package proto

// Packet types of the load of this computer.
const (
	// TypeFluxSystem carries the load of this computer to the phone: the
	// use of the processors in percent, and the used and the total bytes of
	// the memory and of the disk. fluxd sends it as the answer to each
	// flux.system.request. docs/features.md describes the body.
	TypeFluxSystem = "flux.system"
	// TypeFluxSystemRequest asks for the load of this computer. The phone
	// sends it while it shows the load. The body is empty.
	TypeFluxSystemRequest = "flux.system.request"
)

func init() {
	Incoming = append(Incoming, TypeFluxSystemRequest)
	Outgoing = append(Outgoing, TypeFluxSystem)
}
