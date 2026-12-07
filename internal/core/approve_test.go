package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"flux/internal/approve"
	"flux/internal/config"
	"flux/internal/lan"
	"flux/internal/proto"
)

func approveDaemon() (*Daemon, *Device) {
	d := &Daemon{cfg: &config.Config{}, devices: map[string]*Device{}, logger: log.New(io.Discard, "", 0)}
	dev := &Device{ID: "phone1", Name: "Pixel 8", Paired: true}
	dev.Incoming = []string{proto.TypeFluxApprove}
	d.devices[dev.ID] = dev
	return d, dev
}

func approveRaw(t *testing.T, fields map[string]any) json.RawMessage {
	t.Helper()
	base := map[string]any{
		"device": "phone1", "host": "omarchy-xps", "user": "alice", "service": "sudo",
		"tty": "/dev/pts/3", "time": time.Now().Unix(), "nonce": strings.Repeat("ab", 32),
	}
	for k, v := range fields {
		base[k] = v
	}
	b, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// errCode returns the code of an API error, or "" for another error.
func errCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func TestApproveRequestChecks(t *testing.T) {
	d, dev := approveDaemon()
	cases := []struct {
		name   string
		fields map[string]any
		code   string
	}{
		{"a newline in a field", map[string]any{"user": "alice\nservice=sshd"}, "bad_params"},
		{"a short nonce", map[string]any{"nonce": "abcd"}, "bad_params"},
		{"a negative time", map[string]any{"time": int64(math.MinInt64)}, "bad_params"},
		{"an unknown phone", map[string]any{"device": "other"}, "not_found"},
		{"an offline phone", nil, "offline"},
	}
	for _, c := range cases {
		_, err := d.ApproveRequest(approveRaw(t, c.fields))
		if errCode(err) != c.code {
			t.Errorf("%s: got %v, want the code %s", c.name, err, c.code)
		}
	}
	dev.Paired = false
	if _, err := d.ApproveRequest(approveRaw(t, nil)); errCode(err) != "not_paired" {
		t.Errorf("a phone that is not paired: %v", err)
	}
}

func TestApproveTimeoutLimits(t *testing.T) {
	d, _ := approveDaemon()
	for set, want := range map[int]int{0: 20, 1: 5, 30: 30, 900: 120} {
		d.cfg.ApproveTimeout = set
		if got := d.approveTimeout(); got != want {
			t.Errorf("approve_timeout %d: got %d, want %d", set, got, want)
		}
	}
}

func TestApprovalBook(t *testing.T) {
	var b approvalBook
	a := &approval{id: "a1", kind: "request", device: "phone1", deadline: time.Now().Add(time.Minute)}
	l := &lan.Link{}
	a.bind(l)
	if err := b.add(a); err != nil {
		t.Fatal(err)
	}
	if err := b.add(&approval{id: "a2", kind: "request", device: "phone1", deadline: time.Now().Add(time.Minute)}); errCode(err) != "busy" {
		t.Fatalf("a second request for the same phone: %v", err)
	}

	// No answer yet: the wait returns pending after its slice.
	res, expired, err := b.wait(context.Background(), "a1", 20*time.Millisecond)
	if err != nil || expired != nil || res.State != "pending" {
		t.Fatalf("pending: %+v %v %v", res, expired, err)
	}

	// Another phone and a wrong kind cannot answer.
	if b.deliver("phone2", l, "a1", approvalResult{State: "denied"}) {
		t.Fatal("another phone answered the request")
	}
	if b.deliver("phone1", l, "a1", approvalResult{State: "enrolled"}) {
		t.Fatal("an enrollment answered an approval")
	}
	if b.deliver("phone1", &lan.Link{}, "a1", approvalResult{State: "approved"}) {
		t.Fatal("a different link answered the request")
	}
	if !b.deliver("phone1", l, "a1", approvalResult{State: "approved", Signature: "c2ln"}) {
		t.Fatal("the phone could not answer")
	}
	if b.deliver("phone1", l, "a1", approvalResult{State: "denied"}) {
		t.Fatal("the phone answered twice")
	}
	res, _, err = b.wait(context.Background(), "a1", time.Second)
	if err != nil || res.State != "approved" || res.Signature != "c2ln" {
		t.Fatalf("the answer: %+v %v", res, err)
	}
	if _, _, err := b.wait(context.Background(), "a1", time.Second); errCode(err) != "not_found" {
		t.Fatalf("a request after its answer: %v", err)
	}
}

func TestApprovalExpires(t *testing.T) {
	var b approvalBook
	if err := b.add(&approval{id: "a1", kind: "request", device: "phone1", deadline: time.Now().Add(30 * time.Millisecond)}); err != nil {
		t.Fatal(err)
	}
	_, expired, err := b.wait(context.Background(), "a1", time.Second)
	if expired == nil || expired.device != "phone1" || errCode(err) != "timeout" {
		t.Fatalf("expired %v err %v", expired, err)
	}
	// The phone is free for a new request.
	if err := b.add(&approval{id: "a2", kind: "request", device: "phone1", deadline: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
}

func TestHandleApprove(t *testing.T) {
	sig := base64.StdEncoding.EncodeToString([]byte("0123456789"))
	key := base64.StdEncoding.EncodeToString([]byte("key"))
	// The sizes of an RSA 2048 key of Windows Hello and its signature.
	rsaSig := base64.StdEncoding.EncodeToString(make([]byte, 256))
	rsaKey := base64.StdEncoding.EncodeToString(make([]byte, 294))
	longSig := base64.StdEncoding.EncodeToString(make([]byte, approveMaxSignature+1))
	longKey := base64.StdEncoding.EncodeToString(make([]byte, approveMaxPublicKey+1))
	cases := []struct {
		kind  string
		body  map[string]any
		state string
	}{
		{"request", map[string]any{"kind": "response", "denied": true}, "denied"},
		{"request", map[string]any{"kind": "response", "signature": sig}, "approved"},
		{"request", map[string]any{"kind": "response", "error": "No fingerprint is set up"}, "failed"},
		{"enroll", map[string]any{"kind": "enrolled", "signature": sig, "publicKey": key}, "enrolled"},
		{"request", map[string]any{"kind": "response", "signature": rsaSig}, "approved"},
		{"enroll", map[string]any{"kind": "enrolled", "signature": rsaSig, "publicKey": rsaKey}, "enrolled"},
		{"request", map[string]any{"kind": "response", "signature": longSig}, ""},
		{"enroll", map[string]any{"kind": "enrolled", "signature": rsaSig, "publicKey": longKey}, ""},
		{"request", map[string]any{"kind": "response", "signature": "not base64!"}, ""},
		{"request", map[string]any{"kind": "enrolled", "signature": sig, "publicKey": key}, ""},
	}
	for i, c := range cases {
		d, dev := approveDaemon()
		dev.link = &lan.Link{}
		a := &approval{id: "a1", kind: c.kind, device: dev.ID, deadline: time.Now().Add(time.Minute)}
		a.bind(dev.link)
		if err := d.approvals.add(a); err != nil {
			t.Fatal(err)
		}
		c.body["id"] = "a1"
		d.handleApprove(dev, dev.link, proto.New(proto.TypeFluxApprove, c.body))
		res, _, err := d.approvals.wait(context.Background(), "a1", 10*time.Millisecond)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		want := c.state
		if want == "" {
			want = "pending"
		}
		if res.State != want {
			t.Errorf("case %d: state %q, want %q", i, res.State, want)
		}
	}
}

func startOfflineApproval(t *testing.T, d *Daemon, dev *Device, ctx context.Context, issued int64) approve.Started {
	t.Helper()
	dev.Incoming = []string{proto.TypeFluxApprove}
	res, err := d.startApproval(ctx, "approve.request", approveRaw(t, map[string]any{"device": dev.ID, "time": issued, "rhost": "terminal.example"}))
	if err != nil {
		t.Fatal(err)
	}
	s := res.(approve.Started)
	if s.Timeout != approveDefaultTimeout {
		t.Fatalf("approval deadline changed to %ds", s.Timeout)
	}
	return s
}

func TestReconnectApproval(t *testing.T) {
	d, dev, l, ch := invitePhone(t, http.StatusNoContent)
	// IPC delay must not restart the helper's clock.
	issued := time.Now().Add(-4 * time.Second).Unix()
	s := startOfflineApproval(t, d, dev, context.Background(), issued)
	raw := approveRaw(t, map[string]any{"device": dev.ID})
	if _, err := d.ApproveRequest(raw); errCode(err) != "busy" {
		t.Fatalf("duplicate approval: %v", err)
	}
	// Neither an arbitrary link nor an online but not freshly opted-in
	// link gets the challenge. A response before delivery cannot sign it.
	d.mu.Lock()
	dev.link = l
	d.mu.Unlock()
	d.flushPushApproval(dev, &lan.Link{})
	d.flushPushApproval(dev, l)
	d.handleApprove(dev, l, proto.New(proto.TypeFluxApprove, map[string]any{"kind": "response", "id": s.ID, "signature": "c2ln"}))
	noRequest(t, l, ch, "unconfirmed link")
	reconnectInvites(d, dev, l)
	select {
	case p := <-ch:
		var body struct {
			approveParams
			Kind    string
			Timeout int
		}
		if p.Type != proto.TypeFluxApprove || p.Decode(&body) != nil || body.Kind != "request" || body.ID != s.ID ||
			body.Host != "omarchy-xps" || body.User != "alice" || body.Service != "sudo" || body.TTY != "/dev/pts/3" ||
			body.RHost != "terminal.example" || body.Time != issued || body.Nonce != strings.Repeat("ab", 32) ||
			body.Timeout < 1 || body.Timeout > s.Timeout-4 {
			t.Fatalf("changed or renewed original request: %+v", body)
		}
	case <-time.After(time.Second):
		t.Fatal("missing original approval")
	}
	d.flushPushApproval(dev, l)
	noRequest(t, l, ch, "second flush")
	d.handleApprove(dev, l, proto.New(proto.TypeFluxApprove, map[string]any{"kind": "response", "id": s.ID, "signature": "c2ln"}))
	r, err := d.ApproveWait(context.Background(), s.ID)
	if err != nil || r.(approvalResult).State != "approved" {
		t.Fatalf("live answer: %v, %v", r, err)
	}
}

func TestOfflineApprovalCanceledOrExpired(t *testing.T) {
	for _, reason := range []string{"canceled", "disconnected helper", "expired", "unpaired"} {
		t.Run(reason, func(t *testing.T) {
			d, dev, l, ch := invitePhone(t, http.StatusNoContent)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := startOfflineApproval(t, d, dev, ctx, time.Now().Unix())
			switch reason {
			case "canceled":
				if err := d.ApproveCancel(s.ID); err != nil {
					t.Fatal(err)
				}
			case "disconnected helper":
				cancel()
			case "expired":
				d.approvals.mu.Lock()
				d.approvals.byID[s.ID].deadline = time.Now().Add(-time.Second)
				d.approvals.mu.Unlock()
			case "unpaired":
				if err := d.Unpair(dev); err != nil {
					t.Fatal(err)
				}
				// Even re-enrolling the same identity cannot recover
				// a challenge from the previous pairing.
				d.mu.Lock()
				dev.Paired = true
				dev.push.registration = config.PushRegistration{Token: "ab"}
				d.devices[dev.ID] = dev
				d.mu.Unlock()
			}
			reconnectInvites(d, dev, l)
			noRequest(t, l, ch, reason)
			if reason == "expired" {
				r, err := d.ApproveWait(context.Background(), s.ID)
				if errCode(err) != "timeout" {
					t.Fatalf("expired: %v %v", r, err)
				}
			}
		})
	}
}

func TestOfflineApprovalFallback(t *testing.T) {
	d, dev, l, ch := invitePhone(t, http.StatusServiceUnavailable)
	dev.Incoming = []string{proto.TypeFluxApprove}
	raw := approveRaw(t, map[string]any{"device": dev.ID})
	if _, err := d.ApproveEnroll(raw); errCode(err) != "offline" {
		t.Fatalf("enrollment is live-only: %v", err)
	}
	for _, issued := range []int64{time.Now().Add(-time.Hour).Unix(), time.Now().Add(time.Hour).Unix()} {
		if _, err := d.ApproveRequest(approveRaw(t, map[string]any{"device": dev.ID, "time": issued})); errCode(err) != "timeout" {
			t.Fatalf("stale or future challenge: %v", err)
		}
	}
	s := startOfflineApproval(t, d, dev, context.Background(), time.Now().Unix())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := d.ApproveWait(ctx, s.ID)
	if err != nil || r.(approvalResult).State != "failed" {
		t.Fatalf("relay rejection should release the password prompt immediately: %v %v", r, err)
	}
	if _, err := d.ApproveRequest(raw); errCode(err) != "offline" {
		t.Fatalf("rejected wake during backoff: %v", err)
	}
	reconnectInvites(d, dev, l)
	noRequest(t, l, ch, "local fallback")
}

func TestCancelClaimedApproval(t *testing.T) {
	for _, written := range []bool{false, true} {
		d, dev, l, ch := requestDaemon(t)
		a := &approval{id: "a1", kind: "request", device: dev.ID, deadline: time.Now().Add(time.Minute)}
		a.bind(l)
		ctx := context.Background()
		if !written {
			ctx, a.cancelSend = context.WithCancel(ctx)
		}
		if err := d.approvals.add(a); err != nil {
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		go func() { ended <- d.ApproveCancel(a.id) }()
		<-a.done
		// A canceled writer has not sent anything. A writer already in
		// progress can still succeed; in that case cancel must follow it.
		err := a.send(ctx, proto.New(proto.TypeFluxApprove, map[string]any{"kind": "request", "id": a.id}))
		if written && err != nil || !written && !errors.Is(err, context.Canceled) {
			t.Fatalf("written=%v: %v", written, err)
		}
		if err := <-ended; err != nil {
			t.Fatal(err)
		}
		if written {
			for _, want := range []string{"request", "cancel"} {
				select {
				case p := <-ch:
					if b := p.Fields(); p.Type != proto.TypeFluxApprove || b["kind"] != want || b["id"] != a.id {
						t.Fatalf("want %s, got %s %v", want, p.Type, b)
					}
				case <-time.After(time.Second):
					t.Fatalf("missing %s", want)
				}
			}
		}
		noRequest(t, l, ch, "cancel")
	}
}

func TestLateApprovalResponseCannotWin(t *testing.T) {
	var b approvalBook
	l := &lan.Link{}
	a := &approval{id: "late", kind: "request", device: "phone", deadline: time.Now().Add(-time.Second)}
	a.bind(l)
	if err := b.add(a); err != nil {
		t.Fatal(err)
	}
	if b.deliver(a.device, l, a.id, approvalResult{State: "approved", Signature: "c2ln"}) {
		t.Fatal("a response after the deadline won before the next wait")
	}
}

func TestLiveApprovalAndEnrollment(t *testing.T) {
	d, dev, _, ch := requestDaemon(t) // no relay and no push enrollment
	dev.Incoming = []string{proto.TypeFluxApprove}
	d.cfg.ApproveTimeout = 12
	raw := approveRaw(t, map[string]any{"device": dev.ID})
	for _, kind := range []string{"request", "enroll"} {
		s, err := d.startApproval(context.Background(), "approve."+kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		start := s.(approve.Started)
		timeout := d.cfg.ApproveTimeout
		if kind == "enroll" {
			timeout = enrollTimeout
		}
		for _, want := range []string{kind, "cancel"} {
			if want == "cancel" {
				if err := d.ApproveCancel(start.ID); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case p := <-ch:
				b := p.Fields()
				if p.Type != proto.TypeFluxApprove || b["id"] != start.ID || b["kind"] != want ||
					(want != "cancel" && (b["timeout"] != float64(timeout) || start.Timeout != timeout)) {
					t.Fatalf("wrong live %s: %v", want, b)
				}
			case <-time.After(time.Second):
				t.Fatalf("missing live %s", want)
			}
		}
	}
}
