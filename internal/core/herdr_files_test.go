package core

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"flux/internal/lan"
	"flux/internal/proto"
)

const (
	agentIdle    = `"result":{"type":"agent_info","agent":{"pane_id":"w1:p1","agent":"claude","agent_status":"idle"}}`
	agentWaiting = `"result":{"type":"agent_info","agent":{"pane_id":"w1:p1","agent":"claude","agent_status":"blocked"}}`
)

// filesDaemon returns a daemon with 1 agent of the kind in w1:p1. Its
// files go to a new data folder.
func filesDaemon(ctx context.Context, t *testing.T, kind string) (*Daemon, *fakeHerdr) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	wait, poll := agentAttachWait, agentAttachPoll
	agentAttachWait, agentAttachPoll = 30*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { agentAttachWait, agentAttachPoll = wait, poll })
	f := newFakeHerdr(t)
	f.read = `"result":{"type":"agent_read","read":{"pane_id":"w1:p1","text":"","truncated":false}}`
	f.replies = map[string]string{"agent.get": agentIdle}
	d := herdrDaemon(ctx, f.path)
	d.cfg.HerdrControl = true
	d.herdrRunning = true
	d.herdrAgents = []HerdrAgent{{Pane: "w1:p1", Agent: kind, Status: "idle"}}
	return d, f
}

// saveTestFile saves a file as an attach does and returns its ID and path.
func saveTestFile(t *testing.T, name string, data []byte) (id, path string) {
	t.Helper()
	id, path, err := saveAgentFile(agentFilesDir(), name, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return id, path
}

// writes returns the calls that write to the pane.
func (f *fakeHerdr) writes() []string {
	var out []string
	for _, c := range f.takeCalls() {
		if !strings.HasPrefix(c, "agent.read ") && !strings.HasPrefix(c, "agent.get ") {
			out = append(out, c)
		}
	}
	return out
}

func sendAttach(ctx context.Context, t *testing.T, phone *lan.Link, name string, data []byte, req int) {
	t.Helper()
	p := proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "attach", "pane": "w1:p1", "name": name, "request": req})
	go func() {
		if err := phone.SendWithPayload(ctx, p, bytes.NewReader(data), int64(len(data)), nil); err != nil {
			t.Logf("send payload: %v", err)
		}
	}()
}

// A phone sends a file, and the next prompt pastes its path into the
// agent before the text.
func TestHerdrAttachThenPrompt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, f := filesDaemon(ctx, t, "claude")
	desk, phone, _, _ := linkPair(t, ctx)
	dev := &Device{ID: "phone1", Paired: true, link: desk}
	answers := herdrAnswers(t, phone)
	go func() { _ = desk.Receive(func(p *proto.Packet) { d.handleHerdr(dev, desk, p) }) }()

	img := realPNG(t, 4, 4)
	sendAttach(ctx, t, phone, "My photo (1).png", img, 7)
	a := nextAnswer(t, answers)
	id := str(a["file"])
	if a["kind"] != "attached" || a["request"] != float64(7) || a["name"] != "My-photo-1.png" || !agentFileID.MatchString(id) {
		t.Fatalf("attached = %v", a)
	}
	path := filepath.Join(agentFilesDir(), id, "My-photo-1.png")
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, img) {
		t.Fatalf("the file has %d bytes: %v", len(got), err)
	}
	for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700, agentFilesDir(): 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s has mode %v, want %v: %v", p, fi.Mode().Perm(), want, err)
		}
	}

	if body := sentBody(t, d.herdrPrompt(dev, "w1:p1", "What is this?", false, []string{id})); body["error"] != nil {
		t.Fatalf("prompt = %v", body)
	}
	got := f.writes()
	if len(got) != 2 || !strings.HasPrefix(got[0], "pane.send_text ") || !strings.Contains(got[0], `\u001b[200~`+path+`\u001b[201~`) ||
		got[1] != `agent.prompt {"target":"w1:p1","text":"What is this?"}` {
		t.Fatalf("calls = %q", got)
	}
}

func TestHerdrAttachRefusals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, _ := filesDaemon(ctx, t, "claude")
	dev := &Device{ID: "phone1", Paired: true}
	packet := func(size int64) *proto.Packet {
		p := proto.New(proto.TypeFluxHerdr, map[string]any{"kind": "attach"})
		p.PayloadSize = size
		p.PayloadTransferInfo = &proto.TransferInfo{Port: 12070}
		return p
	}
	check := func(name, pane string, p *proto.Packet, want string) {
		t.Helper()
		if got := d.startHerdrAttach(dev, p, pane); !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	check("unknown pane", "w9:p9", packet(10), "No agent runs in w9:p9")
	check("no payload", "w1:p1", proto.New(proto.TypeFluxHerdr, map[string]any{}), "empty")
	check("large file", "w1:p1", packet(agentFileMax+1), "larger than 64 MB")
	for range agentFilesRunning {
		check("a transfer", "w1:p1", packet(10), "")
	}
	check("too many transfers", "w1:p1", packet(10), "busy")
	d.endHerdrAttach(dev)
	check("after the end of a transfer", "w1:p1", packet(10), "")
	d.cfg.HerdrControl = false
	check("control is off", "w1:p1", packet(10), "herdr_control")
	d.cfg.HerdrControl = true
	dev.Paired = false
	check("not paired", "w1:p1", packet(10), "Pair it again")
}

