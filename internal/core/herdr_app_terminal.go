package core

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"flux/internal/hc"
	"flux/internal/herdr"
)

// herdrAppFrameQueue buffers frames while the forwarder sends them to the
// phone, as the frame queue of the herdr CLI bridge does.
const herdrAppFrameQueue = 16

// herdrAppTerminal streams one terminal of the herdr app through
// herdr-core's terminal.attach. It has the same surface as the herdr CLI
// bridge session, so the phone sees the same terminal frames, input,
// resize, and close for both. herdr-core has no remote scroll or mouse
// of a terminal, so those gestures do nothing here.
type herdrAppTerminal struct {
	attach *hc.Attach
	frames chan herdr.Frame
	closed chan struct{}
	exited chan struct{}
	cancel context.CancelFunc

	closeOnce sync.Once
	mu        sync.Mutex
	seq       uint64
	first     bool
	reason    string
	err       error
}

// newHerdrAppTerminal wraps an open herdr-core attach stream. The first
// chunk of the stream is the full paint of the screen, so the first frame
// is marked full for the phone. ctx ends the stream like Close.
func newHerdrAppTerminal(ctx context.Context, attach *hc.Attach) *herdrAppTerminal {
	ctx, cancel := context.WithCancel(ctx)
	t := &herdrAppTerminal{
		attach: attach, frames: make(chan herdr.Frame, herdrAppFrameQueue),
		closed: make(chan struct{}), exited: make(chan struct{}),
		cancel: cancel, first: true,
	}
	go t.read()
	go func() {
		select {
		case <-ctx.Done():
			_ = t.Close()
		case <-t.exited:
		}
	}()
	return t
}

// read converts the chunks of herdr-core into frames of the bridge. It
// sends one credit for each chunk after the frame queue took it, so the
// credit window of herdr-core follows the phone.
func (t *herdrAppTerminal) read() {
	defer close(t.exited)
	defer close(t.frames)
	closed := false
	for chunk := range t.attach.Data() {
		if closed {
			continue
		}
		width, height := t.attach.Size()
		t.mu.Lock()
		t.seq++
		frame := herdr.Frame{
			Seq: t.seq, Encoding: "ansi", Width: width, Height: height,
			Full: t.first, Bytes: chunk,
		}
		t.first = false
		t.mu.Unlock()
		select {
		case t.frames <- frame:
			_ = t.attach.Credit(len(chunk))
		case <-t.closed:
			closed = true
		}
	}
	reason, err := t.attach.Reason()
	t.mu.Lock()
	t.reason, t.err = reason, err
	t.mu.Unlock()
}

// Frames delivers each frame in order and closes when the stream ends.
func (t *herdrAppTerminal) Frames() <-chan herdr.Frame { return t.frames }

// Wait blocks until the stream ends and reports why.
func (t *herdrAppTerminal) Wait() (string, error) {
	<-t.exited
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reason, t.err
}

// Stderr is empty: herdr-core has no bridge process whose errors to keep.
func (t *herdrAppTerminal) Stderr() string { return "" }

// SendInput types text in the terminal. Only a controller can send.
func (t *herdrAppTerminal) SendInput(text string) error {
	if text == "" {
		return errors.New("herdr-core: empty terminal input")
	}
	return t.attach.SendInput([]byte(text))
}

// SendScroll does nothing for the herdr app. herdr-core has no remote
// scroll of a terminal, and the stream stays open.
func (t *herdrAppTerminal) SendScroll(direction string, lines, column, row int) error {
	return nil
}

// SendMouse does nothing for the herdr app. herdr-core does not encode
// mouse events for the mode of the program, and raw escape bytes would
// type into a program that reports no mouse.
func (t *herdrAppTerminal) SendMouse(action, button string, column, row int) error {
	return nil
}

// Resize changes the terminal to the size of the controller viewport.
func (t *herdrAppTerminal) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 1000 || rows > 1000 {
		return fmt.Errorf("herdr-core: invalid terminal size %dx%d", cols, rows)
	}
	return t.attach.Resize(cols, rows)
}

// Close ends the stream and waits for its reader to finish. It is safe
// to call more than once.
func (t *herdrAppTerminal) Close() error {
	t.closeOnce.Do(func() {
		close(t.closed)
		t.cancel()
		_ = t.attach.Close()
	})
	<-t.exited
	return nil
}

// Exited closes when the stream ended and its reader finished.
func (t *herdrAppTerminal) Exited() <-chan struct{} { return t.exited }
