package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"flux/internal/config"
	"flux/internal/desktop"
)

func requireFFmpeg(t *testing.T) (string, string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	return ffmpeg, ffprobe
}

func waitRunnerState(t *testing.T, d *Daemon, want string, timeout time.Duration) *WebcamRunnerView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		d.mu.Lock()
		v := d.webcamRunnerViewLocked()
		d.mu.Unlock()
		if v != nil && v.State == want {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for runner state %q (last: %+v)", want, v)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestRunnerPingPongFrameOrderAndTiming(t *testing.T) {
	ffmpeg, ffprobe := requireFFmpeg(t)
	dir := t.TempDir()

	// Create 6 distinct frames (16x16 yuv420p) with increasing Y luma values:
	// frame i has Y = 30 + i*35 (30, 65, 100, 135, 170, 205).
	const (
		w, h = 16, 16
		fps  = 10
		n    = 6
	)
	rawIn := filepath.Join(dir, "in.yuv")
	var rawBuf []byte
	for i := range n {
		yVal := byte(30 + i*35)
		yPlane := make([]byte, w*h)
		for j := range yPlane {
			yPlane[j] = yVal
		}
		uvPlane := make([]byte, (w*h)/2)
		for j := range uvPlane {
			uvPlane[j] = 128
		}
		rawBuf = append(rawBuf, yPlane...)
		rawBuf = append(rawBuf, uvPlane...)
	}
	if err := os.WriteFile(rawIn, rawBuf, 0o644); err != nil {
		t.Fatal(err)
	}

	clipPath := filepath.Join(dir, "clip.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Use lossless/near-lossless libx264 or ffv1? libx264 -crf 0 is lossless or near-exact.
	if out, err := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "-s", fmt.Sprintf("%dx%d", w, h), "-r", fmt.Sprint(fps),
		"-i", rawIn,
		"-c:v", "libx264", "-crf", "0", "-pix_fmt", "yuv420p", "-y", clipPath,
	).CombinedOutput(); err != nil {
		t.Fatalf("encode clip: %v: %s", err, out)
	}

	meta, err := validateRunnerClip(ctx, ffprobe, clipPath)
	if err != nil {
		t.Fatalf("validateRunnerClip: %v", err)
	}
	if meta.frames != n || meta.width != w || meta.height != h {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	pingpongPath := filepath.Join(dir, "pingpong.mp4")
	if err := buildPingPongClip(ctx, ffmpeg, clipPath, pingpongPath, meta.fps, meta.frames); err != nil {
		t.Fatalf("buildPingPongClip: %v", err)
	}

	ppMeta, err := validateRunnerClip(ctx, ffprobe, pingpongPath)
	if err != nil {
		t.Fatalf("validate pingpong: %v", err)
	}
	// 6 forward + 4 interior reverse = 10 frames (no duplicate boundary frames).
	if ppMeta.frames != 2*n-2 {
		t.Fatalf("pingpong frames = %d, want %d", ppMeta.frames, 2*n-2)
	}

	// Decode 2 full loop iterations and verify exact ping-pong frame sequence:
	// [0,1,2,3,4,5,4,3,2,1, 0,1,2,3,4,5,4,3,2,1]
	loopRaw := filepath.Join(dir, "loop.gray")
	if out, err := exec.CommandContext(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-stream_loop", "1", "-i", pingpongPath,
		"-f", "rawvideo", "-pix_fmt", "gray", "-y", loopRaw,
	).CombinedOutput(); err != nil {
		t.Fatalf("decode loop: %v: %s", err, out)
	}
	data, err := os.ReadFile(loopRaw)
	if err != nil {
		t.Fatal(err)
	}
	frameSize := w * h
	gotFrames := len(data) / frameSize
	if gotFrames != 20 {
		t.Fatalf("looped frames = %d, want 20", gotFrames)
	}
	wantIdx := []int{0, 1, 2, 3, 4, 5, 4, 3, 2, 1, 0, 1, 2, 3, 4, 5, 4, 3, 2, 1}
	for f := range gotFrames {
		// Average center pixel luma and find nearest frame index.
		y := int(data[f*frameSize])
		idx := (y - 30 + 17) / 35
		if idx != wantIdx[f] {
			t.Fatalf("frame %d luma=%d -> idx=%d, want %d", f, y, idx, wantIdx[f])
		}
	}
}

func TestRunnerClipValidation(t *testing.T) {
	_, ffprobe := requireFFmpeg(t)
	ctx := context.Background()
	dir := t.TempDir()

	if _, err := validateRunnerClip(ctx, ffprobe, filepath.Join(dir, "missing.mp4")); err == nil {
		t.Fatal("expected error for missing file")
	}
	empty := filepath.Join(dir, "empty.mp4")
	_ = os.WriteFile(empty, nil, 0o644)
	if _, err := validateRunnerClip(ctx, ffprobe, empty); err == nil {
		t.Fatal("expected error for empty file")
	}
	corrupt := filepath.Join(dir, "corrupt.mp4")
	_ = os.WriteFile(corrupt, []byte("not a video"), 0o644)
	if _, err := validateRunnerClip(ctx, ffprobe, corrupt); err == nil {
		t.Fatal("expected error for corrupt file")
	}
}

func TestRunnerRecordingDurationLimitAndCleanup(t *testing.T) {
	requireFFmpeg(t)

	oldMax := runnerMaxDuration
	oldInput := runnerInputArgs
	oldList := runnerCameraLister
	oldCheck := runnerCameraChecker
	t.Cleanup(func() {
		runnerMaxDuration = oldMax
		runnerInputArgs = oldInput
		runnerCameraLister = oldList
		runnerCameraChecker = oldCheck
	})

	runnerMaxDuration = 2 * time.Second
	runnerInputArgs = func(string) []string {
		return []string{"-f", "lavfi", "-i", "testsrc2=size=160x120:rate=15"}
	}
	runnerCameraLister = func() ([]desktop.CameraDevice, error) {
		return []desktop.CameraDevice{{Device: "/dev/video0", Name: "Test Cam"}}, nil
	}
	runnerCameraChecker = func(dev string) bool { return dev == "/dev/video0" }

	d, _ := sessionDaemon(t, &config.Config{})
	if err := d.SelectRunnerCamera("/dev/video0"); err != nil {
		t.Fatal(err)
	}
	if err := d.StartRunnerRecord("/dev/video0"); err != nil {
		t.Fatal(err)
	}
	v := waitRunnerState(t, d, RunnerStatePreview, 10*time.Second)
	if v.ClipPath == "" || v.Duration > 2.75 || v.Width != 160 || v.Height != 120 {
		t.Fatalf("unexpected preview state: %+v", v)
	}
	clipPath := v.ClipPath
	previewPath := v.PreviewPath
	if _, err := os.Stat(clipPath); err != nil {
		t.Fatalf("clip missing: %v", err)
	}

	if err := d.DiscardRunnerClip(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(clipPath); !os.IsNotExist(err) {
		t.Fatalf("clip not removed on discard: %v", err)
	}
	if previewPath != "" {
		if _, err := os.Stat(previewPath); !os.IsNotExist(err) {
			t.Fatalf("preview not removed on discard: %v", err)
		}
	}

	d.mu.Lock()
	tempDir := d.runner.tempDir
	d.mu.Unlock()
	d.cleanupRunner()
	if tempDir != "" {
		if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
			t.Fatalf("tempDir not removed on cleanupRunner: %v", err)
		}
	}
}

func TestRunnerRecordingCancellation(t *testing.T) {
	requireFFmpeg(t)

	oldMax := runnerMaxDuration
	oldInput := runnerInputArgs
	oldCheck := runnerCameraChecker
	t.Cleanup(func() {
		runnerMaxDuration = oldMax
		runnerInputArgs = oldInput
		runnerCameraChecker = oldCheck
	})

	runnerMaxDuration = 15 * time.Second
	runnerInputArgs = func(string) []string {
		return []string{"-re", "-f", "lavfi", "-i", "testsrc2=size=160x120:rate=15"}
	}
	runnerCameraChecker = func(string) bool { return true }

	d, _ := sessionDaemon(t, &config.Config{})
	if err := d.StartRunnerRecord("/dev/video0"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := d.CancelRunnerRecord(); err != nil {
		t.Fatal(err)
	}
	v := waitRunnerState(t, d, RunnerStateIdle, 3*time.Second)
	if v.ClipPath != "" {
		t.Fatalf("expected empty clipPath after cancel, got %q", v.ClipPath)
	}

	// Early graceful stop keeps a valid preview clip.
	if err := d.StartRunnerRecord("/dev/video0"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if err := d.StopRunnerRecord(); err != nil {
		t.Fatal(err)
	}
	v = waitRunnerState(t, d, RunnerStatePreview, 5*time.Second)
	if v.ClipPath == "" || v.Width <= 0 || v.Height <= 0 || v.Duration <= 0 {
		t.Fatalf("expected valid preview clip after early stop, got %+v", v)
	}
}

func TestRunnerStartStopCrashAndConflicts(t *testing.T) {
	dir := t.TempDir()
	// Install a fake ffmpeg on PATH that handles pingpong creation & playback loop.
	fakeBin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	crashMarker := filepath.Join(dir, "crash")
	fakeFFmpeg := filepath.Join(fakeBin, "ffmpeg")
	script := fmt.Sprintf(`#!/bin/sh
if [ -f %q ]; then
  echo "simulated v4l2 failure" >&2
  exit 1
fi
# If creating pingpong file (last arg ends with .mp4), touch it and exit 0.
for last; do :; done
case "$last" in
  *.mp4)
    printf 'MP4' > "$last"
    exit 0
    ;;
esac
# Otherwise act as long-running player or phone webcam receiver.
trap 'exit 0' TERM INT
while true; do sleep 0.05; done
`, crashMarker)
	if err := os.WriteFile(fakeFFmpeg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	d, dev := sessionDaemon(t, &config.Config{})
	// Pretend Flux Camera loopback is already open.
	d.loopback = &desktop.Loopback{Nr: 9, Path: "/dev/video9", Label: webcamLabel}

	// Prepare a clip in session tempDir.
	tempDir := t.TempDir()
	clipPath := filepath.Join(tempDir, "clip.mp4")
	if err := os.WriteFile(clipPath, []byte("MP4"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.mu.Lock()
	r := d.runnerLocked()
	r.tempDir = tempDir
	r.clipPath = clipPath
	r.width, r.height, r.fps, r.frames, r.duration = 640, 480, 30, 30, 1.0
	r.state = RunnerStatePreview
	d.mu.Unlock()

	// 1. Start and Stop lifecycle.
	if err := d.StartRunner(false); err != nil {
		t.Fatal(err)
	}
	v := waitRunnerState(t, d, RunnerStateRunning, 3*time.Second)
	if v.VirtualDevice != "/dev/video9" {
		t.Fatalf("virtualDevice = %q, want /dev/video9", v.VirtualDevice)
	}
	if err := d.StopRunner(); err != nil {
		t.Fatal(err)
	}
	waitRunnerState(t, d, RunnerStatePreview, 3*time.Second)

	// 2. Restarting phone webcam after stopping runner works.
	link := newFakeStreamLink()
	close(link.release)
	s := d.claimWebcam(dev, link, webcamStart{State: "start", Port: 12071, Width: 640, Height: 480, FPS: 30})
	if s == nil {
		t.Fatal("claimWebcam returned nil after runner stopped")
	}
	done := make(chan struct{})
	go func() {
		d.runWebcam(s, webcamStart{State: "start", Port: 12071, Width: 640, Height: 480, FPS: 30})
		close(done)
	}()
	link.waitDial(t)

	// 3. Conflict: StartRunner(false) refuses while phone webcam is active.
	if err := d.StartRunner(false); err == nil || !strings.Contains(err.Error(), "Stop it first") {
		t.Fatalf("expected already_active conflict error, got %v", err)
	}

	// 4. Explicit switch: StartRunner(true) stops phone webcam and starts runner.
	if err := d.StartRunner(true); err != nil {
		t.Fatalf("StartRunner(true): %v", err)
	}
	<-done
	waitRunnerState(t, d, RunnerStateRunning, 3*time.Second)

	// 5. Phone webcam claiming Flux Camera stops runner playback safely.
	link2 := newFakeStreamLink()
	close(link2.release)
	s2 := d.claimWebcam(dev, link2, webcamStart{State: "start", Port: 12071, Width: 640, Height: 480, FPS: 30})
	if s2 == nil {
		t.Fatal("claimWebcam returned nil")
	}
	done2 := make(chan struct{})
	go func() {
		d.runWebcam(s2, webcamStart{State: "start", Port: 12071, Width: 640, Height: 480, FPS: 30})
		close(done2)
	}()
	link2.waitDial(t)
	waitRunnerState(t, d, RunnerStatePreview, 3*time.Second)
	s2.cancel()
	<-done2

	// 6. Playback process failure transitions to error.
	if err := os.WriteFile(crashMarker, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.StartRunner(true); err != nil {
		t.Fatal(err)
	}
	errView := waitRunnerState(t, d, RunnerStateError, 3*time.Second)
	if !strings.Contains(errView.Error, "simulated v4l2 failure") {
		t.Fatalf("unexpected error: %q", errView.Error)
	}
}

func TestRunnerWebcamDisconnectAndUnavailableVirtualCam(t *testing.T) {
	oldCheck := runnerCameraChecker
	t.Cleanup(func() { runnerCameraChecker = oldCheck })

	// Unavailable physical camera.
	runnerCameraChecker = func(string) bool { return false }
	d, _ := sessionDaemon(t, &config.Config{})
	if err := d.StartRunnerRecord("/dev/video99"); err == nil {
		t.Fatal("expected error for unavailable physical webcam")
	}

	// Physical webcam disconnects during recording.
	runnerCameraChecker = func(string) bool { return true }
	fakeBin := t.TempDir()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		p := filepath.Join(fakeBin, name)
		script := "#!/bin/sh\necho 'Device disconnected' >&2\nexit 1\n"
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := d.StartRunnerRecord("/dev/video0"); err != nil {
		t.Fatal(err)
	}
	v := waitRunnerState(t, d, RunnerStateError, 3*time.Second)
	if !strings.Contains(v.Error, "Device disconnected") {
		t.Fatalf("expected disconnect error, got %q", v.Error)
	}

	// Virtual camera unavailable (no v4l2loopback).
	tempDir := t.TempDir()
	clipPath := filepath.Join(tempDir, "clip.mp4")
	ppPath := filepath.Join(tempDir, "pingpong.mp4")
	_ = os.WriteFile(clipPath, []byte("MP4"), 0o644)
	_ = os.WriteFile(ppPath, []byte("MP4"), 0o644)
	d.mu.Lock()
	r := d.runnerLocked()
	r.tempDir = tempDir
	r.clipPath = clipPath
	r.pingpongPath = ppPath
	r.state = RunnerStatePreview
	d.mu.Unlock()

	if err := d.StartRunner(false); err != nil {
		t.Fatal(err)
	}
	v = waitRunnerState(t, d, RunnerStateError, 3*time.Second)
	if v.Error == "" {
		t.Fatal("expected virtual camera error")
	}
	_ = slices.Contains([]string{RunnerStateError}, v.State)
}
