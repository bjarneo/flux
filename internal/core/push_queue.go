package core

import (
	"context"
	"slices"
	"time"

	"flux/internal/lan"
	"flux/internal/proto"
)

// Short-lived intentional shares never touch disk. Files use their existing
// transfer outbox; approvals use the existing live helper request book.
const (
	pushItems     = 32
	pushBytes     = 4 << 20
	pushBodyBytes = 2 << 20
	pushLifetime  = 15 * time.Minute
)

type pendingPush struct {
	packet  *proto.Packet
	image   []byte // verified clipboard image; never a tunnel description
	expires time.Time
	key     string
}

func (v pendingPush) size() int {
	if v.packet != nil {
		return len(v.packet.Body)
	}
	return len(v.image)
}

// deferPushLocked takes ownership of an explicitly constructed packet; it is
// deliberately not a fallback in send(). A new control protocol therefore
// cannot accidentally become a store-and-forward operation.
func (d *Daemon) deferPushLocked(dev *Device, p *proto.Packet, expires time.Time, key string) error {
	if p == nil || p.PayloadSize != 0 || p.PayloadTransferInfo != nil || len(p.Body) > pushBodyBytes {
		return apiErr("unsupported", "This item cannot be queued for offline delivery")
	}
	return d.queuePushLocked(dev, pendingPush{packet: p, expires: expires, key: key})
}

// data is an immutable snapshot from the local clipboard, not a history
// entry/path that might be replaced before the recipient reconnects.
func (d *Daemon) deferPushImageLocked(dev *Device, data []byte, expires time.Time) error {
	if len(data) == 0 || len(data) > pushBytes {
		return apiErr("too_large", "An offline clipboard image must fit in %d MiB", pushBytes>>20)
	}
	return d.queuePushLocked(dev, pendingPush{image: data, expires: expires})
}

func (d *Daemon) pushAllowedLocked(dev *Device, v pendingPush) bool {
	if !d.pushReadyLocked(dev) {
		return false
	}
	p := v.packet
	if p == nil {
		return dev.accepts(proto.TypeFluxClipboardImage) && d.permittedLocked(dev.ID, "clipboard")
	}
	if !dev.accepts(p.Type) {
		return false
	}
	switch p.Type {
	case proto.TypeClipboard, proto.TypeShare, proto.TypePing, proto.TypeNotification:
		return d.pushShareAllowedLocked(dev, p)
	case proto.TypeFluxStreamRequest:
		return d.pushStreamAllowedLocked(dev, p)
	default:
		return false
	}
}

func (d *Daemon) queuePushLocked(dev *Device, item pendingPush) error {
	now := time.Now()
	if dev.link != nil || !d.pushReadyLocked(dev) {
		return apiErr("unavailable", "Offline alerts are not available for this device")
	}
	if !item.expires.After(now) || !d.pushAllowedLocked(dev, item) {
		return apiErr("unsupported", "This device or its settings do not allow this offline item")
	}
	if limit := now.Add(pushLifetime); item.expires.After(limit) {
		item.expires = limit
	}
	s := &dev.push
	s.prune(now)
	count, size := 1, item.size()
	for _, v := range s.queue {
		if item.key != "" && v.key == item.key {
			continue
		}
		count++
		size += v.size()
	}
	if count > pushItems || size > pushBytes {
		return apiErr("full", "Offline queue is full for this device")
	}
	if !d.wakePushLocked(dev) {
		return apiErr("unavailable", "Wake service unavailable; try again or open Flux on the phone")
	}
	d.cancelPushLocked(dev, item.key)
	s.queue = append(s.queue, item)
	d.schedulePushExpiryLocked(dev)
	return nil
}

func (s *devicePush) prune(now time.Time) {
	s.queue = slices.DeleteFunc(s.queue, func(v pendingPush) bool { return !v.expires.After(now) })
}

// A policy or capability change withdraws not-yet-written packets even
// from a slow link's writer queue, without taking d.mu inside the writer.
func (d *Daemon) restrictPushLocked(dev *Device) {
	s := &dev.push
	if s.delivering != nil && !d.pushAllowedLocked(dev, *s.delivering) {
		s.deliveryStop()
	}
	s.queue = slices.DeleteFunc(s.queue, func(v pendingPush) bool { return !d.pushAllowedLocked(dev, v) })
}

func (d *Daemon) cancelPushLocked(dev *Device, key string) bool {
	if key == "" {
		return false
	}
	s := &dev.push
	s.prune(time.Now())
	before := len(s.queue)
	s.queue = slices.DeleteFunc(s.queue, func(v pendingPush) bool { return v.key == key })
	if s.delivering != nil && s.delivering.key == key {
		s.deliveryStop()
		return true
	}
	return before != len(s.queue)
}

func (d *Daemon) schedulePushExpiryLocked(dev *Device) {
	s := &dev.push
	if s.expiry != nil {
		s.expiry.Stop()
		s.expiry = nil
	}
	if len(s.queue) == 0 {
		s.queue = nil
		return
	}
	next := s.queue[0].expires
	for _, v := range s.queue[1:] {
		if v.expires.Before(next) {
			next = v.expires
		}
	}
	s.expiry = time.AfterFunc(time.Until(next), func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		s.prune(time.Now())
		d.schedulePushExpiryLocked(dev)
	})
}

// Claim each item only immediately before sending. The TLS write or tunnel
// never holds the daemon mutex; a failed/partial write is not blindly replayed.
func (d *Daemon) drainPush(dev *Device, l *lan.Link) {
	s := &dev.push
	for {
		d.mu.Lock()
		if !dev.Paired || dev.link != l || s.confirmed != l || s.draining != l {
			d.mu.Unlock()
			return
		}
		s.prune(time.Now())
		if len(s.queue) == 0 {
			s.draining = nil
			d.schedulePushExpiryLocked(dev)
			d.mu.Unlock()
			return
		}
		v := s.queue[0]
		s.queue = slices.Delete(s.queue, 0, 1)
		if !d.pushAllowedLocked(dev, v) {
			d.mu.Unlock()
			continue
		}
		ctx, cancel := context.WithDeadline(d.ctx, v.expires)
		s.delivering, s.deliveryStop = &v, cancel
		d.mu.Unlock()
		var err error
		if v.image != nil {
			err = sendExplicitClipImage(ctx, l, v.image)
			if err == nil {
				if historyErr := d.recordExplicitImage(dev, v.image); historyErr != nil {
					d.logf("delivered offline clipboard image but could not save local history")
				}
			}
		} else {
			err = l.SendContext(ctx, v.packet)
			if err == nil && (v.packet.Type == proto.TypeShare || v.packet.Type == proto.TypeClipboard) {
				d.recordExplicitShare(dev, v.packet)
			}
		}
		cancel()
		d.mu.Lock()
		if s.delivering == &v {
			s.delivering, s.deliveryStop = nil, nil
		}
		d.mu.Unlock()
		if err != nil {
			d.logf("offline item could not be delivered on the paired link")
			// Continue only if the pinned link is still live. Leave the rest
			// for a fresh registration on the next connection if it closed.
			select {
			case <-l.Done():
				return
			default:
			}
		}
	}
}
