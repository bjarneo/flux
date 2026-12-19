package core

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"flux/internal/proto"
)

// clipPacketsUntilPing returns the clipboard packets that the phone got
// before a marker ping. The ping goes after all earlier sends on the link.
func clipPacketsUntilPing(t *testing.T, d *Daemon, onDesk interface{ Send(*proto.Packet) error }, fromDesk chan *proto.Packet) []*proto.Packet {
	t.Helper()
	_ = onDesk.Send(proto.New(proto.TypePing, nil))
	var got []*proto.Packet
	for {
		select {
		case p := <-fromDesk:
			switch p.Type {
			case proto.TypePing:
				return got
			case proto.TypeClipboard, proto.TypeClipboardConnect, proto.TypeFluxClipboardImage:
				got = append(got, p)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no marker packet")
		}
	}
}

func historyHas(d *Daemon, text string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.clipboard {
		if e.Text == text {
			return true
		}
	}
	return false
}

func snapshotPaused(t *testing.T, d *Daemon) bool {
	t.Helper()
	b, err := json.Marshal(d.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Paused bool `json:"clipboardPaused"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.Paused
}

// TestClipboardPause covers 005-AC8 to 005-AC13 through a real link.
func TestClipboardPause(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, _, _, dev, onDesk, _, fromDesk := phonePair(t, ctx)
	d.mu.Lock()
	d.cfg.AutoClipboard = true
	dev.Paired = true
	dev.Incoming = append(dev.Incoming, proto.TypeFluxClipboardImage)
	d.mu.Unlock()
	if snapshotPaused(t, d) {
		t.Fatal("clipboardPaused is true at the start")
	}

	// The copy before the pause goes to the phone.
	d.onLocalClipboard("before")
	if got := clipPacketsUntilPing(t, d, onDesk, fromDesk); len(got) != 1 {
		t.Fatalf("before the pause: %d packets, want 1", len(got))
	}

	if _, err := d.Call(ctx, "clipboard.pause", nil); err != nil {
		t.Fatal(err)
	}
	if !snapshotPaused(t, d) {
		t.Fatal("state has no clipboardPaused after the pause")
	}

	// AC8 and AC9: no text, no image, no history entry.
	d.onLocalClipboard("secret")
	d.onLocalImage(testPNG(9), "image/png")
	if got := clipPacketsUntilPing(t, d, onDesk, fromDesk); len(got) != 0 {
		t.Fatalf("a paused copy reached the phone: %s", got[0].Type)
	}
	if historyHas(d, "secret") {
		t.Fatal("the paused text is in the history")
	}
	for _, e := range d.clipboard {
		if e.Image != "" {
			t.Fatal("the paused image is in the history")
		}
	}

	// AC10: a new connect and a resume never send the paused text.
	d.sendConnectClipboard(onDesk)
	if got := clipPacketsUntilPing(t, d, onDesk, fromDesk); len(got) != 0 {
		t.Fatalf("a connect during the pause sent %s", got[0].Body)
	}

	// AC13: a copy from the phone still reaches the computer.
	p := proto.New(proto.TypeClipboard, map[string]any{"content": "from phone"})
	d.handleClipboard(dev, p)
	waitFor(t, "the text of the phone", func() bool {
		s, _ := d.clip.Get()
		return s == "from phone"
	})

	if _, err := d.Call(ctx, "clipboard.resume", nil); err != nil {
		t.Fatal(err)
	}
	if snapshotPaused(t, d) {
		t.Fatal("clipboardPaused is true after the resume")
	}
	d.sendConnectClipboard(onDesk)
	if got := clipPacketsUntilPing(t, d, onDesk, fromDesk); len(got) != 0 {
		t.Fatalf("a connect after the resume sent %s", got[0].Body)
	}
	if historyHas(d, "secret") {
		t.Fatal("the paused text is in the history after the resume")
	}

	// AC11: a new copy goes to the phone.
	d.onLocalClipboard("after")
	got := clipPacketsUntilPing(t, d, onDesk, fromDesk)
	if len(got) != 1 || !strings.Contains(string(got[0].Body), "after") {
		t.Fatalf("after the resume: %d packets", len(got))
	}
	if !historyHas(d, "after") {
		t.Fatal("the new copy is not in the history")
	}
}

// TestClipboardPauseNotSaved checks 005-AC12: the pause changes no
// setting, and a new daemon starts without a pause.
func TestClipboardPauseNotSaved(t *testing.T) {
	d, _ := clipDaemon(t, true)
	before := *d.cfg
	d.SetClipboardPaused(true)
	if !reflect.DeepEqual(*d.cfg, before) {
		t.Fatal("the pause changed the configuration")
	}
	if fresh, _ := clipDaemon(t, true); fresh.clipPaused {
		t.Fatal("a new daemon starts paused")
	}
}

// TestClipboardPauseStopsImageSend checks that a pause stops an image
// that is on its way.
func TestClipboardPauseStopsImageSend(t *testing.T) {
	d, _ := clipDaemon(t, true)
	d.ctx = context.Background()
	ctx, cancel := d.newClipSend()
	defer cancel()
	d.SetClipboardPaused(true)
	if ctx.Err() == nil {
		t.Fatal("the pause did not stop the image send")
	}
}
