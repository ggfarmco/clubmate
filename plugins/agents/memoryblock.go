package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
)

const (
	memoryEngineKey    = "memory-engine"
	memoryChangedTopic = "memory.changed"
	memoryPlugin       = "memory"
	memorySource       = "plugin:memory"
	memoryEnginePlugin = "plugin"
	memoryCallTimeout  = 2 * time.Second
)

type memoryEngine struct {
	Engine     string            `json:"engine,omitempty"`
	Workspaces []memoryWorkspace `json:"workspaces"`
	PathRepos  []string          `json:"pathRepos"`
}

type memoryWorkspace struct {
	ID     string `json:"id"`
	Engine string `json:"engine"`
}

func (m memoryEngine) on(workspace string) bool {
	if workspace == "" {
		return false
	}
	return m.Engine == memoryEnginePlugin || slices.Contains(m.Workspaces, memoryWorkspace{ID: workspace, Engine: memoryEnginePlugin})
}

func (m memoryEngine) anyOn() bool {
	return m.Engine == memoryEnginePlugin || slices.ContainsFunc(m.Workspaces, func(w memoryWorkspace) bool { return w.Engine == memoryEnginePlugin })
}

func (m memoryEngine) equal(o memoryEngine) bool {
	return m.Engine == o.Engine && slices.Equal(m.Workspaces, o.Workspaces) && slices.Equal(m.PathRepos, o.PathRepos)
}

type memoryBlockReply struct {
	Text string `json:"text"`
}

func (a *app) loadMemoryEngine(ctx context.Context) {
	var m memoryEngine
	if _, err := a.host.StorageGet(ctx, memoryEngineKey, &m); err != nil {
		logError("read the memory engine", err)
		return
	}
	a.memMu.Lock()
	a.mem = m
	a.memMu.Unlock()
}

func (a *app) refreshMemoryEngine(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, memoryCallTimeout)
	defer cancel()
	a.memMu.Lock()
	seen := a.memSeen
	a.memMu.Unlock()
	var m memoryEngine
	if err := a.host.RunCommand(ctx, cmdid.MemoryEngine, "", struct{}{}, &m); err != nil {
		return
	}
	a.memApplyMu.Lock()
	defer a.memApplyMu.Unlock()
	a.memMu.Lock()
	late := a.memSeen != seen
	a.memMu.Unlock()
	if !late {
		a.setMemoryEngine(ctx, m)
	}
}

func (a *app) memoryChanged(ctx context.Context, payload json.RawMessage) {
	var m memoryEngine
	if json.Unmarshal(payload, &m) != nil || m.Workspaces == nil {
		return
	}
	a.memApplyMu.Lock()
	defer a.memApplyMu.Unlock()
	a.memMu.Lock()
	a.memSeen++
	a.memMu.Unlock()
	a.setMemoryEngine(ctx, m)
}

func (a *app) setMemoryEngine(ctx context.Context, m memoryEngine) {
	if m.Workspaces == nil {
		return
	}
	m.Engine = ""
	m.Workspaces = slices.DeleteFunc(m.Workspaces, func(w memoryWorkspace) bool { return w.Engine != memoryEnginePlugin })
	slices.SortFunc(m.Workspaces, func(x, y memoryWorkspace) int { return strings.Compare(x.ID, y.ID) })
	slices.Sort(m.PathRepos)
	a.memMu.Lock()
	same := a.mem.equal(m)
	a.mem = m
	a.memMu.Unlock()
	if same {
		return
	}
	logError("store the memory engine", a.host.StorageSet(ctx, memoryEngineKey, m))
	logError("write the tool hooks", a.syncToolHooks(ctx))
}

func (a *app) memoryState() memoryEngine {
	a.memMu.Lock()
	defer a.memMu.Unlock()
	return a.mem
}

func (a *app) memoryOn(workspace string) bool {
	return a.memoryState().on(workspace)
}

func (a *app) memoryPathRepos(workspace string) []string {
	m := a.memoryState()
	if !m.on(workspace) {
		return nil
	}
	return slices.Clone(m.PathRepos)
}

func (a *app) memoryHookRepos() []string {
	m := a.memoryState()
	if !m.anyOn() {
		return nil
	}
	return slices.Clone(m.PathRepos)
}

func hearsMemory(rec record) bool {
	return rec.SystemPrompt == "" && !rec.isAside() && rec.GateFor == nil && rec.Night == ""
}

func (a *app) memoryBlock(ctx context.Context, rec record, compacted bool) string {
	if !a.memoryOn(rec.Workspace) || !hearsMemory(rec) || rec.MemoryBlockTurn != 0 && !compacted {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, memoryCallTimeout)
	defer cancel()
	var out memoryBlockReply
	if err := a.host.RunCommand(ctx, cmdid.MemoryBlock, "", map[string]string{"in": rec.Workspace, "session": rec.ID, "worktree": rec.Worktree}, &out); err != nil {
		logError("memory block "+rec.ID, err)
		return ""
	}
	return out.Text
}

func (s *session) compactedSinceLocked(turn int) bool {
	if turn == 0 {
		return false
	}
	for _, en := range s.entries {
		if en.Kind == entryCompaction && en.Turn >= turn && en.Compaction != nil && en.Compaction.Status == compactionCompleted {
			return true
		}
	}
	return false
}

func (a *app) markMemoryBlock(ctx context.Context, s *session, turn int) {
	s.mu.Lock()
	s.rec.MemoryBlockTurn = turn
	s.mu.Unlock()
	a.notes.persist(ctx, s)
}
