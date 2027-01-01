package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"flux/internal/desktop"
	"flux/internal/proto"
)

// Webcam Video Runner records up to 15 seconds from a physical Linux webcam,
// builds a seamless ping-pong (forward + reverse) loop clip, and feeds it
// continuously to the shared "Flux Camera" v4l2loopback device using a single
// long-lived ffmpeg process.

const (
	RunnerStateIdle      = "idle"
	RunnerStateRecording = "recording"
	RunnerStatePreview   = "preview"
	RunnerStateStarting  = "starting"
	RunnerStateRunning   = "running"
	RunnerStateError     = "error"
)

// runnerMaxDuration is the maximum recording length. Tests may shorten it.
var runnerMaxDuration = 15 * time.Second

// runnerInputArgs returns the ffmpeg input arguments for a physical camera.
// Tests override this to use synthetic lavfi video instead of /dev/videoN.
var runnerInputArgs = func(device string) []string {
	return []string{"-f", "v4l2", "-i", device}
}

// runnerCameraLister lists physical cameras. Tests may override it.
var runnerCameraLister = func() ([]desktop.CameraDevice, error) {
	return desktop.ListCameras(webcamLabel)
}

// runnerCameraChecker checks whether a physical camera is accessible.
var runnerCameraChecker = func(device string) bool {
	return desktop.CameraAvailable(device, webcamLabel)
}

// WebcamRunnerView is the Webcam Video Runner state exposed in IPC state.
type WebcamRunnerView struct {
	Supported      bool                   `json:"supported"`
	State          string                 `json:"state"`
	Cameras        []desktop.CameraDevice `json:"cameras"`
	SelectedCamera string                 `json:"selectedCamera,omitempty"`
	StartedAt      int64                  `json:"startedAt,omitempty"`
	MaxDuration    int                    `json:"maxDuration"`
	ClipPath       string                 `json:"clipPath,omitempty"`
	PreviewPath    string                 `json:"previewPath,omitempty"`
	Width          int                    `json:"width,omitempty"`
	Height         int                    `json:"height,omitempty"`
	FPS            int                    `json:"fps,omitempty"`
	Duration       float64                `json:"duration,omitempty"`
	VirtualDevice  string                 `json:"virtualDevice,omitempty"`
	VirtualLabel   string                 `json:"virtualLabel,omitempty"`
	Error          string                 `json:"error,omitempty"`
}

type runnerState struct {
	state             string
	cameras           []desktop.CameraDevice
	camerasLoaded     bool
	camerasRefreshing bool
	selectedCamera    string

	tempDir      string
	clipPath     string
	pingpongPath string
	previewPath  string

	width     int
	height    int
	fps       int
	frames    int
	duration  float64
	startedAt int64

	virtualDevice string
	virtualLabel  string
	errMsg        string

	recGen    uint64
	recCancel context.CancelFunc
	recStop   func()

	playGen    uint64
	playCancel context.CancelFunc
}

func (d *Daemon) runnerLocked() *runnerState {
	if d.runner == nil {
		d.runner = &runnerState{state: RunnerStateIdle}
	}
	return d.runner
}

func (d *Daemon) webcamRunnerViewLocked() *WebcamRunnerView {
	if d.opts.Headless {
		return &WebcamRunnerView{
			Supported:   false,
			State:       RunnerStateIdle,
			Cameras:     []desktop.CameraDevice{},
			MaxDuration: int(runnerMaxDuration.Seconds()),
		}
	}
	r := d.runnerLocked()
	if !r.camerasLoaded && !r.camerasRefreshing {
		r.camerasRefreshing = true
		go d.refreshRunnerCamerasAsync()
	}
	cams := make([]desktop.CameraDevice, len(r.cameras))
	copy(cams, r.cameras)
	return &WebcamRunnerView{
		Supported:      true,
		State:          r.state,
		Cameras:        cams,
		SelectedCamera: r.selectedCamera,
		StartedAt:      r.startedAt,
		MaxDuration:    int(runnerMaxDuration.Seconds()),
		ClipPath:       r.clipPath,
		PreviewPath:    r.previewPath,
		Width:          r.width,
		Height:         r.height,
		FPS:            r.fps,
		Duration:       r.duration,
		VirtualDevice:  r.virtualDevice,
		VirtualLabel:   r.virtualLabel,
		Error:          r.errMsg,
	}
}

