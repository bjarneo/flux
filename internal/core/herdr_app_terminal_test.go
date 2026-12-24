package core

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"flux/internal/hc"
	"flux/internal/proto"
)

// hcFrame is one frame of a framed herdr-core connection.
type hcFrame struct {
	channel uint32
	kind    byte
	payload []byte
}

// The frame kinds of herdr-core's framed mode.
const (
	hcData   = 0
	hcCredit = 1
	hcClose  = 2
	hcResize = 3
)

func writeHCFrame(w io.Writer, channel uint32, kind byte, payload []byte) error {
	var h [9]byte
	binary.LittleEndian.PutUint32(h[0:4], channel)
	h[4] = kind
	binary.LittleEndian.PutUint32(h[5:9], uint32(len(payload)))
	if _, err := w.Write(h[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readHCFrame(r io.Reader) (uint32, byte, []byte, error) {
	var h [9]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, 0, nil, err
	}
	n := binary.LittleEndian.Uint32(h[5:9])
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, 0, nil, err
	}
	return binary.LittleEndian.Uint32(h[0:4]), h[4], payload, nil
}

// fakeHerdrCore serves herdr-core on a Unix socket. Plain connections
// answer terminal.get and terminal.read. A framed connection answers
// hello and terminal.attach, records the frames that fluxd writes on
// the attach channel, and runs script after the attach reply.
type fakeHerdrCore struct {
	t    *testing.T
	path string

	term         hc.Terminal
	script       func(conn net.Conn, channel uint32)
	attachErr    string
	attachParams chan map[string]any
	frames       chan hcFrame
	reads        chan map[string]any
}

func newFakeHerdrCore(t *testing.T, term hc.Terminal) *fakeHerdrCore {
	t.Helper()
	c := &fakeHerdrCore{
		t: t, path: filepath.Join(t.TempDir(), "hc.sock"), term: term,
		attachParams: make(chan map[string]any, 8),
		frames:       make(chan hcFrame, 64),
		reads:        make(chan map[string]any, 8),
	}
	ln, err := net.Listen("unix", c.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go c.serve(conn)
		}
	}()
	return c
}

func (c *fakeHerdrCore) terminalJSON() map[string]any {
	return map[string]any{
		"address": c.term.Address, "state": "live", "cols": c.term.Cols, "rows": c.term.Rows,
		"title": c.term.Title, "labels": c.term.Labels,
	}
}

func (c *fakeHerdrCore) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	line, err := r.ReadString('\n')
	if err != nil {
		return
	}
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params map[string]any  `json:"params"`
	}
	if json.Unmarshal([]byte(line), &req) != nil {
		return
	}
	reply := func(result any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		conn.Write(append(body, '\n'))
	}
	switch {
	case req.Method == "hello" && req.Params["framed"] == true:
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
			"generation": 1, "version": "0.1.23", "framed": true, "methods": []string{"terminal.attach"},
		}})
		conn.Write(append(body, '\n'))
		c.serveFramed(conn, r)
	case req.Method == "terminal.get":
		reply(c.terminalJSON())
	case req.Method == "terminal.read":
		select {
		case c.reads <- req.Params:
		default:
		}
		reply(map[string]any{"text": "screen row", "complete": true, "how": "screen"})
	default:
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unknown method"}})
		conn.Write(append(body, '\n'))
	}
}

func (c *fakeHerdrCore) serveFramed(conn net.Conn, r *bufio.Reader) {
	for {
		ch, kind, payload, err := readHCFrame(r)
		if err != nil {
			return
		}
		if ch != 0 {
			select {
			case c.frames <- hcFrame{channel: ch, kind: kind, payload: payload}:
			default:
			}
			continue
		}
		if kind != hcData {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if json.Unmarshal(payload, &req) != nil || req.Method != "terminal.attach" {
			continue
		}
		select {
		case c.attachParams <- req.Params:
		default:
		}
		if c.attachErr != "" {
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": json.RawMessage(c.attachErr)})
			writeHCFrame(conn, 0, hcData, body)
			continue
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
			"channel": 7, "terminal": c.terminalJSON(),
			"resize_notifications": true, "automatic_input": true,
		}})
		writeHCFrame(conn, 0, hcData, body)
		if c.script != nil {
			go c.script(conn, 7)
		}
	}
}

