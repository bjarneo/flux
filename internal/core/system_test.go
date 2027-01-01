package core

import (
	"testing"
	"time"

	"flux/internal/desktop"
	"flux/internal/proto"
)

// nextSystem returns the body of the next packet on ch, which must be
// flux.system.
func nextSystem(t *testing.T, ch chan *proto.Packet) desktop.System {
	t.Helper()
	select {
	case p := <-ch:
		if p.Type != proto.TypeFluxSystem {
			t.Fatalf("unexpected packet %s", p.Type)
		}
		var s desktop.System
		if err := p.Decode(&s); err != nil {
			t.Fatal(err)
		}
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no flux.system packet within 5 seconds")
		return desktop.System{}
	}
}

// Each request gets the load of this computer.
func TestSystemRequest(t *testing.T) {
	d, dev, onDesk, ch := requestDaemon(t)
	for range 2 {
		d.handlePacket(dev, onDesk, proto.New(proto.TypeFluxSystemRequest, nil))
		s := nextSystem(t, ch)
		if s.CPU == nil || *s.CPU < 0 || *s.CPU > 100 {
			t.Errorf("CPU %v", s.CPU)
		}
		for name, a := range map[string]*desktop.Amount{"memory": s.Memory, "disk": s.Disk} {
			if a == nil || a.Total == 0 || a.Used > a.Total {
				t.Errorf("%s %+v", name, a)
			}
		}
	}

	// A device that is not paired now gets nothing.
	d.mu.Lock()
	dev.Paired = false
	d.mu.Unlock()
	d.handlePacket(dev, onDesk, proto.New(proto.TypeFluxSystemRequest, nil))
	d.answerSystem(onDesk)
	select {
	case p := <-ch:
		t.Fatalf("a device that is not paired got %s", p.Type)
	case <-time.After(100 * time.Millisecond):
	}
}

// A device that sends requests in a loop fills only its queue.
func TestSystemRequestsDoNotPile(t *testing.T) {
	d, _, onDesk, ch := requestDaemon(t)
	for range 200 {
		d.handleSystemRequest(onDesk)
	}
	d.mu.Lock()
	waiting := len(d.content.systemQ.jobs)
	d.mu.Unlock()
	if waiting > maxSystemJobs {
		t.Fatalf("%d requests wait, want at most %d", waiting, maxSystemJobs)
	}
	nextSystem(t, ch)
	waitFor(t, "the end of the requests", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return !d.content.systemQ.running
	})
}