func (d *Daemon) refreshRunnerCamerasAsync() {
	cams, _ := runnerCameraLister()
	d.mu.Lock()
	r := d.runnerLocked()
	r.camerasRefreshing = false
	r.camerasLoaded = true
	r.cameras = cams
	r.selectedCamera = pickRunnerCamera(cams, r.selectedCamera)
	d.mu.Unlock()
	d.markDirty()
}

func pickRunnerCamera(cams []desktop.CameraDevice, current string) string {
	for _, c := range cams {
		if c.Device == current {
			return current
		}
	}
	if len(cams) > 0 {
		return cams[0].Device
	}
	return ""
}

// RefreshRunnerCameras scans for physical V4L2 cameras and updates state.
func (d *Daemon) RefreshRunnerCameras() ([]desktop.CameraDevice, error) {
	if d.opts.Headless {
		return nil, apiErr("not_supported", "Webcam Video Runner is off in headless mode")
	}
	cams, err := runnerCameraLister()
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	r := d.runnerLocked()
	r.cameras = cams
	r.camerasLoaded = true
	r.camerasRefreshing = false
	r.selectedCamera = pickRunnerCamera(cams, r.selectedCamera)
	out := make([]desktop.CameraDevice, len(cams))
	copy(out, cams)
	d.mu.Unlock()
	d.markDirty()
	return out, nil
}

// SelectRunnerCamera chooses the physical webcam for the next recording.
func (d *Daemon) SelectRunnerCamera(device string) error {
	if d.opts.Headless {
		return apiErr("not_supported", "Webcam Video Runner is off in headless mode")
	}
	if device == "" {
		return apiErr("bad_params", "Give a camera device path")
	}
	d.mu.Lock()
	r := d.runnerLocked()
	if r.state == RunnerStateRecording || r.state == RunnerStateStarting || r.state == RunnerStateRunning {
		d.mu.Unlock()
		return apiErr("already_active", "Stop the active recording or runner before changing the camera")
	}
	r.selectedCamera = device
	d.mu.Unlock()
	d.markDirty()
	return nil
}

func runnerTempRoot() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base != "" {
		base = filepath.Join(base, "flux")
		if err := os.MkdirAll(base, 0o700); err != nil {
			base = ""
		}
	}
	if base == "" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "flux-runner-")
	if err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

func (r *runnerState) clearFilesLocked() {
	for _, p := range []string{r.clipPath, r.pingpongPath, r.previewPath} {
		if p != "" {
			_ = os.Remove(p)
		}
	}
	r.clipPath = ""
	r.pingpongPath = ""
	r.previewPath = ""
	r.width = 0
	r.height = 0
	r.fps = 0
	r.frames = 0
	r.duration = 0
}