// herdrAppDaemon returns a daemon that follows a fake herdr-core with an
// agent in the terminal t4 of the herdr app.
func herdrAppDaemon(ctx context.Context, c *fakeHerdrCore) *Daemon {
	d := herdrDaemon(ctx, "/tmp/none.sock")
	d.hcPath = c.path
	d.cfg.HerdrControl = true
	d.herdrNamed = map[string]bool{herdrAppSession: true}
	d.herdrAgents = []HerdrAgent{{Pane: "herdr-app/t4", Agent: "claude", Status: "idle"}}
	return d
}

// nextCoreFrame waits for one frame of the attach stream with the kind.
// Credit frames from the adapter are skipped.
func nextCoreFrame(t *testing.T, frames <-chan hcFrame, kind byte) hcFrame {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case f := <-frames:
			if f.kind == kind {
				return f
			}
		case <-deadline:
			t.Fatalf("no frame of kind %d within 5 seconds", kind)
			return hcFrame{}
		}
	}
}

// TestHerdrAppTerminalOpenObserve checks that an observe stream of the
// herdr app opens at the size of the terminal, forwards the screen, and
// ends with the reason of herdr-core.
func TestHerdrAppTerminalOpenObserve(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 100, Rows: 30, Title: "claude"})
	c.script = func(conn net.Conn, channel uint32) {
		writeHCFrame(conn, channel, hcData, []byte("hello"))
		writeHCFrame(conn, channel, hcClose, []byte(`{"reason":"exited","exit_code":0}`))
	}
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Name: "Pixel 8", Paired: true}
	answers := herdrAnswers(t, phone)

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "observe", "request": 3}))

	open := nextAnswer(t, answers)
	if open["kind"] != "terminal_opened" || open["session"] != "ts1" ||
		open["width"] != 100.0 || open["height"] != 30.0 || open["request"] != 3.0 {
		t.Fatalf("terminal_opened = %v", open)
	}
	frame := nextAnswer(t, answers)
	if frame["kind"] != "terminal_frame" || frame["session"] != "ts1" ||
		frame["seq"] != 1.0 || frame["encoding"] != "ansi" || frame["full"] != true ||
		frame["width"] != 100.0 || frame["height"] != 30.0 || frameText(t, frame) != "hello" {
		t.Fatalf("terminal_frame = %v", frame)
	}
	closed := nextAnswer(t, answers)
	if closed["kind"] != "terminal_closed" || closed["session"] != "ts1" ||
		closed["code"] != "bridge" || closed["reason"] != "exited" {
		t.Fatalf("terminal_closed = %v", closed)
	}
	params := <-c.attachParams
	if params["terminal"] != "t4" || params["observe"] != true || params["cols"] != 100.0 ||
		params["rows"] != 30.0 || params["resize_notifications"] != true ||
		params["history"] != float64(herdrAppHistoryLines) {
		t.Fatalf("attach params = %v", params)
	}
	if f := nextCoreFrame(t, c.frames, hcCredit); binary.LittleEndian.Uint32(f.payload) != 5 {
		t.Fatalf("credit = %v", f)
	}
	waitFor(t, "the stream to end", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.herdrStreams) == 0
	})
}

