package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

const (
	memoryEngineKey    = "memory-engine"
	memoryChangedTopic = "memory.changed"
	memoryPlugin       = "memory"
	memorySource       = "plugin:memory"
	memoryEnginePlugin = "plugin"
	memoryCallTimeout  = 2 * time.Second
)

type memoryHooksCore interface {
	syncToolHooks(ctx context.Context) error
}

type memoryHooks struct {
	core       memoryHooksCore
	host       *pluginsdk.Host
	notes      *notifier
	mem        memoryEngine
	memApplyMu sync.Mutex
	memMu      sync.Mutex
	memSeen    int
}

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

func (mh *memoryHooks) loadMemoryEngine(ctx context.Context) {
	var m memoryEngine
	if _, err := mh.host.StorageGet(ctx, memoryEngineKey, &m); err != nil {
		logError("read the memory engine", err)
		return
	}
	mh.memMu.Lock()
	mh.mem = m
	mh.memMu.Unlock()
}

func (mh *memoryHooks) refreshMemoryEngine(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, memoryCallTimeout)
	defer cancel()
	mh.memMu.Lock()
	seen := mh.memSeen
	mh.memMu.Unlock()
	var m memoryEngine
	if err := mh.host.RunCommand(ctx, cmdid.MemoryEngine, "", struct{}{}, &m); err != nil {
		return
	}
	mh.memApplyMu.Lock()
	defer mh.memApplyMu.Unlock()
	mh.memMu.Lock()
	late := mh.memSeen != seen
	mh.memMu.Unlock()
	if !late {
		mh.setMemoryEngine(ctx, m)
	}
}

func (mh *memoryHooks) memoryChanged(ctx context.Context, payload json.RawMessage) {
	var m memoryEngine
	if json.Unmarshal(payload, &m) != nil || m.Workspaces == nil {
		return
	}
	mh.memApplyMu.Lock()
	defer mh.memApplyMu.Unlock()
	mh.memMu.Lock()
	mh.memSeen++
	mh.memMu.Unlock()
	mh.setMemoryEngine(ctx, m)
}

func (mh *memoryHooks) setMemoryEngine(ctx context.Context, m memoryEngine) {
	if m.Workspaces == nil {
		return
	}
	m.Engine = ""
	m.Workspaces = slices.DeleteFunc(m.Workspaces, func(w memoryWorkspace) bool { return w.Engine != memoryEnginePlugin })
	slices.SortFunc(m.Workspaces, func(x, y memoryWorkspace) int { return strings.Compare(x.ID, y.ID) })
	slices.Sort(m.PathRepos)
	mh.memMu.Lock()
	same := mh.mem.equal(m)
	mh.mem = m
	mh.memMu.Unlock()
	if same {
		return
	}
	logError("store the memory engine", mh.host.StorageSet(ctx, memoryEngineKey, m))
	logError("write the tool hooks", mh.core.syncToolHooks(ctx))
}

func (mh *memoryHooks) memoryState() memoryEngine {
	mh.memMu.Lock()
	defer mh.memMu.Unlock()
	return mh.mem
}

func (mh *memoryHooks) memoryOn(workspace string) bool {
	return mh.memoryState().on(workspace)
}

func (mh *memoryHooks) memoryPathRepos(workspace string) []string {
	m := mh.memoryState()
	if !m.on(workspace) {
		return nil
	}
	return slices.Clone(m.PathRepos)
}

func (mh *memoryHooks) memoryHookRepos() []string {
	m := mh.memoryState()
	if !m.anyOn() {
		return nil
	}
	return slices.Clone(m.PathRepos)
}

func hearsMemory(rec record) bool {
	return rec.SystemPrompt == "" && !rec.isAside() && rec.GateFor == nil && rec.Night == ""
}

func (mh *memoryHooks) memoryBlock(ctx context.Context, rec record, compacted bool) string {
	if !mh.memoryOn(rec.Workspace) || !hearsMemory(rec) || rec.MemoryBlockTurn != 0 && !compacted {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, memoryCallTimeout)
	defer cancel()
	var out memoryBlockReply
	if err := mh.host.RunCommand(ctx, cmdid.MemoryBlock, "", map[string]string{"in": rec.Workspace, "session": rec.ID, "worktree": rec.Worktree}, &out); err != nil {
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

func (mh *memoryHooks) markMemoryBlock(ctx context.Context, s *session, turn int) {
	s.mu.Lock()
	s.rec.MemoryBlockTurn = turn
	s.mu.Unlock()
	mh.notes.persist(ctx, s)
}
