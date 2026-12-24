package core

// The files that a phone attaches to a prompt for an agent. The phone
// sends each file with an attach packet, and fluxd keeps it in a private
// folder. The next prompt names the files by their IDs, so a phone never
// names a path of this computer.
//
// A coding agent reads the path of an image that arrives as one bracketed
// paste and attaches the image. Claude Code then shows "[Image #1]",
// opencode "[Image 1]", and agy "1 media attached". The clipboard of the
// computer does not change. Each other file goes into the prompt as its
// path, and the agent reads it with its own tools.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"flux/internal/config"
	"flux/internal/herdr"
	"flux/internal/lan"
	"flux/internal/proto"
)

// Limits of the files for the agents.
const (
	// agentFileMax is the largest file that a phone can attach.
	agentFileMax = 64 << 20
	// agentFilesMax is the most files of one prompt.
	agentFilesMax = 10
	// agentFilesRunning is the most transfers of one device at a time.
	agentFilesRunning = 4
	// agentFileKeep is how long fluxd keeps a file. An agent can read it
	// again later in its session.
	agentFileKeep = 7 * 24 * time.Hour
	// agentFileTimeout limits the transfer of one file.
	agentFileTimeout = 5 * time.Minute
	// agentFileName is the most characters of a file name.
	agentFileName = 80
)

// agentAttachWait is how long fluxd waits until the agent shows that it
// took an image. agy needs about 2 seconds.
var agentAttachWait = 4 * time.Second

// agentAttachPoll is the time between 2 looks at the screen of the agent
// in agentAttachWait.
var agentAttachPoll = 100 * time.Millisecond

// agentFileID is the ID of a file: the name of its folder.
var agentFileID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// agentAttachMark is what an agent shows for an attached file: "[Image #1]"
// in Claude Code and Codex, "[Image 1]" and "[PDF 1]" in opencode, and
// "1 media attached" in agy.
var agentAttachMark = regexp.MustCompile(`\[(?:Image|PDF) #?\d+\]|\d+ media attached`)

// agentPastes are the agent kinds that attach an image from the paste of
// its path, with the file types that they take. Each other agent gets the
// path in the prompt.
var agentPastes = map[string][]string{
	"claude":   {"image/png", "image/jpeg", "image/gif", "image/webp"},
	"codex":    {"image/png", "image/jpeg", "image/gif", "image/webp"},
	"opencode": {"image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf"},
	"agy":      {"image/png", "image/jpeg", "image/webp"},
}

// agentFileLabel starts the prompt line of a file for an agent that has no
// @ mention for a full path.
const agentFileLabel = "Attached file: "

// agentFile is a file of a phone in the folder of fluxd.
type agentFile struct {
	path string
	mime string
}

// agentFilesDir returns the folder of the files. Each file has a folder
// in it with a random name, so 2 files can have the same name.
func agentFilesDir() string { return filepath.Join(config.DataDir(), "agent-files") }

// herdrAttach receives a file from a phone for the agent in the pane and
// answers with attached. The file is the payload of the packet.
func (d *Daemon) herdrAttach(dev *Device, l *lan.Link, p *proto.Packet, req json.Number, pane, name string) {
	answer := func(body map[string]any) {
		body["kind"], body["pane"] = "attached", pane
		d.herdrSend(dev, l, withRequest(proto.New(proto.TypeFluxHerdr, body), req))
	}
	if why := d.startHerdrAttach(dev, p, pane); why != "" {
		answer(map[string]any{"error": why})
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, agentFileTimeout)
	cancelOnLinkDown(ctx, l, cancel)
	go func() {
		defer d.endHerdrAttach(dev)
		defer cancel()
		defer d.herdrRecover("attach", func() { answer(map[string]any{"error": "fluxd could not receive the file"}) })
		dropAgentFiles(agentFilesDir(), time.Now().Add(-agentFileKeep))
		id, path, err := d.receiveAgentFile(ctx, l, p, name)
		if err != nil {
			d.logf("%s: attach a file for %s: %v", d.nameOf(dev), pane, err)
			answer(map[string]any{"error": "fluxd could not receive the file"})
			return
		}
		d.logf("%s attached a file of %d bytes for the agent in %s", d.nameOf(dev), p.PayloadSize, pane)
		answer(map[string]any{"file": id, "name": filepath.Base(path), "size": p.PayloadSize})
	}()
}

// startHerdrAttach checks an attach packet and counts its transfer. It
// returns why fluxd refuses the file, or an empty string.
func (d *Daemon) startHerdrAttach(dev *Device, p *proto.Packet, pane string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case !dev.Paired:
		return errHerdrNotPaired
	case !d.cfg.Herdr:
		return errHerdrDisabled
	case !d.cfg.HerdrControl:
		return errHerdrControlOff
	case !d.herdrAgentLocked(pane):
		return fmt.Sprintf("No agent runs in %s", pane)
	case !p.HasPayload() || p.PayloadSize <= 0:
		return "The file is empty"
	case p.PayloadSize > agentFileMax:
		return fmt.Sprintf("The file is larger than %d MB", agentFileMax>>20)
	case d.herdrJobs.attaching[dev.ID] >= agentFilesRunning:
		return errHerdrBusy
	}
	if d.herdrJobs.attaching == nil {
		d.herdrJobs.attaching = map[string]int{}
	}
	d.herdrJobs.attaching[dev.ID]++
	return ""
}

// endHerdrAttach ends a transfer that startHerdrAttach counted.
func (d *Daemon) endHerdrAttach(dev *Device) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.herdrJobs.attaching[dev.ID]--; d.herdrJobs.attaching[dev.ID] <= 0 {
		delete(d.herdrJobs.attaching, dev.ID)
	}
}

