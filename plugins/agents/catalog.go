package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/api"
)

const (
	catalogFile       = "catalog.json"
	catalogReady      = "ready"
	catalogSignIn     = "sign in"
	catalogNotRunning = "not installed"
)

type catalogEntry struct {
	Agent   string       `json:"agent"`
	Label   string       `json:"label"`
	State   string       `json:"state"`
	Models  []api.Option `json:"models"`
	Efforts []api.Option `json:"efforts"`
	Modes   []api.Option `json:"modes"`
	Default string       `json:"default"`
}

type catalogArgs struct {
	Agent string `json:"agent"`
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
	e := catalogEntry{Agent: agentID, Models: []api.Option{}, Efforts: []api.Option{}, Modes: []api.Option{}}
	for _, o := range opts {
		switch o.Category {
		case acp.CategoryModel:
			e.Models, e.Default = choiceOptions(o), o.Current()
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
			e.Modes = append(e.Modes, api.Option{Value: m.ID, Label: modeLabel(agentID, m)})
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

func choiceOptions(o acp.SessionConfigOption) []api.Option {
	out := []api.Option{}
	for _, c := range o.Choices() {
		out = append(out, api.Option{Value: c.Value, Label: cmp.Or(c.Name, c.Value)})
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

func (a *app) modelsCommand(_ context.Context, _ pluginsdk.CommandRun, args catalogArgs) (any, error) {
	ids := agent.IDs()
	if args.Agent != "" {
		if _, ok := agent.Get(args.Agent); !ok {
			return nil, fmt.Errorf("%w: %s", errUnknownAgent, args.Agent)
		}
		ids = []string{args.Agent}
	}
	out := catalogResult{Agents: make([]catalogEntry, 0, len(ids))}
	for _, id := range ids {
		e, ok := a.catalog.get(id)
		if !ok {
			e = catalogEntry{Agent: id, State: catalogNotRunning, Models: []api.Option{}, Efforts: []api.Option{}, Modes: []api.Option{}}
		}
		e.Label = agentLabel(id)
		if ok {
			e.State = catalogReady
			if a.signInWaits(id) {
				e.State = catalogSignIn
			}
		}
		out.Agents = append(out.Agents, e)
	}
	return out, nil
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
