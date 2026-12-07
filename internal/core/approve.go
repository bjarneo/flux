package core

// fluxd carries approval and enrollment requests between the flux-approve
// helper, the flux CLI, and the phone. It checks the format of each field,
// but it does not check signatures and it cannot make them: the helper
// checks each signature with the key file that only root can change.
// docs/approve.md is the security design.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"

	"flux/internal/approve"
	"flux/internal/lan"
	"flux/internal/proto"
)

// The wait for the phone, in seconds. config.toml sets approve_timeout.
const (
	approveMinTimeout     = 5
	approveDefaultTimeout = 20
	approveMaxTimeout     = 120
	enrollTimeout         = 120
)

// The longest signature and public key in an answer of a phone, in bytes.
// An RSA 2048 key of Windows Hello signs with 256 bytes, and its
// SubjectPublicKeyInfo has 294 bytes. An EC P-256 key needs at most 72 and 91
// bytes. The helper checks the key and the signature, so these limits only
// keep the answers small.
const (
	approveMaxSignature = 256
	approveMaxPublicKey = 512
)

// waitSlice is the longest time 1 approve.wait call blocks. A longer wait
// returns the state "pending", and the client calls again. The flux CLI
// gives up on a call after 60 seconds.
var waitSlice = 50 * time.Second

// approvalResult is the answer of the phone, as approve.wait returns it.
type approvalResult struct {
	State     string `json:"state"`
	Signature string `json:"signature,omitempty"`
	PublicKey string `json:"publicKey,omitempty"`
	Message   string `json:"message,omitempty"`
}

type approval struct {
	id       string
	kind     string // "request" or "enroll"
	device   string
	deadline time.Time
	done     chan struct{}
	result   *approvalResult

	ctx        context.Context
	challenge  *approve.Request // only while an offline request awaits its first delivery
	expiry     *time.Timer
	link       *lan.Link // bound once, when the request is claimed for delivery
	sent       chan struct{}
	written    bool               // read only after sent closes
	cancelSend context.CancelFunc // interrupts a claimed offline request waiting on the TLS writer
}

func (a *approval) bind(l *lan.Link) {
	a.link, a.sent = l, make(chan struct{})
}

func (a *approval) send(ctx context.Context, p *proto.Packet) error {
	defer close(a.sent)
	// This also bounds ordinary live requests and enrollment if another
	// write on the link is slow. A reconnect already has this deadline.
	if end, ok := ctx.Deadline(); !ok || a.deadline.Before(end) {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, a.deadline)
		defer cancel()
	}
	err := a.link.SendContext(ctx, p)
	a.written = err == nil
	return err
}

// cancelPhone runs after removal from the book. An invitation that never
// left the book needs no cancel; never send a cancel to a replacement link.
func (a *approval) cancelPhone() {
	if a.link != nil {
		<-a.sent
		if !a.written {
			return
		}
		_ = a.link.Send(proto.New(proto.TypeFluxApprove, map[string]any{"kind": "cancel", "id": a.id}))
	}
}

func (a *approval) clearChallenge() {
	a.challenge = nil
	if a.expiry != nil {
		a.expiry.Stop()
		a.expiry = nil
	}
}

func (a *approval) live() bool {
	return a.result == nil && time.Now().Before(a.deadline) && (a.ctx == nil || a.ctx.Err() == nil)
}

func (a *approval) finish(r approvalResult) {
	a.clearChallenge()
	if a.cancelSend != nil {
		a.cancelSend()
	}
	if a.result == nil {
		close(a.done)
	}
	a.result = &r
}

// approvalBook holds the requests that wait for a phone.
type approvalBook struct {
	mu   sync.Mutex
	byID map[string]*approval
}

// add stores a new request. A phone has at most 1 request at a time.
func (b *approvalBook) add(a *approval) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byID == nil {
		b.byID = map[string]*approval{}
	}
	// A request whose helper stopped before approve.wait stays until here.
	for id, other := range b.byID {
		if time.Since(other.deadline) > time.Minute {
			delete(b.byID, id)
		}
	}
	for _, other := range b.byID {
		if other.device == a.device && other.live() {
			return apiErr("busy", "Another request waits for this phone")
		}
	}
	a.done = make(chan struct{})
	if a.challenge != nil {
		// Even if the helper never calls wait, forget the secret at its
		// original deadline. No request is saved or recreated.
		a.expiry = time.AfterFunc(time.Until(a.deadline), func() {
			b.mu.Lock()
			a.clearChallenge()
			b.mu.Unlock()
		})
	}
	b.byID[a.id] = a
	return nil
}

