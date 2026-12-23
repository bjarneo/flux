package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"flux/internal/ipc"
)

type phoneState struct {
	ID     string `json:"id"`
	App    string `json:"app"`
	Paired bool   `json:"paired"`
	Online bool   `json:"online"`
}

type phoneFixture struct {
	initial []phoneState
	current []phoneState
}

func (p phoneFixture) Call(_ context.Context, method string, _ json.RawMessage) (any, error) {
	if method != "state" {
		return nil, fmt.Errorf("unexpected method: %s", method)
	}
	return map[string]any{"devices": p.initial}, nil
}

func (p phoneFixture) Subscribe(send func(string, any)) func() {
	send("state", map[string]any{"devices": p.current})
	return func() {}
}

func TestWaitForEnrolledPhone(t *testing.T) {
	offline := phoneState{ID: "enrolled", App: "ios", Paired: true}
	online := offline
	online.Online = true
	other := online
	other.ID = "other"
	withoutIdentity := offline
	withoutIdentity.App = ""
	android := offline
	android.App = "android"
	for _, tt := range []struct {
		name       string
		initial    []phoneState
		current    []phoneState
		notifyErr  error
		wantAlerts int
		wantError  string
	}{
		{name: "already online", initial: []phoneState{online}},
		{name: "reconnects before subscribe", initial: []phoneState{offline}, current: []phoneState{online}, wantAlerts: 1},
		{name: "stock daemon starts before iPhone connects", initial: []phoneState{withoutIdentity}, current: []phoneState{online}, wantAlerts: 1},
		{name: "known Android device does not trigger wake", initial: []phoneState{android}, wantError: "not a paired iPhone"},
		{name: "wrong iPhone reconnects", initial: []phoneState{offline}, current: []phoneState{offline, other}, wantAlerts: 1, wantError: "did not connect in time"},
		{name: "unpaired while waiting", initial: []phoneState{offline}, current: []phoneState{other}, wantAlerts: 1, wantError: "not a paired iPhone"},
		{name: "not enrolled in this daemon", initial: []phoneState{other}, wantError: "not a paired iPhone"},
		{name: "provider rejects alert", initial: []phoneState{offline}, notifyErr: errors.New("ntfy unavailable"), wantAlerts: 1, wantError: "ntfy unavailable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "s")
			ln, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ln.Close() })
			go func() { _ = ipc.Serve(t.Context(), ln, phoneFixture{tt.initial, tt.current}) }()
			c, err := ipc.Dial(path)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
			defer cancel()
			alerts := 0
			err = waitForPhone(ctx, c, "enrolled", io.Discard, func(context.Context) error {
				alerts++
				return tt.notifyErr
			})
			if tt.wantError == "" && err != nil || tt.wantError != "" && (err == nil || !strings.Contains(err.Error(), tt.wantError)) {
				t.Errorf("preflight error = %v, want %q", err, tt.wantError)
			}
			if alerts != tt.wantAlerts {
				t.Errorf("sent %d alerts, want %d", alerts, tt.wantAlerts)
			}
		})
	}
}

func TestRunFallsThroughToUnchangedSudo(t *testing.T) {
	var out bytes.Buffer
	sudoErr := errors.New("sudo not installed")
	err := run([]string{"--", "printf", "has spaces", "--unchanged"}, &out, func() error {
		return errors.New("no alert credentials")
	}, func(args []string) error {
		if want := []string{"sudo", "--", "printf", "has spaces", "--unchanged"}; !slices.Equal(args, want) {
			t.Errorf("sudo args = %q, want %q", args, want)
		}
		return sudoErr
	})
	if !errors.Is(err, sudoErr) || !strings.Contains(out.String(), "trying normal sudo") {
		t.Fatalf("run returned %v, output %q", err, out.String())
	}
}

func TestNtfyPublishesTappableAlert(t *testing.T) {
	for _, tt := range []struct {
		name      string
		token     string
		status    int
		body      string
		wantError bool
	}{
		{name: "anonymous", status: http.StatusOK, body: `{"event":"message","topic":"test-sudo"}`},
		{name: "authenticated", token: "tk_test", status: http.StatusOK, body: `{"event":"message","topic":"test-sudo"}`},
		{name: "rejected", status: http.StatusForbidden, body: `{"error":"forbidden"}`, wantError: true},
		{name: "sign-in page instead of ntfy", status: http.StatusOK, body: `<html>Sign in</html>`, wantError: true},
		{name: "redirect", token: "tk_test", status: http.StatusTemporaryRedirect, wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantAuth := ""
			if tt.token != "" {
				wantAuth = "Bearer " + tt.token
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/test-sudo":
				case "/redirected":
					t.Error("publish followed a redirect")
					w.WriteHeader(http.StatusForbidden)
					return
				default:
					t.Errorf("unexpected topic path %q", r.URL.Path)
				}
				if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Authorization") != wantAuth {
					t.Error("publish must POST with authentication only when a token is configured")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != "Tap to open Flux and approve sudo." || r.Header.Get("Click") != "shortcuts://run-shortcut?name=Open%20Flux" {
					t.Error("publish must send a generic message and a shortcut on the notification tap")
				}
				if tt.status == http.StatusTemporaryRedirect {
					http.Redirect(w, r, "/redirected", tt.status)
					return
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer srv.Close()
			p := ntfyConfig{TopicURL: srv.URL + "/test-sudo", Token: tt.token}
			err := p.publish(t.Context(), srv.Client().Transport)
			if (err != nil) != tt.wantError {
				t.Errorf("publish returned %v; want error: %v", err, tt.wantError)
			}
		})
	}
}

func TestNtfyRejectsPlaintextBeforeSending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("publish contacted a plaintext endpoint")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	p := ntfyConfig{TopicURL: srv.URL + "/private-sudo", Token: "tk_test"}
	if err := p.publish(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("publish over HTTP returned %v", err)
	}
}

func TestNtfyRejectsPublicSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sudo-phone.json")
	data, err := json.Marshal(ntfyConfig{TopicURL: "https://ntfy.example/private-sudo", Token: "tk_test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readNtfy(path); err == nil || !strings.Contains(err.Error(), "private file") {
		t.Fatalf("reading public ntfy settings returned %v", err)
	}
}
