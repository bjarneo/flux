package hc

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"sync"
	"time"
)

// The framed mode of herdr-core. A frame is a 9-byte header followed by
// its payload: [channel u32 LE][kind u8][len u32 LE]. Channel 0 carries
// JSON-RPC messages; an attach stream gets its own channel with terminal
// bytes, flow control, and the size of the viewer. See wire.rs of
// herdr-core.
const (
	frameHeader     = 9
	maxFramePayload = 16 << 20
)

// The kinds of a frame.
const (
	frameData    = 0 // JSON-RPC on channel 0, terminal bytes on a stream
	frameCredit  = 1 // u32 LE: the receiver consumed this many bytes
	frameClose   = 2 // the stream is over; JSON reason from the core
	frameResize  = 3 // u16 LE cols, u16 LE rows
	frameFocus   = 4 // viewer to core: 1 = gained focus, 0 = lost it
	frameFacts   = 5 // viewer to core: JSON display facts
	frameAutomat = 6 // viewer to core: terminal replies, not typing
)

// attachTimeout limits the open of an attach stream when the context has
// no deadline. A caller with a shorter deadline, such as a phone open,
// passes it in the context.
const attachTimeout = 8 * time.Second

// attachQueue buffers the chunks of a stream while the caller forwards
// them. A chunk can hold several frames of the bridge, and herdr-core
// holds the stream at its credit window while the caller is behind.
const attachQueue = 16

// AttachConfig configures a live stream to one terminal of herdr-core.
// Cols and Rows are the size of the viewer in cells. Observe watches the
// terminal and does not type in it or resize it; control owns its size.
// History is how many scrollback lines the first paint carries, so the
// phone can scroll back through the lines before the screen.
type AttachConfig struct {
	Path     string
	Terminal string
	Cols     int
	Rows     int
	History  int
	Observe  bool

	// ResizeNotifications asks for a RESIZE frame before each repaint
	// when the terminal changes size while observing.
	ResizeNotifications bool
}

// Attach is one framed terminal.attach stream of herdr-core. Data holds
// the bytes of the terminal in order, the first paint first. The caller
// must send Credit after it consumed a chunk, so herdr-core does not run
// out of its window. Done closes when the stream ends; Reason and Err
// then tell why.
type Attach struct {
	conn    net.Conn
	r       *bufio.Reader
	channel uint32
	data    chan []byte
	done    chan struct{}
	closed  chan struct{}

	// wmu serializes the frames of the viewer.
	wmu sync.Mutex

	// mu guards the size and the end of the stream.
	mu     sync.RWMutex
	width  int
	height int
	reason string
	err    error

	closeOnce sync.Once
}

