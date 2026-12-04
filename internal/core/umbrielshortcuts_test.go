package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestUmbrielShortcuts(t *testing.T) {
	data := []byte(`{"Mod+Return":"spawn alacritty","Mod+W":"window-close","Mod+Escape":"session-quit",
		"Mod+WheelUp":"workspace-previous","Mod+O":{"action":"overview-toggle","repeat":false},
		"Mod+Shift+L":"spawn /usr/bin/loginctl lock-session","Mod+Ctrl+W":"window-close"}`)
	binds, err := parseUmbrielBinds(data)
	if err != nil {
		t.Fatal(err)
	}
	got := umbrielShortcuts(binds, nil)
	var descs, keys []string
	for _, s := range got {
		descs = append(descs, s.Description)
		keys = append(keys, s.Keys)
		if !umbrielRef.MatchString(s.Ref) {
			t.Errorf("ref %q is not valid", s.Ref)
		}
	}
	wantD := []string{"alacritty", "window close", "overview toggle", "loginctl lock-session"}
	wantK := []string{"SUPER RETURN", "SUPER W", "SUPER O", "SUPER SHIFT L"}
	if !reflect.DeepEqual(descs, wantD) || !reflect.DeepEqual(keys, wantK) {
		t.Fatalf("got %v %v", descs, keys)
	}
}

func TestUmbrielState(t *testing.T) {
	ws := []byte(`[{"id":"eDP-1:15","name":"1","output":"eDP-1","window_count":1},
		{"id":"eDP-1:16","name":"2","output":"eDP-1","focused":true,"focused_window":"bbbbbbbbbbbbbbbb","window_count":2},
		{"id":"TABLET-1:1","name":"1","output":"TABLET-1","window_count":0}]`)
	wins := []byte(`[{"id":"bbbbbbbbbbbbbbbb","app_id":"b","workspace":"eDP-1:16","column":1},
		{"id":"aaaaaaaaaaaaaaaa","app_id":"a","workspace":"eDP-1:16","column":0},
		{"id":"cccccccccccccccc","app_id":"c","workspace":"eDP-1:15","scratchpad":"s"},
		{"id":"dddddddddddddddd","app_id":"d","workspace":"eDP-1:15"}]`)
	workspaces, active, windows, err := umbrielState(ws, wins, strings.ToUpper)
	if err != nil {
		t.Fatal(err)
	}
	if active != 2 || !reflect.DeepEqual(workspaces, []Workspace{{1, 1}, {2, 2}}) {
		t.Fatalf("workspaces %v active %d", workspaces, active)
	}
	var got []string
	for _, w := range windows {
		got = append(got, w.App)
		if w.Focused != (w.Class == "b") {
			t.Errorf("focus of %s", w.Class)
		}
	}
	if !reflect.DeepEqual(got, []string{"D", "A", "B"}) {
		t.Fatalf("windows %v", got)
	}
}

func TestUmbrielAction(t *testing.T) {
	cases := map[string]shortcutBody{
		"workspace-switch 3":               {Action: "workspace", Workspace: 3},
		"window-move-to-workspace 4":       {Action: "moveToWorkspace", Workspace: 4},
		"window-swap-left":                 {Action: "swap", Direction: "l"},
		"window-modify-primary-extent 0.1": {Action: "wider"},
		"layout-scroll-right":              {Action: "scrollRight"},
		"window-focus 0123456789abcdef":    {Action: "focusWindow", Address: "0123456789abcdef"},
	}
	for want, b := range cases {
		got, err := umbrielAction(b)
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%+v: got %v %v, want %s", b, got, err, want)
		}
	}
	for _, b := range []shortcutBody{{Action: "workspace", Workspace: 11}, {Action: "focus", Direction: "x"},
		{Action: "focusWindow", Address: "x; rm"}, {Action: "nope"}} {
		if _, err := umbrielAction(b); err == nil {
			t.Errorf("%+v: no error", b)
		}
	}
}

func TestUmbrielComments(t *testing.T) {
	conf := `[input]
"Mod+X" = "nope" # Not a bind
[keybinds]
"Mod+B" = "spawn google-chrome-stable" # Navegador
"Mod+C" = "spawn echo '#no'"
"Mod+O" = { action = "overview-toggle", repeat = false } # Vista general
"Mod+W" = "window-close"
[layout]
`
	c := umbrielComments(strings.NewReader(conf))
	want := map[string]string{"Mod+B": "Navegador", "Mod+O": "Vista general"}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %v", c)
	}
	binds := []umbrielBind{{"Mod+B", "spawn google-chrome-stable"}, {"Mod+W", "window-close"}}
	got := umbrielShortcuts(binds, c)
	if got[0].Description != "Navegador" || got[1].Description != "window close" {
		t.Fatalf("got %+v", got)
	}
	// The reference does not depend on the comment.
	if got[0].Ref != umbrielBindRef(binds[0]) {
		t.Fatal("the comment changed the reference")
	}
}