// TestHerdrAppTerminalControl checks a control stream of the herdr app:
// the phone size goes to herdr-core, typing and resize reach it as
// frames, and a release ends the stream and closes the attach.
func TestHerdrAppTerminalControl(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	c.script = func(conn net.Conn, channel uint32) {
		writeHCFrame(conn, channel, hcData, []byte("paint"))
	}
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Name: "Pixel 8", Paired: true}
	answers := herdrAnswers(t, phone)

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "control", "cols": 90, "rows": 25, "request": 1}))
	open := nextAnswer(t, answers)
	if open["kind"] != "terminal_opened" || open["session"] != "ts1" ||
		open["width"] != 90.0 || open["height"] != 25.0 {
		t.Fatalf("terminal_opened = %v", open)
	}
	frame := nextAnswer(t, answers)
	if frame["kind"] != "terminal_frame" || frame["full"] != true || frameText(t, frame) != "paint" {
		t.Fatalf("terminal_frame = %v", frame)
	}
	params := <-c.attachParams
	if params["terminal"] != "t4" || params["observe"] != false || params["cols"] != 90.0 || params["rows"] != 25.0 ||
		params["history"] != float64(herdrAppHistoryLines) {
		t.Fatalf("attach params = %v", params)
	}

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_input", "session": "ts1", "text": "abc"}))
	if f := nextCoreFrame(t, c.frames, hcData); string(f.payload) != "abc" || f.channel != 7 {
		t.Fatalf("input frame = %+v", f)
	}

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_resize", "session": "ts1", "cols": 100, "rows": 30}))
	f := nextCoreFrame(t, c.frames, hcResize)
	if f.channel != 7 || len(f.payload) != 4 ||
		binary.LittleEndian.Uint16(f.payload[0:2]) != 100 || binary.LittleEndian.Uint16(f.payload[2:4]) != 30 {
		t.Fatalf("resize frame = %+v", f)
	}

	// The herdr app has no remote scroll or mouse, so a gesture stays
	// silent and does not end the stream.
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_scroll", "session": "ts1", "direction": "up", "column": 1, "row": 1}))
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_mouse", "session": "ts1", "action": "down", "button": "left", "column": 1, "row": 1}))

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_release", "session": "ts1", "request": 4}))
	closed := nextClosed(t, answers)
	if closed["code"] != "released" || closed["request"] != 4.0 {
		t.Fatalf("terminal_closed = %v", closed)
	}
	if f := nextCoreFrame(t, c.frames, hcClose); f.channel != 7 || len(f.payload) != 0 {
		t.Fatalf("close frame = %+v", f)
	}
}

// TestHerdrAppTerminalMouseReports checks that wheel and click reports
// reach the program while it reports the mouse, and that nothing goes to
// the terminal while it does not.
func TestHerdrAppTerminalMouseReports(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	c.script = func(conn net.Conn, channel uint32) {
		writeHCFrame(conn, channel, hcData, []byte("\x1b[?1000h\x1b[?1006hready"))
	}
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "control", "cols": 80, "rows": 24, "request": 1}))
	nextOpened(t, answers)
	<-answers // the first frame

	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_scroll", "session": "ts1", "direction": "up", "column": 5, "row": 3}))
	if f := nextCoreFrame(t, c.frames, hcData); string(f.payload) != "\x1b[<64;6;4M" {
		t.Fatalf("wheel up = %q", f.payload)
	}
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_mouse", "session": "ts1", "action": "down", "button": "left", "column": 2, "row": 4}))
	if f := nextCoreFrame(t, c.frames, hcData); string(f.payload) != "\x1b[<0;3;5M" {
		t.Fatalf("mouse down = %q", f.payload)
	}
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_mouse", "session": "ts1", "action": "up", "button": "left", "column": 2, "row": 4}))
	if f := nextCoreFrame(t, c.frames, hcData); string(f.payload) != "\x1b[<0;3;5m" {
		t.Fatalf("mouse up = %q", f.payload)
	}
	// The program turned the mouse off, so the next wheel step goes
	// nowhere and the stream stays open.
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_release", "session": "ts1", "request": 2}))
	nextClosed(t, answers)
}

// TestHerdrAppTerminalNeedsCore checks that an open of the herdr app
// without a running herdr-core gets a clear error instead of the herdr
// terminal bridge error.
func TestHerdrAppTerminalNeedsCore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	d := herdrAppDaemon(ctx, c)
	d.herdrNamed = nil
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "observe", "request": 1}))
	if a := nextOpened(t, answers); a["error"] != errHerdrAppCore {
		t.Fatalf("terminal_opened = %v", a)
	}
}

// TestHerdrAppTerminalAttachRefused checks that a finished terminal of
// the herdr app gets the same error as an unknown pane.
func TestHerdrAppTerminalAttachRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	c.attachErr = `{"code":-32000,"message":"t4 has finished","data":{"kind":"finished"}}`
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "control", "cols": 80, "rows": 24, "request": 1}))
	if a := nextOpened(t, answers); a["error"] != "fluxd does not know that pane" {
		t.Fatalf("terminal_opened = %v", a)
	}
}