// pending returns the number of requests that wait for an answer.
func (b *approvalBook) pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, a := range b.byID {
		if a.live() {
			n++
		}
	}
	return n
}

// deliver stores the answer of a phone. It accepts only an answer from the
// phone that got the request, of the kind that the request expects, and
// only once.
func (b *approvalBook) deliver(device string, l *lan.Link, id string, r approvalResult) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.byID[id]
	if a == nil || a.device != device || l == nil || a.link != l || !a.live() {
		return false
	}
	switch r.State {
	case "approved":
		if a.kind != "request" {
			return false
		}
	case "enrolled":
		if a.kind != "enroll" {
			return false
		}
	}
	a.finish(r)
	return true
}

// wait blocks until the phone answers, the request expires, or slice ends.
// On expiry it returns the original request so its link can be notified.
func (b *approvalBook) wait(ctx context.Context, id string, slice time.Duration) (res approvalResult, expired *approval, err error) {
	b.mu.Lock()
	a := b.byID[id]
	b.mu.Unlock()
	if a == nil {
		return res, nil, apiErr("not_found", "No request with ID %s", id)
	}
	t := time.NewTimer(min(slice, max(time.Until(a.deadline), 0)))
	defer t.Stop()
	select {
	case <-a.done:
		// Recheck under the same lock as cancellation and delivery below.
	case <-t.C:
		// A timely response wins even if the timer fired before wait ran.
	case <-ctx.Done():
		return res, nil, ctx.Err()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byID[id] != a {
		return res, nil, apiErr("not_found", "No request with ID %s", id)
	}
	if a.result != nil {
		delete(b.byID, id)
		return *a.result, nil, nil
	}
	if !time.Now().Before(a.deadline) {
		if a.cancelSend != nil {
			a.cancelSend()
		}
		a.clearChallenge()
		delete(b.byID, id)
		return res, a, apiErr("timeout", "The phone did not answer in time")
	}
	return approvalResult{State: "pending"}, nil, nil
}

func (b *approvalBook) remove(id string) *approval {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.byID[id]
	if a != nil {
		a.finish(approvalResult{State: "failed"})
		delete(b.byID, id)
	}
	return a
}

type approveParams struct {
	ID      string `json:"id"`
	Device  string `json:"device"`
	Host    string `json:"host"`
	User    string `json:"user"`
	Service string `json:"service"`
	TTY     string `json:"tty"`
	RHost   string `json:"rhost"`
	Time    int64  `json:"time"`
	Nonce   string `json:"nonce"`
}

func newApprovalID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// approveTimeout returns approve_timeout in seconds, from 5 to 120.
func (d *Daemon) approveTimeout() int {
	d.mu.Lock()
	t := d.cfg.ApproveTimeout
	d.mu.Unlock()
	if t == 0 {
		t = approveDefaultTimeout
	}
	return min(max(t, approveMinTimeout), approveMaxTimeout)
}

// approveDeviceLocked checks the capability before creating a challenge.
// Enrollment always needs a live link.
func (d *Daemon) approveDeviceLocked(dev *Device, allowWake bool) error {
	if !dev.Paired {
		return apiErr("not_paired", "%s is not paired", dev.Name)
	}
	if dev.link == nil && !(allowWake && d.pushReadyLocked(dev)) {
		return offline(dev)
	}
	if !dev.accepts(proto.TypeFluxApprove) {
		return apiErr("unsupported", "Update Flux on %s to approve sudo", dev.Name)
	}
	return nil
}

// ApproveRequest sends an approval request to the phone in the key file.
func (d *Daemon) ApproveRequest(raw json.RawMessage) (any, error) {
	return d.approveRequest(context.Background(), raw)
}

func (d *Daemon) approveRequest(ctx context.Context, raw json.RawMessage) (any, error) {
	var p approveParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, apiErr("bad_params", "params: %v", err)
	}
	req := approve.Request{Host: p.Host, User: p.User, Service: p.Service, TTY: p.TTY, RHost: p.RHost, Time: p.Time, Nonce: p.Nonce}
	if _, err := req.Message(); err != nil {
		return nil, apiErr("bad_params", "%v", err)
	}
	timeout := d.approveTimeout()
	d.mu.Lock()
	dev := d.devices[p.Device]
	if err := ctx.Err(); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	if dev == nil {
		d.mu.Unlock()
		return nil, apiErr("not_found", "The phone of the key is not known to fluxd")
	}
	if err := d.approveDeviceLocked(dev, true); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	name := dev.Name
	now := time.Now()
	wait := time.Duration(timeout) * time.Second
	a := &approval{id: newApprovalID(), kind: "request", device: dev.ID, deadline: now.Add(wait), ctx: ctx}
	if dev.link == nil {
		// The helper took its timestamp before connecting to IPC. Do
		// not turn a delayed/stale IPC request into a new wake deadline.
		age := now.Sub(time.Unix(req.Time, 0))
		if age >= wait || age < -5*time.Second {
			d.mu.Unlock()
			return nil, apiErr("timeout", "The approval request is no longer current")
		}
		a.deadline = a.deadline.Add(-max(0, age))
		a.challenge = &req
	} else {
		a.bind(dev.link)
	}
	if err := d.approvals.add(a); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	if a.link == nil {
		if !d.wakePushLocked(dev) {
			d.approvals.remove(a.id)
			err := offline(dev)
			d.mu.Unlock()
			return nil, err
		}
		d.mu.Unlock()
	} else {
		d.mu.Unlock()
		if err := a.send(ctx, a.requestPacket(&req, timeout)); err != nil {
			d.approvals.remove(a.id)
			return nil, err
		}
	}
	d.logf("approval: %s for %s asks %s", req.Service, req.User, name)
	return approve.Started{ID: a.id, Timeout: timeout, Name: name}, nil
}