// OpenAttach opens a framed connection to herdr-core and attaches it to
// one terminal. It waits for the reply of terminal.attach, so the first
// paint that follows is already for the stream of this Attach.
func OpenAttach(ctx context.Context, cfg AttachConfig) (*Attach, error) {
	if cfg.Path == "" || cfg.Terminal == "" {
		return nil, errors.New("herdr-core: attach needs a socket and a terminal")
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", cfg.Path)
	if err != nil {
		return nil, err
	}
	if err := checkOwner(conn, os.Getuid()); err != nil {
		conn.Close()
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(attachTimeout)
	}
	_ = conn.SetDeadline(deadline)
	fail := func(err error) (*Attach, error) {
		conn.Close()
		return nil, err
	}
	r := bufio.NewReader(conn)
	// The hello reply is the last line of the connection. A hello with
	// framed: true switches herdr-core to frames after it.
	hello, err := json.Marshal(request{
		JSONRPC: "2.0", ID: 0, Method: "hello",
		Params: map[string]any{"generation": Generation, "framed": true},
	})
	if err != nil {
		return fail(err)
	}
	if _, err := conn.Write(append(hello, '\n')); err != nil {
		return fail(err)
	}
	line, err := readLine(r, maxLine)
	if err != nil {
		return fail(fmt.Errorf("herdr-core: hello: %w", err))
	}
	var reply response
	if err := json.Unmarshal(line, &reply); err != nil {
		return fail(fmt.Errorf("herdr-core: hello: %w", err))
	}
	if reply.Error != nil {
		return fail(reply.Error)
	}
	var info struct {
		Generation int      `json:"generation"`
		Framed     bool     `json:"framed"`
		Methods    []string `json:"methods"`
	}
	if err := json.Unmarshal(reply.Result, &info); err != nil {
		return fail(fmt.Errorf("herdr-core: hello: %w", err))
	}
	if info.Generation != Generation {
		return fail(fmt.Errorf("herdr-core speaks protocol generation %d, and Flux speaks %d", info.Generation, Generation))
	}
	if !info.Framed {
		return fail(errors.New("herdr-core did not switch to framed mode"))
	}
	if len(info.Methods) > 0 && !slices.Contains(info.Methods, "terminal.attach") {
		return fail(errors.New("herdr-core does not support terminal.attach"))
	}
	cols, rows := cfg.Cols, cfg.Rows
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	attach, err := json.Marshal(request{
		JSONRPC: "2.0", ID: 1, Method: "terminal.attach",
		Params: map[string]any{
			"terminal":             cfg.Terminal,
			"cols":                 cols,
			"rows":                 rows,
			"observe":              cfg.Observe,
			"resize_notifications": cfg.Observe && cfg.ResizeNotifications,
			"history":              cfg.History,
			"display":              map[string]any{},
		},
	})
	if err != nil {
		return fail(err)
	}
	if err := writeFrame(conn, 0, frameData, attach); err != nil {
		return fail(fmt.Errorf("herdr-core: terminal.attach: %w", err))
	}
	var result struct {
		Channel  uint32   `json:"channel"`
		Terminal Terminal `json:"terminal"`
	}
	for {
		ch, kind, payload, err := readFrame(r)
		if err != nil {
			return fail(fmt.Errorf("herdr-core: terminal.attach: %w", err))
		}
		if ch != 0 || kind != frameData {
			continue
		}
		var resp response
		if err := json.Unmarshal(payload, &resp); err != nil || resp.ID == nil || *resp.ID != 1 {
			continue
		}
		if resp.Error != nil {
			return fail(resp.Error)
		}
		if err := json.Unmarshal(resp.Result, &result); err != nil {
			return fail(fmt.Errorf("herdr-core: terminal.attach: %w", err))
		}
		break
	}
	// The stream has no deadline of its own; Close ends it.
	_ = conn.SetDeadline(time.Time{})
	a := &Attach{
		conn: conn, r: r, channel: result.Channel,
		data: make(chan []byte, attachQueue), done: make(chan struct{}), closed: make(chan struct{}),
		width: result.Terminal.Cols, height: result.Terminal.Rows,
	}
	if a.width < 1 {
		a.width = cols
	}
	if a.height < 1 {
		a.height = rows
	}
	go a.read()
	return a, nil
}

// Data returns the terminal bytes of the stream in order. The first
// bytes are the full screen. The channel closes when the stream ends.
func (a *Attach) Data() <-chan []byte { return a.data }

// Done closes when the stream ended, from the core or from Close.
func (a *Attach) Done() <-chan struct{} { return a.done }

// Reason returns why the stream ended, or an empty string while it runs
// or after a local Close. Err is the error that ended it, if any.
func (a *Attach) Reason() (string, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.reason, a.err
}

// Size returns the size of the terminal in cells.
func (a *Attach) Size() (cols, rows int) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.width, a.height
}

// Credit tells herdr-core that the caller consumed n bytes of the
// stream, so it can send more.
func (a *Attach) Credit(n int) error {
	if n <= 0 {
		return nil
	}
	var p [4]byte
	binary.LittleEndian.PutUint32(p[:], uint32(n))
	return a.send(a.channel, frameCredit, p[:])
}

// SendInput types bytes in the terminal. Only a controller can send.
func (a *Attach) SendInput(text []byte) error {
	if len(text) == 0 {
		return errors.New("herdr-core: empty terminal input")
	}
	return a.send(a.channel, frameData, text)
}

