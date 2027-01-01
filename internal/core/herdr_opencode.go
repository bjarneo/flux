package core

// Live model, reasoning effort (variant), and agent selection for OpenCode
// V2 sessions. fluxd calls the local `opencode api` CLI against the shared
// OpenCode background server using the session ID and directory reported by
// herdr. The phone never supplies a session ID or a directory.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"flux/internal/lan"
	"flux/internal/proto"
	"flux/internal/transcript"
)

// opencodeAPITimeout limits one request to the OpenCode server.
const opencodeAPITimeout = 6 * time.Second

// opencodeMaxField limits an agent, model, provider, or variant name from a phone.
const opencodeMaxField = 160

// OpencodeModelRef selects a model and an optional reasoning effort variant.
type OpencodeModelRef struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Variant  string `json:"variant,omitempty"`
}

// OpencodeAgentChoice is one selectable primary OpenCode agent.
type OpencodeAgentChoice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// OpencodeModelChoice is one selectable OpenCode chat model.
type OpencodeModelChoice struct {
	ID           string   `json:"id"`
	Provider     string   `json:"provider"`
	ProviderName string   `json:"providerName,omitempty"`
	Name         string   `json:"name"`
	Variants     []string `json:"variants,omitempty"`
	Recent       bool     `json:"recent,omitempty"`
	Favorite     bool     `json:"favorite,omitempty"`
	SavedVariant string   `json:"savedVariant,omitempty"`
}

// opencodeAPIFn calls the OpenCode server API. Tests replace it.
var opencodeAPIFn = runOpencodeAPI

// opencodeStatePathFn returns ~/.local/state/opencode/model.json. Tests replace it.
var opencodeStatePathFn = opencodeModelStatePath

func opencodeModelStatePath() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "opencode", "model.json")
}

// runOpencodeAPI runs `opencode api METHOD PATH` with the session directory
// header and an optional JSON body.
func runOpencodeAPI(ctx context.Context, dir, method, path string, body any) ([]byte, error) {
	args := []string{"api", method, path}
	if dir != "" {
		args = append(args, "-H", "x-opencode-directory: "+dir)
	}
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		args = append(args, "--data", string(raw))
	}
	cmd := exec.CommandContext(ctx, "opencode", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("opencode is not installed on this computer")
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, &opencodeAPIError{msg: msg}
	}
	return stdout.Bytes(), nil
}

type opencodeAPIError struct{ msg string }

func (e *opencodeAPIError) Error() string { return e.msg }

func (e *opencodeAPIError) notFound() bool {
	low := strings.ToLower(e.msg)
	return strings.Contains(low, "notfound") || strings.Contains(low, "not found") || strings.Contains(low, "404")
}

// opencodeModelState holds the user's recent models, favorite models, and
// remembered variants from ~/.local/state/opencode/model.json.
type opencodeModelState struct {
	Recent   []opencodeSavedRef `json:"recent"`
	Favorite []opencodeSavedRef `json:"favorite"`
	Variant  map[string]string  `json:"variant"`
}

type opencodeSavedRef struct {
	ProviderID string `json:"providerID"`
	ModelID    string `json:"modelID"`
}

func readOpencodeModelState() opencodeModelState {
	raw, err := os.ReadFile(opencodeStatePathFn())
	if err != nil {
		return opencodeModelState{}
	}
	var s opencodeModelState
	if json.Unmarshal(raw, &s) != nil {
		return opencodeModelState{}
	}
	return s
}

func validOpencodeField(s string) bool {
	if len(s) > opencodeMaxField {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\ufffd'
	})
}

func (d *Daemon) opencodeAgentFor(pane string) (HerdrAgent, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.cfg.Herdr {
		return HerdrAgent{}, errHerdrDisabled
	}
	a, ok := d.herdrAgentOfLocked(pane)
	if !ok {
		return HerdrAgent{}, fmt.Sprintf("No agent runs in %s", pane)
	}
	if a.Agent != "opencode" {
		return HerdrAgent{}, "Model and effort controls apply only to OpenCode agents"
	}
	if a.session == "" || !transcript.Valid("opencode", a.session) {
		return HerdrAgent{}, "Send a prompt first, or use Live to change the model and effort"
	}
	return a, ""
}