// cleanupRunner stops any active runner processes and removes session temp files.
func (d *Daemon) cleanupRunner() {
	d.mu.Lock()
	r := d.runner
	if r == nil {
		d.mu.Unlock()
		return
	}
	if r.recCancel != nil {
		r.recCancel()
		r.recCancel = nil
	}
	r.recStop = nil
	if r.playCancel != nil {
		r.playCancel()
		r.playCancel = nil
	}
	r.clearFilesLocked()
	dir := r.tempDir
	r.tempDir = ""
	r.state = RunnerStateIdle
	d.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

// StartRunnerRecord records up to runnerMaxDuration from the selected webcam.
func (d *Daemon) StartRunnerRecord(device string) error {
	if d.opts.Headless {
		return apiErr("not_supported", "Webcam Video Runner is off in headless mode")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return apiErr("not_supported", "ffmpeg is not installed on the computer. Install it with: sudo pacman -S ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return apiErr("not_supported", "ffprobe is not installed on the computer. Install ffmpeg")
	}

	d.mu.Lock()
	r := d.runnerLocked()
	switch r.state {
	case RunnerStateRecording:
		d.mu.Unlock()
		return apiErr("already_active", "A recording is already in progress")
	case RunnerStateStarting, RunnerStateRunning:
		d.mu.Unlock()
		return apiErr("already_active", "Stop Webcam Video Runner before recording a new clip")
	}
	if device == "" {
		device = r.selectedCamera
	}
	if device == "" {
		d.mu.Unlock()
		return apiErr("no_device", "No physical webcam is selected")
	}
	d.mu.Unlock()

	if !runnerCameraChecker(device) {
		return apiErr("unavailable", "The selected webcam %s is not available", device)
	}

	d.mu.Lock()
	r = d.runnerLocked()
	if r.state == RunnerStateRecording || r.state == RunnerStateStarting || r.state == RunnerStateRunning {
		d.mu.Unlock()
		return apiErr("already_active", "Stop the active session before recording")
	}
	if r.tempDir == "" {
		dir, err := runnerTempRoot()
		if err != nil {
			d.mu.Unlock()
			return fmt.Errorf("create session temp folder: %w", err)
		}
		r.tempDir = dir
	}
	r.clearFilesLocked()
	r.selectedCamera = device
	r.errMsg = ""
	r.state = RunnerStateRecording
	r.startedAt = time.Now().UnixMilli()
	r.recGen++
	gen := r.recGen

	recCtx, recCancel := context.WithCancel(d.ctx)
	stopCh := make(chan struct{})
	var stopOnce sync.Once
	r.recCancel = recCancel
	r.recStop = func() {
		stopOnce.Do(func() { close(stopCh) })
	}
	clipPath := filepath.Join(r.tempDir, fmt.Sprintf("clip-%d.mp4", gen))
	previewPath := filepath.Join(r.tempDir, fmt.Sprintf("preview-%d.png", gen))
	d.mu.Unlock()

	d.markDirty()
	go d.runRunnerRecord(recCtx, recCancel, stopCh, gen, ffmpeg, ffprobe, device, clipPath, previewPath)
	return nil
}

func (d *Daemon) runRunnerRecord(
	ctx context.Context,
	cancel context.CancelFunc,
	stopCh <-chan struct{},
	gen uint64,
	ffmpeg, ffprobe, device, clipPath, previewPath string,
) {
	defer cancel()

	// Hard deadline slightly above runnerMaxDuration in case a V4L2 driver stalls.
	var timedOut atomic.Bool
	watchdog := time.AfterFunc(runnerMaxDuration+3*time.Second, func() {
		timedOut.Store(true)
		cancel()
	})
	defer watchdog.Stop()

	args := []string{"-hide_banner", "-loglevel", "error"}
	args = append(args, runnerInputArgs(device)...)
	args = append(args,
		"-t", fmt.Sprintf("%.3f", runnerMaxDuration.Seconds()),
		"-vf", "fps=30,format=yuv420p,scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "18",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		"-an", "-y", clipPath,
	)

	cmd := childCommand(ctx, ffmpeg, args...)
	stdin, stdinErr := cmd.StdinPipe()
	var stderr lockedBuffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		d.finishRunnerRecordError(gen, clipPath, fmt.Errorf("start ffmpeg recording: %w", err))
		return
	}

	stopDone := make(chan struct{})
	var closeStopDone sync.Once
	endStop := func() { closeStopDone.Do(func() { close(stopDone) }) }
	defer endStop()
	go func() {
		select {
		case <-stopCh:
			if stdinErr == nil && stdin != nil {
				_, _ = io.WriteString(stdin, "q\n")
				_ = stdin.Close()
			} else {
				cancel()
			}
			t := time.AfterFunc(3*time.Second, cancel)
			defer t.Stop()
			select {
			case <-stopDone:
			case <-ctx.Done():
			}
		case <-stopDone:
		case <-ctx.Done():
		}
	}()

	waitErr := cmd.Wait()
	watchdog.Stop()
	endStop()
	if timedOut.Load() {
		d.finishRunnerRecordError(gen, clipPath, errors.New("recording timed out because the webcam stopped sending frames"))
		return
	}
	if ctx.Err() != nil {
		// Canceled by user or daemon shutdown.
		_ = os.Remove(clipPath)
		d.mu.Lock()
		if r := d.runner; r != nil && r.recGen == gen && r.state == RunnerStateRecording {
			r.recCancel = nil
			r.recStop = nil
			r.startedAt = 0
			r.state = RunnerStateIdle
		}
		d.mu.Unlock()
		d.markDirty()
		return
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		d.finishRunnerRecordError(gen, clipPath, fmt.Errorf("recording failed (webcam disconnected or busy): %s", lastLine(msg)))
		return
	}

	valCtx, valCancel := context.WithTimeout(ctx, 15*time.Second)
	defer valCancel()
	meta, err := validateRunnerClip(valCtx, ffprobe, clipPath)
	if err != nil {
		d.finishRunnerRecordError(gen, clipPath, err)
		return
	}

	// Best-effort poster frame for environments without QtMultimedia.
	thumbCmd := childCommand(valCtx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i", clipPath, "-frames:v", "1", "-y", previewPath)
	if thumbErr := thumbCmd.Run(); thumbErr != nil {
		_ = os.Remove(previewPath)
		previewPath = ""
	}

	d.mu.Lock()
	if r := d.runner; r != nil && r.recGen == gen && r.state == RunnerStateRecording {
		r.recCancel = nil
		r.recStop = nil
		r.startedAt = 0
		r.clipPath = clipPath
		r.previewPath = previewPath
		r.width = meta.width
		r.height = meta.height
		r.fps = meta.fps
		r.frames = meta.frames
		r.duration = meta.duration
		r.errMsg = ""
		r.state = RunnerStatePreview
	} else {
		_ = os.Remove(clipPath)
		if previewPath != "" {
			_ = os.Remove(previewPath)
		}
	}
	d.mu.Unlock()
	d.markDirty()
}

func (d *Daemon) finishRunnerRecordError(gen uint64, clipPath string, err error) {
	_ = os.Remove(clipPath)
	d.logf("webcam runner: %v", err)
	d.mu.Lock()
	if r := d.runner; r != nil && r.recGen == gen {
		r.recCancel = nil
		r.recStop = nil
		r.startedAt = 0
		r.state = RunnerStateError
		r.errMsg = err.Error()
	}
	d.mu.Unlock()
	d.markDirty()
}

// StopRunnerRecord stops an in-progress recording early and keeps the clip.
func (d *Daemon) StopRunnerRecord() error {
	d.mu.Lock()
	r := d.runner
	if r == nil || r.state != RunnerStateRecording || r.recStop == nil {
		d.mu.Unlock()
		return apiErr("not_active", "No recording is active")
	}
	stop := r.recStop
	d.mu.Unlock()
	stop()
	return nil
}

// CancelRunnerRecord aborts an in-progress recording and discards the file.
func (d *Daemon) CancelRunnerRecord() error {
	d.mu.Lock()
	r := d.runner
	if r == nil || r.state != RunnerStateRecording {
		d.mu.Unlock()
		return apiErr("not_active", "No recording is active")
	}
	cancel := r.recCancel
	r.recCancel = nil
	r.recStop = nil
	r.startedAt = 0
	r.state = RunnerStateIdle
	r.clearFilesLocked()
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.markDirty()
	return nil
}

// DiscardRunnerClip discards the recorded clip and returns to Idle.
func (d *Daemon) DiscardRunnerClip() error {
	d.mu.Lock()
	r := d.runnerLocked()
	if r.state == RunnerStateRecording || r.state == RunnerStateStarting || r.state == RunnerStateRunning {
		d.mu.Unlock()
		return apiErr("already_active", "Stop the active session before discarding the clip")
	}
	r.clearFilesLocked()
	r.errMsg = ""
	r.state = RunnerStateIdle
	d.mu.Unlock()
	d.markDirty()
	return nil
}

type clipMeta struct {
	width    int
	height   int
	fps      int
	frames   int
	duration float64
}

func validateRunnerClip(ctx context.Context, ffprobe, clipPath string) (clipMeta, error) {
	info, err := os.Stat(clipPath)
	if err != nil || info.Size() == 0 {
		return clipMeta{}, errors.New("recorded video file is empty or missing")
	}
	cmd := childCommand(ctx, ffprobe,
		"-v", "error",
		"-select_streams", "v:0",
		"-count_frames",
		"-show_entries", "stream=width,height,r_frame_rate,avg_frame_rate,nb_read_frames,duration",
		"-show_entries", "format=duration",
		"-of", "json",
		clipPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return clipMeta{}, fmt.Errorf("validate recorded video: %w", err)
	}
	var parsed struct {
		Streams []struct {
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			RFrameRate   string `json:"r_frame_rate"`
			AvgFrameRate string `json:"avg_frame_rate"`
			NbReadFrames string `json:"nb_read_frames"`
			Duration     string `json:"duration"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil || len(parsed.Streams) == 0 {
		return clipMeta{}, errors.New("recorded file has no valid video stream")
	}
	st := parsed.Streams[0]
	if st.Width <= 0 || st.Height <= 0 {
		return clipMeta{}, errors.New("recorded video has invalid dimensions")
	}
	frames, _ := strconv.Atoi(st.NbReadFrames)
	if frames <= 0 {
		return clipMeta{}, errors.New("recorded video contains no frames")
	}
	dur, _ := strconv.ParseFloat(st.Duration, 64)
	if dur <= 0 {
		dur, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
	}
	if dur > runnerMaxDuration.Seconds()+0.75 {
		return clipMeta{}, fmt.Errorf("recorded video exceeds %d second limit (%.1fs)", int(runnerMaxDuration.Seconds()), dur)
	}
	fps := parseFFmpegFPS(st.AvgFrameRate)
	if fps <= 0 {
		fps = parseFFmpegFPS(st.RFrameRate)
	}
	if fps <= 0 {
		fps = 30
	}
	return clipMeta{
		width:    st.Width,
		height:   st.Height,
		fps:      fps,
		frames:   frames,
		duration: dur,
	}, nil
}

func parseFFmpegFPS(rate string) int {
	parts := strings.SplitN(rate, "/", 2)
	if len(parts) != 2 {
		v, _ := strconv.ParseFloat(rate, 64)
		return int(v + 0.5)
	}
	num, err1 := strconv.ParseFloat(parts[0], 64)
	den, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || den <= 0 {
		return 0
	}
	fps := int(num/den + 0.5)
	if fps < 1 {
		return 0
	}
	if fps > 60 {
		return 60
	}
	return fps
}

// buildPingPongClip creates a seamless forward+reverse loop video without
// duplicate boundary frames: [0..N-1] followed by [N-2..1].
func buildPingPongClip(ctx context.Context, ffmpeg, clipPath, pingpongPath string, fps, frames int) error {
	if fps <= 0 {
		fps = 30
	}
	tmpPath := pingpongPath + ".tmp.mp4"
	_ = os.Remove(tmpPath)

	var args []string
	if frames <= 2 {
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-i", clipPath,
			"-vf", fmt.Sprintf("fps=%d,format=yuv420p", fps),
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "18",
			"-pix_fmt", "yuv420p", "-an", "-y", tmpPath,
		}
	} else {
		filter := fmt.Sprintf(
			"[0:v]split=2[fwd][rev_in];[rev_in]trim=start_frame=1:end_frame=%d,setpts=PTS-STARTPTS,reverse[rev];[fwd][rev]concat=n=2:v=1:a=0,fps=%d,format=yuv420p[out]",
			frames-1, fps,
		)
		args = []string{
			"-hide_banner", "-loglevel", "error",
			"-i", clipPath,
			"-filter_complex", filter,
			"-map", "[out]",
			"-c:v", "libx264", "-preset", "ultrafast", "-crf", "18",
			"-pix_fmt", "yuv420p", "-an", "-y", tmpPath,
		}
	}

	cmd := childCommand(ctx, ffmpeg, args...)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("prepare ping-pong video: %s", lastLine(msg))
	}
	if err := os.Rename(tmpPath, pingpongPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("finalize ping-pong video: %w", err)
	}
	return nil
}

// StartRunner starts continuous ping-pong playback of the recorded clip on
// the Flux Camera virtual device. If replace is true, an active phone webcam
// stream is stopped first.
func (d *Daemon) StartRunner(replace bool) error {
	if d.opts.Headless {
		return apiErr("not_supported", "Webcam Video Runner is off in headless mode")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return apiErr("not_supported", "ffmpeg is not installed on the computer. Install it with: sudo pacman -S ffmpeg")
	}

	var stoppedPhone *webcamSession
	d.mu.Lock()
	r := d.runnerLocked()
	if r.state == RunnerStateRecording {
		d.mu.Unlock()
		return apiErr("already_active", "Stop recording before starting playback")
	}
	if r.state == RunnerStateStarting || r.state == RunnerStateRunning {
		d.mu.Unlock()
		return apiErr("already_active", "Webcam Video Runner is already running")
	}
	if r.clipPath == "" {
		d.mu.Unlock()
		return apiErr("not_ready", "Record a video clip first")
	}
	if _, statErr := os.Stat(r.clipPath); statErr != nil {
		r.clearFilesLocked()
		r.state = RunnerStateIdle
		d.mu.Unlock()
		d.markDirty()
		return apiErr("not_ready", "Recorded clip is no longer available. Record again")
	}
	if d.webcam != nil {
		if !replace {
			name := d.webcam.dev.Name
			d.mu.Unlock()
			return apiErr("already_active", "%s already streams the webcam. Stop it first", name)
		}
		stoppedPhone = d.webcam
		d.webcam = nil
		d.webcamConfig, d.webcamCaps = nil, nil
	}

	done, prev := d.sessions.webcamTurn.take()
	playCtx, playCancel := context.WithCancel(d.ctx)
	r.playGen++
	gen := r.playGen
	r.playCancel = playCancel
	r.state = RunnerStateStarting
	r.errMsg = ""
	clipPath := r.clipPath
	pingpongPath := filepath.Join(r.tempDir, fmt.Sprintf("pingpong-%d.mp4", r.recGen))
	r.pingpongPath = pingpongPath
	fps := r.fps
	frames := r.frames
	d.mu.Unlock()

	if stoppedPhone != nil {
		_ = stoppedPhone.link.Send(proto.New(proto.TypeFluxWebcam, map[string]any{"state": "stop"}))
		stoppedPhone.cancel()
	}

	d.markDirty()
	go d.runRunnerPlayback(playCtx, playCancel, gen, done, prev, ffmpeg, clipPath, pingpongPath, fps, frames)
	return nil
}

func (d *Daemon) runRunnerPlayback(
	ctx context.Context,
	cancel context.CancelFunc,
	gen uint64,
	done, prev chan struct{},
	ffmpeg, clipPath, pingpongPath string,
	fps, frames int,
) {
	defer endTurn(done, prev)
	defer cancel()

	fail := func(err error) {
		if ctx.Err() != nil {
			return
		}
		d.logf("webcam runner: %v", err)
		d.mu.Lock()
		if r := d.runner; r != nil && r.playGen == gen {
			r.playCancel = nil
			r.virtualDevice = ""
			r.virtualLabel = ""
			r.state = RunnerStateError
			r.errMsg = err.Error()
		}
		d.mu.Unlock()
		d.markDirty()
	}

	// Wait for any previous virtual camera writer (phone webcam or prior runner) to exit.
	if !waitTurn(ctx, prev) {
		return
	}

	if _, err := os.Stat(pingpongPath); err != nil {
		if err := buildPingPongClip(ctx, ffmpeg, clipPath, pingpongPath, fps, frames); err != nil {
			fail(err)
			return
		}
	}

	loop, err := d.loopbackDevice()
	if err != nil {
		fail(err)
		return
	}

	d.mu.Lock()
	current := d.runner != nil && d.runner.playGen == gen && d.webcam == nil
	d.mu.Unlock()
	if !current || ctx.Err() != nil {
		return
	}

	cmd := childCommand(ctx, ffmpeg,
		"-hide_banner", "-loglevel", "error",
		"-re", "-stream_loop", "-1",
		"-i", pingpongPath,
		"-vf", "format=yuv420p",
		"-f", "v4l2", loop.Path,
	)
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		fail(fmt.Errorf("start playback ffmpeg: %w", err))
		return
	}

	go func() {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			return
		}
		live := false
		d.mu.Lock()
		if r := d.runner; r != nil && r.playGen == gen && (r.state == RunnerStateStarting || r.state == RunnerStateRunning) {
			r.state = RunnerStateRunning
			r.virtualDevice = loop.Path
			r.virtualLabel = loop.Label
			live = true
		}
		d.mu.Unlock()
		if live {
			d.toast("Webcam Video Runner is live as %s (prerecorded)", loop.Label)
			d.markDirty()
		}
	}()

	err = cmd.Wait()
	if err != nil && ctx.Err() == nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		fail(fmt.Errorf("playback stopped unexpectedly: %s", lastLine(msg)))
		return
	}

	d.mu.Lock()
	if r := d.runner; r != nil && r.playGen == gen && (r.state == RunnerStateStarting || r.state == RunnerStateRunning) {
		r.playCancel = nil
		r.virtualDevice = ""
		r.virtualLabel = ""
		if r.clipPath != "" {
			r.state = RunnerStatePreview
		} else {
			r.state = RunnerStateIdle
		}
	}
	d.mu.Unlock()
	d.markDirty()
}

// StopRunner stops ping-pong playback and releases the virtual camera.
func (d *Daemon) StopRunner() error {
	d.mu.Lock()
	r := d.runner
	if r == nil || (r.state != RunnerStateStarting && r.state != RunnerStateRunning) {
		d.mu.Unlock()
		return apiErr("not_active", "Webcam Video Runner is not running")
	}
	cancel := r.playCancel
	r.playCancel = nil
	r.virtualDevice = ""
	r.virtualLabel = ""
	if r.clipPath != "" {
		r.state = RunnerStatePreview
	} else {
		r.state = RunnerStateIdle
	}
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.markDirty()
	return nil
}

// stopRunnerPlaybackLocked cancels an active runner playback when another
// camera source (such as the phone webcam) claims Flux Camera. Caller holds d.mu.
func (d *Daemon) stopRunnerPlaybackLocked() {
	r := d.runner
	if r == nil || (r.state != RunnerStateStarting && r.state != RunnerStateRunning) {
		return
	}
	cancel := r.playCancel
	r.playCancel = nil
	r.virtualDevice = ""
	r.virtualLabel = ""
	if r.clipPath != "" {
		r.state = RunnerStatePreview
	} else {
		r.state = RunnerStateIdle
	}
	if cancel != nil {
		cancel()
	}
}
