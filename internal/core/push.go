package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"flux/internal/config"
	"flux/internal/lan"
	"flux/internal/proto"
)

// The endpoint, caller credential, app topic and APNs environment are never
// supplied by a peer. In particular, never follow a redirect with the token
// in its POST body (307/308 would resend it even without Authorization).
type pushRelay struct {
	url    string
	bearer string
	client *http.Client
	active int // under d.mu; cap concurrent outgoing requests across all phones
}

func loadPushRelay() (*pushRelay, error) {
	endpoint, path := os.Getenv("FLUX_PUSH_RELAY_URL"), os.Getenv("FLUX_PUSH_RELAY_TOKEN_FILE")
	if endpoint == "" && path == "" {
		return nil, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.EscapedPath() != "/v1/wake" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || !filepath.IsAbs(path) {
		return nil, errors.New("configure a fixed HTTPS /v1/wake endpoint and an absolute credential file path")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errors.New("cannot open relay credential file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("relay credential must be a private regular file")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || (stat.Uid != 0 && stat.Uid != uint32(os.Geteuid())) {
		return nil, errors.New("relay credential has an unexpected owner")
	}
	b, err := io.ReadAll(io.LimitReader(f, 131))
	b = bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if err != nil || len(b) < 32 || len(b) > 128 {
		return nil, errors.New("invalid relay credential")
	}
	for _, c := range b {
		if c < '!' || c > '~' {
			return nil, errors.New("invalid relay credential")
		}
	}
	return &pushRelay{url: endpoint, bearer: string(b), client: &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// post returns only the HTTP status, never the response body or a transport
// error (which could contain credential material from a misconfigured URL).
func (r *pushRelay) post(ctx context.Context, token string) int {
	// Validated hex permits a fixed, unambiguous JSON envelope. Nothing from
	// the underlying work is available to this function.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		return 0
	}
	req.Header.Set("Authorization", "Bearer "+r.bearer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return 0
	}
	resp.Body.Close()
	return resp.StatusCode
}

func validPushToken(s string) bool {
	if len(s) == 0 || len(s) > 512 || len(s)%2 != 0 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

type devicePush struct {
	registration config.PushRegistration
	confirmed    *lan.Link // freshly opted in on THIS link
	flight       *pushFlight
	nextWake     time.Time
	accepted     bool
	queue        []pendingPush
	expiry       *time.Timer
	draining     *lan.Link
	delivering   *pendingPush
	deliveryStop context.CancelFunc
}

type pushFlight struct{ cancel context.CancelFunc }

func (s *devicePush) onLinkChanged() {
	s.confirmed, s.draining = nil, nil
	if s.flight != nil {
		s.flight.cancel()
		s.flight = nil
	}
	if s.deliveryStop != nil {
		s.deliveryStop()
		s.deliveryStop = nil
		s.delivering = nil
	}
	s.nextWake, s.accepted = time.Time{}, false
}

func (s *devicePush) clear() {
	s.onLinkChanged()
	if s.expiry != nil {
		s.expiry.Stop()
	}
	*s = devicePush{}
}

func (d *Daemon) pushReadyLocked(dev *Device) bool {
	return d.pushRelay != nil && dev.Paired && !dev.badTrust && dev.App == "ios" && dev.push.registration.Token != ""
}

func (d *Daemon) herdrPushAlertsLocked(dev *Device) (input, done bool) {
	reg := &dev.push.registration
	return reg.AgentInput, reg.AgentDone
}

// Only cache capabilities needed for explicit offline operations. Discovery
// cannot populate them; they come from the pinned link at enrollment. Every
// delivery checks the new link's current capabilities, not this saved list.
var pushFeatures = [...]string{
	proto.TypePing, proto.TypeShare, proto.TypeClipboard, proto.TypeNotification,
	proto.TypeFluxClipboardImage, proto.TypeFluxStreamRequest, proto.TypeFluxSpeaker,
	proto.TypeFluxApprove, proto.TypeFluxHerdr, proto.TypeFluxTransfer,
}

func (d *Daemon) registerPush(dev *Device, l *lan.Link, p *proto.Packet) {
	var body struct {
		Token      *string `json:"token"` // missing/null is not a revoke
		AgentInput bool    `json:"agentInput"`
		AgentDone  bool    `json:"agentDone"`
	}
	if len(p.Body) > 1024 || p.PayloadSize != 0 || p.PayloadTransferInfo != nil || json.Unmarshal(p.Body, &body) != nil || body.Token == nil || (*body.Token != "" && !validPushToken(*body.Token)) {
		return
	}
	d.mu.Lock()
	if l == nil || dev.link != l || !dev.Paired || dev.App != "ios" || dev.Cert == nil || l.Cert == nil || !dev.Cert.Equal(l.Cert) {
		d.mu.Unlock()
		return
	}
	if *body.Token == "" {
		d.revokePushLocked(dev)
		d.mu.Unlock()
		return
	}
	reg := config.PushRegistration{Token: strings.ToLower(*body.Token), AgentInput: body.AgentInput, AgentDone: body.AgentDone}
	for _, typ := range pushFeatures {
		if dev.accepts(typ) {
			reg.Incoming = append(reg.Incoming, typ)
		}
	}
	old := &dev.push.registration
	if old.Token != reg.Token || old.AgentInput != reg.AgentInput || old.AgentDone != reg.AgentDone || !slices.Equal(old.Incoming, reg.Incoming) {
		if err := d.trust.Update(dev.ID, func(t *config.TrustedDevice) { t.Push = &reg }); err != nil {
			d.logf("could not persist push enrollment")
		}
		dev.push.registration = reg
		d.markDirty()
	}
	first := dev.push.confirmed != l
	dev.push.confirmed = l
	start := len(dev.push.queue) != 0 && dev.push.draining != l
	if start {
		dev.push.draining = l
	}
	d.mu.Unlock()
	// Never block receive on a send: clipboard image transfer needs this
	// very receiver to complete the reverse tunnel handshake.
	if first {
		go d.flushPushApproval(dev, l)
	}
	if start {
		go d.drainPush(dev, l)
	}
}

func (d *Daemon) revokePushLocked(dev *Device) {
	if dev.push.registration.Token == "" {
		return
	}
	dev.push.clear()
	d.failPushApprovalLocked(dev)
	if err := d.trust.Update(dev.ID, func(t *config.TrustedDevice) { t.Push = nil }); err != nil {
		d.logf("could not persist push revocation")
	}
	d.markDirty()
}

// wakePushLocked only schedules a generic notice. true does not mean a
// notification was displayed, or that any data/action reached the phone.
func (d *Daemon) wakePushLocked(dev *Device) bool {
	if dev.link != nil || !d.pushReadyLocked(dev) || d.ctx.Err() != nil {
		return false
	}
	s := &dev.push
	if s.flight != nil {
		return true
	}
	if time.Now().Before(s.nextWake) {
		return s.accepted
	}
	r := d.pushRelay
	if r.active >= 8 {
		return false
	}
	ctx, cancel := context.WithCancel(d.ctx)
	flight := &pushFlight{cancel}
	s.flight = flight
	r.active++
	token := s.registration.Token
	go func() {
		status := r.post(ctx, token)
		cancel()
		d.mu.Lock()
		defer d.mu.Unlock()
		r.active--
		if s.flight != flight || s.registration.Token != token {
			return
		}
		s.flight = nil
		s.accepted = status == http.StatusNoContent
		s.nextWake = time.Now().Add(30 * time.Second)
		if status == http.StatusGone {
			d.revokePushLocked(dev)
		} else if !s.accepted {
			s.nextWake = time.Now().Add(time.Minute)
			d.failPushApprovalLocked(dev)
			d.logf("push wake not accepted; work can still be fetched on reconnect")
		}
	}()
	return true
}
