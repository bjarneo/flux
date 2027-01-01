package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestListCamerasFiltersVirtualAndMetadataNodes(t *testing.T) {
	oldSysfs := sysfsVideo
	oldQuery := queryCameraCap
	t.Cleanup(func() {
		sysfsVideo = oldSysfs
		queryCameraCap = oldQuery
	})

	sysfs := t.TempDir()
	sysfsVideo = sysfs

	nodes := map[string]string{
		"video0": "Integrated Camera",
		"video1": "Integrated Camera", // metadata node
		"video2": "Flux Camera",       // our loopback
		"video3": "OBS Virtual Camera",
	}
	for node, label := range nodes {
		dir := filepath.Join(sysfs, node)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "name"), []byte(label+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	queryCameraCap = func(path string) (cameraCap, error) {
		switch path {
		case "/dev/video0":
			return cameraCap{driver: "uvcvideo", card: "Integrated Camera", capture: true}, nil
		case "/dev/video1":
			return cameraCap{driver: "uvcvideo", card: "Integrated Camera", capture: false}, nil
		case "/dev/video2":
			return cameraCap{driver: "v4l2 loopback", card: "Flux Camera", capture: true}, nil
		case "/dev/video3":
			return cameraCap{driver: "v4l2 loopback", card: "OBS Virtual Camera", capture: true}, nil
		default:
			return cameraCap{}, errors.New("not found")
		}
	}

	cams, err := ListCameras("Flux Camera")
	if err != nil {
		t.Fatalf("ListCameras: %v", err)
	}
	if len(cams) != 1 {
		t.Fatalf("got %d cameras (%+v), want 1", len(cams), cams)
	}
	if cams[0].Device != "/dev/video0" || cams[0].Name != "Integrated Camera" {
		t.Fatalf("got %+v", cams[0])
	}

	if !CameraAvailable("/dev/video0", "Flux Camera") {
		t.Error("expected /dev/video0 to be available")
	}
	if CameraAvailable("/dev/video1", "Flux Camera") {
		t.Error("expected metadata node /dev/video1 to be unavailable")
	}
	if CameraAvailable("/dev/video2", "Flux Camera") {
		t.Error("expected loopback /dev/video2 to be unavailable")
	}
	if CameraAvailable("", "Flux Camera") {
		t.Error("expected empty path to be unavailable")
	}
}
