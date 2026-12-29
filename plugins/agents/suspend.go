package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/proc"
	"clubmate/plugins/agents/acp"
)

const (
	suspendAfter    = 10 * time.Minute
	suspendTick     = time.Minute
	suspendAfterEnv = "CLUBMATE_AGENTS_SUSPEND_AFTER"
	startupGrace    = 30 * time.Second
	fsmonitorDaemon = "fsmonitor--daemon"
)

var shells = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh", "csh"}

func (a *app) suspendIdleLoop(after time.Duration) {
	if after <= 0 {
		return
	}
	t := time.NewTicker(max(min(suspendTick, after/2), time.Millisecond))
	defer t.Stop()
	for {
		select {
		case <-a.quit:
			return
		case <-t.C:
			a.suspendIdle(after)
			a.unloadIdle(after)
		}
	}
}

func (a *app) suspendIdle(after time.Duration) {
	a.mu.Lock()
	var idle []*session
	for id, s := range a.sessions {
		if a.dropped[id] == 0 {
			idle = append(idle, s)
		}
	}
	a.mu.Unlock()
	table := sync.OnceValues(proc.List)
	for _, s := range idle {
		if id, ok := s.suspendable(after); ok && a.runningChildren(id) == 0 && a.resumes(id) {
			a.suspend(s, after, table)
		}
	}
}

func (s *session) suspendable(after time.Duration) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.ID, s.proc != nil && s.idleLocked(after)
}

func (a *app) suspend(s *session, after time.Duration, table func() ([]proc.Process, error)) {
	if !s.attachMu.TryLock() {
		return
	}
	defer s.attachMu.Unlock()
	s.mu.Lock()
	p, idle, prompted := s.proc, s.idleLocked(after), s.prompted
	s.mu.Unlock()
	if p == nil || !idle || prompted && p.caps.SessionCapabilities.Resume == nil {
		return
	}
	if procs, err := table(); err != nil || backgroundWork(p.pgid, procs, proc.ReadArgs) {
		return
	}
	s.mu.Lock()
	if s.proc != p || !s.idleLocked(after) {
		s.mu.Unlock()
		return
	}
	agentID := s.rec.AgentSessionID
	s.dropProcLocked()
	s.rec.Suspended = true
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	a.closeAgentSession(p, agentID)
}

func (a *app) closeAgentSession(p *agentProc, agentID string) {
	if p.caps.SessionCapabilities.Close != nil {
		ctx, cancel := context.WithTimeout(a.host.Own("close an agent session"), callTimeout)
		_ = p.conn.Call(ctx, acp.MethodSessionClose, acp.SessionRequest{SessionID: agentID}, nil)
		cancel()
	}
	p.unregister(agentID)
	a.release(p)
}

func (a *app) liveProc(s *session) (*agentProc, string, error) {
	s.mu.Lock()
	p, agentID := s.proc, s.rec.AgentSessionID
	s.mu.Unlock()
	if p != nil {
		return p, agentID, nil
	}
	p, err := a.attach(a.host.Own("start the agent of a session"), s)
	if err != nil {
		return nil, "", err
	}
	return p, s.snapshot().AgentSessionID, nil
}

func (u *uiState) resumes(id string) bool {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	return !u.noResume[id]
}

func (s *session) idleLocked(after time.Duration) bool {
	switch {
	case s.rec.closed(), s.deleted, s.running, len(s.perms) > 0, len(s.queue) > 0, len(s.calls) > 0:
		return false
	case s.rec.Status != statusDone && s.rec.Status != statusIdle:
		return false
	}
	return time.Since(s.rec.UpdatedAt) >= after
}

func backgroundWork(leader int, procs []proc.Process, args func(int) []string) bool {
	kids := childrenOf(procs)
	var late func(pid int, since time.Time) bool
	late = func(pid int, since time.Time) bool {
		for _, c := range kids[pid] {
			if agentHelper(c, args) {
				continue
			}
			if isShell(c.Comm) || c.StartTime.After(since) || late(c.PID, since) {
				return true
			}
		}
		return false
	}
	for _, top := range kids[leader] {
		if agentHelper(top, args) {
			continue
		}
		if isShell(top.Comm) || late(top.PID, top.StartTime.Add(startupGrace)) {
			return true
		}
	}
	return false
}

func agentHelper(p proc.Process, args func(int) []string) bool {
	if !isShell(p.Comm) && filepath.Base(p.Comm) != "git" {
		return false
	}
	return slices.Contains(args(p.PID), fsmonitorDaemon)
}

func isShell(comm string) bool {
	return slices.Contains(shells, strings.TrimPrefix(filepath.Base(comm), "-"))
}

func envDelay(name string, def time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents:", name+":", err)
		return def
	}
	return d
}
