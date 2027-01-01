package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"flux/internal/proto"
)

func TestParseShortcuts(t *testing.T) {
	data := []byte(`[
		{"modmask":64,"key":"W","description":"Close window","has_description":true,"dispatcher":"__lua","arg":"68","submap":""},
		{"modmask":64,"key":"Q","description":"Close window","has_description":true,"dispatcher":"__lua","arg":"70","submap":""},
		{"modmask":65,"key":"RETURN","description":"Browser","has_description":true,"dispatcher":"__lua","arg":"317","submap":""},
		{"modmask":64,"key":"","keycode":0,"description":"Switch to workspace 3","has_description":true,"dispatcher":"__lua","arg":"114","submap":""},
		{"modmask":13,"key":"comma","description":"All modifiers","has_description":true,"dispatcher":"__lua","arg":"9","submap":""},
		{"modmask":64,"key":"mouse:272","description":"Move window","has_description":true,"mouse":true,"dispatcher":"__lua","arg":"200","submap":""},
		{"modmask":64,"key":"R","description":"Resize mode","has_description":true,"dispatcher":"__lua","arg":"201","submap":"resize"},
		{"modmask":64,"key":"E","description":"","has_description":false,"dispatcher":"__lua","arg":"202","submap":""},
		{"modmask":64,"key":"X","description":"Old style","has_description":true,"dispatcher":"exec","arg":"kitty","submap":""},
		{"modmask":64,"key":"1","description":"Old numeric arg","has_description":true,"dispatcher":"workspace","arg":"1","submap":""},
		{"modmask":64,"key":"Y","description":"Bad reference","has_description":true,"dispatcher":"__lua","arg":"1); os.exit(","submap":""},
		{"modmask":0,"key":"XF86AudioRaiseVolume","description":"Volume up","has_description":true,"dispatcher":"HL.Dispatcher(global)","arg":"19","submap":""},
		{"modmask":0,"key":"XF86AudioMicMute","description":"Mute microphone","has_description":true,"dispatcher":"HL.Dispatcher(exec_cmd)","arg":"28","submap":""},
		{"modmask":64,"key":"C","description":"Universal copy","has_description":true,"dispatcher":"function: 0x5608c69e1a80","arg":"11","submap":""}
	]`)
	got, err := parseShortcuts(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Shortcut{
		{Ref: "68", Keys: "SUPER W", Description: "Close window"},
		{Ref: "317", Keys: "SUPER SHIFT RETURN", Description: "Browser"},
		{Ref: "114", Keys: "SUPER", Description: "Switch to workspace 3"},
		{Ref: "9", Keys: "CTRL ALT SHIFT comma", Description: "All modifiers"},
		{Ref: "19", Keys: "XF86AudioRaiseVolume", Description: "Volume up"},
		{Ref: "28", Keys: "XF86AudioMicMute", Description: "Mute microphone"},
		{Ref: "11", Keys: "SUPER C", Description: "Universal copy"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shortcuts:\n got %+v\nwant %+v", got, want)
	}
	if _, err := parseShortcuts([]byte("not json")); err == nil {
		t.Fatal("no error for bad JSON")
	}
}

// testAreas are a laptop panel, and a rotated monitor at its right.
var testAreas = map[int]monitorArea{0: {0, 0, 1440, 900}, 1: {1440, -300, 1080, 1920}}

func TestParseMonitorAreas(t *testing.T) {
	got := parseMonitorAreas([]byte(`[
		{"id":0,"name":"eDP-1","width":2880,"height":1800,"x":0,"y":0,"scale":2.00,"transform":0},
		{"id":1,"name":"DP-1","width":1920,"height":1080,"x":1440,"y":-300,"scale":1.00,"transform":1},
		{"id":2,"name":"DP-2","width":2560,"height":1440,"x":2520,"y":0,"scale":1.33,"transform":0},
		{"id":3,"name":"DP-3","width":2560,"height":1440,"x":0,"y":0,"transform":0}
	]`))
	want := map[int]monitorArea{0: testAreas[0], 1: testAreas[1], 2: {2520, 0, 1920, 1080}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("areas %+v, want %+v", got, want)
	}
	if got := parseMonitorAreas([]byte("not json")); got != nil {
		t.Fatalf("areas %+v for bad JSON", got)
	}
}

func TestParseWorkspaces(t *testing.T) {
	data := []byte(`[{"id":-98,"windows":1,"monitorID":0},{"id":2,"windows":3,"monitorID":1},{"id":10,"windows":0,"monitorID":5}]`)
	got, err := parseWorkspaces(data, testAreas)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Workspace{{2, 3, 1080, 1920}, {ID: 10}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("workspaces %+v, want %+v", got, want)
	}
}

func TestParseWindows(t *testing.T) {
	data := []byte(`[
		{"address":"0x30","mapped":true,"hidden":false,"at":[2000,-280],"size":[520,1900],"monitor":1,"class":"chromium","title":"Pull request","focusHistoryID":2,"workspace":{"id":2}},
		{"address":"0x10","mapped":true,"hidden":false,"at":[1460,-280],"size":[520,940],"monitor":1,"class":"Alacritty","title":"nvim","focusHistoryID":0,"workspace":{"id":2}},
		{"address":"0x20","mapped":true,"hidden":false,"at":[1460,680],"size":[520,940],"monitor":1,"floating":true,"class":"Alacritty","title":"herdr","focusHistoryID":1,"workspace":{"id":2}},
		{"address":"0x40","mapped":true,"hidden":false,"at":[18,38],"size":[1404,850],"monitor":0,"class":"spotify","title":"Weightless","focusHistoryID":3,"workspace":{"id":1}},
		{"address":"0x80","mapped":true,"hidden":false,"at":[5000,38],"size":[1404,850],"monitor":7,"class":"mpv","title":"no monitor","focusHistoryID":8,"workspace":{"id":3}},
		{"address":"0x50","mapped":true,"hidden":false,"at":[0,0],"class":"btop","title":"btop","focusHistoryID":4,"workspace":{"id":-98}},
		{"address":"0x60","mapped":false,"hidden":false,"at":[0,0],"class":"x","title":"unmapped","focusHistoryID":5,"workspace":{"id":1}},
		{"address":"0x70","mapped":true,"hidden":true,"at":[0,0],"class":"x","title":"hidden","focusHistoryID":6,"workspace":{"id":1}},
		{"address":"bad","mapped":true,"hidden":false,"at":[0,0],"class":"x","title":"bad address","focusHistoryID":7,"workspace":{"id":1}}
	]`)
	got, err := parseWindows(data, testAreas, func(c string) string { return "app " + c })
	if err != nil {
		t.Fatal(err)
	}
	// The place counts from the top left corner of the monitor.
	want := []Window{
		{"0x40", 1, "app spotify", "spotify", "Weightless", false, 18, 38, 1404, 850, false},
		{"0x10", 2, "app Alacritty", "Alacritty", "nvim", true, 20, 20, 520, 940, false},
		{"0x30", 2, "app chromium", "chromium", "Pull request", false, 560, 20, 520, 1900, false},
		{"0x20", 2, "app Alacritty", "Alacritty", "herdr", false, 20, 980, 520, 940, true},
		{Address: "0x80", Workspace: 3, App: "app mpv", Class: "mpv", Title: "no monitor"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("windows:\n got %+v\nwant %+v", got, want)
	}
	long, err := parseWindows([]byte(`[{"address":"0x1","mapped":true,"at":[0,0],"title":"`+strings.Repeat("é", 150)+`","workspace":{"id":1}}]`), nil, className)
	if err != nil || len(long) != 1 || len(long[0].Title) > maxWindowTitle {
		t.Fatalf("long title: %v %v", long, err)
	}
	if _, err := parseWindows([]byte("not json"), nil, className); err == nil {
		t.Fatal("no error for bad JSON")
	}
}

// The app name comes from the desktop entry with the class as its
// StartupWMClass or its file name. The user folder wins, and the Name of a
// desktop action does not count.
func TestDesktopAppNames(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	write := func(dir, file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(system, "com.mitchellh.ghostty.desktop", "[Desktop Entry]\nName=Ghostty\nExec=ghostty\n[Desktop Action new-window]\nName=New Window\n")
	write(system, "foot.desktop", "[Desktop Entry]\nName=Foot\n")
	write(user, "foot.desktop", "[Desktop Entry]\nName=My Foot\n")
	write(system, "hey.desktop", "[Desktop Entry]\nName=HEY\nStartupWMClass=chrome-app.hey.com__-Default\n")
	write(system, "broken.desktop", "[Desktop Action x]\nName=Not an app\n")
	t.Setenv("XDG_DATA_HOME", filepath.Dir(user))
	byClass, byID := readDesktopEntries([]string{user, system})
	a := &appNames{byClass: byClass, byID: byID, read: time.Now()}
	for class, want := range map[string]string{
		"com.mitchellh.ghostty":        "Ghostty",
		"foot":                         "My Foot",
		"chrome-app.hey.com__-Default": "HEY",
		"org.gnome.Nautilus":           "Nautilus",
		"broken":                       "Broken",
		"":                             "",
	} {
		if got := a.name(class); got != want {
			t.Errorf("name(%q) = %q, want %q", class, got, want)
		}
	}
}

func TestActionLua(t *testing.T) {
	cases := []struct {
		body shortcutBody
		want string
	}{
		{shortcutBody{Action: "workspace", Workspace: 3}, `hl.dsp.focus({ workspace = "3" })`},
		{shortcutBody{Action: "moveToWorkspace", Workspace: 10}, `hl.dsp.window.move({ workspace = "10" })`},
		{shortcutBody{Action: "focus", Direction: "l"}, `hl.dsp.focus({ direction = "l" })`},
		{shortcutBody{Action: "swap", Direction: "d"}, `hl.dsp.window.swap({ direction = "d" })`},
		{shortcutBody{Action: "close"}, `hl.dsp.window.close()`},
		{shortcutBody{Action: "scratchpad"}, `hl.dsp.workspace.toggle_special("scratchpad")`},
		{shortcutBody{Action: "focusWindow", Address: "0x5f6b3fd55b00"}, `hl.dsp.focus({ window = "address:0x5f6b3fd55b00" })`},
	}
	for _, c := range cases {
		got, err := actionLua(c.body)
		if err != nil || got != c.want {
			t.Errorf("%+v: got %q, %v, want %q", c.body, got, err, c.want)
		}
	}
	for _, bad := range []shortcutBody{
		{Action: "workspace", Workspace: 0},
		{Action: "workspace", Workspace: 11},
		{Action: "focus", Direction: "x"},
		{Action: "swap", Direction: `l" }) os.exit() --`},
		{Action: "exec"},
		{Action: "focusWindow"},
		{Action: "focusWindow", Address: "0x12 })"},
		{Action: "focusWindow", Address: "class:firefox"},
	} {
		if lua, err := actionLua(bad); err == nil {
			t.Errorf("%+v: no error, Lua %q", bad, lua)
		}
	}
}

func TestRunShortcutRefusesAnInvalidReference(t *testing.T) {
	d, _ := inputDaemon(t, true)
	for _, ref := range []string{"abc", "1)", "12345678901", "-1"} {
		err := d.runShortcut(shortcutBody{Run: ref})
		if err == nil || !strings.Contains(err.Error(), "not valid") {
			t.Errorf("run %q: %v", ref, err)
		}
	}
}

// A long value from the phone gives a short error for the journal and the
// answer.
func TestShortcutErrorsCutTheValue(t *testing.T) {
	d, _ := inputDaemon(t, true)
	long := strings.Repeat("x", 1<<20)
	short := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", what)
		} else if n := len(err.Error()); n > 300 {
			t.Errorf("%s: an error of %d bytes", what, n)
		}
	}
	short("run", d.runShortcut(shortcutBody{Run: long}))
	_, err := actionLua(shortcutBody{Action: long})
	short("action", err)
	_, err = actionLua(shortcutBody{Action: "focus", Direction: long})
	short("direction", err)
}

// fakeHyprctl puts a hyprctl on PATH that writes its arguments to the
// returned file and waits for delay seconds.
func fakeHyprctl(t *testing.T, delay string) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + calls + "\n" +
		"/usr/bin/sleep " + delay + "\n" +
		"case \"$*\" in\n" +
		"'-j monitors') echo '[{\"id\":0,\"width\":2880,\"height\":1800,\"scale\":2}]' ;;\n" +
		"'-j workspaces') echo '[{\"id\":1,\"windows\":2,\"monitorID\":0}]' ;;\n" +
		"'-j activeworkspace') echo '{\"id\":1}' ;;\n" +
		"'-j clients') echo '[]' ;;\n" +
		"'-j binds') echo '[]' ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, "hyprctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return calls
}

func hyprctlCalls(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "_"))
}

