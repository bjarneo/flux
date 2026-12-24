package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// toolNames gives the tools of all agents the same names, so that a read
// looks the same for each agent.
var toolNames = map[string]string{
	"bash": "Bash", "shell": "Bash", "run_command": "Bash", "execute": "Run",
	"read": "Read", "read_file": "Read", "view_file": "Read",
	"write": "Write", "write_file": "Write", "write_to_file": "Write",
	"edit": "Edit", "edit_file": "Edit", "multiedit": "Edit", "notebookedit": "Edit", "patch": "Edit",
	"replace_file_content": "Edit", "multi_replace_file_content": "Edit",
	"grep": "Search", "grep_search": "Search", "codebase_search": "Search",
	"glob": "Find", "find_by_name": "Find", "list_dir": "List", "list": "List", "ls": "List",
	"webfetch": "Fetch", "read_url_content": "Fetch", "websearch": "Web search", "search_web": "Web search",
	"task": "Agent", "agent": "Agent", "subagent": "Agent", "invoke_subagent": "Agent",
	"todowrite": "Plan", "update_steps": "Plan", "skill": "Skill", "toolsearch": "Tools",
	"question": "Question", "askuserquestion": "Question", "generate_image": "Image", "monitor": "Watch",
	"manage_task": "Task", "taskstop": "Stop task", "taskoutput": "Task output",
}

// toolTitle returns the name to show for a tool. An MCP tool shows as its
// server and its name.
func toolTitle(name string) string {
	if t, ok := toolNames[strings.ToLower(name)]; ok {
		return t
	}
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if server, tool, ok := strings.Cut(rest, "__"); ok {
			return strings.ReplaceAll(server, "_", " ") + " · " + strings.ReplaceAll(tool, "_", " ")
		}
	}
	return strings.ReplaceAll(name, "_", " ")
}

// args are the arguments of a tool call. agy writes each value as JSON in
// a string, so get reads a string again when it holds a JSON string.
type args map[string]json.RawMessage

func parseArgs(raw json.RawMessage) args {
	var a args
	_ = json.Unmarshal(raw, &a)
	return a
}

func (a args) get(names ...string) string {
	for _, n := range names {
		raw, ok := a[n]
		if !ok {
			continue
		}
		s := text(raw)
		if len(s) > 1 && s[0] == '"' {
			if in := text(json.RawMessage(s)); in != "" {
				s = in
			}
		}
		if s != "" {
			return s
		}
	}
	return ""
}

// describe fills the name, the input, the note, and the path of a call.
func (it *Item) describe(name string, a args, dir string) {
	it.Kind = KindTool
	it.Name = toolTitle(name)
	path := a.get("file_path", "path", "Path", "notebook_path", "AbsolutePath", "TargetFile", "DirectoryPath")
	switch it.Name {
	case "Bash":
		it.Input = a.get("command", "CommandLine")
		it.Note = a.get("description", "toolSummary")
	case "Run":
		it.Input = a.get("code", "command")
	case "Read", "List":
		it.Input = place(path, dir)
	case "Write", "Edit":
		it.Path = place(path, dir)
		it.Input = it.Path
		it.countEdit(name, a, dir)
	case "Search", "Find":
		it.Input = a.get("pattern", "Pattern", "query", "Query")
		if path != "" && path != dir {
			it.Input += " in " + place(path, dir)
		}
	case "Fetch":
		it.Input = a.get("url", "Url")
	case "Agent":
		it.Input = a.get("description", "Role", "prompt", "Prompt")
	case "Plan":
		it.Input = planText(a)
	case "Question":
		it.Input = questionText(a)
	default:
		it.Input = a.get("query", "description", "skill", "prompt", "Prompt", "url", "command", "title", "name", "Action", "task_id")
		if it.Input == "" {
			it.Input = compact(a)
		}
	}
}

// countEdit counts the lines that an edit adds and removes. The result of
// the call can have better counts.
func (it *Item) countEdit(name string, a args, dir string) {
	if p := a.get("patchText", "patch"); p != "" {
		for _, l := range strings.Split(p, "\n") {
			if f, ok := patchFile(l); ok {
				if it.Path == "" {
					it.Path = place(f, dir)
				} else if f = place(f, dir); f != it.Path {
					it.Note = "and more files"
				}
			} else if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
				it.Added++
			} else if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---") {
				it.Removed++
			}
		}
		it.Input = it.Path
		return
	}
	if c := a.get("content", "Content"); c != "" {
		it.Added = lines(c)
		return
	}
	add, del := diffCount(a.get("old_string", "oldString", "Target", "TargetContent"), a.get("new_string", "newString", "Replacement", "ReplacementContent"))
	it.Added, it.Removed = add, del
}

// patchFile returns the file that a line of a patch names.
func patchFile(line string) (string, bool) {
	for _, p := range []string{"*** Update File: ", "*** Add File: ", "*** Delete File: ", "+++ b/"} {
		if f, ok := strings.CutPrefix(line, p); ok {
			return strings.TrimSpace(f), true
		}
	}
	return "", false
}

func lines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

// diffCount returns the lines that change between 2 texts. It skips the
// equal lines at the start and at the end, and it counts the lines that
// are in both texts between them once.
func diffCount(before, after string) (added, removed int) {
	if before == after {
		return 0, 0
	}
	b, a := strings.Split(before, "\n"), strings.Split(after, "\n")
	if before == "" {
		b = nil
	}
	if after == "" {
		a = nil
	}
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	same := map[string]int{}
	for _, l := range b {
		same[l]++
	}
	kept := 0
	for _, l := range a {
		if same[l] > 0 {
			same[l]--
			kept++
		}
	}
	return len(a) - kept, len(b) - kept
}

// planText returns the steps of a plan, 1 on each line, with a mark for
// each state.
func planText(a args) string {
	var steps []struct {
		Content, Title, Text, Step, Description, Status string
	}
	for _, n := range []string{"todos", "steps", "plan"} {
		raw := a[n]
		if s := text(raw); s != "" {
			raw = json.RawMessage(s)
		}
		if json.Unmarshal(raw, &steps) == nil && len(steps) > 0 {
			break
		}
	}
	var out []string
	for _, s := range steps {
		t := s.Content
		for _, o := range []string{s.Title, s.Text, s.Step, s.Description} {
			if t == "" {
				t = o
			}
		}
		if t == "" {
			continue
		}
		mark := "○ "
		switch strings.ToLower(s.Status) {
		case "completed", "done":
			mark = "✓ "
		case "in_progress", "running", "active":
			mark = "● "
		}
		out = append(out, mark+oneLine(t))
	}
	return strings.Join(out, "\n")
}

// questionText returns the questions that an agent asks the user.
func questionText(a args) string {
	var qs []struct{ Question string }
	_ = json.Unmarshal(a["questions"], &qs)
	var out []string
	for _, q := range qs {
		out = append(out, oneLine(q.Question))
	}
	return strings.Join(out, "\n")
}

// compact returns the arguments of an unknown tool on one line.
func compact(a args) string {
	if len(a) == 0 {
		return ""
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return ""
	}
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return ""
	}
	return cut(b.String(), 200)
}

// images names the images of a prompt, whose names the log does not have.
func images(n int) []string {
	switch {
	case n <= 0:
		return nil
	case n == 1:
		return []string{"1 image"}
	}
	return []string{fmt.Sprintf("%d images", n)}
}