func (a *approval) requestPacket(req *approve.Request, timeout int) *proto.Packet {
	return proto.New(proto.TypeFluxApprove, map[string]any{
		"kind": "request", "id": a.id, "host": req.Host, "user": req.User, "service": req.Service,
		"tty": req.TTY, "rhost": req.RHost, "time": req.Time, "nonce": req.Nonce, "timeout": timeout,
	})
}

// flushPushApproval may claim an original challenge only once, on a
// freshly opted-in link. A second reconnect never replays a sent request.
func (d *Daemon) flushPushApproval(dev *Device, l *lan.Link) {
	d.mu.Lock()
	if l == nil || d.devices[dev.ID] != dev || dev.link != l || dev.push.confirmed != l || !d.pushReadyLocked(dev) {
		d.mu.Unlock()
		return
	}
	b := &d.approvals
	b.mu.Lock()
	var send *approval
	var packet *proto.Packet
	var sendCtx context.Context
	for _, a := range b.byID {
		if a.device != dev.ID || a.challenge == nil || !a.live() {
			continue
		}
		remaining := int(time.Until(a.deadline) / time.Second)
		if remaining < 1 || !dev.accepts(proto.TypeFluxApprove) {
			a.finish(approvalResult{State: "failed", Message: "The phone cannot take the request in time"})
			break
		}
		send, packet = a, a.requestPacket(a.challenge, remaining)
		a.clearChallenge()
		a.bind(l)
		sendCtx, a.cancelSend = context.WithDeadline(a.ctx, a.deadline)
		break
	}
	b.mu.Unlock()
	d.mu.Unlock()
	if send != nil {
		if err := send.send(sendCtx, packet); err != nil {
			b.deliver(dev.ID, l, send.id, approvalResult{State: "failed", Message: "The phone disconnected"})
		}
		b.mu.Lock()
		send.cancelSend()
		send.cancelSend = nil
		b.mu.Unlock()
	}
}

// A failed wake must release PAM immediately, not after approve_timeout.
// A request that already reached a paired link no longer needs a wake.
func (d *Daemon) failPushApprovalLocked(dev *Device) {
	b := &d.approvals
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range b.byID {
		if a.device != dev.ID {
			continue
		}
		if a.challenge != nil {
			a.finish(approvalResult{State: "failed", Message: "The phone could not be reached"})
		} else if a.cancelSend != nil && dev.push.registration.Token == "" && a.result == nil {
			// Opt-in was revoked while the original request waited for
			// the TLS writer. If it crossed the wire first, dismiss it.
			a.finish(approvalResult{State: "failed", Message: "Push approval was canceled"})
			go a.cancelPhone()
		}
	}
}

func (d *Daemon) cancelDeviceApprovalsLocked(dev *Device) {
	b := &d.approvals
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range b.byID {
		if a.device == dev.ID {
			a.finish(approvalResult{State: "failed", Message: "The phone is no longer paired"})
		}
	}
}

