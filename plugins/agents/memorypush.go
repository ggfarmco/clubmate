package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/files"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/toolgate"
)

type memoryPathsReply struct {
	Text string `json:"text"`
}

func (a *app) pushMemory(s *session, c editedCall) {
	rec := s.snapshot()
	repos := a.memory.memoryPathRepos(rec.Workspace)
	if len(repos) == 0 || !hearsMemory(rec) {
		return
	}
	ctx, cancel := context.WithTimeout(a.host.Own("give memory notes to a session"), memoryCallTimeout)
	defer cancel()
	primary, err := a.hookPrimary(ctx, rec.Worktree)
	if err != nil || !slices.Contains(repos, primary) || !s.claimMemoryCall(c.id) {
		return
	}
	var out memoryPathsReply
	if err := a.host.RunCommand(ctx, cmdid.MemoryPaths, "", map[string]any{"in": rec.Workspace, "session": rec.ID, "worktree": rec.Worktree, "paths": c.paths}, &out); err != nil {
		s.releaseMemoryCall(c.id)
		logError("memory paths "+rec.ID, err)
		return
	}
	if out.Text == "" {
		return
	}
	if c.dir == "" {
		s.memMu.Lock()
		s.memPending = append(s.memPending, out.Text)
		s.memMu.Unlock()
		return
	}
	path := filepath.Join(c.dir, toolHookFindings, c.id+toolgate.MemorySuffix)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		logError("write a memory push", err)
		return
	}
	if err := files.Save(path, []byte(out.Text)); err != nil {
		logError("write a memory push", err)
		return
	}
	s.memMu.Lock()
	s.memFiles = append(s.memFiles, path)
	s.memMu.Unlock()
}

func (s *session) startEdit(c editedCall) {
	pending := c.dir == ""
	if pending {
		s.memBusy.Add(1)
	}
	go func() {
		if pending {
			defer s.memBusy.Add(-1)
		}
		s.queueEdit(c)
	}()
}

func waitMemoryPushes(busy *atomic.Int32, limit time.Duration) {
	end := time.Now().Add(limit)
	for busy.Load() > 0 && time.Now().Before(end) {
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *session) claimMemoryCall(id string) bool {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	if s.memCalls[id] {
		return false
	}
	if s.memCalls == nil {
		s.memCalls = map[string]bool{}
	}
	s.memCalls[id] = true
	return true
}

func (s *session) releaseMemoryCall(id string) {
	s.memMu.Lock()
	delete(s.memCalls, id)
	s.memMu.Unlock()
}

func (s *session) takeMemoryPending() []harness.ContentBlock {
	waitMemoryPushes(&s.memBusy, memoryCallTimeout)
	s.memMu.Lock()
	defer s.memMu.Unlock()
	texts := s.memPending
	for _, path := range s.memFiles {
		raw, err := os.ReadFile(path)
		if err == nil && os.Remove(path) == nil {
			texts = append(texts, string(raw))
		}
	}
	out := make([]harness.ContentBlock, 0, len(texts))
	for _, text := range texts {
		out = append(out, harness.ContentBlock{Type: "text", Text: text})
	}
	s.memPending, s.memFiles = nil, nil
	return out
}
