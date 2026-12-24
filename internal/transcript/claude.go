package transcript

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// claudeRecord is one line of a Claude Code log.
type claudeRecord struct {
	Type       string `json:"type"`
	Subtype    string `json:"subtype"`
	UUID       string `json:"uuid"`
	Parent     string `json:"parentUuid"`
	Logical    string `json:"logicalParentUuid"`
	Meta       bool   `json:"isMeta"`
	Sidechain  bool   `json:"isSidechain"`
	Compact    bool   `json:"isCompactSummary"`
	APIError   bool   `json:"isApiErrorMessage"`
	Cwd        string `json:"cwd"`
	Attachment struct {
		Type   string          `json:"type"`
		Mode   string          `json:"commandMode"`
		Prompt json.RawMessage `json:"prompt"`
	} `json:"attachment"`
	Message struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Result json.RawMessage `json:"toolUseResult"`
}

type claudeBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	UseID   string          `json:"tool_use_id"`
	Error   bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

// claudeResult is the result of a tool call.
type claudeResult struct {
	text           string
	failed         bool
	added, removed int
	counted        bool
}

// claudeHomes returns the folders where Claude Code can keep its logs. An
// account of the Omarchy agents panel has its own folder.
func claudeHomes() []string {
	home, _ := os.UserHomeDir()
	homes := []string{filepath.Join(home, ".claude")}
	if p := os.Getenv("CLAUDE_CONFIG_DIR"); p != "" {
		homes = append(homes, p)
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	raw, err := os.ReadFile(filepath.Join(state, "omarchy", "agents", "accounts", "claude.json"))
	if err != nil {
		return homes
	}
	var file struct {
		Accounts []struct {
			Home string `json:"home"`
		} `json:"accounts"`
	}
	if json.Unmarshal(raw, &file) == nil {
		for _, a := range file.Accounts {
			if filepath.IsAbs(a.Home) {
				homes = append(homes, a.Home)
			}
		}
	}
	return homes
}

// claudeLog finds the log of the session. Its folder has the name of the
// project folder at the start of the session, which the agent can leave,
// so claudeLog looks in each project.
func claudeLog(id string) (string, error) {
	best, newest := "", int64(-1)
	for _, home := range claudeHomes() {
		dirs, err := os.ReadDir(filepath.Join(home, "projects"))
		if err != nil {
			continue
		}
		for _, d := range dirs {
			p := filepath.Join(home, "projects", d.Name(), id+".jsonl")
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.ModTime().UnixNano() > newest {
				best, newest = p, fi.ModTime().UnixNano()
			}
		}
	}
	if best == "" {
		return "", ErrNone
	}
	return best, nil
}

func readClaude(id string, o Options) (Thread, error) {
	path, err := claudeLog(id)
	if err != nil {
		return Thread{}, err
	}
	return readTail(path, o.Max, func(lines [][]byte, cut bool) []Item { return claudeItems(lines, o.Dir) })
}

func claudeItems(lines [][]byte, dir string) []Item {
	var recs []claudeRecord
	for _, l := range lines {
		// Most lines are records that have no place in the conversation.
		if !bytes.Contains(l, []byte(`"parentUuid"`)) {
			continue
		}
		var r claudeRecord
		if json.Unmarshal(l, &r) != nil || r.UUID == "" || r.Sidechain {
			continue
		}
		recs = append(recs, r)
	}
	on := claudeChain(recs)
	results := map[string]claudeResult{}
	for _, r := range recs {
		if r.Type == "user" {
			for _, b := range claudeBlocks(r.Message.Content) {
				if b.Type == "tool_result" {
					results[b.UseID] = claudeToolResult(b, r.Result)
				}
			}
		}
	}
	var items []Item
	for i, r := range recs {
		if !on[i] {
			continue
		}
		switch r.Type {
		case "user":
			for _, it := range claudePrompt(r) {
				// The output of a shell command that the user ran with ! is
				// the next record.
				if n := len(items) - 1; it.Name == "Output" && n >= 0 && items[n].Name == "Shell" && items[n].Result == "" {
					items[n].Result = it.Result
					continue
				}
				items = append(items, it)
			}
		case "attachment":
			// A prompt that the user sent while the agent worked.
			if r.Attachment.Type == "queued_command" && r.Attachment.Mode == "prompt" {
				if it, ok := claudeUserText(r.UUID, r.Attachment.Prompt); ok {
					items = append(items, it)
				}
			}
		case "system":
			if r.Subtype == "compact_boundary" {
				items = append(items, Item{Kind: KindNote, ID: r.UUID, Text: "The agent summarized the conversation"})
			}
		case "assistant":
			items = append(items, claudeAnswer(r, results, dir)...)
		}
	}
	return items
}

// claudeChain returns the records of the current conversation. Each record
// names its parent. After the user goes back to an earlier prompt, the log
// keeps the old answers, but the chain from the last record skips them.
func claudeChain(recs []claudeRecord) map[int]bool {
	on := map[int]bool{}
	if len(recs) == 0 {
		return on
	}
	at := make(map[string]int, len(recs))
	for i, r := range recs {
		at[r.UUID] = i
	}
	messages := map[string]bool{}
	first := len(recs) - 1
	for i := first; !on[i]; {
		on[i] = true
		first = min(first, i)
		if recs[i].Type == "assistant" {
			messages[recs[i].Message.ID] = true
		}
		parent := recs[i].Parent
		if parent == "" {
			parent = recs[i].Logical
		}
		if parent == "" {
			break
		}
		next, ok := at[parent]
		if !ok {
			// The parent is older than the part, or the log does not have
			// it. The chain cannot check the records before this one.
			for j := range first {
				on[j] = true
			}
			break
		}
		i = next
	}
	// The parallel tool calls of one message are not all in the chain.
	for i, r := range recs {
		if r.Type == "assistant" && r.Message.ID != "" && messages[r.Message.ID] {
			on[i] = true
		}
	}
	return on
}

func claudeBlocks(raw json.RawMessage) []claudeBlock {
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var blocks []claudeBlock
	_ = json.Unmarshal(raw, &blocks)
	return blocks
}

var (
	commandName = regexp.MustCompile(`(?s)<command-name>\s*(.*?)\s*</command-name>`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>\s*(.*?)\s*</command-args>`)
	shellInput  = regexp.MustCompile(`(?s)^<bash-input>(.*?)</bash-input>`)
	shellOutput = regexp.MustCompile(`(?s)<bash-(?:stdout|stderr)>(.*?)</bash-(?:stdout|stderr)>`)
	toolError   = regexp.MustCompile(`</?tool_use_error>`)
	reminder    = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
)

func claudePrompt(r claudeRecord) []Item {
	if r.Meta || r.Compact {
		return nil
	}
	it, ok := claudeUserText(r.UUID, r.Message.Content)
	if !ok {
		return nil
	}
	return []Item{it}
}

// claudeUserText returns the item of a user record. Claude Code also
// writes its own messages to the agent as user records, in tags, and they
// give no item.
func claudeUserText(id string, raw json.RawMessage) (Item, bool) {
	s := text(raw)
	pictures := 0
	if s == "" {
		var parts []string
		for _, b := range claudeBlocks(raw) {
			switch b.Type {
			case "text":
				parts = append(parts, b.Text)
			case "image", "document":
				pictures++
			}
		}
		s = strings.Join(parts, "\n")
	}
	s = strings.TrimSpace(reminder.ReplaceAllString(s, ""))
	switch {
	case s == "" && pictures == 0:
		return Item{}, false
	case strings.HasPrefix(s, "[Request interrupted by user"):
		return Item{Kind: KindNote, ID: id, Text: "Interrupted"}, true
	case strings.HasPrefix(s, "<command-"):
		m := commandName.FindStringSubmatch(s)
		if m == nil {
			return Item{}, false
		}
		whole := s
		s = "/" + strings.TrimPrefix(m[1], "/")
		if a := commandArgs.FindStringSubmatch(whole); a != nil && a[1] != "" {
			s += " " + a[1]
		}
	case strings.HasPrefix(s, "<bash-input>"):
		if m := shellInput.FindStringSubmatch(s); m != nil {
			return Item{Kind: KindTool, ID: id, Name: "Shell", Input: m[1], State: StateDone}, true
		}
		return Item{}, false
	case strings.HasPrefix(s, "<bash-std"):
		var out []string
		for _, m := range shellOutput.FindAllStringSubmatch(s, -1) {
			if m[1] != "" {
				out = append(out, m[1])
			}
		}
		if len(out) == 0 {
			return Item{}, false
		}
		return Item{Kind: KindTool, ID: id, Name: "Output", Result: strings.Join(out, "\n"), State: StateDone}, true
	case strings.HasPrefix(s, "<local-command-"), strings.HasPrefix(s, "<task-notification"), strings.HasPrefix(s, "<teammate-message"):
		return Item{}, false
	}
	return Item{Kind: KindPrompt, ID: id, Text: s, Files: images(pictures)}, true
}

func claudeAnswer(r claudeRecord, results map[string]claudeResult, dir string) []Item {
	var items []Item
	for i, b := range claudeBlocks(r.Message.Content) {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) == "" || (r.Message.Model == "<synthetic>" && !r.APIError) {
				continue
			}
			it := Item{Kind: KindText, ID: r.UUID + "/" + strconv.Itoa(i), Text: b.Text}
			if r.APIError {
				it.Kind, it.State = KindNote, StateFailed
			}
			items = append(items, it)
		case "tool_use":
			it := Item{ID: b.ID, State: StateRunning}
			it.describe(b.Name, parseArgs(b.Input), dir)
			if res, ok := results[b.ID]; ok {
				it.State = StateDone
				it.Result = res.text
				if res.failed {
					it.State = StateFailed
					it.Added, it.Removed = 0, 0
				} else if it.Path != "" {
					// The result of an edit repeats the file. The counts tell it.
					it.Result = ""
					if res.counted {
						it.Added, it.Removed = res.added, res.removed
					}
				} else if it.Name == "Plan" {
					it.Result = ""
				}
			}
			items = append(items, it)
		}
	}
	return items
}

func claudeToolResult(b claudeBlock, structured json.RawMessage) claudeResult {
	res := claudeResult{failed: b.Error}
	if s := text(b.Content); s != "" {
		res.text = s
	} else {
		var parts []string
		for _, c := range claudeBlocks(b.Content) {
			switch c.Type {
			case "text":
				parts = append(parts, c.Text)
			case "image":
				parts = append(parts, "[image]")
			}
		}
		res.text = strings.Join(parts, "\n")
	}
	res.text = strings.TrimSpace(reminder.ReplaceAllString(toolError.ReplaceAllString(res.text, ""), ""))
	var edit struct {
		Patch []struct {
			Lines []string `json:"lines"`
		} `json:"structuredPatch"`
	}
	if len(structured) > 0 && structured[0] == '{' && json.Unmarshal(structured, &edit) == nil && len(edit.Patch) > 0 {
		res.counted = true
		for _, h := range edit.Patch {
			for _, l := range h.Lines {
				if strings.HasPrefix(l, "+") {
					res.added++
				} else if strings.HasPrefix(l, "-") {
					res.removed++
				}
			}
		}
	}
	return res
}
