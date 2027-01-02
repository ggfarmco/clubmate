package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/provenance"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	stopRootWait = 4 * time.Second
	testApps     = runtime.TestApps("/tmp")

	busySelf  = "The agent is still working. Close the session and stop its turn?"
	busyChild = "A child session is still working. Close the session and its child sessions?"
	busyBoth  = "The agent and a child session are still working. Close the session and its child sessions?"
	busyAside = "Close without sending?"
)

type busyResult struct {
	Busy    bool   `json:"busy"`
	Message string `json:"message"`
}

type dropState int

const (
	dropClosed dropState = iota + 1
	dropRemoved
)

func closeBusy(rec record, kids map[string][]*record) busyResult {
	self := turnActive(rec)
	child := activeDescendant(rec.ID, kids, map[string]bool{}) != ""
	switch {
	case self && child:
		return busyResult{Busy: true, Message: busyBoth}
	case self:
		return busyResult{Busy: true, Message: busySelf}
	case child:
		return busyResult{Busy: true, Message: busyChild}
	}
	return busyResult{}
}

func (a *app) closeAsk(rec record, kids map[string][]*record) busyResult {
	busy := closeBusy(rec, kids)
	if busy.Busy || !rec.isAside() || rec.Aside.Sent {
		return busy
	}
	if s := a.session(rec.ID); s != nil && s.currentTurn() > 0 {
		return busyResult{Busy: true, Message: busyAside}
	}
	return busy
}

func (a *app) closeTree(ctx context.Context, s *session) {
	defer a.watchdog.closingTree(s.snapshot().ID)()
	seen := map[string]bool{}
	var walk func(*session)
	walk = func(x *session) {
		id := x.snapshot().ID
		if seen[id] {
			return
		}
		seen[id] = true
		if x.snapshot().isAside() {
			logError("delete aside", a.deleteSession(ctx, x, true))
			return
		}
		a.closeSession(ctx, x, false)
		a.spawnMu.Lock()
		children := a.children(id)
		a.spawnMu.Unlock()
		for _, c := range children {
			walk(c)
		}
	}
	walk(s)
}

func (a *app) unused(s *session) bool {
	s.mu.Lock()
	if s.rec.Turns > 0 {
		s.mu.Unlock()
		return false
	}
	s.loadLocked()
	idle := s.loaded && !s.prompted && s.turn == 0 && !s.running && s.sending == nil && len(s.queue) == 0
	rec := s.rec
	s.mu.Unlock()
	if !idle || rec.closed() || rec.lineage != (lineage{Root: rec.Root}) || rec.Aside != nil || rec.Run != nil || rec.CronJob != "" || rec.Trigger != "" {
		return false
	}
	a.spawnMu.Lock()
	defer a.spawnMu.Unlock()
	return len(a.children(rec.ID)) == 0
}

func (a *app) deleteTree(ctx context.Context, s *session) error {
	defer a.watchdog.closingTree(s.snapshot().ID)()
	seen := map[string]bool{}
	var walk func(*session) error
	walk = func(x *session) error {
		id := x.snapshot().ID
		if seen[id] {
			return nil
		}
		seen[id] = true
		a.closeSession(ctx, x, true)
		a.spawnMu.Lock()
		children := a.children(id)
		a.spawnMu.Unlock()
		var errs []error
		for _, c := range children {
			errs = append(errs, walk(c))
		}
		return errors.Join(append(errs, a.deleteSession(ctx, x, true))...)
	}
	return walk(s)
}

func (a *app) noteBranch(ctx context.Context, s *session) {
	rec := s.snapshot()
	if rec.closed() || rec.Worktree == "" || rec.restricted() {
		return
	}
	branch, err := gitrepo.Branch(ctx, rec.Worktree)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.rec.ClosedBranch = branch
	s.mu.Unlock()
}

func (a *app) closeSession(ctx context.Context, s *session, remove bool) *agentProc {
	return a.closeSessionAs(ctx, s, actorUser, remove)
}

func (a *app) closeGone(ctx context.Context, left []*session) {
	for _, s := range left {
		closing, cancel := context.WithTimeout(ctx, callTimeout)
		a.closeSessionAs(closing, s, actorClubmate, false)
		cancel()
	}
}

