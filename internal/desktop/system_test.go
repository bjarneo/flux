package desktop

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeProc makes procRoot a directory with the files.
func fakeProc(t *testing.T, files map[string]string) string {
	t.Helper()
	old := procRoot
	t.Cleanup(func() { procRoot = old })
	procRoot = t.TempDir()
	for name, text := range files {
		writeProc(t, name, text)
	}
	return procRoot
}

func writeProc(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(procRoot, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadCPU(t *testing.T) {
	// The guest time of 50 and 10 ticks is a part of user and nice.
	fakeProc(t, map[string]string{"stat": "cpu  200 20 100 600 40 10 20 10 50 10\ncpu0 1 1 1 1 1 1 1 1 1 1\n"})
	got, err := readCPU()
	if err != nil {
		t.Fatal(err)
	}
	if want := (cpuTimes{busy: 360, total: 1000}); got != want {
		t.Fatalf("times %+v, want %+v", got, want)
	}
	for _, bad := range []string{"", "intr 5\n", "cpu  1 2\n", "cpu  1 2 x 4 5\n"} {
		writeProc(t, "stat", bad)
		if got, err := readCPU(); err == nil {
			t.Errorf("%q: no error, times %+v", bad, got)
		}
	}
}

func TestCPUUseSince(t *testing.T) {
	old := cpuTimes{busy: 1000, total: 4000}
	for _, c := range []struct {
		now  cpuTimes
		want int
	}{
		{cpuTimes{1250, 5000}, 25},
		{cpuTimes{1996, 5000}, 100},
		{cpuTimes{1004, 5000}, 0},
		{cpuTimes{1005, 5000}, 1},
		// No tick passed, or the idle time of the kernel went back.
		{old, 0},
		{cpuTimes{1010, 4005}, 100},
		{cpuTimes{1000, 3999}, 0},
		{cpuTimes{990, 4100}, 0},
	} {
		if got := c.now.useSince(old); got != c.want {
			t.Errorf("use from %+v to %+v = %d, want %d", old, c.now, got, c.want)
		}
	}
}

// The reader measures between 2 requests. Requests that come together get
// 1 value, and the first request after a pause measures again.
func TestSystemReaderCPU(t *testing.T) {
	fakeProc(t, map[string]string{"stat": "cpu  100 0 0 900\n"})
	r := &SystemReader{last: cpuTimes{busy: 0, total: 800}, at: time.Now().Add(-3 * time.Second)}
	if use, err := r.cpuUse(t.Context()); err != nil || use != 50 {
		t.Fatalf("use %d, %v, want 50", use, err)
	}
	writeProc(t, "stat", "cpu  200 0 0 900\n")
	if use, err := r.cpuUse(t.Context()); err != nil || use != 50 {
		t.Fatalf("a request at the same time: use %d, %v, want 50", use, err)
	}
	r.at = time.Now().Add(-time.Second)
	if use, err := r.cpuUse(t.Context()); err != nil || use != 100 {
		t.Fatalf("the next request: use %d, %v, want 100", use, err)
	}

	// The count before the pause does not matter: no tick passes now.
	r.last, r.at = cpuTimes{}, time.Now().Add(-time.Hour)
	start := time.Now()
	if use, err := r.cpuUse(t.Context()); err != nil || use != 0 {
		t.Fatalf("after a pause: use %d, %v, want 0", use, err)
	}
	if d := time.Since(start); d < cpuWindow {
		t.Fatalf("the reader measured for %v only", d)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := new(SystemReader).cpuUse(ctx); err == nil {
		t.Fatal("no error after the daemon stops")
	}
}

func TestReadMemory(t *testing.T) {
	fakeProc(t, map[string]string{"meminfo": "MemTotal:       32000000 kB\nMemFree:         1000000 kB\nMemAvailable:   20000000 kB\nHugePages_Total:       0\n"})
	got, err := readMemory()
	if err != nil {
		t.Fatal(err)
	}
	if want := (Amount{Used: 12000000 * 1024, Total: 32000000 * 1024}); got != want {
		t.Fatalf("memory %+v, want %+v", got, want)
	}
	writeProc(t, "meminfo", "MemFree: 5 kB\n")
	if got, err := readMemory(); err == nil {
		t.Fatalf("no error without MemTotal, memory %+v", got)
	}
}

func TestDiskAmount(t *testing.T) {
	// 100 blocks of 4096 bytes: 60 used, 40 free, and 5 of these only for root.
	if got, want := diskAmount(100, 40, 35, 4096), (Amount{Used: 60 * 4096, Total: 95 * 4096}); got != want {
		t.Fatalf("disk %+v, want %+v", got, want)
	}
	if got := diskAmount(0, 0, 0, 4096); got != (Amount{}) {
		t.Fatalf("a file system without a size: %+v", got)
	}
	if _, err := readDisk(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("no error for a missing folder")
	}
}

// A value that the system does not give is missing, and the others stay.
func TestSystemReaderLeavesOutMissingValues(t *testing.T) {
	fakeProc(t, map[string]string{"meminfo": "MemTotal: 100 kB\nMemAvailable: 60 kB\n"})
	s := new(SystemReader).Read(t.Context())
	if s.CPU != nil {
		t.Errorf("CPU %d without /proc/stat", *s.CPU)
	}
	if s.Memory == nil || *s.Memory != (Amount{Used: 40 * 1024, Total: 100 * 1024}) {
		t.Errorf("memory %+v", s.Memory)
	}
	if s.Disk == nil || s.Disk.Total == 0 || s.Disk.Used > s.Disk.Total {
		t.Errorf("disk %+v", s.Disk)
	}
}
