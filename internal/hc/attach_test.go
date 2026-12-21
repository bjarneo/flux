package hc

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// attachFrame is one frame that the fake herdr-core reads from the client.
type attachFrame struct {
	channel uint32
	kind    byte
	payload []byte
}

// fakeAttachCore accepts one framed connection of herdr-core. It answers
// hello and terminal.attach, then calls after with the connection and a
// buffered writer. It records the frames that the client writes.
func fakeAttachCore(t *testing.T, result string, after func(conn net.Conn, out *bufio.Writer)) (path string, got <-chan attachFrame, hello <-chan map[string]any, attach <-chan map[string]any) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "hc.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	frames := make(chan attachFrame, 32)
	helloCh := make(chan map[string]any, 1)
	attachCh := make(chan map[string]any, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) != nil || req.Method != "hello" {
			return
		}
		helloCh <- req.Params
		conn.Write([]byte(`{"jsonrpc":"2.0","id":0,"result":{"generation":1,"framed":true,"methods":["terminal.attach"]}}` + "\n"))
		ch, kind, payload, err := readFrame(r)
		if err != nil || ch != 0 || kind != frameData {
			return
		}
		var call struct {
			ID     int            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal(payload, &call) != nil || call.Method != "terminal.attach" {
			return
		}
		attachCh <- call.Params
		reply := `{"jsonrpc":"2.0","id":1,"result":` + result + `}`
		writeFrame(conn, 0, frameData, []byte(reply))
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				ch, kind, payload, err := readFrame(r)
				if err != nil {
					return
				}
				frames <- attachFrame{channel: ch, kind: kind, payload: payload}
			}
		}()
		after(conn, bufio.NewWriter(conn))
		<-done
	}()
	return path, frames, helloCh, attachCh
}

func sendTestFrame(t *testing.T, conn net.Conn, channel uint32, kind byte, payload []byte) {
	t.Helper()
	if err := writeFrame(conn, channel, kind, payload); err != nil {
		t.Errorf("write frame: %v", err)
	}
}

// nextClientFrame waits for one frame that the client wrote.
func nextClientFrame(t *testing.T, got <-chan attachFrame) attachFrame {
	t.Helper()
	select {
	case f := <-got:
		return f
	case <-time.After(5 * time.Second):
		t.Fatal("the client wrote no frame within 5 seconds")
		return attachFrame{}
	}
}