// herdrOpencodeGet loads the current model, effort variant, agent, and
// selectable options of an OpenCode session and sends opencode_config.
func (d *Daemon) herdrOpencodeGet(dev *Device, l *lan.Link, req json.Number, pane string) {
	answer := func(body map[string]any) {
		body["kind"], body["pane"] = "opencode_config", pane
		d.herdrSend(dev, l, withRequest(proto.New(proto.TypeFluxHerdr, body), req))
	}
	if !d.stillPaired(dev) {
		answer(map[string]any{"error": errHerdrNotPaired})
		return
	}
	a, why := d.opencodeAgentFor(pane)
	if why != "" {
		answer(map[string]any{"error": why})
		return
	}
	go func() {
		defer d.herdrRecover("opencode_get", func() {
			answer(map[string]any{"error": "fluxd could not read the OpenCode settings"})
		})
		ctx, cancel := context.WithTimeout(d.ctx, opencodeAPITimeout)
		defer cancel()
		answer(loadOpencodeConfig(ctx, a.dir, a.session))
	}()
}

// loadOpencodeConfig fetches session state, primary agents, providers, and
// enabled chat models from the OpenCode server.
func loadOpencodeConfig(ctx context.Context, dir, sessionID string) map[string]any {
	var (
		sessRaw, modelRaw, provRaw, agentRaw []byte
		sessErr, modelErr, provErr, agentErr error
		wg                                   sync.WaitGroup
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		sessRaw, sessErr = opencodeAPIFn(ctx, dir, "GET", "/api/session/"+sessionID, nil)
	}()
	go func() {
		defer wg.Done()
		modelRaw, modelErr = opencodeAPIFn(ctx, dir, "GET", "/api/model", nil)
	}()
	go func() {
		defer wg.Done()
		provRaw, provErr = opencodeAPIFn(ctx, dir, "GET", "/api/provider", nil)
	}()
	go func() {
		defer wg.Done()
		agentRaw, agentErr = opencodeAPIFn(ctx, dir, "GET", "/api/agent", nil)
	}()
	wg.Wait()

	if sessErr != nil {
		var apiE *opencodeAPIError
		if errors.As(sessErr, &apiE) && apiE.notFound() {
			return map[string]any{"error": "This OpenCode session runs on a private server. Use Live to change its model or effort."}
		}
		return map[string]any{"error": "OpenCode did not answer: " + cleanLabel(lastLine(sessErr.Error()))}
	}
	if modelErr != nil {
		return map[string]any{"error": "Could not load OpenCode models: " + cleanLabel(lastLine(modelErr.Error()))}
	}

	var sessResp struct {
		Data struct {
			Agent string `json:"agent"`
			Model *struct {
				ID         string `json:"id"`
				ProviderID string `json:"providerID"`
				Variant    string `json:"variant"`
			} `json:"model"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sessRaw, &sessResp); err != nil {
		return map[string]any{"error": "Could not parse the OpenCode session"}
	}

	curAgent := sessResp.Data.Agent
	var curModel *OpencodeModelRef
	if m := sessResp.Data.Model; m != nil && m.ID != "" {
		curModel = &OpencodeModelRef{ID: m.ID, Provider: m.ProviderID, Variant: m.Variant}
	} else {
		// New sessions without an explicit override use the default model.
		if defRaw, err := opencodeAPIFn(ctx, dir, "GET", "/api/model/default", nil); err == nil {
			var defResp struct {
				Data struct {
					ID         string `json:"id"`
					ProviderID string `json:"providerID"`
				} `json:"data"`
			}
			if json.Unmarshal(defRaw, &defResp) == nil && defResp.Data.ID != "" {
				curModel = &OpencodeModelRef{ID: defResp.Data.ID, Provider: defResp.Data.ProviderID}
			}
		}
	}

	providerNames := map[string]string{}
	if provErr == nil {
		var provResp struct {
			Data []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
		}
		if json.Unmarshal(provRaw, &provResp) == nil {
			for _, p := range provResp.Data {
				if p.ID != "" && p.Name != "" {
					providerNames[p.ID] = cleanLabel(p.Name)
				}
			}
		}
	}

	agents := []OpencodeAgentChoice{}
	if agentErr == nil {
		var agentResp struct {
			Data []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Mode        string `json:"mode"`
				Hidden      bool   `json:"hidden"`
				Description string `json:"description"`
			} `json:"data"`
		}
		if json.Unmarshal(agentRaw, &agentResp) == nil {
			for _, a := range agentResp.Data {
				if a.ID == "" || a.Hidden || (a.Mode != "" && a.Mode != "primary") {
					continue
				}
				name := cleanLabel(a.Name)
				if name == "" {
					name = cleanLabel(a.ID)
				}
				agents = append(agents, OpencodeAgentChoice{
					ID:          cleanLabel(a.ID),
					Name:        name,
					Description: cleanLabel(a.Description),
				})
			}
		}
	}
	if curAgent == "" && len(agents) > 0 {
		curAgent = agents[0].ID
	}

	var modelResp struct {
		Data []struct {
			ID         string `json:"id"`
			ProviderID string `json:"providerID"`
			Name       string `json:"name"`
			Enabled    *bool  `json:"enabled"`
			Variants   []struct {
				ID string `json:"id"`
			} `json:"variants"`
		} `json:"data"`
	}
	if err := json.Unmarshal(modelRaw, &modelResp); err != nil {
		return map[string]any{"error": "Could not parse the OpenCode model list"}
	}

	saved := readOpencodeModelState()
	favRank := map[string]int{}
	for i, f := range saved.Favorite {
		key := f.ProviderID + "/" + f.ModelID
		if _, ok := favRank[key]; !ok {
			favRank[key] = i
		}
	}
	recRank := map[string]int{}
	for i, r := range saved.Recent {
		key := r.ProviderID + "/" + r.ModelID
		if _, ok := recRank[key]; !ok {
			recRank[key] = i
		}
	}

	var favs, recents, rest []OpencodeModelChoice
	favByRank := make([]*OpencodeModelChoice, len(saved.Favorite))
	recByRank := make([]*OpencodeModelChoice, len(saved.Recent))
	for _, m := range modelResp.Data {
		if m.ID == "" || m.ProviderID == "" || (m.Enabled != nil && !*m.Enabled) {
			continue
		}
		var variants []string
		for _, v := range m.Variants {
			if id := cleanLabel(v.ID); id != "" {
				variants = append(variants, id)
			}
		}
		name := cleanLabel(m.Name)
		if name == "" {
			name = cleanLabel(m.ID)
		}
		key := m.ProviderID + "/" + m.ID
		_, isFav := favRank[key]
		_, isRec := recRank[key]
		choice := OpencodeModelChoice{
			ID:           cleanLabel(m.ID),
			Provider:     cleanLabel(m.ProviderID),
			ProviderName: providerNames[m.ProviderID],
			Name:         name,
			Variants:     variants,
			Recent:       isRec,
			Favorite:     isFav,
			SavedVariant: cleanLabel(saved.Variant[key]),
		}
		if curModel != nil && curModel.ID == choice.ID && curModel.Provider == choice.Provider && curModel.Variant == "" && choice.SavedVariant != "" {
			curModel.Variant = choice.SavedVariant
		}
		switch {
		case isFav:
			c := choice
			favByRank[favRank[key]] = &c
		case isRec:
			c := choice
			recByRank[recRank[key]] = &c
		default:
			rest = append(rest, choice)
		}
	}
	for _, c := range favByRank {
		if c != nil {
			favs = append(favs, *c)
		}
	}
	for _, c := range recByRank {
		if c != nil {
			recents = append(recents, *c)
		}
	}
	models := make([]OpencodeModelChoice, 0, len(favs)+len(recents)+len(rest))
	models = append(models, favs...)
	models = append(models, recents...)
	models = append(models, rest...)

	body := map[string]any{
		"agent":  cleanLabel(curAgent),
		"agents": agents,
		"models": models,
	}
	if curModel != nil {
		body["model"] = curModel
	}
	return body
}

// herdrOpencodeSet updates the agent, model, and/or effort variant of an
// OpenCode session and answers with opencode_set.
func (d *Daemon) herdrOpencodeSet(dev *Device, l *lan.Link, req json.Number, pane, agent string, model *OpencodeModelRef) {
	answer := func(body map[string]any) {
		body["kind"], body["pane"] = "opencode_set", pane
		d.herdrSend(dev, l, withRequest(proto.New(proto.TypeFluxHerdr, body), req))
	}
	d.mu.Lock()
	enabled, control, paired := d.cfg.Herdr, d.cfg.HerdrControl, dev.Paired
	d.mu.Unlock()
	switch {
	case !paired:
		answer(map[string]any{"error": errHerdrNotPaired})
		return
	case !enabled:
		answer(map[string]any{"error": errHerdrDisabled})
		return
	case !control:
		answer(map[string]any{"error": errHerdrControlOff})
		return
	}
	a, why := d.opencodeAgentFor(pane)
	if why != "" {
		answer(map[string]any{"error": why})
		return
	}
	if !validOpencodeField(agent) {
		answer(map[string]any{"error": "The agent name is not valid"})
		return
	}
	agent = strings.TrimSpace(agent)
	var cleanModel *OpencodeModelRef
	if model != nil && (model.ID != "" || model.Provider != "") {
		if !validOpencodeField(model.ID) || !validOpencodeField(model.Provider) || !validOpencodeField(model.Variant) {
			answer(map[string]any{"error": "The model or effort value is not valid"})
			return
		}
		m := OpencodeModelRef{
			ID:       strings.TrimSpace(model.ID),
			Provider: strings.TrimSpace(model.Provider),
			Variant:  strings.TrimSpace(model.Variant),
		}
		if m.ID == "" || m.Provider == "" {
			answer(map[string]any{"error": "Give both model id and provider"})
			return
		}
		cleanModel = &m
	}
	if agent == "" && cleanModel == nil {
		answer(map[string]any{"error": "Give an agent or a model to switch to"})
		return
	}

	switch d.startHerdrSend(dev, pane) {
	case herdrSendUnknown:
		answer(map[string]any{"error": fmt.Sprintf("No agent runs in %s", pane)})
		return
	case herdrSendBusy:
		answer(map[string]any{"error": errHerdrBusy})
		return
	}

	go func() {
		defer d.endHerdrSend(dev)
		defer d.herdrRecover("opencode_set", func() {
			answer(map[string]any{"error": "fluxd could not update the OpenCode settings"})
		})
		ctx, cancel := context.WithTimeout(d.ctx, opencodeAPITimeout)
		defer cancel()
		reply := map[string]any{}
		if agent != "" {
			if _, err := opencodeAPIFn(ctx, a.dir, "POST", "/api/session/"+a.session+"/agent", map[string]any{"agent": agent}); err != nil {
				answer(map[string]any{"error": opencodeSetError(err)})
				return
			}
			d.logf("%s switched the OpenCode agent in %s to %s", d.nameOf(dev), pane, agent)
			reply["agent"] = agent
		}
		if cleanModel != nil {
			ref := map[string]any{"id": cleanModel.ID, "providerID": cleanModel.Provider}
			if cleanModel.Variant != "" && cleanModel.Variant != "default" {
				ref["variant"] = cleanModel.Variant
			}
			if _, err := opencodeAPIFn(ctx, a.dir, "POST", "/api/session/"+a.session+"/model", map[string]any{"model": ref}); err != nil {
				answer(map[string]any{"error": opencodeSetError(err)})
				return
			}
			label := cleanModel.ID
			if cleanModel.Variant != "" && cleanModel.Variant != "default" {
				label += " (" + cleanModel.Variant + ")"
			}
			d.logf("%s switched the OpenCode model in %s to %s", d.nameOf(dev), pane, label)
			reply["model"] = cleanModel
		}
		d.staleHerdrOutput(pane)
		answer(reply)
	}()
}

func opencodeSetError(err error) string {
	var apiE *opencodeAPIError
	if errors.As(err, &apiE) && apiE.notFound() {
		return "This OpenCode session runs on a private server. Use Live to change its model or effort."
	}
	return "OpenCode refused the change: " + cleanLabel(lastLine(err.Error()))
}
