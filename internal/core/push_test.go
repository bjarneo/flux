package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"flux/internal/config"
	"flux/internal/lan"
	"flux/internal/proto"
)

func pushTestDevice(t *testing.T) (*Daemon, *Device, *lan.Link) {
	t.Helper()
	d, dev := sessionDaemon(t, &config.Config{})
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	trust, err := config.LoadTrust()
	if err != nil {
		t.Fatal(err)
	}
	cert, _, err := proto.LoadOrCreateCert(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dev.App, dev.Cert = "ios", cert.Leaf
	dev.Incoming = []string{proto.TypePing, proto.TypeClipboard, proto.TypeFluxApprove, proto.TypeRunCommandRequest}
	l := &lan.Link{Cert: dev.Cert}
	dev.link = l
	d.trust = trust
	if err := trust.Put(config.TrustedDevice{ID: dev.ID, CertPEM: proto.CertPEM(dev.Cert)}); err != nil {
		t.Fatal(err)
	}
	return d, dev, l
}

func TestPushEnrollmentBoundToPinAndPrivateAcrossRestart(t *testing.T) {
	d, dev, l := pushTestDevice(t)
	logs := &logLines{}
	d.logger = log.New(logs, "", 0)
	d.pushRelay = &pushRelay{}
	token := config.NewID(32)
	reg := proto.New(proto.TypeFluxPushRegister, map[string]any{"token": token, "agentInput": true})
	dev.Paired = false
	dev.pairState, dev.pairLink = "confirm", l
	d.handlePacket(dev, l, reg)
	if len(dev.confirmQueue) != 0 || dev.push.registration.Token != "" {
		t.Fatal("unpaired registration retained")
	}
	dev.Paired = true
	d.registerPush(dev, &lan.Link{Cert: dev.Cert}, reg)
	if d.pushReadyLocked(dev) {
		t.Fatal("registration from superseded TLS link accepted")
	}
	dev.App = "android"
	d.registerPush(dev, l, reg)
	if dev.push.registration.Token != "" {
		t.Fatal("non-iPhone registration accepted")
	}
	dev.App = "ios"
	d.handlePacket(dev, l, reg)
	for _, invalid := range []any{map[string]any{}, map[string]any{"token": nil}, map[string]any{"token": "not-hex"}} {
		d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, invalid))
	}
	if !d.pushReadyLocked(dev) || dev.push.registration.Token != token {
		t.Fatal("valid enrollment missing after malformed update")
	}
	if state := d.Snapshot(); bytes.Contains(state, []byte(token)) || !bytes.Contains(state, []byte(`"pushReady":true`)) || logs.has(token) {
		t.Fatal("IPC or log enrollment disclosure, or missing readiness")
	}
	reopened, err := config.LoadTrust()
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := reopened.Get(dev.ID)
	restored := newDevice(dev.ID)
	if err := restored.applyTrust(entry); err != nil {
		t.Fatal(err)
	}
	if !d.pushReadyLocked(restored) || !restored.accepts(proto.TypeFluxApprove) || restored.accepts(proto.TypeRunCommandRequest) || !restored.push.registration.AgentInput || restored.push.registration.AgentDone {
		t.Fatal("wrong enrollment or capabilities restored from trust")
	}
	info, err := os.Stat(filepath.Join(config.DataDir(), "devices.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("enrollment is not in a private trust file")
	}
	d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, map[string]any{"token": ""}))
	entry, _ = d.trust.Get(dev.ID)
	if entry.Push != nil || d.pushReadyLocked(dev) {
		t.Fatal("revocation left an enrollment")
	}
	d.registerPush(dev, l, reg)
	d.mu.Lock()
	dev.link = nil
	dev.push.onLinkChanged()
	d.mu.Unlock()
	if err := d.Unpair(dev); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.trust.Get(dev.ID); ok || dev.push.registration.Token != "" {
		t.Fatal("unpair kept registration")
	}
}

