package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flux/internal/herdr"
	"flux/internal/proto"
)

const threadSession = "11111111-2222-4333-8444-555555555555"

// threadDaemon returns a daemon with a Claude Code agent and its log.
func threadDaemon(ctx context.Context, t *testing.T, log string) (*Daemon, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	d, _ := filesDaemon(ctx, t, "claude")
	d.herdrAgents[0].session, d.herdrAgents[0].dir, d.herdrAgents[0].Thread = threadSession, "/src/app", true
	path := filepath.Join(home, ".claude", "projects", "-src-app", threadSession+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	return d, path
}

func prompt(id, parent, text string) string {
	raw, _ := json.Marshal(map[string]any{"parentUuid": parent, "uuid": id, "type": "user", "message": map[string]any{"content": text}})
	return string(raw) + "\n"
}

func TestHerdrThread(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, path := threadDaemon(ctx, t, prompt("u1", "", "One\u202e \x07two"))
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true, link: desk}
	answers := herdrAnswers(t, phone)
	ask := func(rev string, limit int) map[string]any {
		t.Helper()
		d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "thread", "pane": "w1:p1", "rev": rev, "limit": limit, "request": 5}))
		a := nextAnswer(t, answers)
		if a["kind"] != "thread" || a["pane"] != "w1:p1" || a["request"] != float64(5) {
			t.Fatalf("answer = %v", a)
		}
		return a
	}
	texts := func(a map[string]any) string {
		var out []string
		items, _ := a["items"].([]any)
		for _, i := range items {
			out = append(out, str(i.(map[string]any)["text"]))
		}
		return strings.Join(out, "|")
	}
	// Reading a thread needs no herdr_control.
	d.cfg.HerdrControl = false
	first := ask("", 0)
	if texts(first) != "One\ufffd two" || first["more"] != false {
		t.Fatalf("thread = %v", first)
	}
	if a := ask(str(first["rev"]), 0); a["same"] != true || a["items"] != nil {
		t.Errorf("an unchanged thread = %v", a)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(prompt("u2", "u1", "Three"))
	f.Close()
	if a := ask(str(first["rev"]), 0); texts(a) != "One\ufffd two|Three" || a["rev"] == first["rev"] {
		t.Errorf("a changed thread = %v", a)
	}
	if a := ask("", 1); texts(a) != "Three" || a["more"] != true {
		t.Errorf("1 item = %v", a)
	}

	os.Remove(path)
	if a := ask("", 0); a["code"] != threadNone {
		t.Errorf("no log = %v", a)
	}
	d.mu.Lock()
	d.herdrAgents[0].session = ""
	d.mu.Unlock()
	if a := ask("", 0); a["code"] != threadNone {
		t.Errorf("no session = %v", a)
	}
	d.mu.Lock()
	d.cfg.Herdr = false
	d.mu.Unlock()
	if a := ask("", 0); a["error"] == nil {
		t.Errorf("herdr is off, but the phone got %v", a)
	}
}

func TestAgentSessionAndTitle(t *testing.T) {
	for _, tt := range []struct {
		agent, title, kind, id, wantTitle string
		thread                            bool
	}{
		{"claude", "Fix the login", "id", threadSession, "Fix the login", true},
		{"claude", "user@host: a task", "path", "/x/" + threadSession + ".jsonl", "user@host: a task", false},
		{"opencode", "OC | Fix it", "id", "ses_0123456789abcdef", "Fix it", true},
		{"agy", "me@desk-1:/home/me/src", "id", threadSession, "", true},
		{"agy", "me@desk:~/src", "id", "../x", "", false},
		{"codex", "Fix it", "id", threadSession, "Fix it", false},
	} {
		got := herdrAgents(herdr.Snapshot{Agents: []herdr.Agent{{
			PaneID: "w1:p1", Agent: tt.agent, Title: tt.title, Cwd: "/src/app", Session: herdr.AgentSession{Kind: tt.kind, Value: tt.id},
		}}})
		if len(got) != 1 || got[0].Title != tt.wantTitle || got[0].Thread != tt.thread {
			t.Errorf("%s %q: %+v", tt.agent, tt.title, got)
		}
	}
	raw, _ := json.Marshal(HerdrAgent{Pane: "w1:p1", session: threadSession, dir: "/home/me/secret"})
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), threadSession) {
		t.Errorf("the state has private fields: %s", raw)
	}
}
