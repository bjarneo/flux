package core

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"flux/internal/config"
	"flux/internal/proto"
)

type herdrWakeCounter struct{ calls atomic.Int32 }

func (c *herdrWakeCounter) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	_ = r.Body.Close()
	return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
}

func TestOfflineHerdrAttention(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		input, done, deny, off bool
		statuses               []string
		unpairDuringHold       bool
		want                   int32
	}{
		{name: "first snapshot is quiet", input: true, statuses: []string{"blocked"}},
		{name: "blocked once despite snapshot edits", input: true, statuses: []string{"working", "blocked", "blocked"}, want: 1},
		{name: "only input enabled", input: true, statuses: []string{"working", "done"}},
		{name: "only completion enabled", done: true, statuses: []string{"working", "blocked"}},
		{name: "quiet", statuses: []string{"working", "blocked", "working", "done"}},
		{name: "read forbidden", input: true, deny: true, statuses: []string{"working", "blocked"}},
		{name: "sync disabled", done: true, off: true, statuses: []string{"working", "idle"}},
		{name: "completion once", done: true, statuses: []string{"working", "idle", "done"}, want: 1},
		{name: "working again", done: true, statuses: []string{"working", "idle", "working"}},
		{name: "unpaired before completion", done: true, statuses: []string{"working", "done"}, unpairDuringHold: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := testDaemon()
				d.ctx = context.Background()
				d.cfg.Herdr = !tc.off
				dev := newDevice("phone")
				dev.Paired, dev.App = true, "ios"
				dev.Incoming = []string{proto.TypeFluxHerdr}
				dev.push.registration = config.PushRegistration{Token: strings.Repeat("ab", 32), AgentInput: tc.input, AgentDone: tc.done}
				d.devices[dev.ID] = dev
				if tc.deny {
					d.cfg.Devices = map[string]map[string]bool{dev.ID: {"herdr": false}}
				}
				counter := new(herdrWakeCounter)
				d.pushRelay = &pushRelay{url: "https://relay.invalid/wake", bearer: "paired", client: &http.Client{Transport: counter}}
				for i, status := range tc.statuses {
					// Move beyond relay coalescing for repeated snapshots, so an
					// incorrect wake on title edits isn't hidden by throttling.
					if i > 0 && tc.statuses[i-1] == status {
						time.Sleep(time.Hour)
					}
					d.setHerdrSession(nil, "", true, herdrLive{Agents: []HerdrAgent{{Pane: "p", Status: status, Title: strings.Repeat("x", i)}}})
				}
				if tc.unpairDuringHold {
					d.mu.Lock()
					dev.Paired = false
					d.mu.Unlock()
				}
				time.Sleep(time.Hour)
				synctest.Wait()
				if got := counter.calls.Load(); got != tc.want {
					t.Errorf("relay wakes = %d, want %d", got, tc.want)
				}
			})
		})
	}
}