func (a *app) closeSessionAs(ctx context.Context, s *session, actor string, remove bool) *agentProc {
	a.noteBranch(ctx, s)
	s.mu.Lock()
	p, agentID, running, rec := s.proc, s.rec.AgentSessionID, s.running, s.rec
	s.dropProcLocked()
	s.running = false
	s.epoch++
	s.dropBackgroundLocked()
	unread := s.unreadLocked()
	s.queue, s.sending = nil, nil
	s.rec.closeAllDocs(docCut, docClosedWhy)
	if s.rec.handingOff() {
		s.queue, unread = unread, nil // the queue waits for the next session
	}
	s.cancelPermissionsLocked()
	dropped, spares := s.endCallsLocked(true)
	if !s.rec.closed() {
		s.recordLocked(actor, kindClose, harness.SessionRef{SessionID: agentID})
		s.cancelAskDocsLocked()
		s.rec.dropHandoffAsk()
		s.setStatusLocked(statusClosed, "")
	}
	ended := s.turnLocked()
	s.mu.Unlock()
	if !rec.isAside() {
		a.journalSession(s)
	}
	a.dropVerdicts(heldOf(dropped))
	a.dropSpares(spares)
	if running {
		s.turned(ended)
	}
	s.changed(changeStatus, true)
	if !rec.isAside() {
		a.asideMu.Lock()
		asides := a.asides(rec.ID)
		a.asideMu.Unlock()
		for _, x := range asides {
			logError("delete aside", a.deleteSession(ctx, x, true))
		}
	}
	if !rec.handingOff() {
		logError("mark the test apps of "+rec.ID, testApps.Ended(rec.ID))
		if gone := s.endPluginAsks(); len(gone) > 0 {
			a.asksClosed(ctx, s, gone)
		}
	}
	a.wakeOpenAging()
	a.gateTurnEnded(s, false)
	a.landerClosed(ctx, s)
	a.tellDropped(rec, fromAgents(unread), droppedClosed)
	a.questions.Lost(promptIDs(unread))
	a.cancelSignIn(ctx, rec.Workspace, rec.ID)
	if p == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if running {
		_ = p.conn.Cancel(ctx, agentID)
	}
	_ = p.conn.Close(ctx, agentID, remove)
	p.unregister(agentID)
	a.release(p)
	return p
}

func (a *app) deleteSession(ctx context.Context, s *session, remote bool) error {
	a.closeSession(ctx, s, remote)
	s.log.Flush()
	target, timed := a.times.keepLog(s.snapshot(), s.log.Size())
	s.mu.Lock()
	s.deleted = true
	rec := s.rec
	moved := timed && s.log.MoveTo(target) == nil
	var err error
	if !moved {
		err = s.log.Remove()
	}
	s.mu.Unlock()
	switch {
	case moved:
		a.times.deleted(rec.ID)
	case timed:
		a.times.dropLog(rec.ID)
	}
	a.texts.Forget(logPath(a.stateDir, rec.ID))
	a.usage.Fold(rec.ID, spendParent(rec))
	err = errors.Join(err, a.dropUploads(rec.ID), a.dropHome(rec))
	a.mu.Lock()
	delete(a.sessions, rec.ID)
	delete(a.dropped, rec.ID)
	a.mu.Unlock()
	recordsRev.Add(1)
	a.forgetJournaled(rec.ID)
	a.baseCache.forget(rec.ID)
	if rec.handingOff() {
		h := &handover{app: a, old: s}
		err = errors.Join(err, h.dropHeir(ctx, record{ID: rec.Handing, Workspace: rec.Workspace}))
	}
	a.notes.superseded(rec.ID)
	a.notes.mark(s, changeDeleted, true)
	a.forgetSession(ctx, rec.Workspace, rec.ID)
	a.kick(rec.Workspace)
	refsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refsTimeout)
	defer cancel()
	return errors.Join(err, a.deleteRefs(refsCtx, rec))
}

