package core

// The remote desktop on umbriel, a wlroots compositor.
//
// umbriel has no hyprctl, so fluxd lists the monitors with
// `umbriel outputs --json`, turns the displays on with `umbriel msg dpms-on`,
// and captures with wf-recorder through the screencopy protocol. With a
// render node, wf-recorder encodes on the GPU with VA-API.
//
// A device named in FLUX_EXTEND_DEVICES gets a second screen: when it starts
// the remote desktop, fluxd adds the virtual output TABLET-1 with the size
// of that device, the device sees it, and fluxd removes it at the end.
//
//	FLUX_EXTEND_DEVICES="Xiaomi Pad 6 Pro=2880x1800@60:2"
//
// Each entry is NAME=WIDTHxHEIGHT, with an optional @FPS and :SCALE, and
// entries are separated by ";".

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// umbrielExtendOutput is the name of the virtual output of the second screen.
const umbrielExtendOutput = "TABLET-1"

// umbrielRenderNode is the render node that wf-recorder encodes on.
var umbrielRenderNode = "/dev/dri/renderD128"

// onUmbriel reports whether fluxd runs in an umbriel session. Tests
// replace it, so that they do not depend on the session that runs them.
var onUmbriel = detectUmbriel

func detectUmbriel() bool {
	if os.Getenv("UMBRIEL_SOCKET") == "" && os.Getenv("XDG_CURRENT_DESKTOP") != "umbriel" {
		return false
	}
	_, err := exec.LookPath("umbriel")
	return err == nil
}

func umbriel(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "umbriel", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if msg := strings.TrimSpace(string(exit.Stderr)); msg != "" {
				return nil, fmt.Errorf("umbriel %s: %s", args[0], strings.TrimPrefix(msg, "error: "))
			}
		}
		return nil, fmt.Errorf("umbriel %s: %w", args[0], err)
	}
	return out, nil
}

// umbrielOutput is 1 output in `umbriel outputs --json`.
type umbrielOutput struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Powered   *bool  `json:"powered"`
	Focused   bool   `json:"focused"`
	Transform string `json:"transform"`
	Modes     []struct {
		Width   int  `json:"width"`
		Height  int  `json:"height"`
		Current bool `json:"current"`
	} `json:"modes"`
}

// parseUmbrielOutputs returns the outputs that show an image, with their
// size in pixels as the capture has it, and the name of the focused one.
func parseUmbrielOutputs(out []byte) ([]monitor, string, error) {
	var outs []umbrielOutput
	if err := json.Unmarshal(out, &outs); err != nil {
		return nil, "", fmt.Errorf("read the umbriel outputs: %w", err)
	}
	var ms []monitor
	focused := ""
	for _, o := range outs {
		if o.Name == "" || !o.Enabled || (o.Powered != nil && !*o.Powered) {
			continue
		}
		w, h := 0, 0
		for _, m := range o.Modes {
			if m.Current {
				w, h = m.Width, m.Height
			}
		}
		if w <= 0 || h <= 0 {
			continue
		}
		if strings.HasSuffix(o.Transform, "90") || strings.HasSuffix(o.Transform, "270") {
			w, h = h, w
		}
		ms = append(ms, monitor{o.Name, w, h})
		if o.Focused {
			focused = o.Name
		}
	}
	return ms, focused, nil
}

func umbrielMonitors(ctx context.Context) ([]monitor, error) {
	out, err := umbriel(ctx, "outputs", "--json")
	if err != nil {
		return nil, fmt.Errorf("list the monitors: %w", err)
	}
	ms, _, err := parseUmbrielOutputs(out)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, errors.New("no output of umbriel shows an image to capture")
	}
	return ms, nil
}

// umbrielFocused returns the focused output, or "" when umbriel does not
// answer. The second screen wins when it exists.
func umbrielFocused(ctx context.Context) string {
	out, err := umbriel(ctx, "outputs", "--json")
	if err != nil {
		return ""
	}
	ms, focused, err := parseUmbrielOutputs(out)
	if err != nil {
		return ""
	}
	for _, m := range ms {
		if m.Name == umbrielExtendOutput {
			return m.Name
		}
	}
	return focused
}

func umbrielWake(ctx context.Context) error {
	_, err := umbriel(ctx, "msg", "dpms-on")
	return err
}

