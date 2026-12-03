package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// makoMode is the mako mode that Omarchy and the mako docs use for Do Not
// Disturb.
const makoMode = "do-not-disturb"

// dndTimeout limits each run of omarchy-shell and makoctl.
const dndTimeout = 5 * time.Second

// DND reads and sets Do Not Disturb of the desktop notification service.
// It supports the notification service of the Omarchy shell, and mako.
type DND struct {
	kind      string
	statePath string

	// Older Omarchy shells have no isDnd call. They write Do Not Disturb to
	// statePath only when it changes. getLegacy reads the file again only
	// when its time or size changes.
	mu       sync.Mutex
	cached   bool
	modTime  time.Time
	size     int64
	cachedOn bool
}

// NewDND picks the notification service of this desktop. Kind returns an
// empty string when Flux supports none of the services on this desktop.
func NewDND() *DND {
	home, _ := os.UserHomeDir()
	d := &DND{statePath: filepath.Join(home, ".local", "state", "omarchy", "notifications.json")}
	switch {
	case onPath("omarchy-shell"):
		d.kind = "omarchy-shell"
	case onPath("makoctl"):
		d.kind = "mako"
	case onPath("noctalia"):
		d.kind = "noctalia"
	}
	return d
}

// dndCommand returns a command that stops after the context ends. WaitDelay
// makes Wait return also when a child keeps the output open.
func dndCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	return cmd
}

func onPath(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Kind returns "omarchy-shell", "mako", "noctalia", or an empty string.
func (d *DND) Kind() string { return d.kind }

// Get returns the Do Not Disturb state. ok is false when the service does
// not answer.
func (d *DND) Get() (on, ok bool) {
	switch d.kind {
	case "omarchy-shell":
		return d.getOmarchy()
	case "mako":
		ctx, cancel := context.WithTimeout(context.Background(), dndTimeout)
		defer cancel()
		out, err := dndCommand(ctx, "makoctl", "mode").Output()
		if err != nil {
			return false, false
		}
		return makoDND(string(out)), true
	case "noctalia":
		ctx, cancel := context.WithTimeout(context.Background(), dndTimeout)
		defer cancel()
		out, err := dndCommand(ctx, "noctalia", "msg", "notification-dnd-status").Output()
		if err != nil {
			return false, false
		}
		return noctaliaDND(string(out))
	}
	return false, false
}

// getOmarchy asks the running Omarchy shell. The shell keeps the state in
// its notification service and in files that change between versions, so
// the IPC call is the stable source. The call takes about 10 ms. When the
// call fails, getOmarchy reads the state file of an older shell.
func (d *DND) getOmarchy() (on, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), dndTimeout)
	defer cancel()
	out, err := dndCommand(ctx, "omarchy-shell", "notifications", "isDnd").Output()
	if err == nil {
		if on, ok = omarchyDND(string(out)); ok {
			return on, true
		}
	}
	return d.getLegacy()
}

// getLegacy reads the state file of an older Omarchy shell. The shell
// writes the file atomically 200 ms after a change.
func (d *DND) getLegacy() (on, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	st, err := os.Stat(d.statePath)
	if errors.Is(err, os.ErrNotExist) {
		// The shell does not answer and no older shell wrote a file.
		// The state is unknown.
		return false, false
	}
	if err != nil {
		return false, false
	}
	if d.cached && st.ModTime().Equal(d.modTime) && st.Size() == d.size {
		return d.cachedOn, true
	}
	b, err := os.ReadFile(d.statePath)
	if err != nil {
		return false, false
	}
	on, err = parseOmarchyDND(b)
	if err != nil {
		return false, false
	}
	d.cached, d.modTime, d.size, d.cachedOn = true, st.ModTime(), st.Size(), on
	return on, true
}

// Set turns Do Not Disturb on or off.
func (d *DND) Set(on bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), dndTimeout)
	defer cancel()
	switch d.kind {
	case "omarchy-shell":
		value := "off"
		if on {
			value = "on"
		}
		if out, err := dndCommand(ctx, "omarchy-shell", "notifications", "setDnd", value).CombinedOutput(); err != nil {
			return fmt.Errorf("omarchy-shell: %w: %s", err, strings.TrimSpace(string(out)))
		}
		// The bar shows the state. omarchy-toggle-notification-silencing
		// refreshes it the same way.
		_ = dndCommand(ctx, "omarchy-shell", "-q", "omarchy.indicators", "refresh").Run()
		return nil
	case "mako":
		flag := "-r"
		if on {
			flag = "-a"
		}
		if out, err := dndCommand(ctx, "makoctl", "mode", flag, makoMode).CombinedOutput(); err != nil {
			return fmt.Errorf("makoctl: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	case "noctalia":
		value := "off"
		if on {
			value = "on"
		}
		if out, err := dndCommand(ctx, "noctalia", "msg", "notification-dnd-set", value).CombinedOutput(); err != nil {
			return fmt.Errorf("noctalia: %w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return errors.New("no supported notification service")
}

// omarchyDND reads the output of `omarchy-shell notifications isDnd`. The
// shell prints "on" or "off".
func omarchyDND(out string) (on, ok bool) {
	switch strings.TrimSpace(out) {
	case "on":
		return true, true
	case "off":
		return false, true
	}
	return false, false
}

// noctaliaDND reads the output of `noctalia msg notification-dnd-status`,
// "on" or "off". ok is false for any other output.
func noctaliaDND(out string) (on, ok bool) {
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "on", "true", "enabled":
		return true, true
	case "off", "false", "disabled":
		return false, true
	}
	return false, false
}

// parseOmarchyDND reads the "dnd" key of notifications.json. A file with
// no key means off.
func parseOmarchyDND(b []byte) (bool, error) {
	var s struct {
		DND *bool `json:"dnd"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return false, err
	}
	return s.DND != nil && *s.DND, nil
}

// makoDND reports whether the output of `makoctl mode` has the Do Not
// Disturb mode.
func makoDND(modes string) bool {
	for _, m := range strings.Fields(modes) {
		if m == makoMode {
			return true
		}
	}
	return false
}
