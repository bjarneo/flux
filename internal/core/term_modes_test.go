package core

import "testing"

// TestTermModesMouseProtocols checks that the scanner follows the mouse
// modes of a program and encodes wheel and pointer reports for them.
func TestTermModesMouseProtocols(t *testing.T) {
	var m termModes
	m.write([]byte("plain output \x1b[?1000h\x1b[?1006h"))
	if !m.mouseActive() {
		t.Fatal("the mouse modes did not turn the mouse on")
	}
	if got := string(m.wheel("up", 5, 3)); got != "\x1b[<64;6;4M" {
		t.Fatalf("wheel up = %q", got)
	}
	if got := string(m.wheel("down", 0, 0)); got != "\x1b[<65;1;1M" {
		t.Fatalf("wheel down = %q", got)
	}
	if got := string(m.pointer("down", "left", 5, 3)); got != "\x1b[<0;6;4M" {
		t.Fatalf("down = %q", got)
	}
	if got := string(m.pointer("up", "left", 5, 3)); got != "\x1b[<0;6;4m" {
		t.Fatalf("up = %q", got)
	}
	if got := string(m.pointer("down", "right", 1, 2)); got != "\x1b[<2;2;3M" {
		t.Fatalf("right down = %q", got)
	}
	// VT200 reports no drag and no move.
	if got := m.pointer("drag", "left", 1, 2); got != nil {
		t.Fatalf("drag in VT200 = %q", got)
	}
	if got := m.pointer("move", "left", 1, 2); got != nil {
		t.Fatalf("move in VT200 = %q", got)
	}
	// A reset of any mouse mode turns the protocol off.
	m.write([]byte("\x1b[?1002l"))
	if m.mouseActive() {
		t.Fatal("a reset left the mouse on")
	}
	if m.wheel("up", 1, 1) != nil || m.pointer("down", "left", 1, 1) != nil {
		t.Fatal("reports went out without mouse tracking")
	}
}

// TestTermModesDefaultEncoding checks the X10 encoding of the reports.
func TestTermModesDefaultEncoding(t *testing.T) {
	var m termModes
	m.write([]byte("\x1b[?1000h"))
	if got := m.wheel("up", 1, 1); string(got) != "\x1b[M\x60\x22\x22" {
		t.Fatalf("wheel up in default encoding = %q", got)
	}
	if got := m.pointer("down", "left", 1, 2); string(got) != "\x1b[M\x20\x22\x23" {
		t.Fatalf("down in default encoding = %q", got)
	}
	if got := m.pointer("up", "left", 1, 2); string(got) != "\x1b[M\x23\x22\x23" {
		t.Fatalf("up in default encoding = %q", got)
	}
	// A cell past 223 does not fit the default encoding.
	if got := m.wheel("up", 230, 0); got != nil {
		t.Fatalf("wheel at column 230 = %q", got)
	}
	// SGR names any cell.
	m.write([]byte("\x1b[?1006h"))
	if got := string(m.wheel("up", 230, 0)); got != "\x1b[<64;231;1M" {
		t.Fatalf("wheel at column 230 in SGR = %q", got)
	}
	// A reset of 1016 clears the encoding too, as in xterm.js.
	m.write([]byte("\x1b[?1016l"))
	if got := m.wheel("up", 1, 1); string(got) != "\x1b[M\x60\x22\x22" {
		t.Fatalf("wheel after 1016 reset = %q", got)
	}
}

// TestTermModesX10 checks that the X10 protocol reports only presses.
func TestTermModesX10(t *testing.T) {
	var m termModes
	m.write([]byte("\x1b[?9h\x1b[?1006h"))
	if !m.mouseActive() {
		t.Fatal("X10 did not turn the mouse on")
	}
	if got := m.wheel("up", 1, 1); got != nil {
		t.Fatalf("X10 wheel = %q", got)
	}
	if got := string(m.pointer("down", "left", 1, 1)); got != "\x1b[<0;2;2M" {
		t.Fatalf("X10 down = %q", got)
	}
	if got := m.pointer("up", "left", 1, 1); got != nil {
		t.Fatalf("X10 up = %q", got)
	}
}

// TestTermModesDragAndMove checks the protocols of drag and any-motion.
func TestTermModesDragAndMove(t *testing.T) {
	var m termModes
	m.write([]byte("\x1b[?1002h\x1b[?1006h"))
	if got := string(m.pointer("drag", "left", 1, 1)); got != "\x1b[<32;2;2M" {
		t.Fatalf("drag = %q", got)
	}
	if got := m.pointer("move", "left", 1, 1); got != nil {
		t.Fatalf("move in DRAG = %q", got)
	}
	m.write([]byte("\x1b[?1003h"))
	if got := string(m.pointer("move", "left", 1, 1)); got != "\x1b[<35;2;2M" {
		t.Fatalf("move in ANY = %q", got)
	}
}

// TestTermModesPixels checks that pixel coordinates, which fluxd does
// not know, send nothing.
func TestTermModesPixels(t *testing.T) {
	var m termModes
	m.write([]byte("\x1b[?1000h\x1b[?1016h"))
	if m.wheel("up", 1, 1) != nil || m.pointer("down", "left", 1, 1) != nil {
		t.Fatal("pixel coordinates were sent as cells")
	}
}

// TestTermModesSplitAndStrings checks sequences split across writes,
// several parameters in one sequence, and escape bytes inside strings.
func TestTermModesSplitAndStrings(t *testing.T) {
	var m termModes
	// An OSC title that holds what looks like a mouse mode.
	m.write([]byte("\x1b]0;title \x1b[?1000h\x07"))
	if m.mouseActive() {
		t.Fatal("an escape inside an OSC title turned the mouse on")
	}
	// A DCS string ends at ST, not at BEL.
	m.write([]byte("\x1bPpayload \x1b[?1006h\x1b\\"))
	if m.mouseActive() {
		t.Fatal("an escape inside a DCS string turned the mouse on")
	}
	// Several modes in one sequence, split in the middle.
	m.write([]byte("\x1b[?1000;10"))
	m.write([]byte("06h"))
	if !m.mouseActive() || m.encoding != "sgr" {
		t.Fatalf("split sequence gave mouse %d and encoding %q", m.mouse, m.encoding)
	}
	// A soft reset leaves the mouse modes alone, as in xterm.js.
	m.write([]byte("\x1b[!p"))
	if !m.mouseActive() {
		t.Fatal("a soft reset turned the mouse off")
	}
	// The paint of herdr-core resets the modes and replays the screen's.
	m.write([]byte("\x1b[?9l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1049h"))
	if m.mouseActive() || m.encoding != "" {
		t.Fatalf("a repaint left mouse %d and encoding %q", m.mouse, m.encoding)
	}
}
