package core

import (
	"time"

	"flux/internal/proto"
)

// Explicit copies need a consent card on an updated iPhone. Other platforms
// keep their existing wire behavior (some interpret manual as a sync override).
func (d *Daemon) explicitText(dev *Device, typ, field, text string) *proto.Packet {
	d.mu.Lock()
	ios := dev.App == "ios"
	d.mu.Unlock()
	body := map[string]any{field: text}
	if ios {
		body["manual"] = true
	}
	return proto.New(typ, body)
}

// sendExplicit is only for a user-directed share to one device. Clipboard
// monitoring and privileged control packets never enter this path. A true
// result means queued locally, not that a push or the content arrived.
func (d *Daemon) sendExplicit(dev *Device, p *proto.Packet) (bool, error) {
	d.mu.Lock()
	l := dev.link
	switch {
	case !dev.Paired:
		err := apiErr("not_paired", "%s is not paired", dev.Name)
		d.mu.Unlock()
		return false, err
	case l == nil:
		if !d.pushReadyLocked(dev) {
			err := offline(dev)
			d.mu.Unlock()
			return false, err
		}
		err := d.deferPushLocked(dev, p, time.Now().Add(pushLifetime), "")
		d.mu.Unlock()
		return err == nil, err
	}
	d.mu.Unlock()
	if err := l.Send(p); err != nil {
		return false, err
	}
	d.recordExplicitShare(dev, p)
	return false, nil
}

// pushShareAllowedLocked validates the complete offline request, both before
// queueing and against the fresh identity and access policy at reconnect.
func (d *Daemon) pushShareAllowedLocked(dev *Device, p *proto.Packet) bool {
	if !dev.Paired || p == nil || !dev.accepts(p.Type) || p.PayloadSize != 0 || p.PayloadTransferInfo != nil {
		return false
	}
	var f map[string]any
	if p.Decode(&f) != nil || f == nil {
		return false
	}
	switch p.Type {
	case proto.TypePing:
		msg, ok := f["message"].(string)
		return len(f) == 0 || (len(f) == 1 && ok && len(msg) <= maxSentText)
	case proto.TypeClipboard:
		text, ok := f["content"].(string)
		return len(f) == 2 && f["manual"] == true && ok && text != "" && len(text) <= maxSentText && d.permittedLocked(dev.ID, "clipboard")
	case proto.TypeShare:
		if url, ok := f["url"].(string); ok {
			_, valid := webURL(url)
			return len(f) == 1 && len(url) <= maxSentText && valid
		}
		text, ok := f["text"].(string)
		return len(f) == 2 && f["manual"] == true && ok && text != "" && len(text) <= maxSentText && d.permittedLocked(dev.ID, "clipboard")
	case proto.TypeNotification:
		if len(f) != 7 || f["isClearable"] != true || !d.permittedLocked(dev.ID, "notifications") {
			return false
		}
		for _, key := range []string{"id", "appName", "title", "text", "ticker", "time"} {
			if _, ok := f[key].(string); !ok {
				return false
			}
		}
		return f["title"] != ""
	default:
		return false
	}
}

func (d *Daemon) recordExplicitShare(dev *Device, p *proto.Packet) {
	var text, source string
	switch p.Type {
	case proto.TypeClipboard:
		text, _ = p.Fields()["content"].(string)
	case proto.TypeShare:
		fields := p.Fields()
		if url, ok := fields["url"].(string); ok {
			text, source = url, "link"
		} else {
			text, _ = fields["text"].(string)
			source = "share"
		}
	default:
		return
	}
	d.mu.Lock()
	if dev.Paired {
		d.addClipLocked(ClipEntry{Text: text, Dir: "out", Device: dev.ID, DeviceName: "this pc", Source: source, Time: time.Now().Unix()})
	}
	d.mu.Unlock()
	d.markDirty()
}

func shareResult(queued bool, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true, "queued": queued}, nil
}
