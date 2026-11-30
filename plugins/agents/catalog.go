package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

const (
	catalogFile       = "catalog.json"
	catalogReady      = "ready"
	catalogSignIn     = "sign in"
	catalogSigningIn  = "signing in"
	catalogFailed     = "failed"
	catalogInstalling = "installing"
	catalogNotRunning = "not installed"
	installWord       = "install"
	defaultAgentWord  = "default"
	defaultModel      = "default"
)

var stateWords = map[string]string{
	catalogSignIn:     "sign in",
	catalogSigningIn:  "signing in…",
	catalogFailed:     "sign-in failed",
	catalogInstalling: "installing…",
}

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
}

type catalogArgs struct {
	Agent string `json:"agent"`
	Root  string `json:"root"`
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

func (c *catalog) note(agentID string, modes *acp.SessionModeState, opts []acp.SessionConfigOption) {
	e := catalogEntry{Agent: agentID, Models: []agentsapi.Option{}, Efforts: []agentsapi.Option{}, Modes: []agentsapi.Option{}}
	for _, o := range opts {
		switch o.Category {
		case acp.CategoryModel:
			e.Models, e.Default = choiceOptions(o), o.Current()
			for i, m := range e.Models {
				e.Models[i].Short = modelShort(agentID, m.Value, m.Label)
			}
		case acp.CategoryThoughtLevel:
			e.Efforts = choiceOptions(o)
		case acp.CategoryMode:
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
	c.entries[agentID] = e
	data, err := json.Marshal(c.entries)
	if err == nil {
		err = writeAtomic(c.path, data)
	}
	logError("save the model catalog", err)
}

func choiceOptions(o acp.SessionConfigOption) []agentsapi.Option {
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
	ready     bool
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
}

func (a *app) agentList(ctx context.Context, args catalogArgs) (catalogResult, error) {
	ids := agent.IDs()
	if args.Agent != "" {
		if _, ok := agent.Get(args.Agent); !ok {
			return catalogResult{}, fmt.Errorf("%w: %s", errUnknownAgent, args.Agent)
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
	out := catalogResult{Agents: make([]catalogEntry, 0, len(bases))}
	for _, b := range bases {
		out.Agents = append(out.Agents, a.liveEntry(b))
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
		e.Label, e.First = ag.Label(), id == agent.Default()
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
		out = append(out, agentBase{entry: e, ready: ran || a.agentInstalled(id), transient: transient})
	}
	return out
}

func (a *app) liveEntry(b agentBase) catalogEntry {
	e := b.entry
	e.State, e.Failure = a.agentState(e.Agent, b.ready)
	e.Word = stateWords[e.State]
	if e.Word == "" && e.First {
		e.Word = defaultAgentWord
	}
	if e.State == catalogNotRunning {
		e.Word = installWord
		if s, sized := agentByID(e.Agent).(agent.Sized); sized {
			e.Word += " · " + s.InstallSize()
		}
	}
	if e.Blocked != "" {
		e.Word = blockedWord
	}
	return e
}

func (a *app) agentState(id string, ready bool) (string, string) {
	a.uiMu.Lock()
	installing, browsing, failure := a.installing[id], a.browserAuth[id] != nil, a.signInFailed[id]
	a.uiMu.Unlock()
	switch {
	case installing:
		return catalogInstalling, ""
	case browsing:
		return catalogSigningIn, ""
	case failure != "":
		return catalogFailed, failure
	case a.signInWaits(id):
		return catalogSignIn, ""
	case ready:
		return catalogReady, ""
	}
	return catalogNotRunning, ""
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
		rec := s.snapshot()
		if rec.Agent != agentID || rec.closed() {
			continue
		}
		a.uiMu.Lock()
		_, waits := a.auth[rec.ID]
		a.uiMu.Unlock()
		if waits || rec.SignIn != "" {
			return true
		}
	}
	return false
}

type agentMark struct {
	Monogram string `json:"monogram"`
	Label    string `json:"label"`
}

type rowAgentInfo struct {
	Mark  *agentMark
	Short string
	Words string
}

func (a *app) rowAgent(rec record) rowAgentInfo {
	id := agentByID(rec.Agent).ID()
	label := agentLabel(id)
	model := rec.ModelName
	if rec.ModelID == defaultModel {
		model = ""
	}
	mark := &agentMark{Monogram: agent.Monogram(label), Label: strings.Join(nonEmpty(label, model), " · ")}
	words := strings.Join(nonEmpty(label, model, rec.EffortName), " · ")
	short := modelShort(id, rec.ModelID, rec.ModelName)
	if id == agent.Default() {
		if e, ok := a.catalogEntry(id); ok && e.Default == rec.ModelID {
			short = ""
		}
	}
	return rowAgentInfo{Mark: mark, Short: short, Words: words}
}

func (a *app) catalogEntry(id string) (catalogEntry, bool) {
	if a.catalog == nil {
		return catalogEntry{}, false
	}
	return a.catalog.get(id)
}
