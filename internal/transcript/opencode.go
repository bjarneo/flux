package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// opencodeTimeout limits a query of the OpenCode database.
const opencodeTimeout = 5 * time.Second

// opencodeDB returns the database where OpenCode keeps all sessions.
func opencodeDB() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "opencode", "opencode.db")
}

// opencodeQuery gets the last messages of a session with their parts. It
// names each field, because a message can hold a picture as text. The
// limits of the texts keep the answer small. The messages that OpenCode
// writes to the agent have other types, and the query skips them.
//
// %[1]s is the session ID, which has only letters, digits, and an
// underscore. %[2]d is the number of messages.
const opencodeQuery = `
with m as (
  select id, type, seq, data from session_message
  where session_id = '%[1]s' and type in ('user', 'assistant', 'compaction')
  order by seq desc limit %[2]d
)
select m.id as id, m.type as type, m.seq as seq,
  substr(json_extract(m.data, '$.text'), 1, 65536) as text,
  json_array_length(m.data, '$.files') as files,
  json_extract(m.data, '$.error.message') as error,
  p.ordinal as ord, p.type as ptype,
  substr(json_extract(p.data, '$.text'), 1, 65536) as ptext,
  json_extract(p.data, '$.name') as name,
  json_extract(p.data, '$.state.status') as status,
  json_extract(p.data, '$.state.input') as input,
  json_extract(p.data, '$.state.metadata.exit') as exit,
  substr(json_extract(p.data, '$.state.content[0].text'), 1, 65536) as result,
  substr(coalesce(json_extract(p.data, '$.state.error.message'), json_extract(p.data, '$.state.error')), 1, 4096) as perror
from m left join session_part p
  on p.session_id = '%[1]s' and p.message_id = m.id and p.type in ('text', 'tool')
order by m.seq, p.ordinal;`

// opencodeRow is one part of a message, or a message without a part.
type opencodeRow struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Text   string `json:"text"`
	Files  int    `json:"files"`
	Error  string `json:"error"`
	Ord    int    `json:"ord"`
	Part   string `json:"ptype"`
	PText  string `json:"ptext"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Input  string `json:"input"`
	Exit   int    `json:"exit"`
	Result string `json:"result"`
	PError string `json:"perror"`
}

// readOpencode reads the session with the sqlite3 command, which each Arch
// computer has. It opens the database read-only, so it cannot change a
// session or stop OpenCode.
func readOpencode(ctx context.Context, id string, o Options) (Thread, error) {
	db := opencodeDB()
	f, _, err := openOwn(db)
	if err != nil {
		return Thread{}, ErrNone
	}
	f.Close()
	ctx, cancel := context.WithTimeout(ctx, opencodeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sqlite3", "-batch", "-readonly", "-json", "-cmd", ".timeout 1000", db,
		fmt.Sprintf(opencodeQuery, id, o.Max))
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return Thread{}, fmt.Errorf("sqlite3: %s", oneLine(cut(string(exit.Stderr), 300)))
		}
		return Thread{}, err
	}
	var rows []opencodeRow
	if len(strings.TrimSpace(string(out))) > 0 {
		if err := json.Unmarshal(out, &rows); err != nil {
			return Thread{}, err
		}
	}
	items, messages := opencodeItems(rows, o.Dir)
	return Thread{Items: items, More: messages >= o.Max}, nil
}

// opencodeItems returns the items of the rows and the number of messages.
func opencodeItems(rows []opencodeRow, dir string) ([]Item, int) {
	var items []Item
	var seen []string
	for _, r := range rows {
		first := !slices.Contains(seen[max(len(seen)-1, 0):], r.ID)
		if first {
			seen = append(seen, r.ID)
		}
		switch r.Type {
		case "user":
			if first && (strings.TrimSpace(r.Text) != "" || r.Files > 0) {
				items = append(items, Item{Kind: KindPrompt, ID: r.ID, Text: r.Text, Files: images(r.Files)})
			}
		case "compaction":
			if first {
				items = append(items, Item{Kind: KindNote, ID: r.ID, Text: "The agent summarized the conversation"})
			}
		case "assistant":
			id := r.ID + "/" + strconv.Itoa(r.Ord)
			switch r.Part {
			case "text":
				if strings.TrimSpace(r.PText) != "" {
					items = append(items, Item{Kind: KindText, ID: id, Text: r.PText})
				}
			case "tool":
				items = append(items, opencodeTool(r, id, dir))
			}
		}
	}
	// An error of a message shows after its parts.
	for i := len(rows) - 1; i >= 0; i-- {
		if r := rows[i]; r.Type == "assistant" && r.Error != "" {
			if i == len(rows)-1 {
				items = append(items, Item{Kind: KindNote, ID: r.ID + "/error", Text: r.Error, State: StateFailed})
			}
			break
		}
	}
	return items, len(seen)
}

func opencodeTool(r opencodeRow, id, dir string) Item {
	it := Item{ID: id, State: StateRunning}
	it.describe(r.Name, parseArgs(json.RawMessage(r.Input)), dir)
	switch r.Status {
	case "completed":
		it.State = StateDone
		it.Result = r.Result
		if it.Path != "" || it.Name == "Plan" {
			it.Result = ""
		}
		// A command that fails still completes its call.
		if r.Exit != 0 {
			it.State = StateFailed
		}
	case "error":
		it.State = StateFailed
		it.Result = r.PError
		if it.Result == "" {
			it.Result = r.Result
		}
		it.Added, it.Removed = 0, 0
	}
	return it
}
