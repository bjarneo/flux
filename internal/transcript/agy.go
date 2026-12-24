package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// agyRecord is one line of a log of the Antigravity CLI.
type agyRecord struct {
	Step    int    `json:"step_index"`
	Source  string `json:"source"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Content string `json:"content"`
	Error   string `json:"error"`
	Calls   []struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"tool_calls"`
}

// agyLog finds the log of the session. The full log has the whole
// answers, and the other log cuts the long ones.
func agyLog(id string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
	for _, name := range []string{"transcript_full.jsonl", "transcript.jsonl"} {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", ErrNone
}

func readAgy(id string, o Options) (Thread, error) {
	path, err := agyLog(id)
	if err != nil {
		return Thread{}, err
	}
	return readTail(path, o.Max, func(lines [][]byte, cut bool) []Item { return agyItems(lines, o.Dir) })
}

var (
	agyRequest = regexp.MustCompile(`(?s)<USER_REQUEST>\n?(.*?)\n?</USER_REQUEST>`)
	agyImages  = regexp.MustCompile(`The user has uploaded (\d+) image`)
	// agyTimes are the first lines of a tool result.
	agyTimes = regexp.MustCompile(`^(?:(?:Created|Completed) At: [^\n]*\n)+`)
	agyExit  = regexp.MustCompile(`^Command exited with code (\d+)\.\s*(?:Command output:[ \t]*\n?)?`)
	agyFile  = regexp.MustCompile(`^Showing lines \d+-\d+ of \d+\n?`)
)

// agyItems returns the items of the log. The results of the tool calls
// follow the answer that made the calls, in the order of the calls.
func agyItems(lines [][]byte, dir string) []Item {
	var items []Item
	var open []int // the calls that wait for a result
	for _, l := range lines {
		var r agyRecord
		if len(l) == 0 || json.Unmarshal(l, &r) != nil {
			continue
		}
		id := strconv.Itoa(r.Step)
		switch r.Type {
		case "USER_INPUT":
			m := agyRequest.FindStringSubmatch(r.Content)
			if m == nil {
				continue
			}
			n := 0
			if c := agyImages.FindStringSubmatch(r.Content); c != nil {
				n, _ = strconv.Atoi(c[1])
			}
			open = nil
			if strings.TrimSpace(m[1]) != "" || n > 0 {
				items = append(items, Item{Kind: KindPrompt, ID: id, Text: m[1], Files: images(n)})
			}
		case "PLANNER_RESPONSE":
			if strings.TrimSpace(r.Content) != "" {
				items = append(items, Item{Kind: KindText, ID: id, Text: r.Content})
			}
			open = nil
			for i, c := range r.Calls {
				it := Item{ID: id + "/" + strconv.Itoa(i), State: StateRunning}
				it.describe(c.Name, parseArgs(c.Args), dir)
				open = append(open, len(items))
				items = append(items, it)
			}
			if r.Status == "ERROR" && r.Error != "" {
				items = append(items, Item{Kind: KindNote, ID: id + "/error", Text: r.Error, State: StateFailed})
			}
		case "GENERIC":
			if len(open) == 0 {
				continue
			}
			it := &items[open[0]]
			open = open[1:]
			it.agyResult(r)
		case "CHECKPOINT":
			items = append(items, Item{Kind: KindNote, ID: id, Text: "The agent summarized the conversation"})
		}
	}
	return items
}

func (it *Item) agyResult(r agyRecord) {
	out := agyTimes.ReplaceAllString(r.Content, "")
	it.State = StateDone
	if r.Status == "RUNNING" {
		// The command did not end in its wait time, and agy goes on. The
		// log never tells the end of this call.
		it.Note = "Runs in the background"
		return
	}
	if r.Status == "ERROR" {
		it.State = StateFailed
		if r.Error != "" && !strings.Contains(out, r.Error) {
			out = r.Error + "\n" + out
		}
	}
	if m := agyExit.FindStringSubmatch(out); m != nil {
		out = strings.TrimPrefix(out, m[0])
		if m[1] != "0" {
			it.State = StateFailed
		}
	}
	it.Result = agyFile.ReplaceAllString(out, "")
	if it.State == StateFailed {
		it.Added, it.Removed = 0, 0
	} else if it.Path != "" || it.Name == "Plan" {
		it.Result = ""
	}
}