// Resize sets the size of the terminal in cells. Only a controller can
// resize, and the core repaints the screen for the new size.
func (a *Attach) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 65535 || rows > 65535 {
		return fmt.Errorf("herdr-core: invalid terminal size %dx%d", cols, rows)
	}
	var p [4]byte
	binary.LittleEndian.PutUint16(p[0:2], uint16(cols))
	binary.LittleEndian.PutUint16(p[2:4], uint16(rows))
	a.mu.Lock()
	a.width, a.height = cols, rows
	a.mu.Unlock()
	return a.send(a.channel, frameResize, p[:])
}

// Close ends the stream and its connection. It is safe to call more
// than once, and it waits for the reader to finish.
func (a *Attach) Close() error {
	a.closeOnce.Do(func() {
		close(a.closed)
		_ = a.send(a.channel, frameClose, nil)
		_ = a.conn.Close()
	})
	<-a.done
	return nil
}

// read receives the frames of the stream until it ends. It closes Data
// and Done, so the caller sees every chunk before the end.
func (a *Attach) read() {
	defer close(a.done)
	defer close(a.data)
	for {
		ch, kind, payload, err := readFrame(a.r)
		if err != nil {
			a.end("", err)
			return
		}
		if ch != a.channel {
			// JSON-RPC replies and notifications on channel 0.
			continue
		}
		switch kind {
		case frameData:
			chunk := append([]byte(nil), payload...)
			select {
			case a.data <- chunk:
			case <-a.closed:
				a.end("", nil)
				return
			}
		case frameClose:
			a.end(closeReason(payload), nil)
			return
		case frameResize:
			if len(payload) >= 4 {
				cols := int(binary.LittleEndian.Uint16(payload[0:2]))
				rows := int(binary.LittleEndian.Uint16(payload[2:4]))
				if cols > 0 && rows > 0 {
					a.mu.Lock()
					a.width, a.height = cols, rows
					a.mu.Unlock()
				}
			}
		}
	}
}

// end records why the stream ended. A stream that this client closed
// ended cleanly, so its read error does not show.
func (a *Attach) end(reason string, err error) {
	select {
	case <-a.closed:
		reason, err = "released", nil
	default:
	}
	a.mu.Lock()
	a.reason, a.err = reason, err
	a.mu.Unlock()
}

// closeReason returns the reason of a CLOSE frame. herdr-core sends a
// JSON object such as {"reason":"exited"}; a peer that released sends
// no payload.
func closeReason(payload []byte) string {
	if len(payload) == 0 {
		return "released"
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(payload, &body) == nil && body.Reason != "" {
		return body.Reason
	}
	return "ended"
}

// send writes one frame of the stream. Writes are serialized, because
// input, credit, and resize can come from different goroutines.
func (a *Attach) send(channel uint32, kind byte, payload []byte) error {
	a.wmu.Lock()
	defer a.wmu.Unlock()
	return writeFrame(a.conn, channel, kind, payload)
}

// readFrame reads one frame of a framed connection.
func readFrame(r *bufio.Reader) (channel uint32, kind byte, payload []byte, err error) {
	var h [frameHeader]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, 0, nil, err
	}
	channel = binary.LittleEndian.Uint32(h[0:4])
	kind = h[4]
	n := binary.LittleEndian.Uint32(h[5:9])
	if n > maxFramePayload {
		return 0, 0, nil, fmt.Errorf("herdr-core: frame of %d bytes is too large", n)
	}
	payload = make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, 0, nil, err
	}
	return channel, kind, payload, nil
}

// writeFrame writes one frame of a framed connection.
func writeFrame(conn net.Conn, channel uint32, kind byte, payload []byte) error {
	if len(payload) > maxFramePayload {
		return fmt.Errorf("herdr-core: frame of %d bytes is too large", len(payload))
	}
	buf := make([]byte, frameHeader+len(payload))
	binary.LittleEndian.PutUint32(buf[0:4], channel)
	buf[4] = kind
	binary.LittleEndian.PutUint32(buf[5:9], uint32(len(payload)))
	copy(buf[frameHeader:], payload)
	for len(buf) > 0 {
		n, err := conn.Write(buf)
		if err != nil {
			return err
		}
		buf = buf[n:]
	}
	return nil
}
