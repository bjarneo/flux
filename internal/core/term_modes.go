package core

import "fmt"

// The states of the escape scanner of termModes.
const (
	tmGround = iota
	tmEsc
	tmEscSkip
	tmCsi
	tmString
	tmStringEsc
)

// The mouse protocols of a terminal program, from its DEC private modes.
// The value is the mode that turned the protocol on.
const (
	tmMouseNone = 0
	tmMouseX10  = 9
	tmMouseVT   = 1000
	tmMouseDrag = 1002
	tmMouseAny  = 1003
)

// termModes follows the mouse protocol and encoding that the program of
// a terminal asked for, by reading the escape sequences of its output.
// herdr-core has no remote scroll or mouse of its own, so fluxd sends
// wheel and click reports only while the program reports the mouse, and
// never types escape bytes into a shell that does not.
type termModes struct {
	state    int
	private  bool
	params   []int
	cur      int
	hasCur   bool
	mouse    int    // tmMouseNone, or the mode that set the protocol
	encoding string // "", "sgr", or "pixels"
}

// write feeds the output bytes of the terminal to the scanner.
func (m *termModes) write(p []byte) {
	for _, b := range p {
		m.byte(b)
	}
}

func (m *termModes) byte(b byte) {
	switch m.state {
	case tmGround:
		if b == 0x1b {
			m.state = tmEsc
		}
	case tmEsc:
		switch b {
		case '[':
			m.state = tmCsi
			m.private = false
			m.params = m.params[:0]
			m.cur, m.hasCur = 0, false
		case ']', 'P', '^', '_', 'X':
			// OSC, DCS, PM, APC, and SOS carry a string that can hold
			// anything, including escape bytes.
			m.state = tmString
		case '(', ')', '*', '+', '#', ' ', '%':
			// A designator or charset sequence with one more byte.
			m.state = tmEscSkip
		case 0x1b:
		default:
			m.state = tmGround
		}
	case tmEscSkip:
		m.state = tmGround
	case tmCsi:
		switch {
		case b >= '0' && b <= '9':
			if m.cur < 1<<20 {
				m.cur = m.cur*10 + int(b-'0')
			}
			m.hasCur = true
		case b == ';':
			m.pushParam()
		case b == '?' && !m.private && !m.hasCur && len(m.params) == 0:
			m.private = true
		case b >= 0x20 && b <= 0x2f:
			// Intermediate bytes, such as the ! of a soft reset.
		case b >= 0x40 && b <= 0x7e:
			if m.private && (b == 'h' || b == 'l') {
				m.pushParam()
				m.apply(b == 'h')
			}
			m.state = tmGround
		case b == 0x1b:
			m.state = tmEsc
		default:
			m.state = tmGround
		}
	case tmString:
		switch b {
		case 0x07:
			m.state = tmGround
		case 0x1b:
			m.state = tmStringEsc
		}
	case tmStringEsc:
		switch b {
		case '\\':
			m.state = tmGround
		case 0x1b:
		default:
			m.state = tmString
		}
	}
}

func (m *termModes) pushParam() {
	if m.hasCur {
		m.params = append(m.params, m.cur)
	} else {
		m.params = append(m.params, 0)
	}
	m.cur, m.hasCur = 0, false
}

// apply sets or resets the modes of one DEC private mode sequence, as
// xterm.js does for the modes that Flux encodes.
func (m *termModes) apply(set bool) {
	for _, p := range m.params {
		switch p {
		case 9, 1000, 1002, 1003:
			if set {
				m.mouse = p
			} else {
				m.mouse = tmMouseNone
			}
		case 1006, 1016:
			if !set {
				m.encoding = ""
			} else if p == 1006 {
				m.encoding = "sgr"
			} else {
				m.encoding = "pixels"
			}
		}
	}
}

// mouseActive reports whether the program reports mouse events.
func (m *termModes) mouseActive() bool { return m.mouse != tmMouseNone }

// wheel returns the bytes of one wheel step at a zero-based cell of the
// viewport, or nil when the program does not report the mouse wheel.
func (m *termModes) wheel(direction string, column, row int) []byte {
	switch m.mouse {
	case tmMouseVT, tmMouseDrag, tmMouseAny:
	default:
		return nil
	}
	if column < 0 || row < 0 {
		return nil
	}
	code := 64
	if direction == "down" {
		code = 65
	} else if direction != "up" {
		return nil
	}
	return m.report(code, 'M', column, row)
}

// pointer returns the bytes of one pointer event at a zero-based cell of
// the viewport, or nil when the protocol of the program does not report
// that event.
func (m *termModes) pointer(action, button string, column, row int) []byte {
	if m.mouse == tmMouseNone || column < 0 || row < 0 {
		return nil
	}
	btn := -1
	switch button {
	case "left":
		btn = 0
	case "middle":
		btn = 1
	case "right":
		btn = 2
	}
	if btn < 0 {
		return nil
	}
	switch action {
	case "down":
		return m.report(btn, 'M', column, row)
	case "up":
		if m.mouse == tmMouseX10 {
			return nil
		}
		return m.report(btn, 'm', column, row)
	case "drag":
		if m.mouse == tmMouseX10 || m.mouse == tmMouseVT {
			return nil
		}
		return m.report(btn+32, 'M', column, row)
	case "move":
		if m.mouse != tmMouseAny {
			return nil
		}
		return m.report(35, 'M', column, row)
	}
	return nil
}

// report encodes one mouse event in the active encoding of the program.
// final is M for a press and m for a release of SGR. The default encoding
// reports a release as button 3, and cannot name a cell past 223.
func (m *termModes) report(code int, final byte, column, row int) []byte {
	x, y := column+1, row+1
	switch m.encoding {
	case "sgr":
		return []byte(fmt.Sprintf("\x1b[<%d;%d;%d%c", code, x, y, final))
	case "pixels":
		// The program asked for pixel coordinates, and fluxd knows the
		// cell size of the phone, not of the terminal grid.
		return nil
	}
	if final == 'm' {
		code = 3
	}
	if code+32 > 255 || x+32 > 255 || y+32 > 255 {
		return nil
	}
	return []byte{0x1b, '[', 'M', byte(code + 32), byte(x + 32), byte(y + 32)}
}
