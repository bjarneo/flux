package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"flux/internal/approve"
	"github.com/godbus/dbus/v5"
)

func TestConcurrent(t *testing.T) {
	fail := errors.New("offline")
	instant := func(context.Context) error { return nil }
	offline := func(context.Context) error { return fail }
	waiting := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	dismiss := func(context.Context) error { return errDismissed }
	for _, tt := range []struct {
		name         string
		phone, local authenticate
		want         error
	}{
		{"phone asleep", waiting, instant, nil},
		{"phone offline", offline, instant, nil},
		{"phone wins", instant, waiting, nil},
		{"simultaneous", instant, instant, nil},
		{"desktop missing", waiting, offline, fail},
		{"escape", waiting, dismiss, errDismissed},
		{"neither", offline, offline, fail},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			if got := concurrent(ctx, tt.phone, tt.local); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if concurrent(ctx, instant, instant) != context.Canceled {
		t.Fatal("accepted late approval")
	}
}

func TestDesktopBoundary(t *testing.T) {
	o := approve.Options{User: "alice", RUser: "alice", UserUID: 1000, Service: "sudo", TTY: "/dev/pts/3"}
	if !eligible(o) {
		t.Fatal("local sudo skipped")
	}
	for _, change := range []func(*approve.Options){
		func(o *approve.Options) { o.RHost = "remote" },
		func(o *approve.Options) { o.TTY = "" },
		func(o *approve.Options) { o.Service = "polkit-1" },
		func(o *approve.Options) { o.RUser = "bob" },
		func(o *approve.Options) { o.CallerUID = 1001 },
	} {
		bad := o
		change(&bad)
		if eligible(bad) {
			t.Fatal("unsafe caller")
		}
	}
	s := map[string]dbus.Variant{"Type": dbus.MakeVariant("wayland"), "Active": dbus.MakeVariant(true), "Remote": dbus.MakeVariant(false), "LockedHint": dbus.MakeVariant(false), "Audit": dbus.MakeVariant(uint32(1))}
	if sessionMatches(s, 3, false) || !sessionMatches(s, 1, false) || !sessionMatches(s, 2, true) {
		t.Fatal("audit session mismatch")
	}
	for key, v := range map[string]any{"Active": false, "LockedHint": true, "Remote": true, "Type": "tty"} {
		old := s[key]
		s[key] = dbus.MakeVariant(v)
		if sessionMatches(s, 1, true) {
			t.Fatal(key)
		}
		s[key] = old
	}
	if challenge(decision{Authorized: true}) || challenge(decision{}) || !challenge(decision{Challenge: true}) {
		t.Fatal("expected fresh authentication only")
	}
}

func TestLiveSession(t *testing.T) {
	if os.Getenv("FLUX_TEST_LOCAL_SESSION") != "1" {
		t.Skip("requires local graphical login")
	}
	conn, err := dbus.Connect("unix:path=/run/dbus/system_bus_socket")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if !localSession(t.Context(), conn, os.Getuid()) {
		t.Fatal("session not identified")
	}
}

func TestPromptLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user.pub")
	o := approve.Options{KeyPath: path, KeyOwner: os.Getuid()}
	if got := promptLine(o); got != "Authenticate on the desktop." {
		t.Fatalf("without a key file, got %q", got)
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	content, err := approve.EncodeKey(spki, "3f8e2a1c9b7d4e6fa0c5b8d2e1f47a93", "Phone", time.Unix(1790000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := approve.WriteKey(path, os.Getuid(), content); err != nil {
		t.Fatal(err)
	}
	if got := promptLine(o); got != "Authenticate on the desktop or approve on your phone." {
		t.Fatalf("with a key file, got %q", got)
	}
}
