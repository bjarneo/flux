package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"flux/internal/config"
	"flux/internal/proto"
)

// writeHerdrUsageFile writes one record of the Omarchy agents panel.
func writeHerdrUsageFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHerdrUsageProviderMapping(t *testing.T) {
	dir := t.TempDir()
	writeHerdrUsageFile(t, dir, "opencode.json", `{
		"schemaVersion": 1,
		"id": "opencode",
		"name": "OpenCode",
		"tierLabel": "Go",
		"usageStatusText": "",
		"authHelpText": "",
		"scope": "",
		"ready": true,
		"limits": [
			{"label": "Rolling (5h)", "percent": 0.05, "resetsAt": "2026-12-01T13:00:44.000Z"},
			{"label": "Weekly (7-day)", "title": "Custom", "percent": 0.09, "resetsAt": "2026-12-07T00:00:00.000Z"},
			{"label": "Monthly", "percent": 0.52, "resetsAt": "2026-12-12T09:44:33.000Z"}
		],
		"limitsStale": false,
		"limitsFetchedAt": 1796115101058,
		"updatedAt": "2026-12-01T08:51:41.059459+00:00",
		"todayPrompts": 33,
		"todaySessions": 5,
		"todayTotalTokens": 164886139,
		"recentDays": [
			{"date": "2026-11-25", "messageCount": 100},
			{"date": "2026-11-26", "messageCount": 23}
		],
		"totalPrompts": 2599,
		"totalSessions": 265,
		"activeDays": 117,
		"modelUsage": {
			"alpha": {"inputTokens": 1, "outputTokens": 2, "cacheReadInputTokens": 3, "cacheCreationInputTokens": 4},
			"bravo": {"inputTokens": 100},
			"charlie": {"outputTokens": 30},
			"delta": {"cacheReadInputTokens": 1},
			"echo": {"cacheCreationInputTokens": 50},
			"foxtrot": {"inputTokens": 20}
		},
		"accountName": "me@example.com",
		"accounts": [{"email": "me@example.com"}]
	}`)
	records := readHerdrUsageRecords(dir)
	if len(records) != 1 {
		t.Fatalf("records %d", len(records))
	}
	p := herdrUsageProvider(records[0])
	if p.ID != "opencode" || p.Name != "OpenCode" || p.Tier != "Go" || p.Status != "" || p.AuthHelp != "" || p.Scope != "" {
		t.Errorf("provider %+v", p)
	}
	if p.Stale || p.FetchedAt != 1796115101058 || p.UpdatedAt != "2026-12-01T08:51:41.059459+00:00" {
		t.Errorf("times %+v", p)
	}
	if p.Today != (HerdrUsageToday{Prompts: 33, Sessions: 5, Tokens: 164886139}) {
		t.Errorf("today %+v", p.Today)
	}
	if p.Week.Tokens != 123 {
		t.Errorf("week %d", p.Week.Tokens)
	}
	if p.Total != (HerdrUsageTotal{Prompts: 2599, Sessions: 265, ActiveDays: 117, Tokens: 211}) {
		t.Errorf("total %+v", p.Total)
	}
	wantDays := []HerdrUsageDay{{Date: "2026-11-25", Tokens: 100}, {Date: "2026-11-26", Tokens: 23}}
	if !slices.Equal(p.Days, wantDays) {
		t.Errorf("days %+v", p.Days)
	}
	wantLimits := []HerdrUsageLimit{
		{Label: "Rolling (5h)", Title: "Session", Percent: 0.05, ResetsAt: "2026-12-01T13:00:44.000Z"},
		{Label: "Weekly (7-day)", Title: "Custom", Percent: 0.09, ResetsAt: "2026-12-07T00:00:00.000Z"},
		{Label: "Monthly", Title: "Monthly", Percent: 0.52, ResetsAt: "2026-12-12T09:44:33.000Z"},
	}
	if !slices.Equal(p.Limits, wantLimits) {
		t.Errorf("limits %+v", p.Limits)
	}
	wantModels := []HerdrUsageModel{
		{Name: "bravo", Tokens: 100}, {Name: "echo", Tokens: 50}, {Name: "charlie", Tokens: 30},
		{Name: "foxtrot", Tokens: 20}, {Name: "alpha", Tokens: 10},
	}
	if !slices.Equal(p.TopModels, wantModels) {
		t.Errorf("top models %+v", p.TopModels)
	}
	// The phone gets no account name and no raw model map.
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"accountName", "accounts", "modelUsage", "me@example.com"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the wire holds %q: %s", secret, raw)
		}
	}
}

