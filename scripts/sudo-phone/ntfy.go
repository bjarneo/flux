package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type ntfyConfig struct {
	TopicURL string `json:"topic_url"`
	Token    string `json:"token,omitempty"`
}

func readNtfy(path string) (ntfyConfig, error) {
	var p ntfyConfig
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return p, fmt.Errorf("cannot open ntfy settings at %s", path)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 || int(st.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return p, errors.New("ntfy settings must be a private file owned by you (mode 0600)")
	}
	if st.Size() > 4096 {
		return p, errors.New("ntfy settings are too large")
	}
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(b) > 4096 || json.Unmarshal(b, &p) != nil {
		return ntfyConfig{}, errors.New("cannot read ntfy settings as JSON")
	}
	return p, nil
}

func notifyPhone(ctx context.Context) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return errors.New("cannot find your user config directory")
	}
	p, err := readNtfy(filepath.Join(dir, "flux", "sudo-phone.json"))
	if err != nil {
		return err
	}
	return p.publish(ctx, nil)
}

func (p ntfyConfig) publish(ctx context.Context, transport http.RoundTripper) error {
	u, err := url.Parse(p.TopicURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.Trim(u.Path, "/") == "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("ntfy settings need an HTTPS topic_url without credentials, query, or fragment")
	}
	if strings.ContainsAny(p.Token, " \t\r\n") {
		return errors.New("ntfy access token must not contain whitespace")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader("Tap to open Flux and approve sudo."))
	if err != nil {
		return errors.New("cannot prepare the ntfy notification")
	}
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("Title", "Flux sudo")
	req.Header.Set("Click", "shortcuts://run-shortcut?name=Open%20Flux")
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("cannot reach the ntfy topic")
	}
	defer res.Body.Close()
	var result struct {
		Event string `json:"event"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&result) != nil || result.Event != "message" {
		return errors.New("ntfy did not accept the notification")
	}
	return nil
}