// umbrielRecorderArgs returns the arguments of wf-recorder for an output and
// a stream size: VA-API on the render node when it exists, else x264 as in
// cpuRecorderArgs. Both write H.264 without B-frames in FLV to stdout.
func umbrielRecorderArgs(name string, w, h int) []string {
	if _, err := os.Stat(umbrielRenderNode); err != nil {
		return cpuRecorderArgs(name, w, h)
	}
	return []string{
		"-o", name, "-c", "h264_vaapi", "-d", umbrielRenderNode, "-m", "flv", "-f", "pipe:1",
		"-F", fmt.Sprintf("scale_vaapi=w=%d:h=%d:format=nv12", w, h),
		// No B-frames and 1 frame in flight keep the delay low. A key frame
		// only every 600 frames, because the stream runs over TCP and loses
		// no frame, and a key frame of a full screen is large.
		"-p", "bf=0", "-p", "async_depth=1", "-p", "g=600", "-p", "qp=24",
	}
}

func umbrielRecorder(path string) recorder {
	return recorder{desktopCPURecorder, path, umbrielMonitors, umbrielRecorderArgs}
}

// extendSpec is the second screen of 1 device.
type extendSpec struct {
	Width, Height, FPS int
	Scale              float64
}

// parseExtendDevices reads FLUX_EXTEND_DEVICES.
func parseExtendDevices(v string) map[string]extendSpec {
	specs := map[string]extendSpec{}
	for _, entry := range strings.Split(v, ";") {
		name, val, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		s := extendSpec{FPS: 60}
		if rest, scale, ok := strings.Cut(val, ":"); ok {
			if f, err := strconv.ParseFloat(scale, 64); err == nil && f >= 1 && f <= 4 {
				s.Scale = f
			}
			val = rest
		}
		if rest, fps, ok := strings.Cut(val, "@"); ok {
			if n, err := strconv.Atoi(fps); err == nil && n >= 10 && n <= 144 {
				s.FPS = n
			}
			val = rest
		}
		ws, hs, ok := strings.Cut(val, "x")
		w, errW := strconv.Atoi(ws)
		h, errH := strconv.Atoi(hs)
		if !ok || errW != nil || errH != nil || w < 320 || h < 240 || w > 7680 || h > 4320 {
			continue
		}
		s.Width, s.Height = w, h
		specs[strings.TrimSpace(name)] = s
	}
	return specs
}

// extendFor returns the second screen of the device with the name.
func extendFor(name string) (extendSpec, bool) {
	s, ok := parseExtendDevices(os.Getenv("FLUX_EXTEND_DEVICES"))[name]
	return s, ok
}

// addUmbrielExtend adds the second screen and waits until umbriel lists it.
// It replaces a second screen that exists, so the size always fits.
func addUmbrielExtend(ctx context.Context, s extendSpec) error {
	scale := s.Scale
	if scale == 0 {
		scale = 1
		if s.Width >= 2400 {
			scale = 2
		} else if s.Width >= 1900 {
			scale = 1.5
		}
	}
	if err := addUmbrielOutput(ctx, umbrielExtendOutput, s.Width, s.Height, s.FPS, scale); err != nil {
		return fmt.Errorf("add the second screen: %w", err)
	}
	return nil
}

func removeUmbrielExtend() {
	removeUmbrielOutput(umbrielExtendOutput)
}

// addUmbrielOutput adds the virtual output name of w × h pixels at fps with
// the scale, and waits until umbriel lists it. An output with that name that
// an earlier session left goes away first.
func addUmbrielOutput(ctx context.Context, name string, w, h, fps int, scale float64) error {
	_, _ = umbriel(ctx, "output-destroy", name)
	mode := fmt.Sprintf("%dx%d@%d", w, h, fps)
	if _, err := umbriel(ctx, "output-create", name, mode); err != nil {
		return err
	}
	_, _ = umbriel(ctx, "config", "set", "output."+name+".scale", strconv.FormatFloat(scale, 'f', -1, 64))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ms, err := umbrielMonitors(ctx); err == nil {
			for _, m := range ms {
				if m.Name == name {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return fmt.Errorf("umbriel did not add the output %s", name)
}

// removeUmbrielOutput removes the virtual output name and its scale.
func removeUmbrielOutput(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = umbriel(ctx, "output-destroy", name)
	_, _ = umbriel(ctx, "config", "unset", "output."+name+".scale")
}