// ApproveEnroll asks a phone to make a key for approvals.
func (d *Daemon) ApproveEnroll(raw json.RawMessage) (any, error) {
	var p approveParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, apiErr("bad_params", "params: %v", err)
	}
	e := approve.Enrollment{Host: p.Host, User: p.User, Time: p.Time, Nonce: p.Nonce}
	if _, err := e.Message(nil); err != nil {
		return nil, apiErr("bad_params", "%v", err)
	}
	dev, err := d.pick(p.Device)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	if err := d.approveDeviceLocked(dev, false); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	a := &approval{id: newApprovalID(), kind: "enroll", device: dev.ID, deadline: time.Now().Add(enrollTimeout * time.Second)}
	a.bind(dev.link)
	name := dev.Name
	if err := d.approvals.add(a); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	d.mu.Unlock()
	body := map[string]any{
		"kind": "enroll", "id": a.id, "host": e.Host, "user": e.User, "time": e.Time, "nonce": e.Nonce, "timeout": enrollTimeout,
	}
	if err := a.send(context.Background(), proto.New(proto.TypeFluxApprove, body)); err != nil {
		d.approvals.remove(a.id)
		return nil, err
	}
	d.logf("approval: enrollment for %s asks %s", e.User, name)
	return approve.Started{ID: a.id, Device: dev.ID, Name: name, Timeout: enrollTimeout}, nil
}

// startApproval starts an approval or an enrollment. The IPC server ends
// ctx when the connection of the helper closes, and the request then ends
// and closes on the phone. So a helper that stops does not keep the phone
// busy until the timeout.
func (d *Daemon) startApproval(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var res any
	var err error
	if method == "approve.enroll" {
		res, err = d.ApproveEnroll(raw)
	} else {
		res, err = d.approveRequest(ctx, raw)
	}
	if s, ok := res.(approve.Started); ok && err == nil {
		d.cancelOnClose(ctx, s.ID)
	}
	return res, err
}

// cancelOnClose ends the request id when ctx ends. After an answer, the
// request is gone, and the cancel does nothing.
func (d *Daemon) cancelOnClose(ctx context.Context, id string) {
	context.AfterFunc(ctx, func() { _ = d.ApproveCancel(id) })
}

// ApproveWait waits for the answer of the phone. An expired request is
// cancelled on the phone.
func (d *Daemon) ApproveWait(ctx context.Context, id string) (any, error) {
	res, expired, err := d.approvals.wait(ctx, id, waitSlice)
	if expired != nil {
		// A slow link must not hold up the local password prompt.
		go expired.cancelPhone()
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// ApproveCancel ends a request and closes it on the phone.
func (d *Daemon) ApproveCancel(id string) error {
	a := d.approvals.remove(id)
	if a == nil {
		return apiErr("not_found", "No request with ID %s", id)
	}
	a.cancelPhone()
	return nil
}

// handleApprove takes the answer of a phone.
func (d *Daemon) handleApprove(dev *Device, l *lan.Link, p *proto.Packet) {
	var b struct {
		Kind      string `json:"kind"`
		ID        string `json:"id"`
		Denied    bool   `json:"denied"`
		Signature string `json:"signature"`
		PublicKey string `json:"publicKey"`
		Error     string `json:"error"`
	}
	if p.Decode(&b) != nil || b.ID == "" {
		return
	}
	var r approvalResult
	switch {
	case b.Kind == "response" && b.Denied:
		r = approvalResult{State: "denied"}
	case b.Kind == "response" && b.Error != "":
		r = approvalResult{State: "failed", Message: cleanMessage(b.Error)}
	case b.Kind == "response" && validBase64(b.Signature, approveMaxSignature):
		r = approvalResult{State: "approved", Signature: b.Signature}
	case b.Kind == "enrolled" && validBase64(b.Signature, approveMaxSignature) && validBase64(b.PublicKey, approveMaxPublicKey):
		r = approvalResult{State: "enrolled", Signature: b.Signature, PublicKey: b.PublicKey}
	default:
		d.logf("approval: %s sent an answer that fluxd does not know", dev.Name)
		return
	}
	d.mu.Lock()
	name := dev.Name
	accepted := dev.Paired && dev.link == l && d.devices[dev.ID] == dev && d.approvals.deliver(dev.ID, l, b.ID, r)
	d.mu.Unlock()
	if !accepted {
		d.logf("approval: %s answered a request that does not wait", name)
	}
}

// validBase64 reports whether s is standard base64 of at most n bytes.
func validBase64(s string, n int) bool {
	if s == "" {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(b) > 0 && len(b) <= n
}

// cleanMessage keeps an error text of the phone short and on 1 line.
func cleanMessage(s string) string {
	if approve.CheckField("error", s) != nil {
		return "The phone could not approve the request"
	}
	return s
}