func configureTestRelay(t *testing.T, srv *httptest.Server) (*pushRelay, string) {
	t.Helper()
	bearer := config.NewID(32)
	path := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(path, []byte(bearer+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLUX_PUSH_RELAY_URL", srv.URL+"/v1/wake")
	t.Setenv("FLUX_PUSH_RELAY_TOKEN_FILE", path)
	r, err := loadPushRelay()
	if err != nil {
		t.Fatal(err)
	}
	r.client.Transport = srv.Client().Transport
	return r, bearer
}

func TestPushRelayFailsClosed(t *testing.T) {
	t.Setenv("FLUX_PUSH_RELAY_URL", "")
	t.Setenv("FLUX_PUSH_RELAY_TOKEN_FILE", "")
	if r, err := loadPushRelay(); r != nil || err != nil {
		t.Fatal("unconfigured relay was not idle")
	}
	file := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(file, []byte(config.NewID(32)), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FLUX_PUSH_RELAY_TOKEN_FILE", file)
	t.Setenv("FLUX_PUSH_RELAY_URL", "https://relay.invalid/v1/wake")
	if r, err := loadPushRelay(); r != nil || err == nil {
		t.Fatal("accepted nonprivate credential")
	}
	if err := os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"http://relay.invalid/v1/wake", "https://user@relay.invalid/v1/wake", "https://relay.invalid/v1/wake?env=production", "https://relay.invalid/other"} {
		t.Setenv("FLUX_PUSH_RELAY_URL", endpoint)
		if r, err := loadPushRelay(); r != nil || err == nil {
			t.Fatal("accepted unsafe relay endpoint")
		}
	}
	var followed atomic.Bool
	sink := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer sink.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	r, _ := configureTestRelay(t, srv)
	if r.post(context.Background(), config.NewID(32)) != http.StatusTemporaryRedirect || followed.Load() {
		t.Fatal("redirect leaked registration to another endpoint")
	}
}

func TestPushWakeCoalescesWithoutWorkDisclosure(t *testing.T) {
	type received struct {
		auth, path, method, contentType string
		body                            []byte
	}
	requests := make(chan received, 2)
	var count atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		b, _ := io.ReadAll(r.Body)
		requests <- received{r.Header.Get("Authorization"), r.URL.RequestURI(), r.Method, r.Header.Get("Content-Type"), b}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	d, dev, l := pushTestDevice(t)
	r, bearer := configureTestRelay(t, srv)
	d.pushRelay = r
	token := config.NewID(32)
	d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, map[string]string{"token": token}))
	d.mu.Lock()
	dev.link = nil
	dev.push.onLinkChanged()
	for range pushItems {
		p := proto.New(proto.TypePing, map[string]string{"message": "a private message"})
		if err := d.deferPushLocked(dev, p, time.Now().Add(time.Minute), ""); err != nil {
			d.mu.Unlock()
			t.Fatal(err)
		}
	}
	if err := d.deferPushLocked(dev, proto.New(proto.TypePing, nil), time.Now().Add(time.Minute), ""); errCode(err) != "full" {
		d.mu.Unlock()
		t.Fatal("queue did not stop at its limit")
	}
	for _, typ := range []string{proto.TypeRunCommandRequest, proto.TypeFluxApprove, proto.TypeFluxHerdr, proto.TypeFluxMic, proto.TypeClipboardConnect} {
		dev.Incoming = append(dev.Incoming, typ)
		if err := d.deferPushLocked(dev, proto.New(typ, nil), time.Now().Add(time.Minute), ""); errCode(err) != "unsupported" {
			d.mu.Unlock()
			t.Fatal("control, history or live protocol entered generic queue")
		}
	}
	d.mu.Unlock()
	select {
	case got := <-requests:
		var fields map[string]string
		if got.method != "POST" || got.path != "/v1/wake" || got.auth != "Bearer "+bearer || got.contentType != "application/json" || json.Unmarshal(got.body, &fields) != nil || len(fields) != 1 || fields["token"] != token {
			t.Fatal("wake was not a fixed authenticated token-only request")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no wake")
	}
	waitFor(t, "accepted wake", func() bool { return field(d, func() bool { return dev.push.accepted }) })
	d.mu.Lock()
	if !d.wakePushLocked(dev) || count.Load() != 1 {
		d.mu.Unlock()
		t.Fatal("duplicate wake")
	}
	dev.link = l
	dev.push.onLinkChanged()
	d.mu.Unlock()
	// Opening Flux is not consent after disabling wake while offline.
	d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, map[string]string{"token": ""}))
	if field(d, func() bool { return len(dev.push.queue) != 0 || dev.push.confirmed != nil }) {
		t.Fatal("opt-out delivered or retained queued work")
	}
}

