// Package transcript reads the session log of a coding agent and returns
// it as a list of items: prompts, messages, and tool calls. It knows the
// logs of Claude Code, OpenCode, and the Antigravity CLI, agy.
//
// The log has the whole text of each item with its Markdown, and the
// screen of the agent does not. The screen wraps the text, cuts long
// lines, folds tool calls, and scrolls old lines away.
//
// The package only reads. An agent can write its log at the same time, so
// a last line that is not complete is not an error.
package transcript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"
)

// The kinds of an item.
const (
	KindPrompt = "prompt" // text of the user
	KindText   = "text"   // text of the agent, in Markdown
	KindTool   = "tool"   // a tool call
	KindNote   = "note"   // an event, such as an interrupt or an error
)

// The states of a tool call. A note with StateFailed is an error.
const (
	StateRunning = "running" // the log has no result yet
	StateDone    = "done"
	StateFailed  = "failed"
)

// Limits of an item. A phone shows a preview of a result, and the whole
// result stays on the computer.
const (
	maxText        = 64 << 10
	maxInput       = 2000
	maxResultLines = 40
	maxResultLine  = 400
)

// tailWindow is the first part that readTail reads from the end of a log.
// It doubles until the part has enough items, up to maxWindow. A log can
// have hundreds of megabytes. They are variables, so a test can use a
// short log.
var (
	tailWindow int64 = 2 << 20
	maxWindow  int64 = 16 << 20
)

// ErrNone is the error for an agent without a session log that the
// package can read.
var ErrNone = errors.New("the agent has no session log")