func shortcutPacket(body map[string]any) *proto.Packet {
	return proto.New(proto.TypeFluxShortcuts, body)
}

// While the screen is locked, the phone gets the workspaces and nothing
// else: no binding, no window action, and no binding list.
func TestShortcutsWhileLocked(t *testing.T) {
	calls := fakeHyprctl(t, "0")
	locked := screenLocked
	screenLocked = func(context.Context) bool { return true }
	t.Cleanup(func() { screenLocked = locked })
	d, _ := inputDaemon(t, true)
	dev := inputDevice("phone", "Pixel 8")
	l := newFakeStreamLink()
	for _, body := range []map[string]any{
		{"run": "12"},
		{"action": "close"},
		{"action": "workspace", "workspace": 3},
		{"request": true},
	} {
		d.handleShortcuts(dev, l, shortcutPacket(body))
		waitFor(t, "the answer", func() bool { return len(l.states()) > 0 })
		l.mu.Lock()
		answer := l.sent[len(l.sent)-1]
		l.sent = nil
		l.mu.Unlock()
		if answer["error"] != lockedText {
			t.Fatalf("%v: answer %v", body, answer)
		}
	}
	if got := hyprctlCalls(t, calls); len(got) != 0 {
		t.Fatalf("hyprctl ran while the screen is locked: %q", got)
	}
	d.handleShortcuts(dev, l, shortcutPacket(map[string]any{}))
	waitFor(t, "the workspaces", func() bool { return len(l.states()) > 0 })
	l.mu.Lock()
	answer := l.sent[0]
	l.mu.Unlock()
	// The windows stay hidden while the screen is locked.
	if answer["error"] != nil || answer["workspaces"] == nil || answer["shortcuts"] != nil || answer["windows"] != nil {
		t.Fatalf("answer %v", answer)
	}
}

// A device has 1 request in flight. The requests that come during it join
// into 1 next request.
func TestShortcutsOneRequestInFlight(t *testing.T) {
	calls := fakeHyprctl(t, "0.2")
	locked := screenLocked
	screenLocked = func(context.Context) bool { return false }
	t.Cleanup(func() { screenLocked = locked })
	d, _ := inputDaemon(t, true)
	dev := inputDevice("phone", "Pixel 8")
	l := newFakeStreamLink()
	for range 50 {
		d.handleShortcuts(dev, l, shortcutPacket(map[string]any{}))
	}
	waitFor(t, "2 answers", func() bool { return len(l.states()) >= 2 })
	waitFor(t, "the end of the requests", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		_, busy := d.sessions.shortcuts[dev.ID]
		return !busy
	})
	time.Sleep(100 * time.Millisecond)
	if n := len(l.states()); n != 2 {
		t.Fatalf("%d answers, want 2", n)
	}
	// Each answer reads the monitors, the workspaces, the active workspace, and the windows.
	if got := hyprctlCalls(t, calls); len(got) != 8 {
		t.Fatalf("hyprctl ran %d times: %q", len(got), got)
	}
}
