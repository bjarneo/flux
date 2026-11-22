package core

import "testing"

// The tests of the package do not depend on the session that runs them.
func init() { onUmbriel = func() bool { return false } }

func TestParseUmbrielOutputs(t *testing.T) {
	out := []byte(`[
		{"name":"eDP-1","enabled":true,"powered":true,"focused":true,"transform":"normal",
		 "modes":[{"width":2880,"height":1800,"current":false},{"width":2880,"height":1800,"current":true}]},
		{"name":"TABLET-1","enabled":true,"powered":true,"focused":false,"transform":"90",
		 "modes":[{"width":2880,"height":1800,"current":true}]},
		{"name":"DP-1","enabled":false,"modes":[{"width":2560,"height":1440,"current":true}]},
		{"name":"HDMI-A-1","enabled":true,"powered":false,"modes":[{"width":2560,"height":1440,"current":true}]}
	]`)
	ms, focused, err := parseUmbrielOutputs(out)
	if err != nil {
		t.Fatal(err)
	}
	if focused != "eDP-1" {
		t.Errorf("focused = %q", focused)
	}
	want := []monitor{{"eDP-1", 2880, 1800}, {"TABLET-1", 1800, 2880}}
	if len(ms) != len(want) {
		t.Fatalf("monitors = %v", ms)
	}
	for i := range want {
		if ms[i] != want[i] {
			t.Errorf("monitor %d = %v, want %v", i, ms[i], want[i])
		}
	}
}

func TestParseExtendDevices(t *testing.T) {
	got := parseExtendDevices("Xiaomi Pad 6 Pro=2880x1800@60:2; Bad=10x10; Other=1920x1200 ;=1x1;Fast=2560x1600@120")
	if s := got["Xiaomi Pad 6 Pro"]; s != (extendSpec{2880, 1800, 60, 2}) {
		t.Errorf("pad = %+v", s)
	}
	if s := got["Other"]; s != (extendSpec{1920, 1200, 60, 0}) {
		t.Errorf("other = %+v", s)
	}
	if s := got["Fast"]; s.FPS != 120 {
		t.Errorf("fast = %+v", s)
	}
	if _, ok := got["Bad"]; ok {
		t.Error("a too small size was accepted")
	}
	if len(got) != 3 {
		t.Errorf("entries = %v", got)
	}
}