// Item is one part of a thread.
type Item struct {
	Kind string `json:"kind"`
	// ID stays the same for an item in each read of the log.
	ID   string `json:"id,omitempty"`
	Text string `json:"text,omitempty"`
	// Files are the names of the files that the user attached.
	Files []string `json:"files,omitempty"`
	// Name is the name of the tool. Input is its main argument, such as
	// the command or the path. Note is what the agent says about the call.
	Name   string `json:"name,omitempty"`
	Input  string `json:"input,omitempty"`
	Note   string `json:"note,omitempty"`
	Result string `json:"result,omitempty"`
	State  string `json:"state,omitempty"`
	// Path is the file that the call edited, with the changed lines.
	Path    string `json:"path,omitempty"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// Thread is the end of a session.
type Thread struct {
	Items []Item
	// More is true when the session has older items.
	More bool
}

// Options say how much Read returns and how it shows paths.
type Options struct {
	// Max is the most items.
	Max int
	// Dir is the project folder. A path in it shows without the folder.
	Dir string
	// FilesDir has the files that Flux attached to a prompt. Each file is
	// in its own folder there. A prompt shows such a file by its name.
	FilesDir string
}

var (
	uuidID     = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
	opencodeID = regexp.MustCompile(`^ses_[A-Za-z0-9]{8,64}$`)
)

// Valid reports whether the package can read a session with this ID of an
// agent of this kind. An ID goes into a path or a query, so only the form
// of a real ID passes.
func Valid(kind, id string) bool {
	switch kind {
	case "claude", "agy":
		return uuidID.MatchString(id)
	case "opencode":
		return opencodeID.MatchString(id)
	}
	return false
}

// Read returns the end of the session.
func Read(ctx context.Context, kind, id string, o Options) (Thread, error) {
	if !Valid(kind, id) {
		return Thread{}, ErrNone
	}
	var t Thread
	var err error
	switch kind {
	case "claude":
		t, err = readClaude(id, o)
	case "agy":
		t, err = readAgy(id, o)
	case "opencode":
		t, err = readOpencode(ctx, id, o)
	}
	if err != nil {
		return Thread{}, err
	}
	if len(t.Items) > o.Max {
		t.Items, t.More = t.Items[len(t.Items)-o.Max:], true
	}
	for i := range t.Items {
		t.Items[i].finish(o)
	}
	return t, nil
}

// Stamp returns a text that changes when the log of the session changes.
// It does not read the log.
func Stamp(kind, id string) (string, error) {
	if !Valid(kind, id) {
		return "", ErrNone
	}
	var paths []string
	switch kind {
	case "claude":
		p, err := claudeLog(id)
		if err != nil {
			return "", err
		}
		paths = []string{p}
	case "agy":
		p, err := agyLog(id)
		if err != nil {
			return "", err
		}
		paths = []string{p}
	case "opencode":
		db := opencodeDB()
		paths = []string{db, db + "-wal"}
	}
	var b strings.Builder
	found := false
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			found = true
			fmt.Fprintf(&b, "%s:%d:%d;", p, fi.Size(), fi.ModTime().UnixNano())
		}
	}
	if !found {
		return "", ErrNone
	}
	return b.String(), nil
}

// finish cleans the texts of the item and cuts the long ones.
func (it *Item) finish(o Options) {
	if it.Kind == KindPrompt {
		it.Text, it.Files = splitFiles(it.Text, it.Files, o.FilesDir)
	}
	it.Text = cut(strings.TrimSpace(clean(it.Text)), maxText)
	it.Input = cut(strings.TrimSpace(clean(it.Input)), maxInput)
	it.Note = cut(oneLine(clean(it.Note)), maxResultLine)
	it.Result = shorten(clean(it.Result))
	it.Name = oneLine(clean(it.Name))
	it.Path = oneLine(clean(it.Path))
	for i, f := range it.Files {
		it.Files[i] = oneLine(clean(f))
	}
}

// openOwn opens a regular file that belongs to the user. A log is private,
// so a file of another user is not a log of this user.
func openOwn(path string) (*os.File, int64, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = errors.New("the log is not a regular file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); err == nil && ok && int(st.Uid) != os.Getuid() {
		err = errors.New("the log belongs to another user")
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

// readTail calls parse with the lines at the end of the log. It gives
// parse a larger part until parse returns at least max items or the part
// is the whole log. cut tells parse that the part does not start at the
// start of the log.
func readTail(path string, max int, parse func(lines [][]byte, cut bool) []Item) (Thread, error) {
	f, size, err := openOwn(path)
	if err != nil {
		return Thread{}, err
	}
	defer f.Close()
	for window := tailWindow; ; window *= 2 {
		start := size - min(window, size)
		data := make([]byte, size-start)
		n, err := f.ReadAt(data, start)
		if err != nil && err != io.EOF {
			return Thread{}, err
		}
		data = data[:n]
		if start > 0 {
			// The part starts in the middle of a line.
			_, rest, _ := bytes.Cut(data, []byte("\n"))
			data = rest
		}
		items := parse(bytes.Split(data, []byte("\n")), start > 0)
		if len(items) >= max || start == 0 || window >= maxWindow {
			return Thread{Items: items, More: start > 0}, nil
		}
	}
}

// splitFiles takes the files that Flux attached out of a prompt, because
// their long paths tell the user nothing. It also removes the marks of
// the images, because the files already name them.
func splitFiles(text string, files []string, dir string) (string, []string) {
	if dir != "" && strings.Contains(text, dir) {
		var keep []string
		for _, line := range strings.Split(text, "\n") {
			p := strings.TrimSpace(line)
			p = strings.TrimPrefix(strings.TrimPrefix(p, "Attached file: "), "@")
			if rest, ok := strings.CutPrefix(p, dir+"/"); ok && strings.Count(rest, "/") == 1 && !strings.ContainsAny(rest, " \t") {
				files = append(files, filepath.Base(rest))
				continue
			}
			keep = append(keep, line)
		}
		text = strings.Join(keep, "\n")
	}
	if len(files) > 0 {
		text = imageMark.ReplaceAllString(text, "")
	}
	return text, files
}

// imageMark is what Claude Code and OpenCode put in the prompt for an
// attached image.
var imageMark = regexp.MustCompile(`\[(?:Image|PDF) #?\d+\] ?`)

// ansiCode is an escape sequence of a terminal in the output of a command.
var ansiCode = regexp.MustCompile(`\x1b(?:\[[0-9;:?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

func clean(s string) string {
	if strings.IndexByte(s, 0x1b) >= 0 {
		s = ansiCode.ReplaceAllString(s, "")
	}
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// cut returns at most max bytes of s, at the end of a character.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for len(s) > 0 {
		if r, n := utf8.DecodeLastRuneInString(s); r != utf8.RuneError || n > 1 {
			break
		}
		s = s[:len(s)-1]
	}
	return s + "…"
}

// shorten keeps the first and the last lines of a result. The end of a
// long output often has the error.
func shorten(s string) string {
	lines := strings.Split(strings.Trim(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = cut(strings.TrimRight(l, " \t\r"), maxResultLine)
	}
	if len(lines) > maxResultLines {
		half := maxResultLines / 2
		gap := fmt.Sprintf("… %d more lines …", len(lines)-2*half)
		lines = append(append(append([]string{}, lines[:half]...), gap), lines[len(lines)-half:]...)
	}
	return strings.Join(lines, "\n")
}

// place returns path as the user knows it: relative to the project folder,
// or with ~ for the home folder.
func place(path, dir string) string {
	if rel, ok := strings.CutPrefix(path, strings.TrimRight(dir, "/")+"/"); ok && dir != "" {
		return rel
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rel, ok := strings.CutPrefix(path, home+"/"); ok {
			return "~/" + rel
		}
	}
	return path
}

// text returns the string value of the JSON, or an empty string.
func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}
