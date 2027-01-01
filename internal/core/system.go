package core

import (
	"flux/internal/lan"
	"flux/internal/proto"
)

// The phone shows the load of this computer: the processors, the memory,
// and the disk. It asks with flux.system.request while it shows the load,
// and fluxd answers each request with flux.system. fluxd reads nothing
// while no phone asks. Each paired device gets the load, as it gets the
// battery.

// maxSystemJobs is the number of load requests that can wait.
const maxSystemJobs = 8

// handleSystemRequest answers a flux.system.request of a paired device.
// The first read waits while it measures the processors, so the requests
// have their own worker. A request that finds no place gets no answer, and
// the phone asks again.
func (d *Daemon) handleSystemRequest(l *lan.Link) {
	d.runContent(&d.content.systemQ, maxSystemJobs, func() { d.answerSystem(l) })
}

// answerSystem sends the load to the device of l while it is paired.
func (d *Daemon) answerSystem(l *lan.Link) {
	if !d.isPairedLink(l) {
		return
	}
	_ = l.Send(proto.New(proto.TypeFluxSystem, d.system.Read(d.ctx)))
}
