package core

// The thread of an agent: its session log as prompts, messages, and tool
// calls. herdr names the session of each agent, and the package transcript
// reads the log of the session. A phone shows the thread as a chat. For an
// agent without a log, the phone still reads the screen.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"regexp"
	"strings"
	"time"

	"flux/internal/herdr"
	"flux/internal/lan"
	"flux/internal/proto"
	"flux/internal/transcript"
)

// Limits of a thread for a phone.
const (
	threadItems    = 120
	threadMaxItems = 600
	threadMaxBytes = 512 << 10
	// threadsRunning is the most reads of one device at a time.
	threadsRunning = 2
	threadTimeout  = 10 * time.Second
)

// threadNone is the code of the answer for an agent without a session log.
// The phone then shows the screen of the agent.
const threadNone = "none"

// herdrThreadCache is the last thread of a pane. While the log and the
// limit stay the same, fluxd does not read the log again.
type herdrThreadCache struct {
	session, stamp string
	limit          int
	rev            string
	items          json.RawMessage
	more           bool
}

// agentSession returns the ID of the session log of an agent, or an empty
// string when fluxd cannot read its log.
func agentSession(a herdr.Agent) string {
	if a.Session.Kind != "id" || !transcript.Valid(a.Agent, a.Session.Value) {
		return ""
	}
	return a.Session.Value
}

// shellTitle is the title that a shell sets, such as user@host:~/src. An
// agent that sets no title keeps the title of its shell.
var shellTitle = regexp.MustCompile(`^[\w.-]+@[\w.-]+:\s*[~/]`)

// agentTitle returns the title of an agent without the parts that tell
// nothing about its task.
func agentTitle(a herdr.Agent) string {
	title := cleanLabel(a.Title)
	if a.Agent == "opencode" {
		title = strings.TrimPrefix(title, "OC | ")
	}
	if shellTitle.MatchString(title) {
		return ""
	}
	return title
}

// herdrThread answers with the thread of the agent in the pane. A phone
// sends the rev of the thread that it has, and gets no items when the
// thread is the same.
func (d *Daemon) herdrThread(dev *Device, l *lan.Link, req json.Number, pane, rev string, limit int) {
	answer := func(body map[string]any) {
		body["kind"], body["pane"] = "thread", pane
		d.herdrSend(dev, l, withRequest(proto.New(proto.TypeFluxHerdr, body), req))
	}
	d.mu.Lock()
	busy := d.herdrJobs.threads[dev.ID] >= threadsRunning
	if !busy {
		if d.herdrJobs.threads == nil {
			d.herdrJobs.threads = map[string]int{}
		}
		d.herdrJobs.threads[dev.ID]++
	}
	d.mu.Unlock()
	if busy {
		answer(map[string]any{"error": errHerdrBusy})
		return
	}
	go func() {
		defer func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.herdrJobs.threads[dev.ID]--; d.herdrJobs.threads[dev.ID] <= 0 {
				delete(d.herdrJobs.threads, dev.ID)
			}
		}()
		defer d.herdrRecover("thread", func() { answer(map[string]any{"error": "fluxd could not read the session"}) })
		answer(d.readThread(pane, rev, limit))
	}()
}

// readThread returns the answer for a thread.
func (d *Daemon) readThread(pane, rev string, limit int) map[string]any {
	if limit <= 0 {
		limit = threadItems
	}
	limit = min(limit, threadMaxItems)
	d.mu.Lock()
	enabled := d.cfg.Herdr
	agent, known := d.herdrAgentOfLocked(pane)
	last := d.herdrThreads[pane]
	d.mu.Unlock()
	switch {
	case !enabled:
		return map[string]any{"error": errHerdrDisabled}
	case !known:
		return map[string]any{"error": fmt.Sprintf("No agent runs in %s", pane)}
	case agent.session == "":
		return map[string]any{"error": "fluxd cannot read the session of this agent", "code": threadNone}
	}
	stamp, err := transcript.Stamp(agent.Agent, agent.session)
	if err == nil && (last.session != agent.session || last.stamp != stamp || last.limit != limit) {
		last, err = d.loadThread(agent, stamp, limit)
	}
	if errors.Is(err, transcript.ErrNone) {
		return map[string]any{"error": "The agent has no session log yet", "code": threadNone}
	}
	if err != nil {
		d.logf("read the session of the agent in %s: %v", pane, err)
		return map[string]any{"error": "fluxd could not read the session", "code": threadNone}
	}
	d.mu.Lock()
	enabled = d.cfg.Herdr
	if d.herdrThreads == nil {
		d.herdrThreads = map[string]herdrThreadCache{}
	}
	d.herdrThreads[pane] = last
	// An agent that ended needs no thread.
	maps.DeleteFunc(d.herdrThreads, func(p string, _ herdrThreadCache) bool { return !d.herdrAgentLocked(p) })
	d.mu.Unlock()
	if !enabled {
		return map[string]any{"error": errHerdrDisabled}
	}
	if rev != "" && rev == last.rev {
		return map[string]any{"rev": rev, "same": true}
	}
	return map[string]any{"rev": last.rev, "items": last.items, "more": last.more}
}

// loadThread reads the log of the agent. Its rev is a hash of the items,
// so a change of the log that shows nothing keeps the rev.
func (d *Daemon) loadThread(a HerdrAgent, stamp string, limit int) (herdrThreadCache, error) {
	ctx, cancel := context.WithTimeout(d.ctx, threadTimeout)
	defer cancel()
	t, err := transcript.Read(ctx, a.Agent, a.session, transcript.Options{Max: limit, Dir: a.dir, FilesDir: agentFilesDir()})
	if err != nil {
		return herdrThreadCache{}, err
	}
	total := 0
	from := len(t.Items)
	parts := make([]json.RawMessage, len(t.Items))
	for ; from > 0; from-- {
		it := t.Items[from-1]
		cleanItem(&it)
		raw, err := json.Marshal(it)
		if err != nil {
			return herdrThreadCache{}, err
		}
		if total += len(raw) + 1; total > threadMaxBytes {
			break
		}
		parts[from-1] = raw
	}
	items, err := json.Marshal(parts[from:])
	if err != nil {
		return herdrThreadCache{}, err
	}
	more := t.More || from > 0
	h := fnv.New64a()
	_, _ = h.Write(items)
	return herdrThreadCache{
		session: a.session, stamp: stamp, limit: limit, items: items, more: more,
		rev: fmt.Sprintf("%016x-%t", h.Sum64(), more),
	}, nil
}

// cleanItem removes the characters that a phone must not show, as fluxd
// does for the output of an agent: control characters and characters that
// change the direction of the text.
func cleanItem(it *transcript.Item) {
	for _, s := range []*string{&it.Text, &it.Input, &it.Result} {
		*s = cleanPlain(*s)
	}
	for _, s := range []*string{&it.ID, &it.Name, &it.Note, &it.Path} {
		*s = cleanLabel(*s)
	}
	for i := range it.Files {
		it.Files[i] = cleanLabel(it.Files[i])
	}
}

// herdrAgentOfLocked returns the agent in the pane.
func (d *Daemon) herdrAgentOfLocked(pane string) (HerdrAgent, bool) {
	for _, a := range d.herdrAgents {
		if a.Pane == pane {
			return a, true
		}
	}
	return HerdrAgent{}, false
}
