package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
)

const (
	catalogFile      = "catalog.json"
	defaultAgentWord = "default"
	defaultModel     = "default"
)

type catalogEntry struct {
	Agent   string             `json:"agent"`
	Label   string             `json:"label"`
	State   string             `json:"state"`
	Models  []agentsapi.Option `json:"models"`
	Efforts []agentsapi.Option `json:"efforts"`
	Modes   []agentsapi.Option `json:"modes"`
	Default string             `json:"default"`
	Word    string             `json:"word,omitempty"`
	Failure string             `json:"failure,omitempty"`
	First   bool               `json:"isDefault,omitempty"`
	Blocked string             `json:"blocked,omitempty"`
	Note    string             `json:"note,omitempty"`
	Can     agentsapi.Can      `json:"can"`
}

type catalogArgs struct {
	Agent string `json:"agent"`
	Root  string `json:"root"`
	For   string `json:"for"`
}

type catalogResult struct {
	Agents []catalogEntry `json:"agents"`
}

type catalog struct {
	path    string
	mu      sync.Mutex
	loaded  bool
	entries map[string]catalogEntry
}

func newCatalog(stateDir string) *catalog {
	return &catalog{path: filepath.Join(stateDir, catalogFile), entries: map[string]catalogEntry{}}
}

func (c *catalog) loadLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	data, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(data, &c.entries)
	}
	logError("read the model catalog", err)
}