func TestHerdrPromptFiles(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, f := filesDaemon(ctx, t, "claude")
	dev := &Device{ID: "phone1", Paired: true}
	image, imagePath := saveTestFile(t, "a.png", realPNG(t, 2, 2))
	text, textPath := saveTestFile(t, "notes.txt", []byte("hello\n"))
	pdf, pdfPath := saveTestFile(t, "a.pdf", []byte("%PDF-1.7\n"))
	paste := func(path string) string {
		return `pane.send_text {"pane_id":"w1:p1","text":"\u001b[200~` + path + `\u001b[201~"}`
	}
	prompt := func(text string) string { return `agent.prompt {"target":"w1:p1","text":"` + text + `"}` }
	enter := `agent.send_keys {"keys":["enter"],"target":"w1:p1"}`
	for _, tt := range []struct {
		name, kind, text string
		files            []string
		want             []string
	}{
		{"claude reads a text file from its mention, and the blank closes its file menu", "claude", "Read it", []string{text}, []string{prompt(`Read it\n\n@` + textPath + ` `)}},
		{"an image and a text file", "claude", "Look", []string{text, image}, []string{paste(imagePath), prompt(`Look\n\n@` + textPath + ` `)}},
		{"only an image", "claude", "", []string{image}, []string{paste(imagePath), enter}},
		{"only a text file", "opencode", " ", []string{text}, []string{prompt("Attached file: " + textPath)}},
		{"opencode takes a PDF", "opencode", "Sum up", []string{pdf}, []string{paste(pdfPath), prompt("Sum up")}},
		{"agy gets the path of a PDF", "agy", "Sum up", []string{pdf}, []string{prompt(`Sum up\n\nAttached file: ` + pdfPath)}},
		{"another agent gets the path of an image", "pi", "Look", []string{image}, []string{prompt(`Look\n\nAttached file: ` + imagePath)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d.mu.Lock()
			d.herdrAgents[0].Agent = tt.kind
			d.mu.Unlock()
			if body := sentBody(t, d.herdrPrompt(dev, "w1:p1", tt.text, false, tt.files)); body["error"] != nil {
				t.Fatalf("prompt = %v", body)
			}
			if got := f.writes(); strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// A file that fluxd does not have, and an agent that waits for a choice,
// get no paste.
func TestHerdrPromptFilesRefusals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, f := filesDaemon(ctx, t, "claude")
	dev := &Device{ID: "phone1", Paired: true}
	image, _ := saveTestFile(t, "a.png", realPNG(t, 2, 2))
	if err := os.WriteFile(filepath.Join(filepath.Dir(agentFilesDir()), "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "..", "../secret", "0123456789abcdef", image + "/a.png"} {
		body := sentBody(t, d.herdrPrompt(dev, "w1:p1", "Look", false, []string{id}))
		if !strings.Contains(str(body["error"]), "Attach it again") {
			t.Errorf("file %q: %v", id, body)
		}
	}
	many := make([]string, agentFilesMax+1)
	if body := sentBody(t, d.herdrPrompt(dev, "w1:p1", "Look", false, many)); !strings.Contains(str(body["error"]), "at most 10") {
		t.Errorf("many files: %v", body)
	}
	f.mu.Lock()
	f.replies["agent.get"] = agentWaiting
	f.mu.Unlock()
	if body := sentBody(t, d.herdrPrompt(dev, "w1:p1", "Look", false, []string{image})); body["code"] != "blocked" {
		t.Errorf("blocked agent: %v", body)
	}
	if got := f.writes(); len(got) != 0 {
		t.Errorf("a refused prompt wrote %q", got)
	}
}

func TestSaveAgentFileShort(t *testing.T) {
	dir := t.TempDir()
	for _, size := range []int64{2, 9} {
		if _, _, err := saveAgentFile(dir, "a.txt", strings.NewReader("hello"), size); err == nil {
			t.Errorf("a payload of 5 bytes passed with the size %d", size)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("%d folders stay after a failed transfer", len(left))
	}
}

func TestCleanFileName(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":                        "photo.jpg",
		"My photo (1).png":                 "My-photo-1.png",
		"../../etc/passwd":                 "passwd",
		`C:\Users\a b.txt`:                 "a-b.txt",
		".bashrc":                          "file.bashrc",
		"":                                 "file",
		"..":                               "file",
		"/":                                "file",
		"a\x1b[201~\nb.txt":                "a-201-b.txt",
		"Skjermbilde øæå.png":              "Skjermbilde-øæå.png",
		"$(rm -rf ~).sh":                   "rm-rf.sh",
		strings.Repeat("x", 200) + ".jpeg": strings.Repeat("x", agentFileName-5) + ".jpeg",
	} {
		if got := cleanFileName(in); got != want {
			t.Errorf("cleanFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDropAgentFiles(t *testing.T) {
	dir := t.TempDir()
	keep, old, other := filepath.Join(dir, "0123456789abcdef"), filepath.Join(dir, "fedcba9876543210"), filepath.Join(dir, "not-ours")
	past := time.Now().Add(-2 * agentFileKeep)
	for _, p := range []string{keep, old, other} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if p != keep {
			if err := os.Chtimes(p, past, past); err != nil {
				t.Fatal(err)
			}
		}
	}
	dropAgentFiles(dir, time.Now().Add(-agentFileKeep))
	for p, want := range map[string]bool{keep: true, old: false, other: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s stays: %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

func TestAgentAttachMark(t *testing.T) {
	for _, s := range []string{"❯ [Image #1] ", "┃  [Image 1]", "┃ [PDF 2]", "▸ 📎 1 media attached (file, 300 B, image/png)"} {
		if !agentAttachMark.MatchString(s) {
			t.Errorf("no mark in %q", s)
		}
	}
	if agentAttachMark.MatchString("❯ /home/u/a.png") {
		t.Error("a path is not a mark")
	}
}
