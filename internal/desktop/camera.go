package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// CameraDevice describes a physical V4L2 video capture device on Linux.
type CameraDevice struct {
	Device string `json:"device"`
	Name   string `json:"name"`
}

const (
	v4l2CapVideoCapture = 0x00000001
	v4l2CapDeviceCaps   = 0x80000000
	// vidiocQueryCap is _IOR('V', 0, struct v4l2_capability) (104 bytes).
	vidiocQueryCap = uintptr(0x80685600)
)

// v4l2Capability matches struct v4l2_capability from <linux/videodev2.h>.
type v4l2Capability struct {
	Driver       [16]byte
	Card         [32]byte
	BusInfo      [32]byte
	Version      uint32
	Capabilities uint32
	DeviceCaps   uint32
	Reserved     [3]uint32
}

type cameraCap struct {
	driver  string
	card    string
	capture bool
}

// queryCameraCap probes a V4L2 device node. Tests override it.
var queryCameraCap = defaultQueryCameraCap

func defaultQueryCameraCap(path string) (cameraCap, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return cameraCap{}, err
	}
	defer unix.Close(fd)

	var cap v4l2Capability
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), vidiocQueryCap, uintptr(unsafe.Pointer(&cap))); errno != 0 {
		return cameraCap{}, errno
	}
	caps := cap.Capabilities
	if caps&v4l2CapDeviceCaps != 0 {
		caps = cap.DeviceCaps
	}
	return cameraCap{
		driver:  cString(cap.Driver[:]),
		card:    cString(cap.Card[:]),
		capture: caps&v4l2CapVideoCapture != 0,
	}, nil
}

func cString(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

// ListCameras returns available physical V4L2 capture cameras on Linux,
// excluding virtual loopback devices and any device matching excludeLabel.
func ListCameras(excludeLabel string) ([]CameraDevice, error) {
	entries, err := os.ReadDir(sysfsVideo)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", sysfsVideo, err)
	}

	type numbered struct {
		nr  int
		dev CameraDevice
	}
	var found []numbered
	for _, e := range entries {
		nameAttr := e.Name()
		if !strings.HasPrefix(nameAttr, "video") {
			continue
		}
		nr, err := strconv.Atoi(strings.TrimPrefix(nameAttr, "video"))
		if err != nil {
			continue
		}
		rawName, err := os.ReadFile(filepath.Join(sysfsVideo, nameAttr, "name"))
		if err != nil {
			continue
		}
		label := strings.TrimSpace(string(rawName))
		if excludeLabel != "" && label == excludeLabel {
			continue
		}
		devPath := fmt.Sprintf("/dev/video%d", nr)
		info, err := queryCameraCap(devPath)
		if err != nil || !info.capture {
			continue
		}
		if strings.Contains(strings.ToLower(info.driver), "loopback") {
			continue
		}
		if excludeLabel != "" && info.card == excludeLabel {
			continue
		}
		if label == "" {
			label = info.card
		}
		if label == "" {
			label = devPath
		}
		found = append(found, numbered{
			nr:  nr,
			dev: CameraDevice{Device: devPath, Name: label},
		})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].nr < found[j].nr })
	out := make([]CameraDevice, len(found))
	for i, f := range found {
		out[i] = f.dev
	}
	return out, nil
}

// CameraAvailable reports whether path is an accessible physical V4L2
// capture device.
func CameraAvailable(path, excludeLabel string) bool {
	if path == "" {
		return false
	}
	info, err := queryCameraCap(path)
	if err != nil || !info.capture {
		return false
	}
	if strings.Contains(strings.ToLower(info.driver), "loopback") {
		return false
	}
	if excludeLabel != "" && info.card == excludeLabel {
		return false
	}
	return true
}
