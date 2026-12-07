package core

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"flux/internal/lan"
	"flux/internal/proto"
)

// This computer can ask a device to start its camera or its microphone,
// or to play the audio of this computer. The flux.stream.request packet
// only asks. The device shows a prompt or a notification, and it starts
// the stream with flux.webcam, flux.mic, or flux.speaker only after its
// user taps start on the device. fluxd then handles that start as each
// other start from the device.

// streamRequestGap is the shortest time between 2 requests of 1 kind to 1
// device. The device ignores a request in the same time too.
const streamRequestGap = 3 * time.Second

// Match the phone's one-minute invitation lifetime. A queued packet can
// only open its normal consent prompt, never start or configure a stream.
const streamRequestTTL = time.Minute

// streamAsk names a request: the kind, "webcam", "mic", or "speaker", and
// the device ID.
type streamAsk struct{ kind, device string }

// streamWhat returns the name of a kind for the messages.
func streamWhat(kind string) string {
	switch kind {
	case "mic":
		return "the mic"
	case "speaker":
		return "the speaker"
	}
	return "the webcam"
}

// takesRequest reports whether the device can take a request for kind. A
// device takes a speaker request only when it can also play the audio.
func takesRequest(dev *Device, kind string) bool {
	return dev.accepts(proto.TypeFluxStreamRequest) && (kind != "speaker" || dev.accepts(proto.TypeFluxSpeaker))
}

// RequestWebcam asks a device to start its camera as the webcam of this
// computer. device is a name or an ID. An empty device selects the only
// connected device that accepts the request, or the only wakeable one if
// none is connected. The user must tap start before the camera turns on.
func (d *Daemon) RequestWebcam(device string) error {
	_, _, _, err := d.requestStream("webcam", device)
	return err
}

// RequestMic asks a device to start its microphone for this computer. It
// selects the device as RequestWebcam does. The user of the device must tap
// start before the microphone turns on.
func (d *Daemon) RequestMic(device string) error {
	_, _, _, err := d.requestStream("mic", device)
	return err
}

// requestStream sends a flux.stream.request for kind to the device that
// key names, or queues the invitation until the opted-in device reconnects.
func (d *Daemon) requestStream(kind, key string) (id, name string, queued bool, err error) {
	var named *Device
	if key != "" {
		if named, err = d.find(key, nil); err != nil {
			return "", "", false, err
		}
	}
	now := time.Now()
	var l *lan.Link
	d.mu.Lock()
	dev, err := d.streamTargetLocked(kind, named)
	if err == nil {
		id, name, l = dev.ID, dev.Name, dev.link
		ask := streamAsk{kind, dev.ID}
		if last, ok := d.sessions.streamAsked[ask]; ok && now.Sub(last) < streamRequestGap {
			err = apiErr("too_soon", "%s got a request for %s less than %d seconds ago. Wait, then ask again", name, streamWhat(kind), int(streamRequestGap.Seconds()))
		} else {
			if l == nil {
				err = d.deferPushLocked(dev, streamInvitation(kind), now.Add(streamRequestTTL), streamInviteKey(kind))
			} else {
				// An explicitly repeated live invitation supersedes any
				// invitation still awaiting this link's opt-in.
				d.cancelPushLocked(dev, streamInviteKey(kind))
			}
			if err == nil {
				d.streamAskedLocked(ask, now)
			}
		}
	}
	d.mu.Unlock()
	if err != nil {
		return "", "", false, err
	}
	if l != nil {
		if err := l.Send(streamInvitation(kind)); err != nil {
			return "", "", false, fmt.Errorf("cannot send the request to %s: %w", name, err)
		}
	}
	d.logf("%s: asked for %s", name, streamWhat(kind))
	return id, name, l == nil, nil
}

func streamInvitation(kind string) *proto.Packet {
	return proto.New(proto.TypeFluxStreamRequest, map[string]any{"kind": kind})
}