// receiveAgentFile writes the payload to a new folder and returns the ID
// and the path of the file. A transfer that stops leaves no file.
func (d *Daemon) receiveAgentFile(ctx context.Context, l *lan.Link, p *proto.Packet, name string) (id, path string, err error) {
	rc, err := l.FetchPayload(ctx, p)
	if err != nil {
		return "", "", err
	}
	defer rc.Close()
	stop := context.AfterFunc(ctx, func() { rc.Close() })
	defer stop()
	return saveAgentFile(agentFilesDir(), name, rc, p.PayloadSize)
}

// saveAgentFile writes size bytes of r to a new folder in dir. Only the
// user can read the folder and the file.
func saveAgentFile(dir, name string, r io.Reader, size int64) (id, path string, err error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	id = hex.EncodeToString(raw)
	folder := filepath.Join(dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		return "", "", err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(folder)
		}
	}()
	path = filepath.Join(folder, cleanFileName(name))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", err
	}
	n, err := io.Copy(f, io.LimitReader(r, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = fmt.Errorf("received %d of %d bytes", n, size)
	}
	if err != nil {
		return "", "", err
	}
	return id, path, nil
}

// cleanFileName returns a file name for a prompt. It keeps letters,
// digits, dots, dashes, and underscores, and it puts a dash in the place
// of each other run. Thus the path needs no quotes, and an agent reads it
// as one word. A long name keeps its extension.
func cleanFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	dash := false
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	ext := filepath.Ext(b.String())
	stem := strings.Trim(strings.TrimSuffix(b.String(), ext), ".-")
	ext = strings.TrimRight(ext, ".-")
	if len([]rune(ext)) > 12 {
		stem, ext = stem+ext, ""
	}
	if stem == "" {
		stem = "file"
	}
	if r := []rune(stem); len(r)+len([]rune(ext)) > agentFileName {
		stem = strings.TrimRight(string(r[:agentFileName-len([]rune(ext))]), ".-")
	}
	return stem + ext
}

// findAgentFile returns the file with the ID in dir. The ID comes from a
// phone, so it must have the form of an ID.
func findAgentFile(dir, id string) (agentFile, error) {
	if !agentFileID.MatchString(id) {
		return agentFile{}, fs.ErrNotExist
	}
	entries, err := os.ReadDir(filepath.Join(dir, id))
	if err != nil {
		return agentFile{}, err
	}
	if len(entries) != 1 || !entries[0].Type().IsRegular() {
		return agentFile{}, fs.ErrNotExist
	}
	path := filepath.Join(dir, id, entries[0].Name())
	f, err := os.Open(path)
	if err != nil {
		return agentFile{}, err
	}
	defer f.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return agentFile{}, err
	}
	mime, _, _ := strings.Cut(http.DetectContentType(head[:n]), ";")
	return agentFile{path: path, mime: mime}, nil
}

// dropAgentFiles removes the files that are older than before.
func dropAgentFiles(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !agentFileID.MatchString(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(before) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// agentFilesOf returns the files with the IDs of a prompt.
func agentFilesOf(ids []string) ([]agentFile, error) {
	if len(ids) > agentFilesMax {
		return nil, herdrRefusal(fmt.Sprintf("Attach at most %d files", agentFilesMax))
	}
	files := make([]agentFile, 0, len(ids))
	for _, id := range ids {
		f, err := findAgentFile(agentFilesDir(), id)
		if err != nil {
			return nil, herdrRefusal("A file is not on the computer now. Attach it again.")
		}
		files = append(files, f)
	}
	return files, nil
}

// splitAgentFiles returns the files that the agent kind attaches from a
// paste, and the files whose paths go into the prompt.
func splitAgentFiles(kind string, files []agentFile) (pasted, named []agentFile) {
	for _, f := range files {
		if slices.Contains(agentPastes[kind], f.mime) {
			pasted = append(pasted, f)
		} else {
			named = append(named, f)
		}
	}
	return pasted, named
}

// withAgentFiles returns the prompt text with a line for each file. The
// text comes first, because agy reads a path at the start of the input as
// a command.
func withAgentFiles(kind, text string, files []agentFile) string {
	if len(files) == 0 {
		return text
	}
	lines := make([]string, 0, len(files))
	for _, f := range files {
		if kind == "claude" {
			// Claude Code reads the file of an @ mention before its turn.
			lines = append(lines, "@"+f.path)
		} else {
			lines = append(lines, agentFileLabel+f.path)
		}
	}
	all := strings.Join(lines, "\n")
	if kind == "claude" {
		// A mention at the end of the input opens the file menu of Claude
		// Code, and Enter then picks a file and does not send the prompt.
		// The blank ends the mention.
		all += " "
	}
	if text == "" {
		return all
	}
	return text + "\n\n" + all
}

// pasteAgentFiles pastes the path of each file into the input of the
// agent, and waits until the agent shows the attachment. An agent that
// shows nothing in agentAttachWait keeps the path as text, and it can
// still read the file. sock is the API socket of the herdr session, and
// pane is the herdr ID.
func pasteAgentFiles(ctx context.Context, sock, pane string, files []agentFile) error {
	marks := func() string {
		r, err := herdr.ReadAgentFrom(ctx, sock, pane, herdr.SourceVisible, 200, false)
		if err != nil {
			return ""
		}
		return strings.Join(agentAttachMark.FindAllString(r.Text, -1), " ")
	}
	for _, f := range files {
		before := marks()
		if err := herdr.SendText(ctx, sock, pane, "\x1b[200~"+f.path+"\x1b[201~"); err != nil {
			return err
		}
		for end := time.Now().Add(agentAttachWait); time.Now().Before(end) && marks() == before; {
			if err := sleepCtx(ctx, agentAttachPoll); err != nil {
				return err
			}
		}
	}
	return nil
}
