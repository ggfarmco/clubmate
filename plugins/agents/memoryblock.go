package main

import (
	"context"
	"encoding/json"
	"slices"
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
	Engine    string   `json:"engine"`
	PathRepos []string `json:"pathRepos"`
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
	var m memoryEngine
	if err := a.host.RunCommand(ctx, cmdid.MemoryEngine, "", struct{}{}, &m); err != nil {
		return
	}
	a.setMemoryEngine(ctx, m)
}

func (a *app) memoryChanged(ctx context.Context, payload json.RawMessage) {
	var m memoryEngine
	if json.Unmarshal(payload, &m) != nil {
		return
	}
	a.setMemoryEngine(ctx, m)
}

func (a *app) setMemoryEngine(ctx context.Context, m memoryEngine) {
	slices.Sort(m.PathRepos)
	a.memMu.Lock()
	same := a.mem.Engine == m.Engine && slices.Equal(a.mem.PathRepos, m.PathRepos)
	a.mem = m
	a.memMu.Unlock()
	if same {
		return
	}
	logError("store the memory engine", a.host.StorageSet(ctx, memoryEngineKey, m))
	logError("write the tool hooks", a.syncToolHooks(ctx))
}

func (a *app) memoryOn() bool {
	a.memMu.Lock()
	defer a.memMu.Unlock()
	return a.mem.Engine == memoryEnginePlugin
}

func (a *app) memoryPathRepos() []string {
	a.memMu.Lock()
	defer a.memMu.Unlock()
	if a.mem.Engine != memoryEnginePlugin {
		return nil
	}
	return slices.Clone(a.mem.PathRepos)
}

func hearsMemory(rec record) bool {
	return rec.SystemPrompt == "" && !rec.isAside() && rec.GateFor == nil && rec.Night == ""
}

func (a *app) memoryBlock(ctx context.Context, rec record, compacted bool) string {
	if !a.memoryOn() || !hearsMemory(rec) || rec.MemoryBlockTurn != 0 && !compacted {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, memoryCallTimeout)
	defer cancel()
	var out memoryBlockReply
	if err := a.host.RunCommand(ctx, cmdid.MemoryBlock, "", map[string]string{"session": rec.ID, "worktree": rec.Worktree}, &out); err != nil {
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
