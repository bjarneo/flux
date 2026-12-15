package core

// The AI agent usage of the Omarchy agents panel, as the phone sees it.
// The panel writes one JSON record per provider to the state folder.
// A record can hold the name of an account, so fluxd sends only the
// counters, the limits, and the ids of the models.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// herdrUsageMaxFile is the largest record that fluxd reads. A record has a
// few kilobytes, so a larger file is not a record.
const herdrUsageMaxFile = 1 << 20

// herdrUsageTopModels is the number of models that the phone gets.
const herdrUsageTopModels = 5

// herdrUsageDays is the number of recent days that the phone gets.
const herdrUsageDays = 7

// HerdrUsageProvider is one AI agent provider's usage as the phone sees it.
type HerdrUsageProvider struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Tier      string            `json:"tier"`
	Status    string            `json:"status"`
	AuthHelp  string            `json:"authHelp"`
	Scope     string            `json:"scope"`
	Limits    []HerdrUsageLimit `json:"limits"`
	Stale     bool              `json:"stale"`
	FetchedAt int64             `json:"fetchedAt"`
	UpdatedAt string            `json:"updatedAt"`
	Today     HerdrUsageToday   `json:"today"`
	Week      HerdrUsageWeek    `json:"week"`
	Total     HerdrUsageTotal   `json:"total"`
	Days      []HerdrUsageDay   `json:"days"`
	TopModels []HerdrUsageModel `json:"topModels"`
}

// HerdrUsageLimit is one rate limit of a provider. Percent is a fraction
// from 0 to 1.
type HerdrUsageLimit struct {
	Label    string  `json:"label"`
	Title    string  `json:"title"`
	Percent  float64 `json:"percent"`
	ResetsAt string  `json:"resetsAt"`
}

// HerdrUsageToday counts the prompts, the sessions, and the tokens of
// today.
type HerdrUsageToday struct {
	Prompts  int64 `json:"prompts"`
	Sessions int64 `json:"sessions"`
	Tokens   int64 `json:"tokens"`
}

// HerdrUsageWeek sums the tokens of the recent days.
type HerdrUsageWeek struct {
	Tokens int64 `json:"tokens"`
}

// HerdrUsageTotal counts all time.
type HerdrUsageTotal struct {
	Prompts    int64 `json:"prompts"`
	Sessions   int64 `json:"sessions"`
	ActiveDays int64 `json:"activeDays"`
	Tokens     int64 `json:"tokens"`
}

// HerdrUsageDay is the tokens of one day.
type HerdrUsageDay struct {
	Date   string `json:"date"`
	Tokens int64  `json:"tokens"`
}

// HerdrUsageModel is the tokens that one model used.
type HerdrUsageModel struct {
	Name   string `json:"name"`
	Tokens int64  `json:"tokens"`
}

// herdrUsageRecord is the record of one provider as the panel writes it.
// The fields that the phone does not get, such as the accounts, stay out
// of it.
type herdrUsageRecord struct {
	SchemaVersion int                              `json:"schemaVersion"`
	ID            string                           `json:"id"`
	Name          string                           `json:"name"`
	TierLabel     string                           `json:"tierLabel"`
	Status        string                           `json:"usageStatusText"`
	AuthHelp      string                           `json:"authHelpText"`
	Scope         string                           `json:"scope"`
	Ready         bool                             `json:"ready"`
	Limits        []herdrUsageLimitRecord          `json:"limits"`
	Stale         bool                             `json:"limitsStale"`
	FetchedAt     int64                            `json:"limitsFetchedAt"`
	UpdatedAt     string                           `json:"updatedAt"`
	TodayPrompts  int64                            `json:"todayPrompts"`
	TodaySessions int64                            `json:"todaySessions"`
	TodayTokens   int64                            `json:"todayTotalTokens"`
	RecentDays    []herdrUsageDayRecord            `json:"recentDays"`
	TotalPrompts  int64                            `json:"totalPrompts"`
	TotalSessions int64                            `json:"totalSessions"`
	ActiveDays    int64                            `json:"activeDays"`
	ModelUsage    map[string]herdrUsageModelRecord `json:"modelUsage"`
}

// herdrUsageLimitRecord is one limit in a record. Title is optional, and
// the panel derives it from the label when it is empty.
type herdrUsageLimitRecord struct {
	Label    string  `json:"label"`
	Title    string  `json:"title"`
	Percent  float64 `json:"percent"`
	ResetsAt string  `json:"resetsAt"`
}