func TestAttachStream(t *testing.T) {
	resize := make(chan struct{})
	path, got, hellos, attaches := fakeAttachCore(t,
		`{"channel":7,"terminal":{"address":"t4","cols":100,"rows":30},"resize_notifications":true,"automatic_input":true}`,
		func(conn net.Conn, _ *bufio.Writer) {
			sendTestFrame(t, conn, 7, frameData, []byte("first paint"))
			<-resize
			var size [4]byte
			binary.LittleEndian.PutUint16(size[0:2], 120)
			binary.LittleEndian.PutUint16(size[2:4], 40)
			sendTestFrame(t, conn, 7, frameResize, size[:])
			sendTestFrame(t, conn, 7, frameData, []byte("more"))
			sendTestFrame(t, conn, 7, frameClose, []byte(`{"reason":"exited","exit_code":0}`))
		})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, err := OpenAttach(ctx, AttachConfig{Path: path, Terminal: "t4", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if h := <-hellos; h["framed"] != true || h["generation"] != float64(Generation) {
		t.Fatalf("hello params = %v", h)
	}
	if p := <-attaches; p["terminal"] != "t4" || p["cols"] != float64(100) || p["rows"] != float64(30) || p["observe"] != false {
		t.Fatalf("attach params = %v", p)
	}
	if cols, rows := a.Size(); cols != 100 || rows != 30 {
		t.Fatalf("size = %dx%d", cols, rows)
	}
	close(resize)
	select {
	case chunk := <-a.Data():
		if string(chunk) != "first paint" {
			t.Fatalf("first chunk = %q", chunk)
		}
		if err := a.Credit(len(chunk)); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no first chunk")
	}
	if err := a.SendInput([]byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	if err := a.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	if cols, rows := a.Size(); cols != 120 || rows != 40 {
		t.Fatalf("size after resize = %dx%d", cols, rows)
	}
	if f := nextClientFrame(t, got); f.channel != 7 || f.kind != frameCredit || binary.LittleEndian.Uint32(f.payload) != 11 {
		t.Fatalf("credit frame = %+v", f)
	}
	if f := nextClientFrame(t, got); f.channel != 7 || f.kind != frameData || string(f.payload) != "ls\n" {
		t.Fatalf("input frame = %+v", f)
	}
	f := nextClientFrame(t, got)
	if f.channel != 7 || f.kind != frameResize || len(f.payload) != 4 ||
		binary.LittleEndian.Uint16(f.payload[0:2]) != 120 || binary.LittleEndian.Uint16(f.payload[2:4]) != 40 {
		t.Fatalf("resize frame = %+v", f)
	}
	select {
	case chunk := <-a.Data():
		if string(chunk) != "more" {
			t.Fatalf("second chunk = %q", chunk)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no second chunk")
	}
	select {
	case <-a.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
	}
	if _, open := <-a.Data(); open {
		t.Fatal("Data stayed open after the end")
	}
	reason, err := a.Reason()
	if reason != "exited" || err != nil {
		t.Fatalf("reason = %q, %v", reason, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("a second Close: %v", err)
	}
}

// TestAttachObserveResize checks that an observer asks for resize
// notifications and follows the size that herdr-core reports.
func TestAttachObserveResize(t *testing.T) {
	path, _, _, attaches := fakeAttachCore(t,
		`{"channel":3,"terminal":{"address":"t4","cols":90,"rows":20},"resize_notifications":true,"automatic_input":true}`,
		func(conn net.Conn, _ *bufio.Writer) {
			var size [4]byte
			binary.LittleEndian.PutUint16(size[0:2], 110)
			binary.LittleEndian.PutUint16(size[2:4], 35)
			sendTestFrame(t, conn, 3, frameResize, size[:])
			sendTestFrame(t, conn, 3, frameData, []byte("paint"))
			sendTestFrame(t, conn, 3, frameClose, nil)
		})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, err := OpenAttach(ctx, AttachConfig{Path: path, Terminal: "t4", Cols: 90, Rows: 20, History: 2000, Observe: true, ResizeNotifications: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if p := <-attaches; p["observe"] != true || p["resize_notifications"] != true || p["history"] != float64(2000) {
		t.Fatalf("attach params = %v", p)
	}
	<-a.Data()
	if cols, rows := a.Size(); cols != 110 || rows != 35 {
		t.Fatalf("size after core resize = %dx%d", cols, rows)
	}
	<-a.Done()
	if reason, err := a.Reason(); reason != "released" || err != nil {
		t.Fatalf("reason after an empty CLOSE = %q, %v", reason, err)
	}
}

// TestAttachClose checks that Close sends CLOSE to herdr-core and ends
// the stream cleanly.
func TestAttachClose(t *testing.T) {
	path, got, _, _ := fakeAttachCore(t,
		`{"channel":5,"terminal":{"address":"t4","cols":80,"rows":24}}`,
		func(conn net.Conn, _ *bufio.Writer) {
			sendTestFrame(t, conn, 5, frameData, []byte("screen"))
		})
	a, err := OpenAttach(context.Background(), AttachConfig{Path: path, Terminal: "t4", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	<-a.Data()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not end the stream")
	}
	if reason, err := a.Reason(); reason != "released" || err != nil {
		t.Fatalf("reason after Close = %q, %v", reason, err)
	}
	f := nextClientFrame(t, got)
	if f.channel != 5 || f.kind != frameClose || len(f.payload) != 0 {
		t.Fatalf("close frame = %+v", f)
	}
}

// TestAttachRefusals checks the errors of an attach that herdr-core
// refuses, and a core that does not have terminal.attach.
func TestAttachRefusals(t *testing.T) {
	t.Run("attach error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hc.sock")
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			r := bufio.NewReader(conn)
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			conn.Write([]byte(`{"jsonrpc":"2.0","id":0,"result":{"generation":1,"framed":true,"methods":["terminal.attach"]}}` + "\n"))
			if _, _, _, err := readFrame(r); err != nil {
				return
			}
			writeFrame(conn, 0, frameData, []byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"t4 has finished","data":{"kind":"finished"}}}`))
		}()
		_, err = OpenAttach(context.Background(), AttachConfig{Path: path, Terminal: "t4", Cols: 80, Rows: 24})
		if Kind(err) != "finished" || !strings.Contains(err.Error(), "has finished") {
			t.Fatalf("error = %v, kind %q", err, Kind(err))
		}
	})
	t.Run("wrong generation", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hc.sock")
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			bufio.NewReader(conn).ReadString('\n')
			conn.Write([]byte(`{"jsonrpc":"2.0","id":0,"result":{"generation":99,"framed":true}}` + "\n"))
		}()
		_, err = OpenAttach(context.Background(), AttachConfig{Path: path, Terminal: "t4", Cols: 80, Rows: 24})
		if err == nil || !strings.Contains(err.Error(), "generation") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("no terminal.attach", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hc.sock")
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			bufio.NewReader(conn).ReadString('\n')
			conn.Write([]byte(`{"jsonrpc":"2.0","id":0,"result":{"generation":1,"framed":true,"methods":["terminal.list"]}}` + "\n"))
		}()
		_, err = OpenAttach(context.Background(), AttachConfig{Path: path, Terminal: "t4", Cols: 80, Rows: 24})
		if err == nil || !strings.Contains(err.Error(), "terminal.attach") {
			t.Fatalf("error = %v", err)
		}
	})
}