func (a *app) dropHome(rec record) error {
	if rec.Agent != agentQwen || !agentsapi.Valid(rec.ID) {
		return nil
	}
	return os.RemoveAll(filepath.Join(a.stateDir, "qwen-code", "homes", rec.ID))
}

func (a *app) deleteRefs(ctx context.Context, rec record) error {
	if _, err := os.Stat(rec.Worktree); err == nil {
		return dropCheckpoints(ctx, rec)
	}
	p, err := a.host.GetWorkspace(ctx, rec.Workspace)
	if workspaceGone(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete checkpoints of %s: %w", rec.ID, err)
	}
	var errs []error
	for _, repo := range p.Paths() {
		errs = append(errs, provenance.DeleteCheckpoints(ctx, repo, rec.ID))
	}
	return errors.Join(errs...)
}

func workspaceGone(err error) bool {
	rpcErr, ok := errors.AsType[*jsonrpc2.Error](err)
	return ok && rpcErr.Code == contract.CodeNotFound && contract.ReasonIn(rpcErr.Data) == contract.ReasonStale
}

func (a *app) stopRoot(ctx context.Context, root, except string) error {
	ctx, cancel := context.WithTimeout(ctx, stopRootWait)
	defer cancel()
	root = gitrepo.Canonical(root)
	inside := func(dir string) bool { return gitrepo.Within(gitrepo.Canonical(dir), root) }
	a.mu.Lock()
	var hit []*session
	var kept *agentProc
	for id, s := range a.sessions {
		if id == except {
			s.mu.RLock()
			kept = s.proc
			s.mu.RUnlock()
			continue
		}
		if inside(s.snapshot().Worktree) {
			a.dropped[id] = max(a.dropped[id], dropClosed)
			hit = append(hit, s)
		}
	}
	a.mu.Unlock()
	for _, s := range hit {
		a.closeSession(ctx, s, false)
	}
	for _, s := range hit {
		for _, c := range a.children(s.snapshot().ID) {
			a.permissionsDue(c)
		}
	}
	a.mu.Lock()
	var procs []*agentProc
	for p := range a.live {
		if p != kept && inside(p.root) {
			procs = append(procs, p)
		}
	}
	for k, slot := range a.procs {
		if slot.proc != nil && slot.proc != kept && inside(slot.proc.root) {
			delete(a.procs, k)
		}
	}
	a.mu.Unlock()
	for _, p := range procs {
		go p.shutdown()
	}
	for _, p := range procs {
		select {
		case <-p.exited:
		case <-ctx.Done():
		}
	}
	a.dropHookPrimaries(root)
	refsCtx, refsCancel := context.WithTimeout(context.WithoutCancel(ctx), refsTimeout)
	defer refsCancel()
	var errs []error
	for _, s := range hit {
		errs = append(errs, dropCheckpoints(refsCtx, s.snapshot()))
	}
	return errors.Join(errs...)
}

func (a *app) dropWorkspace(workspaceID string, match func(record) bool, remove bool) {
	ctx, cancel := context.WithTimeout(a.host.Own("drop the sessions of a workspace"), refsTimeout)
	defer cancel()
	want := dropClosed
	if remove {
		want = dropRemoved
	}
	a.mu.Lock()
	all := slices.Collect(maps.Values(a.sessions))
	a.mu.Unlock()
	for _, s := range all {
		rec := s.snapshot()
		if rec.Workspace != workspaceID || (match != nil && !match(rec)) || !a.claimDrop(rec.ID, want) {
			continue
		}
		var err error
		if remove {
			err = a.deleteSession(ctx, s, false)
		} else {
			a.closeSession(ctx, s, false)
			err = a.deleteRefs(ctx, rec)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: drop session:", err)
		}
	}
}

func (a *app) worktreeGone(rec record) bool {
	if s := a.session(rec.ID); s != nil && s.settingUp() {
		return false
	}
	_, err := os.Stat(rec.Worktree)
	return errors.Is(err, os.ErrNotExist)
}

func (a *app) claimDrop(id string, want dropState) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions[id] == nil || a.dropped[id] >= want {
		return false
	}
	a.dropped[id] = want
	return true
}