// TestHerdrAppBridgeCaps checks that the herdr app alone offers the
// live terminal, and that the device policy still limits the actions.
func TestHerdrAppBridgeCaps(t *testing.T) {
	d := herdrDaemon(context.Background(), "/tmp/none.sock")
	d.cfg.HerdrControl = true
	d.herdrNamed = map[string]bool{herdrAppSession: true}
	if v := d.herdrViewLocked(); !slices.Equal(v.Bridge, herdrBridgeCaps) {
		t.Fatalf("bridge caps with the herdr app = %v", v.Bridge)
	}
	if v := d.herdrViewForLocked("phone1"); !slices.Equal(v.Bridge, herdrBridgeCaps) {
		t.Fatalf("bridge caps for a phone = %v", v.Bridge)
	}
	d.cfg.HerdrControl = false
	if v := d.herdrViewForLocked("phone1"); !slices.Equal(v.Bridge, []string{"observe"}) {
		t.Fatalf("bridge caps without herdr_control = %v", v.Bridge)
	}
	d.herdrNamed[herdrAppSession] = false
	if v := d.herdrViewForLocked("phone1"); len(v.Bridge) != 0 {
		t.Fatalf("bridge caps without the herdr app = %v", v.Bridge)
	}
}

// TestReadHerdrAppHeldWhileControlled checks that a read of a herdr app
// terminal skips its history while a control stream holds the pane, so
// herdr-core does not scroll the terminal of the phone.
func TestReadHerdrAppHeldWhileControlled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	c.script = func(conn net.Conn, channel uint32) {
		writeHCFrame(conn, channel, hcData, []byte("paint"))
	}
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "control", "cols": 80, "rows": 24, "request": 1}))
	nextOpened(t, answers)
	<-answers // the first frame

	if text, _, err := d.readHerdrApp(ctx, "herdr-app/t4", 200, false); err != nil || text != "screen row" {
		t.Fatalf("controlled read = %q, %v", text, err)
	}
	if p := <-c.reads; p["lines"] != float64(0) {
		t.Fatalf("controlled read asked for %v lines", p["lines"])
	}
	d.stopHerdrTerminal(d.streamByPane(t, "herdr-app/t4"), herdrTermReleased)
	waitFor(t, "the stream to end", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.herdrStreams) == 0
	})
	if _, _, err := d.readHerdrApp(ctx, "herdr-app/t4", 200, false); err != nil {
		t.Fatal(err)
	}
	if p := <-c.reads; p["lines"] != float64(200) {
		t.Fatalf("released read asked for %v lines", p["lines"])
	}
}

// TestHerdrAppTerminalEndsWithTheAgent checks that a stream of the
// herdr app ends when its agent leaves the terminal list, as the herdr
// terminal bridge does.
func TestHerdrAppTerminalEndsWithTheAgent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newFakeHerdrCore(t, hc.Terminal{Address: "t4", State: "live", Cols: 80, Rows: 24})
	c.script = func(conn net.Conn, channel uint32) {
		writeHCFrame(conn, channel, hcData, []byte("paint"))
	}
	d := herdrAppDaemon(ctx, c)
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "terminal_open", "pane": "herdr-app/t4", "mode": "control", "cols": 80, "rows": 24, "request": 1}))
	nextOpened(t, answers)
	<-answers // the first frame

	// The agent ends, and the terminal stays as a shell.
	live := qualifyHerdrLive(herdrAppSession, herdrLive{Terminals: []HerdrTerminal{{Pane: "t4", Title: "bash"}}})
	d.setHerdrSession(ctx, herdrAppSession, true, live)
	closed := nextClosed(t, answers)
	if closed["code"] != herdrTermAgentGone {
		t.Fatalf("terminal_closed = %v", closed)
	}
	waitFor(t, "the stream to end", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return len(d.herdrStreams) == 0
	})
}

// streamByPane returns the stream of the pane for a test.
func (d *Daemon) streamByPane(t *testing.T, pane string) *herdrTerminal {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.herdrStreams {
		if s.pane == pane {
			return s
		}
	}
	t.Fatalf("no stream of %s", pane)
	return nil
}