func streamInviteKey(kind string) string { return "stream:" + kind }

// stop targets the stream kind, not a device: withdraw every as-yet-unsent
// invitation for that kind, including when no session has started.
func (d *Daemon) cancelStreamInvites(kind string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	canceled := false
	key := streamInviteKey(kind)
	for _, dev := range d.devices {
		if d.cancelPushLocked(dev, key) {
			canceled = true
		}
	}
	return canceled
}

// Recheck the current link's capabilities, daemon mode and active streams
// before sending an offline invitation. Control packets are not invitations.
func (d *Daemon) pushStreamAllowedLocked(dev *Device, p *proto.Packet) bool {
	if p.Type != proto.TypeFluxStreamRequest || p.PayloadSize != 0 || p.PayloadTransferInfo != nil {
		return false
	}
	body := p.Fields()
	kind, _ := body["kind"].(string)
	if len(body) != 1 || (kind != "webcam" && kind != "mic" && kind != "speaker") {
		return false
	}
	_, err := d.streamTargetLocked(kind, dev)
	return err == nil
}

// streamTargetLocked returns the device that a request for kind goes to:
// named, or else the only connected candidate, falling back to wakeable
// devices only when no connected candidate exists. It refuses the request
// while a stream of that kind runs. The caller holds d.mu.
func (d *Daemon) streamTargetLocked(kind string, named *Device) (*Device, error) {
	what := streamWhat(kind)
	if d.opts.Headless {
		return nil, apiErr("not_supported", "fluxd runs in headless mode and cannot take %s", what)
	}
	var from *Device
	switch {
	case kind == "webcam" && d.webcam != nil:
		from = d.webcam.dev
	case kind == "mic" && d.mic != nil:
		from = d.mic.dev
	case kind == "speaker" && d.speaker != nil:
		return nil, apiErr("already_active", "%s already plays the audio of this computer. To stop it, run: flux-cli speaker stop", d.speaker.dev.Name)
	}
	if from != nil {
		return nil, apiErr("already_active", "%s already streams %s to this computer. To stop it, run: flux-cli %s stop", from.Name, what, kind)
	}
	if named != nil {
		switch {
		case !named.Paired:
			return nil, apiErr("not_paired", "%s is not paired", named.Name)
		case named.link == nil && !d.pushReadyLocked(named):
			return nil, offline(named)
		case !takesRequest(named, kind):
			return nil, apiErr("not_supported", "%s cannot start %s from this computer. Update Flux on %s", named.Name, what, named.Name)
		}
		return named, nil
	}
	var found []*Device
	var away []*Device
	for _, dev := range d.devices {
		if !dev.Paired || !takesRequest(dev, kind) {
			continue
		}
		if dev.link != nil {
			found = append(found, dev)
		} else if d.pushReadyLocked(dev) {
			away = append(away, dev)
		}
	}
	if len(found) == 0 {
		found = away
	}
	switch len(found) {
	case 0:
		return nil, apiErr("no_device", "No connected device can start %s from this computer. If the Flux app on the device is old, update it", what)
	case 1:
		return found[0], nil
	}
	names := make([]string, 0, len(found))
	for _, dev := range found {
		names = append(names, dev.Name)
	}
	sort.Strings(names)
	return nil, apiErr("ambiguous", "%d devices can start %s (%s). Use --device", len(found), what, strings.Join(names, ", "))
}

// streamAskedLocked keeps the time of a request, and forgets the requests
// that are older than streamRequestGap. The caller holds d.mu.
func (d *Daemon) streamAskedLocked(ask streamAsk, now time.Time) {
	if d.sessions.streamAsked == nil {
		d.sessions.streamAsked = map[streamAsk]time.Time{}
	}
	for k, t := range d.sessions.streamAsked {
		if now.Sub(t) >= streamRequestGap {
			delete(d.sessions.streamAsked, k)
		}
	}
	d.sessions.streamAsked[ask] = now
}