func TestPushFreshRegistrationDeliversOnlyUnexpiredAllowedItems(t *testing.T) {
	d, dev, _ := pushTestDevice(t)
	onDesk, onPhone, _, _ := linkPair(t, d.ctx)
	defer onDesk.Close()
	defer onPhone.Close()
	dev.link, dev.Cert = onDesk, onDesk.Cert
	d.pushRelay = &pushRelay{}
	token := config.NewID(32)
	reg := proto.New(proto.TypeFluxPushRegister, map[string]string{"token": token})
	d.registerPush(dev, onDesk, reg)
	d.mu.Lock()
	dev.link = nil
	dev.push.onLinkChanged()
	// A previously accepted/coalesced wake avoids a network call in this test.
	dev.push.nextWake, dev.push.accepted = time.Now().Add(time.Minute), true
	for _, v := range []struct {
		p   *proto.Packet
		key string
	}{
		{proto.New(proto.TypePing, map[string]string{"message": "withdrawn"}), "withdraw"},
		{proto.New(proto.TypeClipboard, map[string]any{"content": "private", "manual": true}), ""},
		{proto.New(proto.TypePing, map[string]string{"message": "expired"}), "ttl"},
		{proto.New(proto.TypePing, map[string]string{"message": "deliver"}), ""},
	} {
		if err := d.deferPushLocked(dev, v.p, time.Now().Add(time.Minute), v.key); err != nil {
			d.mu.Unlock()
			t.Fatal(err)
		}
	}
	d.cancelPushLocked(dev, "withdraw")
	for i, v := range dev.push.queue {
		if v.key == "ttl" {
			dev.push.queue[i].expires = time.Now().Add(-time.Second)
		}
	}
	d.cfg.Devices = map[string]map[string]bool{dev.ID: {"clipboard": false}}
	dev.link = onDesk
	dev.push.onLinkChanged()
	d.mu.Unlock()
	got := make(chan *proto.Packet, 4)
	go onPhone.Receive(func(p *proto.Packet) { got <- p })
	d.registerPush(dev, onDesk, reg)
	select {
	case p := <-got:
		if p.Type != proto.TypePing || p.Fields()["message"] != "deliver" {
			t.Fatal("private, expired or cancelled item reached phone")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("fresh registration did not deliver pending ping")
	}
	waitFor(t, "drained push queue", func() bool {
		return field(d, func() bool { return len(dev.push.queue) == 0 && dev.push.draining == nil })
	})
	if b := string(d.Snapshot()); strings.Contains(b, "withdrawn") || strings.Contains(b, "private") {
		t.Fatal("sensitive pending work appeared in IPC")
	}
}

type delayedPushTransport struct {
	started chan struct{}
	reply   chan int
}

func (rt delayedPushTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	close(rt.started)
	// A provider response may already be in flight when unpair, refresh, or
	// a new TLS link cancels the old request.
	status := <-rt.reply
	return &http.Response{StatusCode: status, Body: http.NoBody, Header: make(http.Header), Request: r}, nil
}

func TestPushRelayFailureAffectsOnlyCurrentEnrollment(t *testing.T) {
	for _, tc := range []struct {
		name      string
		code      int
		refresh   bool
		wantReady bool
	}{
		{"gone", http.StatusGone, false, false},
		{"gone-after-refresh", http.StatusGone, true, true},
		{"provider-unavailable", http.StatusServiceUnavailable, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, dev, l := pushTestDevice(t)
			rt := delayedPushTransport{make(chan struct{}), make(chan int, 1)}
			d.pushRelay = &pushRelay{url: "https://relay.invalid/v1/wake", client: &http.Client{Transport: rt}}
			token := config.NewID(32)
			register := func() {
				d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, map[string]string{"token": token}))
			}
			register()
			d.mu.Lock()
			dev.link = nil
			dev.push.onLinkChanged()
			started := d.wakePushLocked(dev)
			d.mu.Unlock()
			if !started {
				t.Fatal("wake not scheduled")
			}
			select {
			case <-rt.started:
			case <-time.After(time.Second):
				t.Fatal("wake not attempted")
			}
			if tc.refresh {
				d.mu.Lock()
				dev.link = l
				dev.push.onLinkChanged()
				d.mu.Unlock()
				token = config.NewID(32)
				register()
			}
			rt.reply <- tc.code
			waitFor(t, "relay response", func() bool { return field(d, func() bool { return d.pushRelay.active == 0 }) })
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.pushReadyLocked(dev) != tc.wantReady {
				t.Fatal("wrong enrollment after relay response")
			}
			tr, _ := d.trust.Get(dev.ID)
			if tc.wantReady && (tr.Push == nil || tr.Push.Token != token) || !tc.wantReady && tr.Push != nil {
				t.Fatal("persisted wrong enrollment")
			}
			if tc.code == http.StatusServiceUnavailable && d.wakePushLocked(dev) {
				t.Fatal("provider outage did not back off")
			}
		})
	}
}

func TestPushQueueExpiresWhilePhoneStaysAway(t *testing.T) {
	d, dev, l := pushTestDevice(t)
	d.pushRelay = &pushRelay{}
	d.registerPush(dev, l, proto.New(proto.TypeFluxPushRegister, map[string]string{"token": config.NewID(32)}))
	d.mu.Lock()
	dev.link = nil
	dev.push.onLinkChanged()
	dev.push.nextWake, dev.push.accepted = time.Now().Add(time.Minute), true
	err := d.deferPushLocked(dev, proto.New(proto.TypePing, map[string]string{"message": "private"}), time.Now().Add(25*time.Millisecond), "")
	d.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "release of expired payload", func() bool { return field(d, func() bool { return dev.push.queue == nil && dev.push.expiry == nil }) })
}
