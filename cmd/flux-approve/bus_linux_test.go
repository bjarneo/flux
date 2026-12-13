package main

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func testBus(t *testing.T) (*dbus.Conn, *dbus.Conn) {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("dbus-daemon unavailable")
	}
	cmd := exec.CommandContext(t.Context(), "dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	connect := func() *dbus.Conn {
		conn, err := dbus.Connect(address[:len(address)-1])
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	return connect(), connect()
}

func TestPrivateAuthority(t *testing.T) {
	for _, mode := range []string{"allow", "deny", "automatic", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			server, client := testBus(t)
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			started := make(chan struct{})
			canceled := make(chan struct{})
			check := func(who subject, name string, details map[string]string, flags uint32, id string) (decision, *dbus.Error) {
				if name != action || details["terminal"] != "pts/4" || who.Kind != "unix-process" {
					return decision{}, dbus.MakeFailedError(errors.New("bad request"))
				}
				if flags == 0 {
					return decision{Authorized: mode == "automatic", Challenge: mode != "automatic"}, nil
				}
				if flags != 1 || id == "" {
					return decision{}, dbus.MakeFailedError(errors.New("expected a cancellable interactive check"))
				}
				close(started)
				if mode == "cancel" {
					select {
					case <-canceled:
					case <-ctx.Done():
					}
				}
				return decision{Authorized: mode == "allow"}, nil
			}
			cancel := func(id string) *dbus.Error {
				if id == "flux-sudo" {
					close(canceled)
				}
				return nil
			}
			if err := server.ExportMethodTable(map[string]any{"CheckAuthorization": check, "CancelCheckAuthorization": cancel}, "/org/freedesktop/PolicyKit1/Authority", authority); err != nil {
				t.Fatal(err)
			}
			if _, err := server.RequestName("org.freedesktop.PolicyKit1", 0); err != nil {
				t.Fatal(err)
			}
			local := func(c context.Context) error { return desktop(c, client, subject{Kind: "unix-process"}, "pts/4") }
			if mode == "cancel" {
				phone := func(c context.Context) error {
					select {
					case <-started:
						return nil
					case <-c.Done():
						return c.Err()
					}
				}
				if err := concurrent(ctx, phone, local); err != nil {
					t.Fatal(err)
				}
				select {
				case <-canceled:
				case <-ctx.Done():
					t.Fatal("dialog was left open")
				}
				return
			}
			err := local(ctx)
			if mode == "allow" && err != nil || mode == "deny" && !errors.Is(err, errDismissed) || mode == "automatic" && (err == nil || errors.Is(err, errDismissed)) {
				t.Fatalf("%s: %v", mode, err)
			}
			if mode == "automatic" {
				select {
				case <-started:
					t.Fatal("automatic grant prompted")
				default:
				}
			}
		})
	}
}
