package core

// flux.shortcuts on umbriel.
//
// umbriel has no hyprctl. fluxd reads the key bindings with
// `umbriel config get keybinds`, the workspaces with
// `umbriel workspaces --json`, the windows with `umbriel windows --json`,
// and runs a binding or an action with `umbriel msg <action>`.
//
// umbriel bindings have no description, so the description is the action
// itself: "spawn ghostty" becomes "ghostty", and "window-close" becomes
// "window close". A comment at the end of the line of the binding in the
// [keybinds] table of config.toml replaces it:
//
//	"Mod+B" = "spawn google-chrome-stable" # Browser
//
// The reference of a binding is a hash of its keys and its
// action, so that it stays the same while the configuration does not
// change.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// umbrielRef matches the reference of an umbriel binding.
var umbrielRef = regexp.MustCompile(`^[0-9]{1,10}$`)

// umbrielWindowID matches the id of an umbriel window.
var umbrielWindowID = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// umbrielBind is 1 key binding of umbriel.
type umbrielBind struct {
	Keys   string
	Action string
}

// umbrielSkipped are the actions that the phone does not get: they end the
// session or take the keyboard away from the computer.
var umbrielSkipped = map[string]bool{
	"session-quit":             true,
	"shortcuts-inhibit-toggle": true,
}

// parseUmbrielBinds reads `umbriel config get keybinds`: an object from the
// key combination to the action, or to a table with the action. It keeps the
// order of the object.
func parseUmbrielBinds(data []byte) ([]umbrielBind, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("read the umbriel key bindings: not an object")
	}
	var out []umbrielBind
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("read the umbriel key bindings: %w", err)
		}
		keys, _ := t.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("read the umbriel key bindings: %w", err)
		}
		var action string
		if json.Unmarshal(raw, &action) != nil {
			var table struct {
				Action string `json:"action"`
			}
			if json.Unmarshal(raw, &table) != nil {
				continue
			}
			action = table.Action
		}
		action = strings.TrimSpace(action)
		if keys == "" || action == "" {
			continue
		}
		out = append(out, umbrielBind{Keys: keys, Action: action})
	}
	return out, nil
}

// umbrielMouse reports whether a key combination uses the mouse.
func umbrielMouse(keys string) bool {
	k := strings.ToLower(keys)
	return strings.Contains(k, "wheel") || strings.Contains(k, "mouse") || strings.Contains(k, "btn")
}

// umbrielBindRef returns the reference of a binding.
func umbrielBindRef(b umbrielBind) string {
	h := fnv.New32a()
	h.Write([]byte(b.Keys + "\x00" + b.Action))
	return strconv.FormatUint(uint64(h.Sum32()), 10)
}

// umbrielKeysLabel writes a combination as Hyprland does: "Mod+Shift+Return"
// becomes "SUPER SHIFT RETURN".
func umbrielKeysLabel(keys string) string {
	parts := strings.Split(keys, "+")
	for i, p := range parts {
		switch strings.ToLower(p) {
		case "mod", "super", "logo", "meta", "win":
			parts[i] = "SUPER"
		case "control":
			parts[i] = "CTRL"
		default:
			parts[i] = strings.ToUpper(p)
		}
	}
	return strings.Join(parts, " ")
}

// umbrielDescription returns the description of an action.
func umbrielDescription(action string) string {
	if cmd, ok := strings.CutPrefix(action, "spawn "); ok {
		f := strings.Fields(cmd)
		if len(f) == 0 {
			return action
		}
		f[0] = filepath.Base(f[0])
		return strings.Join(f, " ")
	}
	return strings.ReplaceAll(action, "-", " ")
}

// umbrielBindComment matches 1 binding with a comment at the end of the
// line: the key combination, the action as a string or a table, and the
// comment.
var umbrielBindComment = regexp.MustCompile(`^\s*"([^"]+)"\s*=\s*("(?:[^"\\]|\\.)*"|\{[^}]*\})\s*#\s*(.+?)\s*$`)

// umbrielComments reads the comments at the end of the bindings in the
// [keybinds] table of an umbriel config.toml, by key combination.
func umbrielComments(r io.Reader) map[string]string {
	out := map[string]string{}
	in := false
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[keybinds]"
			continue
		}
		if !in {
			continue
		}
		if m := umbrielBindComment.FindStringSubmatch(line); m != nil {
			out[m[1]] = cutText(m[3], 80)
		}
	}
	return out
}

// umbrielConfigComments reads the comments of the config.toml of the user.
func umbrielConfigComments() map[string]string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	f, err := os.Open(filepath.Join(dir, "umbriel", "config.toml"))
	if err != nil {
		return nil
	}
	defer f.Close()
	return umbrielComments(f)
}