func TestHerdrUsageKeepsTheNewestDays(t *testing.T) {
	r := herdrUsageRecord{SchemaVersion: 1, ID: "opencode", Name: "OpenCode"}
	for i := 1; i <= 9; i++ {
		r.RecentDays = append(r.RecentDays, herdrUsageDayRecord{
			Date: fmt.Sprintf("2026-11-%02d", i), MessageCount: int64(i),
		})
	}
	p := herdrUsageProvider(r)
	want := []HerdrUsageDay{
		{Date: "2026-11-03", Tokens: 3},
		{Date: "2026-11-04", Tokens: 4},
		{Date: "2026-11-05", Tokens: 5},
		{Date: "2026-11-06", Tokens: 6},
		{Date: "2026-11-07", Tokens: 7},
		{Date: "2026-11-08", Tokens: 8},
		{Date: "2026-11-09", Tokens: 9},
	}
	if !slices.Equal(p.Days, want) {
		t.Errorf("days %+v", p.Days)
	}
	if p.Week.Tokens != 42 {
		t.Errorf("week %d", p.Week.Tokens)
	}
}

func TestHerdrUsageTitle(t *testing.T) {
	cases := []struct{ label, want string }{
		{"Monthly", "Monthly"},
		{"Monthly (30-day)", "Monthly"},
		{"30-day", "Monthly"},
		{"Weekly (7-day)", "Weekly"},
		{"Seven day", "Weekly"},
		{"5h window", "Session"},
		{"Rolling (5h)", "Session"},
		{"Session (5-hour)", "Session"},
		{"45 min", "Session"},
		{"Credits", "Credits"},
		{"Something (with note)", "Something"},
		{"Foo (bar) baz (qux)", "Foo baz"},
		{"(only a note)", "Limit"},
		{"", "Limit"},
	}
	for _, c := range cases {
		if got := herdrUsageTitle(c.label); got != c.want {
			t.Errorf("%q: %q, want %q", c.label, got, c.want)
		}
	}
}