func (c *catalog) note(agentID string, modes *harness.ModeState, opts []harness.ConfigOption) {
	e := catalogEntry{Agent: agentID, Models: []agentsapi.Option{}, Efforts: []agentsapi.Option{}, Modes: []agentsapi.Option{}}
	for _, o := range opts {
		switch o.Category {
		case harness.CategoryModel:
			e.Models, e.Default = choiceOptions(o), o.Current()
			for i, m := range e.Models {
				e.Models[i].Short = modelShort(agentID, m.Value, m.Label)
			}
		case harness.CategoryThoughtLevel:
			e.Efforts = choiceOptions(o)
		case harness.CategoryMode:
			if modes == nil {
				e.Modes = choiceOptions(o)
			}
		}
	}
	if modes != nil {
		for _, m := range modes.AvailableModes {
			e.Modes = append(e.Modes, agentsapi.Option{Value: m.ID, Label: modeLabel(agentID, m)})
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	if old := c.entries[agentID]; modes != nil && len(e.Modes) == 1 && len(old.Modes) > 1 {
		// A session with a fixed mode offers only that one.
		e.Modes = old.Modes
	}
	c.entries[agentID] = e
	data, err := json.Marshal(c.entries)
	if err == nil {
		err = files.Save(c.path, data)
	}
	logError("save the model catalog", err)
}

func choiceOptions(o harness.ConfigOption) []agentsapi.Option {
	out := []agentsapi.Option{}
	for _, c := range o.Choices() {
		out = append(out, agentsapi.Option{Value: c.Value, Label: cmp.Or(c.Name, c.Value)})
	}
	return out
}

func (c *catalog) get(agentID string) (catalogEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	e, ok := c.entries[agentID]
	return e, ok
}

func modelShort(agentID, value, label string) string {
	if value == "" || value == defaultModel {
		return ""
	}
	return agent.ModelShort(agentByID(agentID), value, label)
}

func (a *app) modelsCommand(ctx context.Context, run pluginsdk.CommandRun, args catalogArgs) (any, error) {
	if args.Root == "" && run.WorkspaceID != "" {
		if _, root, err := workspaceRoot(ctx, a.host, run.WorkspaceID); err == nil {
			args.Root = root
		}
	}
	return a.agentList(ctx, args)
}

type agentsCache struct {
	mu      sync.Mutex
	entries map[string]agentsCached
}

type agentsCached struct {
	gen   [2]uint64
	bases []agentBase
}

type agentBase struct {
	entry     catalogEntry
	installed bool
	ran       bool
	transient bool
}

func (c *agentsCache) get(root string, gen [2]uint64, build func() []agentBase) []agentBase {
	c.mu.Lock()
	hit, ok := c.entries[root]
	c.mu.Unlock()
	if ok && hit.gen == gen {
		return hit.bases
	}
	bases := build()
	if slices.ContainsFunc(bases, func(b agentBase) bool { return b.transient }) {
		return bases
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]agentsCached{}
	}
	c.entries[root] = agentsCached{gen: gen, bases: bases}
	return bases
}

func (a *app) agentsChanged() {
	a.agentsGen.Add(1)
	select {
	case <-a.loaded:
		a.settingsMoved()
	default:
	}
}

func (a *app) agentList(ctx context.Context, args catalogArgs) (catalogResult, error) {
	ids := agent.IDs()
	if args.Agent != "" {
		if _, ok := agent.Get(args.Agent); !ok {
			return catalogResult{}, agent.Unknown(args.Agent)
		}
		ids = []string{args.Agent}
	}
	build := func() []agentBase { return a.agentBases(ctx, ids, args.Root) }
	var bases []agentBase
	if args.Agent == "" {
		bases = a.agentsCache.get(args.Root, [2]uint64{a.agentsGen.Load(), a.gatesGen.Load()}, build)
	} else {
		bases = build()
	}
	first := a.pick()
	if args.For == agentsapi.ModelsForJob {
		first = rolesPart(a).jobs()
	}
	out := catalogResult{Agents: make([]catalogEntry, 0, len(bases))}
	for _, b := range bases {
		out.Agents = append(out.Agents, a.liveEntry(b, first))
	}
	return out, nil
}

func (a *app) agentBases(ctx context.Context, ids []string, root string) []agentBase {
	out := make([]agentBase, 0, len(ids))
	for _, id := range ids {
		e, ran := a.catalog.get(id)
		if !ran {
			e = catalogEntry{Agent: id, Models: []agentsapi.Option{}, Efforts: []agentsapi.Option{}, Modes: []agentsapi.Option{}}
		}
		ag := agentByID(id)
		e.Label, e.Can = ag.Label(), agent.Can(ag)
		if l, ok := ag.(agent.ModeLister); ok && len(e.Modes) == 0 {
			e.Modes = l.ModeList()
		}
		var transient bool
		if root != "" {
			var gated toolGatedError
			switch err := a.toolGatesAllow(ctx, ag, root); {
			case errors.As(err, &gated):
				e.Blocked = err.Error()
			case err != nil:
				e.Blocked, transient = ag.Label()+" can't run here now: Clubmate could not read this repo's Tool call gates", true
			}
		}
		out = append(out, agentBase{entry: e, installed: a.agentInstalled(id), ran: ran, transient: transient})
	}
	return out
}

func (a *app) liveEntry(b agentBase, first string) catalogEntry {
	e := b.entry
	e.First = e.Agent == first
	facts := a.agentFacts(e.Agent, b.installed, b.ran)
	state := facts.State()
	e.State, e.Failure, e.Word = string(state.Listed()), facts.Failure(), state.Word(installSize(e.Agent))
	if e.Word == "" && e.First {
		e.Word = defaultAgentWord
	}
	e.Note = state.PhoneNote(e.Label, installSize(e.Agent), e.Failure)
	if e.Blocked != "" {
		e.Word, e.Note = blockedWord, ""
	}
	return e
}

func (a *app) agentInstalled(id string) bool {
	if os.Getenv(agent.CommandEnv(id)) != "" {
		return true
	}
	i, ok := agentByID(id).(agent.Installer)
	return !ok || i.Installed(a.stateDir)
}

func (a *app) signInWaits(agentID string) bool {
	for _, s := range a.allSessions() {
		id, facts := s.signInFacts(agentID)
		if id == "" {
			continue
		}
		if runtime.Waits(a.asked(id, facts)) {
			return true
		}
	}
	return false
}

func rowAgentWords(rec record) string {
	model := rec.ModelName
	if rec.ModelID == defaultModel {
		model = ""
	}
	return strings.Join(nonEmpty(agentLabel(agentOf(rec).ID()), model, rec.EffortName), " · ")
}
