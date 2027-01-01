package transcript

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	claudeID = "11111111-2222-4333-8444-555555555555"
	agyID    = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	ocID     = "ses_0123456789abcdefABCDEF"
)

// home gives the test a new home folder.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	for _, v := range []string{"CLAUDE_CONFIG_DIR", "XDG_STATE_HOME", "XDG_DATA_HOME", "OPENCODE_DB"} {
		t.Setenv(v, "")
	}
	return dir
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// show returns 1 line for each item, for a comparison.
func show(items []Item) string {
	var b strings.Builder
	for _, i := range items {
		b.WriteString(i.Kind)
		for _, f := range []string{i.Text, strings.Join(i.Files, ","), i.Name, i.Input, i.Note, i.Result, i.State} {
			if f != "" {
				fmt.Fprintf(&b, " | %s", strings.ReplaceAll(f, "\n", "⏎"))
			}
		}
		if i.Path != "" {
			fmt.Fprintf(&b, " | +%d -%d", i.Added, i.Removed)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func check(t *testing.T, got []Item, want string) {
	t.Helper()
	if g := show(got); g != strings.TrimPrefix(want, "\n") {
		t.Errorf("items:\n%s\nwant:\n%s", g, strings.TrimPrefix(want, "\n"))
	}
}

const claudeLogText = `
{"type":"mode","mode":"auto","sessionId":"x"}
{"parentUuid":null,"uuid":"u1","type":"user","isMeta":true,"message":{"role":"user","content":"a rule"}}
{"parentUuid":"u1","uuid":"u2","type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>\n<command-message>clear</command-message>\n<command-args></command-args>"}}
{"parentUuid":"u2","uuid":"old1","type":"user","message":{"role":"user","content":"A prompt that the user took back"}}
{"parentUuid":"old1","uuid":"old2","type":"assistant","message":{"id":"m0","content":[{"type":"text","text":"An old answer"}]}}
{"parentUuid":"u2","uuid":"b1","type":"user","message":{"role":"user","content":"<bash-input>git status</bash-input>"}}
{"parentUuid":"b1","uuid":"b2","type":"user","message":{"role":"user","content":"<bash-stdout>clean</bash-stdout><bash-stderr></bash-stderr>"}}
{"parentUuid":"b2","uuid":"u3","type":"user","message":{"role":"user","content":[{"type":"text","text":"[Image #1] Fix the login\n@/files/0123456789abcdef/notes.md"},{"type":"image","source":{"type":"base64","data":"AAAA"}}]}}
{"parentUuid":"u3","uuid":"a1","type":"assistant","message":{"id":"m1","content":[{"type":"thinking","thinking":"secret"}]}}
{"parentUuid":"a1","uuid":"a2","type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"I look at **2 files**."}]}}
{"parentUuid":"a2","uuid":"a3","type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"npm test","description":"Run the tests"}}]}}
{"parentUuid":"a3","uuid":"a4","type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/src/app/login.ts"}}]}}
{"parentUuid":"a3","uuid":"r1","type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"\u001b[31mFAIL\u001b[0m login\n<system-reminder>hidden</system-reminder>"}]},"toolUseResult":"Error"}
{"parentUuid":"a4","uuid":"r2","type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"1\tlogin()"}]}]},"toolUseResult":{"type":"text"}}
{"parentUuid":"r1","uuid":"q1","type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","prompt":"Also add a test"}}
{"parentUuid":"q1","uuid":"q2","type":"attachment","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"<task-notification>x</task-notification>"}}
{"parentUuid":"q2","uuid":"s1","type":"assistant","isSidechain":true,"message":{"id":"m9","content":[{"type":"text","text":"A subagent"}]}}
{"parentUuid":"q2","uuid":"a5","type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","id":"t3","name":"Edit","input":{"file_path":"/src/app/login.ts","old_string":"a","new_string":"b"}}]}}
{"parentUuid":"a5","uuid":"r3","type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t3","content":"The file was updated"}]},"toolUseResult":{"structuredPatch":[{"lines":[" x","-a","+b","+c"]}]}}
{"parentUuid":"r3","uuid":"a6","type":"assistant","message":{"id":"m3","content":[{"type":"tool_use","id":"t4","name":"mcp__my_server__get_page","input":{"id":7}}]}}
{"parentUuid":"a6","uuid":"r4","type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}
{"parentUuid":"r4","uuid":"a7","type":"assistant","isApiErrorMessage":true,"message":{"id":"m4","model":"<synthetic>","content":[{"type":"text","text":"API Error: 529"}]}}
{"parentUuid":"a7","uuid":"a8","type":"assist`

func TestClaude(t *testing.T) {
	h := home(t)
	write(t, filepath.Join(h, ".claude", "projects", "-src-app", claudeID+".jsonl"), strings.TrimPrefix(claudeLogText, "\n"))
	th, err := Read(context.Background(), "claude", claudeID, Options{Max: 50, Dir: "/src/app", FilesDir: "/files"})
	if err != nil || th.More {
		t.Fatalf("Read: %v, more %v", err, th.More)
	}
	check(t, th.Items, `
prompt | /clear
tool | Shell | git status | clean | done
prompt | Fix the login | 1 image,notes.md
text | I look at **2 files**.
tool | Bash | npm test | Run the tests | FAIL login | failed
tool | Read | login.ts | 1	login() | done
prompt | Also add a test
tool | Edit | login.ts | done | +2 -1
tool | my server · get page | {"id":7} | running
note | Interrupted
note | API Error: 529 | failed
`)
}

// An account of the Omarchy agents panel keeps its logs in its own folder.
// The newest log of the session wins.
func TestClaudeAccountHome(t *testing.T) {
	h := home(t)
	write(t, filepath.Join(h, ".local", "state", "omarchy", "agents", "accounts", "claude.json"), `{"accounts":[{"home":"`+h+`/second"},{"home":"../x"}]}`)
	p := filepath.Join(h, "second", "projects", "-src", claudeID+".jsonl")
	write(t, p, `{"parentUuid":null,"uuid":"u1","type":"user","message":{"content":"Hello"}}`)
	if got, err := claudeLog(claudeID); err != nil || got != p {
		t.Fatalf("claudeLog = %q, %v", got, err)
	}
	a, err := Stamp("claude", claudeID)
	if err != nil {
		t.Fatal(err)
	}
	write(t, p, `{"parentUuid":null,"uuid":"u1","type":"user","message":{"content":"Hello again"}}`)
	if b, _ := Stamp("claude", claudeID); a == b {
		t.Error("the stamp stays after a change of the log")
	}
}

// The parent of the first record can be older than the part that Read
// loads, and a summary can name a parent that the log does not have.
func TestClaudeChainWithMissingParent(t *testing.T) {
	items := claudeItems([][]byte{
		[]byte(`{"parentUuid":"gone","uuid":"u1","type":"user","message":{"content":"One"}}`),
		[]byte(`{"parentUuid":null,"logicalParentUuid":"lost","uuid":"c1","type":"system","subtype":"compact_boundary"}`),
		[]byte(`{"parentUuid":"c1","uuid":"u2","type":"user","isCompactSummary":true,"message":{"content":"The summary"}}`),
		[]byte(`{"parentUuid":"u2","uuid":"u3","type":"user","message":{"content":"Two"}}`),
	}, "")
	check(t, items, `
prompt | One
note | The agent summarized the conversation
prompt | Two
`)
}

func TestTailWindow(t *testing.T) {
	h := home(t)
	w, m := tailWindow, maxWindow
	tailWindow, maxWindow = 300, 1200
	t.Cleanup(func() { tailWindow, maxWindow = w, m })
	var b strings.Builder
	parent := "null"
	for i := range 40 {
		fmt.Fprintf(&b, `{"parentUuid":%s,"uuid":"u%d","type":"user","message":{"content":"Prompt %d"}}`+"\n", parent, i, i)
		parent = fmt.Sprintf(`"u%d"`, i)
	}
	write(t, filepath.Join(h, ".claude", "projects", "p", claudeID+".jsonl"), b.String())
	for _, tt := range []struct {
		max, min int
		last     string
	}{{2, 2, "Prompt 39"}, {30, 8, "Prompt 39"}} {
		th, err := Read(context.Background(), "claude", claudeID, Options{Max: tt.max})
		if err != nil || !th.More || len(th.Items) < tt.min || len(th.Items) > tt.max || th.Items[len(th.Items)-1].Text != tt.last {
			t.Errorf("max %d: %d items, more %v, %v", tt.max, len(th.Items), th.More, err)
		}
	}
}

func TestAgy(t *testing.T) {
	h := home(t)
	dir := filepath.Join(h, ".gemini", "antigravity-cli", "brain", agyID, ".system_generated", "logs")
	write(t, filepath.Join(dir, "transcript.jsonl"), `{"type":"USER_INPUT","content":"<USER_REQUEST>short</USER_REQUEST>"}`)
	write(t, filepath.Join(dir, "transcript_full.jsonl"), `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nLook at this\n\nAttached file: /files/0123456789abcdef/a.txt\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe user has uploaded 2 image(s):\n- /x.png\n</ADDITIONAL_METADATA>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","thinking":"secret","content":"I start.","tool_calls":[{"name":"run_command","args":{"CommandLine":"\"go test ./...\"","toolSummary":"\"Run the tests\""}},{"name":"read_file","args":{"Path":"\"/src/app/main.go\"","StartLine":"1"}},{"name":"edit_file","args":{"Path":"\"/src/app/main.go\"","Target":"\"a\\nb\"","Replacement":"\"a\\nc\\nd\""}},{"name":"run_command","args":{"CommandLine":"\"npm run dev\""}}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-20T18:34:34+01:00\nCompleted At: 2026-12-20T18:34:36+01:00\nCommand exited with code 1.\n\nCommand output:\nFAIL app\n"}
{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-20T18:34:34+01:00\nCompleted At: 2026-12-20T18:34:36+01:00\nShowing lines 1-2 of 2\npackage main\n"}
{"step_index":4,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"hidden"}
{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: 2026-12-20T18:34:34+01:00\nThe file was edited"}
{"step_index":6,"source":"MODEL","type":"GENERIC","status":"RUNNING","content":"Created At: 2026-12-20T18:34:34+01:00\nTask 1"}
{"step_index":7,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"update_steps","args":{"steps":"[{\"title\":\"Fix it\",\"status\":\"done\"},{\"title\":\"Test it\",\"status\":\"in_progress\"}]"}},{"name":"read_file","args":{"Path":"\"/home/x/b\""}}]}
{"step_index":8,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created At: x\nok"}
{"step_index":9,"source":"MODEL","type":"GENERIC","status":"ERROR","error":"no such file","content":"Created At: x\nEncountered error in step execution"}
`)
	th, err := Read(context.Background(), "agy", agyID, Options{Max: 50, Dir: "/src/app", FilesDir: "/files"})
	if err != nil {
		t.Fatal(err)
	}
	check(t, th.Items, `
prompt | Look at this | 2 images,a.txt
text | I start.
tool | Bash | go test ./... | Run the tests | FAIL app | failed
tool | Read | main.go | package main | done
tool | Edit | main.go | done | +2 -1
tool | Bash | npm run dev | Runs in the background | done
tool | Plan | ✓ Fix it⏎● Test it | done
tool | Read | /home/x/b | no such file⏎Encountered error in step execution | failed
`)
}

func TestOpencode(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not installed")
	}
	h := home(t)
	db := filepath.Join(h, ".local", "share", "opencode", "opencode.db")
	write(t, db, "")
	sql := `
create table session_message (id text primary key, session_id text, type text, seq integer, data text);
create table session_part (message_id text, session_id text, ordinal integer, type text, data text);
insert into session_message values
 ('m0', 'ses_other', 'user', 1, '{"text":"Another session"}'),
 ('m1', '` + ocID + `', 'user', 1, '{"text":"[Image 1] Fix it","files":[{"data":"AAAA"}]}'),
 ('m2', '` + ocID + `', 'synthetic', 2, '{"text":"hidden"}'),
 ('m3', '` + ocID + `', 'assistant', 3, '{"finish":"tool-calls"}'),
 ('m3b', '` + ocID + `', 'shell', 4, '{"command":"git status","status":"exited","exit":0,"output":{"output":"clean\n"}}'),
 ('m3c', '` + ocID + `', 'model-switched', 5, '{"model":{"id":"google/gemini-4-neon","providerID":"openrouter","variant":"high"}}'),
 ('m3d', '` + ocID + `', 'agent-switched', 6, '{"agent":"plan"}'),
 ('m3e', '` + ocID + `', 'assistant', 7, '{"error":{"type":"aborted","message":"Step interrupted"}}'),
 ('m4', '` + ocID + `', 'assistant', 8, '{"error":{"message":"No credits"}}'),
 ('m5', '` + ocID + `', 'idle', 9, '{}');
insert into session_part values
 ('m3', '` + ocID + `', 0, 'reasoning', '{"text":"secret"}'),
 ('m3', '` + ocID + `', 1, 'text', '{"text":"I look."}'),
 ('m3', '` + ocID + `', 2, 'tool', '{"name":"shell","state":{"status":"completed","input":{"command":"ls","description":"List"},"content":[{"type":"text","text":"a.go"}],"metadata":{"exit":2}}}'),
 ('m3', '` + ocID + `', 3, 'tool', '{"name":"patch","state":{"status":"completed","input":{"patchText":"*** Begin Patch\n*** Update File: /src/app/a.go\n@@\n-old\n+new\n+more\n*** End Patch"}}}'),
 ('m3', '` + ocID + `', 4, 'tool', '{"name":"grep","state":{"status":"error","input":{"pattern":"x","path":"/src/app/lib"},"error":{"message":"bad pattern"}}}'),
 ('m3', '` + ocID + `', 5, 'tool', '{"name":"shell","state":{"status":"running","input":{"command":"make"}}}');`
	if out, err := exec.Command("sqlite3", db, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	th, err := Read(context.Background(), "opencode", ocID, Options{Max: 50, Dir: "/src/app"})
	if err != nil {
		t.Fatal(err)
	}
	check(t, th.Items, `
prompt | Fix it | 1 image
text | I look.
tool | Bash | ls | List | a.go | failed
tool | Edit | a.go | done | +2 -1
tool | Search | x in lib | bad pattern | failed
tool | Bash | make | running
tool | Shell | git status | clean | done
note | Switched model to google/gemini-4-neon (high)
note | Switched agent to plan
note | Interrupted
note | No credits | failed
`)
	if th, err = Read(context.Background(), "opencode", ocID, Options{Max: 1}); err != nil || !th.More || len(th.Items) != 1 {
		t.Errorf("1 message: %d items, more %v, %v", len(th.Items), th.More, err)
	}

	// OPENCODE_DB overrides the database location.
	custom := filepath.Join(h, "custom.db")
	t.Setenv("OPENCODE_DB", custom)
	if got := opencodeDB(); got != custom {
		t.Errorf("opencodeDB = %q, want %q", got, custom)
	}
	t.Setenv("OPENCODE_DB", "alt.db")
	if want := filepath.Join(h, ".local", "share", "opencode", "alt.db"); opencodeDB() != want {
		t.Errorf("relative opencodeDB = %q, want %q", opencodeDB(), want)
	}
	t.Setenv("OPENCODE_DB", ":memory:")
	if opencodeDB() != db {
		t.Errorf(":memory: opencodeDB = %q, want %q", opencodeDB(), db)
	}
}

// Only the ID of a real session goes into a path or a query.
func TestValid(t *testing.T) {
	home(t)
	for _, tt := range []struct {
		kind, id string
		want     bool
	}{
		{"claude", claudeID, true}, {"agy", agyID, true}, {"opencode", ocID, true},
		{"claude", "../../etc/passwd", false}, {"claude", claudeID + "/x", false}, {"claude", "", false},
		{"opencode", "ses_1' or '1'='1", false}, {"opencode", claudeID, false}, {"codex", claudeID, false},
	} {
		if got := Valid(tt.kind, tt.id); got != tt.want {
			t.Errorf("Valid(%s, %q) = %v", tt.kind, tt.id, got)
		}
		if _, err := Read(context.Background(), tt.kind, tt.id, Options{Max: 5}); !errors.Is(err, ErrNone) {
			t.Errorf("Read(%s, %q) without a log: %v", tt.kind, tt.id, err)
		}
	}
}

func TestShorten(t *testing.T) {
	var in []string
	for i := range 100 {
		in = append(in, fmt.Sprint(i))
	}
	out := strings.Split(shorten("\n"+strings.Join(in, "\n")+"\n\n"), "\n")
	if len(out) != maxResultLines+1 || out[0] != "0" || out[20] != "… 60 more lines …" || out[40] != "99" {
		t.Errorf("shorten kept %d lines: %q", len(out), out)
	}
	if got := cut("aøå", 4); got != "aø…" {
		t.Errorf("cut = %q", got)
	}
}