// umbrielShortcuts returns the bindings that the phone can run, 1 for each
// description, in the order of the configuration. comments holds the
// descriptions that replace the action, by key combination.
func umbrielShortcuts(binds []umbrielBind, comments map[string]string) []Shortcut {
	seen := map[string]bool{}
	out := []Shortcut{}
	for _, b := range binds {
		name := strings.Fields(b.Action)[0]
		d := umbrielDescription(b.Action)
		if c := comments[b.Keys]; c != "" {
			d = c
		}
		if umbrielMouse(b.Keys) || umbrielSkipped[name] || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, Shortcut{Ref: umbrielBindRef(b), Keys: umbrielKeysLabel(b.Keys), Description: d})
	}
	return out
}

// umbrielWorkspace is 1 entry of `umbriel workspaces --json`.
type umbrielWorkspace struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Output        string `json:"output"`
	Focused       bool   `json:"focused"`
	FocusedWindow string `json:"focused_window"`
	WindowCount   int    `json:"window_count"`
}

// umbrielWindow is 1 entry of `umbriel windows --json`.
type umbrielWindow struct {
	ID         string `json:"id"`
	AppID      string `json:"app_id"`
	Title      string `json:"title"`
	Workspace  string `json:"workspace"`
	Column     int    `json:"column"`
	Row        int    `json:"row"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Floating   bool   `json:"floating"`
	Minimized  bool   `json:"minimized"`
	Scratchpad string `json:"scratchpad"`
}

// umbrielState reads the workspaces and the windows of the output with the
// focus. The phone numbers the workspaces as Hyprland does, so fluxd keeps
// the workspaces with a number as their name. It returns the workspaces,
// the number of the focused workspace, and with windows the windows.
func umbrielState(wsData, winData []byte, name func(string) string) ([]Workspace, int, []Window, error) {
	var all []umbrielWorkspace
	if err := json.Unmarshal(wsData, &all); err != nil {
		return nil, 0, nil, fmt.Errorf("read the umbriel workspaces: %w", err)
	}
	output, focusedWindow := "", ""
	for _, w := range all {
		if w.Focused {
			output, focusedWindow = w.Output, w.FocusedWindow
		}
	}
	if output == "" && len(all) > 0 {
		output = all[0].Output
	}
	numbers := map[string]int{}
	workspaces := []Workspace{}
	active := 0
	for _, w := range all {
		n, err := strconv.Atoi(w.Name)
		if err != nil || n < 1 || w.Output != output {
			continue
		}
		numbers[w.ID] = n
		workspaces = append(workspaces, Workspace{ID: n, Windows: w.WindowCount})
		if w.Focused {
			active = n
		}
	}
	sort.Slice(workspaces, func(i, j int) bool { return workspaces[i].ID < workspaces[j].ID })
	if winData == nil {
		return workspaces, active, nil, nil
	}
	var wins []umbrielWindow
	if err := json.Unmarshal(winData, &wins); err != nil {
		return nil, 0, nil, fmt.Errorf("read the umbriel windows: %w", err)
	}
	sort.SliceStable(wins, func(i, j int) bool {
		a, b := wins[i], wins[j]
		if numbers[a.Workspace] != numbers[b.Workspace] {
			return numbers[a.Workspace] < numbers[b.Workspace]
		}
		if a.Floating != b.Floating {
			return !a.Floating
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		return a.X < b.X
	})
	windows := []Window{}
	for _, w := range wins {
		n, ok := numbers[w.Workspace]
		if !ok || w.Minimized || w.Scratchpad != "" || !umbrielWindowID.MatchString(w.ID) {
			continue
		}
		windows = append(windows, Window{
			Address:   w.ID,
			Workspace: n,
			App:       name(w.AppID),
			Class:     w.AppID,
			Title:     cutText(w.Title, maxWindowTitle),
			Focused:   w.ID == focusedWindow,
		})
	}
	return workspaces, active, windows, nil
}

// umbrielFixedActions are the actions without a value, as umbriel actions.
var umbrielFixedActions = map[string][]string{
	"close":             {"window-close"},
	"fullscreen":        {"window-toggle-fullscreen"},
	"float":             {"window-toggle-floating"},
	"split":             {"layout-toggle-split"},
	"scratchpad":        {"scratchpad-toggle"},
	"nextWindow":        {"window-focus-next"},
	"nextWorkspace":     {"workspace-next"},
	"previousWorkspace": {"workspace-previous"},
	// The scrolling layout of umbriel: the width of the column, and the
	// strip of columns.
	"wider":       {"window-modify-primary-extent", "0.1"},
	"narrower":    {"window-modify-primary-extent", "-0.1"},
	"cycleWidth":  {"window-cycle-primary-extent"},
	"maximize":    {"window-toggle-maximize"},
	"center":      {"column-center"},
	"scrollLeft":  {"layout-scroll-left"},
	"scrollRight": {"layout-scroll-right"},
}

var umbrielDirections = map[string]string{"l": "left", "r": "right", "u": "up", "d": "down"}

// umbrielAction returns the umbriel action of an action from the phone. The
// values come from fixed text and checked values, never from the phone.
func umbrielAction(b shortcutBody) ([]string, error) {
	if a, ok := umbrielFixedActions[b.Action]; ok {
		return a, nil
	}
	switch b.Action {
	case "workspace", "moveToWorkspace":
		if b.Workspace < 1 || b.Workspace > maxWorkspace {
			return nil, fmt.Errorf("workspace %d is not from 1 to %d", b.Workspace, maxWorkspace)
		}
		n := strconv.Itoa(b.Workspace)
		if b.Action == "workspace" {
			return []string{"workspace-switch", n}, nil
		}
		return []string{"window-move-to-workspace", n}, nil
	case "focus", "swap":
		dir, ok := umbrielDirections[b.Direction]
		if !ok {
			return nil, fmt.Errorf("the direction %s is not l, r, u, or d", peerText(b.Direction))
		}
		if b.Action == "focus" {
			return []string{"window-focus-" + dir}, nil
		}
		return []string{"window-swap-" + dir}, nil
	case "focusWindow":
		if !umbrielWindowID.MatchString(b.Address) {
			return nil, fmt.Errorf("the window %s is not an umbriel window", peerText(b.Address))
		}
		return []string{"window-focus", b.Address}, nil
	}
	return nil, fmt.Errorf("the action %s is not known", peerText(b.Action))
}

// umbrielMsg runs `umbriel msg` with the action and reports the error of
// umbriel.
func umbrielMsg(ctx context.Context, action ...string) error {
	_, err := umbriel(ctx, append([]string{"msg"}, action...)...)
	return err
}

// runShortcutUmbriel is runShortcut on umbriel.
func (d *Daemon) runShortcutUmbriel(b shortcutBody) error {
	ctx := d.ctx
	switch {
	case b.Run != "":
		if !umbrielRef.MatchString(b.Run) {
			return fmt.Errorf("the shortcut %s is not valid", peerText(b.Run))
		}
		data, err := umbriel(ctx, "config", "get", "keybinds")
		if err != nil {
			return err
		}
		binds, err := parseUmbrielBinds(data)
		if err != nil {
			return err
		}
		allowed := map[string]bool{}
		for _, s := range umbrielShortcuts(binds, umbrielConfigComments()) {
			allowed[s.Ref] = true
		}
		for _, bind := range binds {
			if umbrielBindRef(bind) == b.Run && allowed[b.Run] {
				f := strings.Fields(bind.Action)
				if f[0] == "spawn" || f[0] == "spawn-floating" {
					// spawn runs the rest as 1 shell command.
					return umbrielMsg(ctx, f[0], strings.TrimSpace(strings.TrimPrefix(bind.Action, f[0])))
				}
				return umbrielMsg(ctx, f...)
			}
		}
		return errors.New("the shortcut is gone. umbriel read its configuration again")
	case b.Action != "":
		action, err := umbrielAction(b)
		if err != nil {
			return err
		}
		return umbrielMsg(ctx, action...)
	}
	return nil
}

// shortcutStateUmbriel is shortcutState on umbriel.
func (d *Daemon) shortcutStateUmbriel(list, windows bool) (map[string]any, error) {
	ctx := d.ctx
	body := map[string]any{}
	if list {
		data, err := umbriel(ctx, "config", "get", "keybinds")
		if err != nil {
			return nil, err
		}
		binds, err := parseUmbrielBinds(data)
		if err != nil {
			return nil, err
		}
		body["shortcuts"] = umbrielShortcuts(binds, umbrielConfigComments())
	}
	wsData, err := umbriel(ctx, "workspaces", "--json")
	if err != nil {
		return nil, err
	}
	var winData []byte
	if windows {
		if winData, err = umbriel(ctx, "windows", "--json"); err != nil {
			return nil, err
		}
	}
	workspaces, active, wins, err := umbrielState(wsData, winData, desktopApps.name)
	if err != nil {
		return nil, err
	}
	body["workspaces"] = workspaces
	if windows {
		body["windows"] = wins
	}
	body["active"] = active
	return body, nil
}
