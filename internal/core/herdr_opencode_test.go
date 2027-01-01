package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"flux/internal/proto"
)

func TestHerdrOpencodeGetAndSet(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := herdrDaemon(ctx, "")
	d.cfg.HerdrControl = true
	d.herdrAgents = []HerdrAgent{
		{Pane: "w1:p1", Agent: "opencode", Status: "idle", Thread: true, session: "ses_0123456789abcdef", dir: "/src/flux"},
		{Pane: "w1:p2", Agent: "claude", Status: "idle"},
	}

	// State advertises opencode_config when control is on.
	if p := herdrStatePacket(d.herdrViewLocked()).Fields(); p["opencode_config"] != true {
		t.Fatalf("opencode_config = %v, want true", p["opencode_config"])
	}

	// Write a temporary model.json with favorites, recents, and saved variants.
	statePath := filepath.Join(t.TempDir(), "model.json")
	if err := os.WriteFile(statePath, []byte(`{
		"favorite":[{"providerID":"openai","modelID":"gpt-6.2-sol"}],
		"recent":[{"providerID":"openrouter","modelID":"google/gemini-4-neon"}],
		"variant":{"openai/gpt-6.2-sol":"max"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldState := opencodeStatePathFn
	opencodeStatePathFn = func() string { return statePath }
	t.Cleanup(func() { opencodeStatePathFn = oldState })

	var callsMu sync.Mutex
	var calls []string
	takeCalls := func() []string {
		callsMu.Lock()
		defer callsMu.Unlock()
		out := calls
		calls = nil
		return out
	}
	oldAPI := opencodeAPIFn
	opencodeAPIFn = func(_ context.Context, dir, method, path string, body any) ([]byte, error) {
		raw, _ := json.Marshal(body)
		callsMu.Lock()
		calls = append(calls, method+" "+path+" "+dir+" "+string(raw))
		callsMu.Unlock()
		switch method + " " + path {
		case "GET /api/session/ses_0123456789abcdef":
			return []byte(`{"data":{"id":"ses_0123456789abcdef","agent":"build","model":{"id":"google/gemini-4-neon","providerID":"openrouter","variant":"xhigh"}}}`), nil
		case "GET /api/provider":
			return []byte(`{"data":[{"id":"openrouter","name":"OpenRouter"},{"id":"openai","name":"OpenAI"}]}`), nil
		case "GET /api/agent":
			return []byte(`{"data":[{"id":"build","name":"Build","mode":"primary","hidden":false},{"id":"plan","name":"Plan","mode":"primary","hidden":false},{"id":"explore","name":"Explore","mode":"subagent","hidden":false},{"id":"title","name":"Title","mode":"primary","hidden":true}]}`), nil
		case "GET /api/model":
			return []byte(`{"data":[
				{"id":"other/m","providerID":"openrouter","name":"Other","enabled":true,"variants":[]},
				{"id":"google/gemini-4-neon","providerID":"openrouter","name":"Gemini 4 Neon","enabled":true,"variants":[{"id":"low"},{"id":"high"},{"id":"xhigh"}]},
				{"id":"gpt-6.2-sol","providerID":"openai","name":"GPT 6.2 Sol","enabled":true,"variants":[{"id":"high"},{"id":"max"}]},
				{"id":"disabled/m","providerID":"openai","name":"Off","enabled":false,"variants":[]}
			]}`), nil
		case "POST /api/session/ses_0123456789abcdef/model", "POST /api/session/ses_0123456789abcdef/agent":
			return []byte(`{}`), nil
		default:
			return nil, &opencodeAPIError{msg: "404 NotFound"}
		}
	}
	t.Cleanup(func() { opencodeAPIFn = oldAPI })

	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Name: "Pixel 8", Paired: true}
	answers := herdrAnswers(t, phone)

	// Non-OpenCode pane is refused immediately.
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "opencode_get", "pane": "w1:p2", "request": 1}))
	if a := nextAnswer(t, answers); a["kind"] != "opencode_config" || a["request"] != 1.0 || a["error"] == nil {
		t.Fatalf("non-opencode get = %v", a)
	}

	// OpenCode pane returns ordered models (favorites -> recent -> rest), primary non-hidden agents, and active selection.
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "opencode_get", "pane": "w1:p1", "request": 2}))
	cfg := nextAnswer(t, answers)
	if cfg["kind"] != "opencode_config" || cfg["request"] != 2.0 || cfg["error"] != nil || cfg["agent"] != "build" {
		t.Fatalf("opencode_config = %v", cfg)
	}
	models, _ := cfg["models"].([]any)
	if len(models) != 3 {
		t.Fatalf("models count = %d, want 3 (disabled excluded)", len(models))
	}
	first := models[0].(map[string]any)
	second := models[1].(map[string]any)
	if first["id"] != "gpt-6.2-sol" || first["favorite"] != true || first["savedVariant"] != "max" {
		t.Fatalf("first model = %v, want favorite gpt-6.2-sol", first)
	}
	if second["id"] != "google/gemini-4-neon" || second["recent"] != true || second["providerName"] != "OpenRouter" {
		t.Fatalf("second model = %v, want recent gemini-4-neon", second)
	}
	agents, _ := cfg["agents"].([]any)
	if len(agents) != 2 {
		t.Fatalf("agents = %v, want 2 primary non-hidden agents", agents)
	}

	// Set both agent and model+effort.
	takeCalls()
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "opencode_set", "pane": "w1:p1", "request": 3, "agent": "plan",
		"model": map[string]any{"id": "gpt-6.2-sol", "provider": "openai", "variant": "high"},
	}))
	setAns := nextAnswer(t, answers)
	if setAns["kind"] != "opencode_set" || setAns["request"] != 3.0 || setAns["error"] != nil || setAns["agent"] != "plan" {
		t.Fatalf("opencode_set = %v", setAns)
	}
	joined := strings.Join(takeCalls(), "\n")
	if !strings.Contains(joined, `POST /api/session/ses_0123456789abcdef/agent /src/flux {"agent":"plan"}`) {
		t.Errorf("agent call missing: %s", joined)
	}
	if !strings.Contains(joined, `POST /api/session/ses_0123456789abcdef/model /src/flux {"model":{"id":"gpt-6.2-sol","providerID":"openai","variant":"high"}}`) {
		t.Errorf("model call missing: %s", joined)
	}

	// Variant "default" omits variant so OpenCode resets to default.
	takeCalls()
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "opencode_set", "pane": "w1:p1", "request": 4,
		"model": map[string]any{"id": "gpt-6.2-sol", "provider": "openai", "variant": "default"},
	}))
	if a := nextAnswer(t, answers); a["error"] != nil {
		t.Fatalf("default variant set = %v", a)
	}
	if gotCalls := takeCalls(); !strings.Contains(strings.Join(gotCalls, "\n"), `{"model":{"id":"gpt-6.2-sol","providerID":"openai"}}`) {
		t.Errorf("default variant should omit variant: %v", gotCalls)
	}

	// Control characters in model or agent are refused before calling OpenCode.
	takeCalls()
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{
		"kind": "opencode_set", "pane": "w1:p1", "request": 5, "agent": "plan\n",
	}))
	if a := nextAnswer(t, answers); a["error"] == nil || len(takeCalls()) != 0 {
		t.Fatalf("bad agent = %v", a)
	}

	// Standalone session 404 gives a clear Live fallback message.
	d.mu.Lock()
	d.herdrAgents[0].session = "ses_privateserver12345"
	d.mu.Unlock()
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "opencode_get", "pane": "w1:p1", "request": 6}))
	if a := nextAnswer(t, answers); !strings.Contains(str(a["error"]), "private server") {
		t.Fatalf("private server error = %v", a)
	}
}
