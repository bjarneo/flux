package desktop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// procRoot is the proc file system. Tests change it to a fake directory.
var procRoot = "/proc"

// Amount is the used part of a total in bytes.
type Amount struct {
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

// System is the load of this computer. A value that the system does not
// give is nil.
type System struct {
	// CPU is the use of all processors in percent, from 0 to 100.
	CPU *int `json:"cpu,omitempty"`
	// Memory counts the memory that the programs hold as used. The kernel
	// gives the cache back when a program needs it, so the cache is free.
	Memory *Amount `json:"memory,omitempty"`
	// Disk is the file system of the home folder. Its total leaves out the
	// blocks that the file system keeps for root, as the percent of df does.
	Disk *Amount `json:"disk,omitempty"`
}

const (
	// cpuWindow is the shortest time over which SystemReader measures the
	// processors. Requests that are closer together get the same value.
	cpuWindow = 250 * time.Millisecond
	// cpuMaxWindow is the longest time. After a longer pause, the average
	// would tell about the pause and not about now.
	cpuMaxWindow = 15 * time.Second
)

// SystemReader reads the load of this computer. The kernel only counts the
// processor time since the start, so the reader keeps the last count and
// compares it with the next one. The zero value is ready to use.
type SystemReader struct {
	mu   sync.Mutex
	last cpuTimes
	at   time.Time
	use  int
}

// Read returns the load now. The first call, and a call after a long
// pause, waits for cpuWindow to measure the processors.
func (r *SystemReader) Read(ctx context.Context) System {
	var s System
	if use, err := r.cpuUse(ctx); err == nil {
		s.CPU = &use
	}
	if m, err := readMemory(); err == nil {
		s.Memory = &m
	}
	if d, err := readDisk(homeDir()); err == nil {
		s.Disk = &d
	}
	return s
}

// cpuUse returns the use of the processors since the last call in percent.
func (r *SystemReader) cpuUse(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch age := time.Since(r.at); {
	case r.at.IsZero() || age > cpuMaxWindow:
		t, err := readCPU()
		if err != nil {
			return 0, err
		}
		r.last, r.at = t, time.Now()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(cpuWindow):
		}
	case age < cpuWindow:
		return r.use, nil
	}
	t, err := readCPU()
	if err != nil {
		return 0, err
	}
	r.use = t.useSince(r.last)
	r.last, r.at = t, time.Now()
	return r.use, nil
}

// cpuTimes is the time of all processors since the start of the computer,
// in ticks of the kernel.
type cpuTimes struct {
	busy, total int64
}

// useSince returns the use in percent between old and t. The idle time of
// the kernel can go back by a few ticks, so the result stays in its range.
func (t cpuTimes) useSince(old cpuTimes) int {
	busy, total := t.busy-old.busy, t.total-old.total
	if total <= 0 {
		return 0
	}
	return int(max(0, min(100, (busy*100+total/2)/total)))
}

// readCPU reads the first line of /proc/stat: user, nice, system, idle,
// iowait, irq, softirq, steal, guest, and guest_nice. The kernel counts
// the 2 guest times in user and nice too.
func readCPU() (cpuTimes, error) {
	f, err := os.Open(filepath.Join(procRoot, "stat"))
	if err != nil {
		return cpuTimes{}, err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return cpuTimes{}, err
	}
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}, fmt.Errorf("read the processor time: %q", strings.TrimSpace(line))
	}
	var t cpuTimes
	for i, v := range fields[1:min(len(fields), 9)] {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return cpuTimes{}, fmt.Errorf("read the processor time: %w", err)
		}
		t.total += n
		if idle := i == 3 || i == 4; !idle {
			t.busy += n
		}
	}
	return t, nil
}

// readMemory reads the memory from /proc/meminfo.
func readMemory() (Amount, error) {
	f, err := os.Open(filepath.Join(procRoot, "meminfo"))
	if err != nil {
		return Amount{}, err
	}
	defer f.Close()
	var total, available uint64
	lines := bufio.NewScanner(f)
	for lines.Scan() && (total == 0 || available == 0) {
		key, value, _ := strings.Cut(lines.Text(), ":")
		n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(value), " kB"), 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			total = n * 1024
		case "MemAvailable":
			available = n * 1024
		}
	}
	if err := lines.Err(); err != nil {
		return Amount{}, err
	}
	if total == 0 || available > total {
		return Amount{}, errors.New("read the memory: /proc/meminfo has no MemTotal")
	}
	return Amount{Used: total - available, Total: total}, nil
}

// readDisk reads the file system that holds dir.
func readDisk(dir string) (Amount, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return Amount{}, err
	}
	a := diskAmount(st.Blocks, st.Bfree, st.Bavail, uint64(st.Frsize))
	if a.Total == 0 {
		return Amount{}, fmt.Errorf("the file system of %s reports no size", dir)
	}
	return a, nil
}

// diskAmount returns the used and the total bytes of a file system with
// blocks of size bytes. available is the free part without the blocks that
// the file system keeps for root.
func diskAmount(blocks, free, available, size uint64) Amount {
	used := blocks - min(free, blocks)
	return Amount{Used: used * size, Total: (used + available) * size}
}

// homeDir returns the home folder, or the root folder for a user without
// one.
func homeDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return "/"
}
