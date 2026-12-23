// sudo-phone notifies an enrolled iPhone before running standard sudo.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"syscall"
	"time"

	"flux/internal/approve"
	"flux/internal/ipc"

	"golang.org/x/sys/unix"
)

const usage = "Usage: sudo-phone [--] COMMAND [ARG ...]"
const waitTime = 30 * time.Second

func main() {
	err := run(os.Args[1:], os.Stderr, warmup, func(args []string) error {
		return syscall.Exec("/usr/bin/sudo", args, os.Environ())
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "sudo-phone:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer, prepare func() error, sudo func([]string) error) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, usage)
		fmt.Fprintln(out, "Wake the enrolled iPhone with ntfy, then run sudo. Set topic_url and, if needed, token in flux/sudo-phone.json in your user config directory.")
		return nil
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		return errors.New(usage)
	}
	if err := prepare(); err != nil {
		fmt.Fprintf(out, "sudo-phone: %s; trying normal sudo.\n", err)
	}
	return sudo(append([]string{"sudo", "--"}, args...))
}

func warmup() error {
	// Do not send alerts or delay scripts whose stdin is not a terminal.
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil || os.Getuid() == 0 {
		return nil
	}
	u, err := user.Current()
	if err != nil || !approve.ValidUser(u.Username) {
		return errors.New("cannot find a local user for Flux approval")
	}
	key, err := approve.ReadKey(approve.KeyPath(u.Username), 0)
	if err != nil {
		return errors.New("cannot read the enrolled Flux approval device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), waitTime)
	defer cancel()
	c, err := ipc.Dial(approve.SocketPath(os.Getuid()))
	if err != nil {
		return errors.New("cannot connect to fluxd")
	}
	defer c.Close()
	return waitForPhone(ctx, c, key.DeviceID, os.Stderr, notifyPhone)
}

type snapshot struct {
	Devices []struct {
		ID     string `json:"id"`
		App    string `json:"app"`
		Paired bool   `json:"paired"`
		Online bool   `json:"online"`
	} `json:"devices"`
}

func (s snapshot) online(id string) (bool, error) {
	for _, d := range s.Devices {
		// Stock fluxd learns the app name on the first link after startup.
		// The enrolled, paired device is still identifiable before that link.
		if d.ID == id && d.Paired && (d.App == "ios" || d.App == "" && !d.Online) {
			return d.Online, nil
		}
	}
	return false, errors.New("the enrolled Flux device is not a paired iPhone")
}

func waitForPhone(ctx context.Context, c *ipc.Client, id string, out io.Writer, notify func(context.Context) error) error {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	stopProbe := context.AfterFunc(probe, func() { c.Close() })
	var state snapshot
	err := c.Call("state", nil, &state)
	stopProbe()
	cancel()
	if err != nil {
		return errors.New("cannot read Flux device state")
	}
	if online, err := state.online(id); err != nil || online {
		return err
	}
	if err := notify(ctx); err != nil {
		return err
	}
	fmt.Fprintln(out, "sudo-phone: Open Flux on your iPhone. Waiting for it to connect…")
	// subscribe sends a fresh snapshot, including a link that came up while
	// ntfy was handling the notification.
	if err := c.Call("subscribe", nil, nil); err != nil {
		return errors.New("cannot watch Flux device state")
	}
	for {
		select {
		case <-ctx.Done():
			return errors.New("the iPhone did not connect in time")
		case ev, ok := <-c.Events():
			if !ok {
				if ctx.Err() != nil {
					return errors.New("the iPhone did not connect in time")
				}
				return errors.New("fluxd disconnected")
			}
			if ev.Event != "state" {
				continue
			}
			var state snapshot
			if err := json.Unmarshal(ev.Data, &state); err != nil {
				return errors.New("cannot read Flux device state")
			}
			if online, err := state.online(id); err != nil || online {
				return err
			}
		}
	}
}