// herdrUsageDayRecord is one day of a record.
type herdrUsageDayRecord struct {
	Date         string `json:"date"`
	MessageCount int64  `json:"messageCount"`
}

// herdrUsageModelRecord is the usage of one model in a record.
type herdrUsageModelRecord struct {
	InputTokens              int64 `json:"inputTokens"`
	OutputTokens             int64 `json:"outputTokens"`
	CacheReadInputTokens     int64 `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64 `json:"cacheCreationInputTokens"`
}

// herdrUsagePaths returns the folder of the records, the shell settings,
// and the order file of the panel.
func herdrUsagePaths() (dir, shell, order string) {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, _ := os.UserHomeDir()
		state = filepath.Join(home, ".local", "state")
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, _ := os.UserHomeDir()
		config = filepath.Join(home, ".config")
	}
	agents := filepath.Join(state, "omarchy", "agents")
	return filepath.Join(agents, "usage"), filepath.Join(config, "omarchy", "shell.json"), filepath.Join(agents, "order.json")
}

// herdrUsage returns the providers of the Omarchy agents panel for a
// phone. It returns an empty list when herdr is off.
func (d *Daemon) herdrUsage() []HerdrUsageProvider {
	d.mu.Lock()
	enabled := d.cfg.Herdr
	d.mu.Unlock()
	if !enabled {
		return []HerdrUsageProvider{}
	}
	usage, shell, order := herdrUsagePaths()
	return loadHerdrUsage(usage, shell, order)
}

// loadHerdrUsage reads the records and the settings of the panel and
// returns the providers for the wire. It never fails: a missing folder
// gives an empty list.
func loadHerdrUsage(dir, shellPath, orderPath string) []HerdrUsageProvider {
	enabled := readHerdrUsageEnabled(shellPath)
	records := readHerdrUsageRecords(dir)
	providers := make([]HerdrUsageProvider, 0, len(records))
	for _, r := range records {
		if !herdrUsageKeep(r) {
			continue
		}
		if on, known := enabled[r.ID]; known && !on {
			continue
		}
		providers = append(providers, herdrUsageProvider(r))
	}
	herdrUsageSort(providers, readHerdrUsageOrder(orderPath))
	return providers
}

// readHerdrUsageRecords reads each record of the folder. It skips a
// record with another schema, a malformed record, and a file over the
// limit. A missing folder gives no records.
func readHerdrUsageRecords(dir string) []herdrUsageRecord {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []herdrUsageRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() > herdrUsageMaxFile {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || len(raw) > herdrUsageMaxFile {
			continue
		}
		var r herdrUsageRecord
		if json.Unmarshal(raw, &r) != nil || r.SchemaVersion != 1 || r.ID == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// readHerdrUsageEnabled reads the enabled flags of the panel from the
// shell settings. A provider with no entry is enabled.
func readHerdrUsageEnabled(path string) map[string]bool {
	out := map[string]bool{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var shell struct {
		Bar struct {
			Layout map[string][]json.RawMessage `json:"layout"`
		} `json:"bar"`
	}
	if json.Unmarshal(raw, &shell) != nil {
		return out
	}
	for _, items := range shell.Bar.Layout {
		for _, raw := range items {
			var item struct {
				ID        string `json:"id"`
				Providers map[string]struct {
					Enabled *bool `json:"enabled"`
				} `json:"providers"`
			}
			if json.Unmarshal(raw, &item) != nil || item.ID != "omarchy.agents" {
				continue
			}
			for id, provider := range item.Providers {
				out[id] = provider.Enabled == nil || *provider.Enabled
			}
		}
	}
	return out
}

// readHerdrUsageOrder reads the order of the providers. A malformed file
// gives no order.
func readHerdrUsageOrder(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var ids []string
	if json.Unmarshal(raw, &ids) != nil {
		return nil
	}
	return ids
}

// herdrUsageKeep reports whether the panel shows the record. All-time
// counts keep a quiet day from hiding a provider, and a signed-in
// provider with a plan shows before its first numbers arrive.
func herdrUsageKeep(r herdrUsageRecord) bool {
	return r.TotalPrompts > 0 || r.TotalSessions > 0 || r.ActiveDays > 0 ||
		r.TodayPrompts > 0 || r.TodaySessions > 0 || len(r.Limits) > 0 ||
		r.Ready && r.TierLabel != ""
}

// herdrUsageProvider converts a record for the wire and sums its tokens.
func herdrUsageProvider(r herdrUsageRecord) HerdrUsageProvider {
	p := HerdrUsageProvider{
		ID: r.ID, Name: r.Name, Tier: r.TierLabel, Status: r.Status,
		AuthHelp: r.AuthHelp, Scope: r.Scope, Stale: r.Stale,
		FetchedAt: r.FetchedAt, UpdatedAt: r.UpdatedAt,
		Today:  HerdrUsageToday{Prompts: r.TodayPrompts, Sessions: r.TodaySessions, Tokens: r.TodayTokens},
		Total:  HerdrUsageTotal{Prompts: r.TotalPrompts, Sessions: r.TotalSessions, ActiveDays: r.ActiveDays},
		Limits: make([]HerdrUsageLimit, 0, len(r.Limits)),
		Days:   make([]HerdrUsageDay, 0, min(len(r.RecentDays), herdrUsageDays)),
	}
	for _, l := range r.Limits {
		title := l.Title
		if title == "" {
			title = herdrUsageTitle(l.Label)
		}
		p.Limits = append(p.Limits, HerdrUsageLimit{Label: l.Label, Title: title, Percent: l.Percent, ResetsAt: l.ResetsAt})
	}
	days := r.RecentDays
	if len(days) > herdrUsageDays {
		days = days[len(days)-herdrUsageDays:]
	}
	for _, d := range days {
		p.Days = append(p.Days, HerdrUsageDay{Date: d.Date, Tokens: d.MessageCount})
		p.Week.Tokens += d.MessageCount
	}
	var models []HerdrUsageModel
	for name, m := range r.ModelUsage {
		tokens := m.InputTokens + m.OutputTokens + m.CacheReadInputTokens + m.CacheCreationInputTokens
		p.Total.Tokens += tokens
		models = append(models, HerdrUsageModel{Name: name, Tokens: tokens})
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Tokens != models[j].Tokens {
			return models[i].Tokens > models[j].Tokens
		}
		return models[i].Name < models[j].Name
	})
	if len(models) > herdrUsageTopModels {
		models = models[:herdrUsageTopModels]
	}
	p.TopModels = models
	if p.TopModels == nil {
		p.TopModels = []HerdrUsageModel{}
	}
	return p
}

// herdrUsageSort orders the providers as the panel does. The order file
// names the first providers, and the rest follow in name order.
func herdrUsageSort(providers []HerdrUsageProvider, order []string) {
	rank := map[string]int{}
	for i, id := range order {
		if _, known := rank[id]; !known {
			rank[id] = i
		}
	}
	at := func(p HerdrUsageProvider) int {
		if i, known := rank[p.ID]; known {
			return i
		}
		return len(order)
	}
	sort.SliceStable(providers, func(i, j int) bool {
		ri, rj := at(providers[i]), at(providers[j])
		if ri != rj {
			return ri < rj
		}
		if providers[i].Name != providers[j].Name {
			return providers[i].Name < providers[j].Name
		}
		return providers[i].ID < providers[j].ID
	})
}

// herdrUsageParen matches the part of a label in parentheses.
var herdrUsageParen = regexp.MustCompile(`\([^)]*\)`)

// herdrUsageHours matches a duration in hours, for example "5h" or
// "5-hour".
var herdrUsageHours = regexp.MustCompile(`(\d+)\s*-?\s*h(our)?\b`)

// herdrUsageMinutes matches a duration in minutes, for example "30m" or
// "30 minutes".
var herdrUsageMinutes = regexp.MustCompile(`(\d+)\s*-?\s*m(in(ute)?s?)?\b`)

// herdrUsageTitle returns the window title of a limit, as the panel
// names it.
func herdrUsageTitle(label string) string {
	text := strings.ToLower(label)
	switch {
	case strings.Contains(text, "month"), strings.Contains(text, "30-day"):
		return "Monthly"
	case strings.Contains(text, "week"), strings.Contains(text, "7-day"), strings.Contains(text, "seven"):
		return "Weekly"
	case strings.Contains(text, "session"), herdrUsageSpan(text) > 0:
		return "Session"
	}
	plain := strings.Join(strings.Fields(herdrUsageParen.ReplaceAllString(label, " ")), " ")
	if plain == "" {
		return "Limit"
	}
	return plain
}

// herdrUsageSpan returns the length of a window in milliseconds that the
// label names, or 0.
func herdrUsageSpan(text string) int64 {
	if m := herdrUsageHours.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n * 3600 * 1000
	}
	if m := herdrUsageMinutes.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n * 60 * 1000
	}
	return 0
}