func TestHerdrUsageKeep(t *testing.T) {
	cases := []struct {
		name string
		r    herdrUsageRecord
		want bool
	}{
		{"empty", herdrUsageRecord{}, false},
		{"prompts", herdrUsageRecord{TotalPrompts: 1}, true},
		{"sessions", herdrUsageRecord{TotalSessions: 1}, true},
		{"active days", herdrUsageRecord{ActiveDays: 1}, true},
		{"today prompts", herdrUsageRecord{TodayPrompts: 1}, true},
		{"today sessions", herdrUsageRecord{TodaySessions: 1}, true},
		{"limits", herdrUsageRecord{Limits: []herdrUsageLimitRecord{{Label: "Weekly"}}}, true},
		{"ready with a plan", herdrUsageRecord{Ready: true, TierLabel: "Go"}, true},
		{"ready without a plan", herdrUsageRecord{Ready: true}, false},
		{"plan without ready", herdrUsageRecord{TierLabel: "Go"}, false},
	}
	for _, c := range cases {
		if got := herdrUsageKeep(c.r); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// usageRecord writes a record with the name and the prompts of a provider.
func usageRecord(id, name string, prompts int64) string {
	return fmt.Sprintf(`{"schemaVersion":1,"id":%q,"name":%q,"totalPrompts":%d}`, id, name, prompts)
}

func TestLoadHerdrUsageHidesDisabledProviders(t *testing.T) {
	usage, shell := t.TempDir(), filepath.Join(t.TempDir(), "shell.json")
	for _, id := range []string{"alpha", "bravo", "charlie"} {
		writeHerdrUsageFile(t, usage, id+".json", usageRecord(id, strings.ToUpper(id[:1])+id[1:], 1))
	}
	if err := os.WriteFile(shell, []byte(`{"bar":{"layout":{"left":[{"id":"omarchy.menu"}],`+
		`"right":[{"id":"omarchy.agents","providers":{"bravo":{"enabled":false},"charlie":{"enabled":true}}}]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadHerdrUsage(usage, shell, filepath.Join(t.TempDir(), "order.json"))
	if ids := usageIDs(got); !slices.Equal(ids, []string{"alpha", "charlie"}) {
		t.Errorf("providers %v", ids)
	}
}

func TestLoadHerdrUsageOrder(t *testing.T) {
	usage, order := t.TempDir(), filepath.Join(t.TempDir(), "order.json")
	for _, p := range [][2]string{{"alpha", "Alpha"}, {"bravo", "Bravo"}, {"charlie", "Charlie"}, {"zed", "Zed"}, {"aardvark", "Aardvark"}} {
		writeHerdrUsageFile(t, usage, p[0]+".json", usageRecord(p[0], p[1], 1))
	}
	if err := os.WriteFile(order, []byte(`["charlie"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := loadHerdrUsage(usage, filepath.Join(t.TempDir(), "shell.json"), order)
	if ids := usageIDs(got); !slices.Equal(ids, []string{"charlie", "aardvark", "alpha", "bravo", "zed"}) {
		t.Errorf("providers %v", ids)
	}
}

func TestLoadHerdrUsageSkipsBadRecords(t *testing.T) {
	usage := t.TempDir()
	writeHerdrUsageFile(t, usage, "good.json", usageRecord("good", "Good", 1))
	writeHerdrUsageFile(t, usage, "old.json", `{"schemaVersion":2,"id":"old","totalPrompts":1}`)
	writeHerdrUsageFile(t, usage, "malformed.json", `{"schemaVersion":1,`)
	writeHerdrUsageFile(t, usage, "empty.json", `{"schemaVersion":1,"id":"","totalPrompts":1}`)
	writeHerdrUsageFile(t, usage, "notes.txt", `not a record`)
	writeHerdrUsageFile(t, usage, "large.json", strings.Repeat(" ", herdrUsageMaxFile+1))
	if err := os.MkdirAll(filepath.Join(usage, "folder.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := loadHerdrUsage(usage, filepath.Join(t.TempDir(), "shell.json"), filepath.Join(t.TempDir(), "order.json"))
	if ids := usageIDs(got); !slices.Equal(ids, []string{"good"}) {
		t.Errorf("providers %v", ids)
	}
}

func TestLoadHerdrUsageMissingDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	got := loadHerdrUsage(missing, missing, missing)
	if got == nil || len(got) != 0 {
		t.Fatalf("providers %v", got)
	}
}

func TestHerdrUsageDaemonReadsPaths(t *testing.T) {
	state, configDir := t.TempDir(), t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", configDir)
	writeHerdrUsageFile(t, filepath.Join(state, "omarchy", "agents", "usage"), "opencode.json",
		usageRecord("opencode", "OpenCode", 1))
	d := &Daemon{cfg: &config.Config{Herdr: true}}
	if got := d.herdrUsage(); len(got) != 1 || got[0].ID != "opencode" {
		t.Fatalf("providers %+v", got)
	}
	d.cfg.Herdr = false
	if got := d.herdrUsage(); len(got) != 0 {
		t.Errorf("feature off: %+v", got)
	}
}

func TestHerdrStatePacketUsage(t *testing.T) {
	d := &Daemon{cfg: &config.Config{Herdr: true}}
	var body map[string]any
	if err := herdrStatePacket(d.herdrViewLocked()).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["usage"] != true {
		t.Errorf("usage %v", body["usage"])
	}
	d.cfg.Herdr = false
	if err := herdrStatePacket(d.herdrViewLocked()).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["usage"] != false {
		t.Errorf("usage off %v", body["usage"])
	}
}

func TestHerdrUsageAnswer(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	writeHerdrUsageFile(t, filepath.Join(state, "omarchy", "agents", "usage"), "opencode.json",
		usageRecord("opencode", "OpenCode", 1))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	desk, phone, _, _ := linkPair(t, ctx)
	d := herdrDaemon(ctx, "")
	dev := &Device{ID: "phone1", Paired: true}
	answers := herdrAnswers(t, phone)
	// herdr_control is false, and the usage read still works.
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "usage", "request": 3}))
	a := nextAnswer(t, answers)
	providers, ok := a["providers"].([]any)
	if a["kind"] != "usage" || a["request"] != 3.0 || !ok || len(providers) != 1 {
		t.Fatalf("answer %v", a)
	}
	first, ok := providers[0].(map[string]any)
	if !ok || first["id"] != "opencode" || first["name"] != "OpenCode" {
		t.Fatalf("provider %v", providers[0])
	}

	// With herdr off, the device gets an empty list and an error.
	d.cfg.Herdr = false
	d.handleHerdr(dev, desk, proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "usage", "request": 4}))
	a = nextAnswer(t, answers)
	if a["kind"] != "usage" || a["request"] != 4.0 || a["error"] == nil {
		t.Fatalf("off answer %v", a)
	}
	if providers, ok := a["providers"].([]any); !ok || len(providers) != 0 {
		t.Fatalf("off providers %v", a["providers"])
	}
}

// usageIDs returns the provider IDs in order.
func usageIDs(providers []HerdrUsageProvider) []string {
	ids := make([]string, 0, len(providers))
	for _, p := range providers {
		ids = append(ids, p.ID)
	}
	return ids
}
