package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"flux/internal/config"
	"flux/internal/proto"
)

// The receiving phones and a relay are independent destinations. A desktop
// clipboard change must reach neither while both phones are disconnected.
func explicitShareDesk(t *testing.T, ids ...string) (*Daemon, <-chan string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	wake := make(chan string, 16)
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		wake <- string(body)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(relay.Close)
	d, _ := clipDaemon(t, true)
	d.ctx = t.Context()
	d.pushRelay = &pushRelay{url: relay.URL, client: relay.Client()}
	for i, id := range ids {
		dev := &Device{ID: id, App: "ios", Name: id, Paired: true, Incoming: []string{proto.TypePing, proto.TypeShare, proto.TypeClipboard, proto.TypeNotification, proto.TypeFluxClipboardImage}}
		dev.push.registration.Token = []string{"ab", "cd"}[i]
		d.devices[id] = dev
		t.Cleanup(func() { d.mu.Lock(); dev.push.clear(); d.mu.Unlock() })
	}
	return d, wake
}

func expectWake(t *testing.T, wake <-chan string) {
	t.Helper()
	select {
	case body := <-wake:
		if body != `{"token":"ab"}` {
			t.Fatalf("relay received %q, want only the selected destination", body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the queued request did not wake its destination")
	}
}

func checkShareResult(t *testing.T, result any, err error, queued bool) {
	t.Helper()
	var status struct {
		Queued *bool `json:"queued"`
	}
	if err != nil || json.Unmarshal(mustJSON(result), &status) != nil || status.Queued == nil || *status.Queued != queued {
		t.Fatalf("share result: %v, %v; want queued=%v", result, err, queued)
	}
}

func TestExplicitClipboardTargetsOnePhoneWithoutImplicitBroadcast(t *testing.T) {
	l, phone, _, phoneID := linkPair(t, t.Context())
	d, wake := explicitShareDesk(t, phoneID, "other")
	dev := d.devices[phoneID]
	d.onLocalImage(testPNG(3), "image/png")
	d.onLocalClipboard("automatic clipboard must stay local")
	d.mu.Lock()
	for _, peer := range d.devices {
		if len(peer.push.queue) != 0 || peer.push.flight != nil || !peer.push.nextWake.IsZero() {
			d.mu.Unlock()
			t.Fatalf("background clipboard woke or queued for %s", peer.ID)
		}
	}
	d.mu.Unlock()
	if _, err := d.Call(d.ctx, "clipboard.send", json.RawMessage(`{"text":"no destination"}`)); err == nil {
		t.Fatal("unspecified destination selected a suspended phone")
	}
	result, err := d.Call(d.ctx, "clipboard.send", mustJSON(map[string]string{"device": phoneID, "text": "selected item"}))
	checkShareResult(t, result, err, true)
	expectWake(t, wake)
	d.mu.Lock()
	other := d.devices["other"]
	wrong := len(other.push.queue) > 0 || other.push.flight != nil || !other.push.nextWake.IsZero()
	dev.link, dev.push.confirmed, dev.push.draining = l, l, l
	d.mu.Unlock()
	if wrong {
		t.Fatal("explicit send reached a different enrolled phone")
	}
	got := make(chan *proto.Packet, 3)
	go phone.Receive(func(p *proto.Packet) { got <- p })
	d.sendConnectClipboard(l)
	d.drainPush(dev, l)
	result, err = d.Call(d.ctx, "ping", mustJSON(map[string]string{"device": phoneID, "message": "live"}))
	checkShareResult(t, result, err, false)
	for _, typ := range []string{proto.TypeClipboard, proto.TypePing} {
		select {
		case p := <-got:
			if p.Type != typ || (typ == proto.TypeClipboard && (p.Fields()["manual"] != true || p.Fields()["content"] != "selected item")) {
				t.Fatalf("unexpected packet: %s %s", p.Type, p.Body)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %s on the paired link", typ)
		}
	}
}

func TestExpiredAndDisallowedSharesNeverReachReconnectedPhone(t *testing.T) {
	l, phone, _, phoneID := linkPair(t, t.Context())
	d, _ := explicitShareDesk(t, phoneID)
	dev := d.devices[phoneID]
	if _, err := d.ShareText(dev, "url", "https://example.org/expired"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SendClipboard(dev, "blocked before reconnect"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SendNotification(dev, "old permission", "blocked before reconnect"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	dev.push.queue[0].expires = time.Now().Add(-time.Second)
	d.cfg.Devices = map[string]map[string]bool{dev.ID: {"clipboard": false, "notifications": false}}
	dev.link, dev.push.confirmed, dev.push.draining = l, l, l
	d.mu.Unlock()
	got := make(chan *proto.Packet, 4)
	go phone.Receive(func(p *proto.Packet) { got <- p })
	d.drainPush(dev, l)
	if err := d.send(dev, proto.New(proto.TypePing, nil)); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-got:
		if p.Type != proto.TypePing {
			t.Fatalf("stale share delivered: %s", p.Type)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("live sentinel missing")
	}
	if len(d.clipboard) != 0 {
		t.Fatal("undelivered share appeared in history")
	}
}

func TestRevokeOrUnpairBlocksExplicitShares(t *testing.T) {
	d, _ := explicitShareDesk(t, "one")
	dev := d.devices["one"]
	if err := d.SendSms(dev, []string{"+15550100123"}, "never enqueue SMS"); errCode(err) != "not_supported" {
		t.Fatalf("SMS to an iPhone: %v", err)
	}
	var err error
	if d.trust, err = config.LoadTrust(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SendClipboard(dev, "drop on revoke"); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	d.revokePushLocked(dev)
	left := len(dev.push.queue)
	d.mu.Unlock()
	if _, err := d.SendClipboard(dev, "after revoke"); errCode(err) != "offline" || left != 0 {
		t.Fatalf("revocation left %d requests, new send: %v", left, err)
	}
	dev.Paired = false
	if _, err := d.ShareText(dev, "text", "after unpair"); errCode(err) != "not_paired" {
		t.Fatalf("unpaired send: %v", err)
	}
}

func TestFileWakeDoesNotResurrectCanceledOutbox(t *testing.T) {
	d, wake := explicitShareDesk(t, "one", "two")
	if err := d.loadOutbox(); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "sensitive-filename.txt")
	if err := os.WriteFile(source, []byte("sensitive contents"), 0600); err != nil {
		t.Fatal(err)
	}
	ts, err := d.SendFiles(d.devices["one"], []string{source})
	if err != nil {
		t.Fatal(err)
	}
	expectWake(t, wake)
	if err := d.CancelTransfer(ts[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := d.loadOutbox(); err != nil {
		t.Fatal(err)
	}
	if len(d.outbox.jobs) != 0 {
		t.Fatal("cancelled file survived an outbox reload")
	}
	for _, dev := range d.devices {
		if len(dev.push.queue) != 0 {
			t.Fatal("file was also queued as a replayable packet")
		}
	}
}

func TestQueueRejectsImplicitAndMultipurposePackets(t *testing.T) {
	d, _ := explicitShareDesk(t, "one")
	dev := d.devices["one"]
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range []*proto.Packet{
		proto.New(proto.TypeClipboard, map[string]any{"content": "automatic"}),
		proto.New(proto.TypeShare, map[string]any{"filename": "file", "open": true}),
		proto.New(proto.TypeShare, map[string]any{"text": "text", "manual": true, "scan": true}),
		proto.New(proto.TypeShare, map[string]any{"url": "file:///tmp/file"}),
		proto.New(proto.TypeNotification, map[string]any{"id": "id", "isCancel": true}),
		proto.New(proto.TypeSmsRequest, map[string]any{"messageBody": "not an offline feature"}),
	} {
		if err := d.deferPushLocked(dev, p, time.Now().Add(time.Minute), ""); err == nil {
			t.Fatalf("queued unexpected request: %s %s", p.Type, p.Body)
		}
	}
}

func TestQueuedImageCopiesAreDistinctAndBounded(t *testing.T) {
	d, _ := explicitShareDesk(t, "one")
	dev := d.devices["one"]
	for _, image := range [][]byte{testPNG(1), testPNG(2)} {
		if err := d.clip.SetImage(image, "image/png"); err != nil {
			t.Fatal(err)
		}
		if queued, err := d.SendClipboard(dev, ""); !queued || err != nil {
			t.Fatalf("queue image: queued=%v err=%v", queued, err)
		}
	}
	if _, err := d.sendImageTo(dev, make([]byte, pushBytes+1)); errCode(err) != "too_large" {
		t.Fatalf("oversize image: %v", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(dev.push.queue) != 2 || string(dev.push.queue[0].image) != string(testPNG(1)) || string(dev.push.queue[1].image) != string(testPNG(2)) {
		t.Fatal("explicit clipboard images replaced one another or followed a later copy")
	}
	dev.Incoming = []string{proto.TypeClipboard}
	if d.pushAllowedLocked(dev, dev.push.queue[0]) {
		t.Fatal("a phone that no longer accepts images can still receive its queued image")
	}
}
