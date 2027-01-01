package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/internal/gitrepo"
)

var errParentBranch = errors.New("the parent's branch can't be resolved")

const (
	closeAfterDefault = time.Hour
	closeStale        = 3 * 24 * time.Hour
	closeAfterEnv     = "CLUBMATE_AGENTS_CLOSE_AFTER"
	closeGateEnv      = "CLUBMATE_AGENTS_CLOSE_GATE"
	closeGatePoll     = 20 * time.Millisecond
	jobOwnersLimit    = 3 * time.Second
)

// settleRule says what may count as finished: idleOK a session with no turn yet, evenAsking one whose last message asks, failedOK a child that stopped with an error and waits for nothing.
type settleRule struct {
	after      time.Duration
	idleOK     bool
	evenAsking bool
	failedOK   bool
}

func (r settleRule) ended(rec record) bool {
	switch rec.Status {
	case statusDone:
		return true
	case statusIdle:
		return r.idleOK
	case statusError:
		return r.failedOK && rec.ParentSession != "" && !rec.waitsToContinue()
	}
	return false
}

// staleTree reports whether nothing happened in the open sessions of a tree for so long that a failed child or work that never landed holds it no more.
func staleTree(tree []*session, now time.Time) bool {
	return !slices.ContainsFunc(tree, func(s *session) bool {
		rec := s.snapshot()
		return !rec.closed() && now.Sub(rec.UpdatedAt) < closeStale
	})
}

type ownedJob struct {
	Owner string `json:"owner"`
}

func (a *app) closeDoneLoop() {
	t := time.NewTimer(a.closeTick())
	defer t.Stop()
	for {
		select {
		case <-a.quit:
			return
		case <-t.C:
			if after := time.Duration(a.closeAfter.Load()); after > 0 {
				a.closeDone(after)
			}
			t.Reset(a.closeTick())
		}
	}
}

func (a *app) closeDone(after time.Duration) {
	a.mu.Lock()
	var roots []*session
	for id, s := range a.sessions {
		if rec := s.snapshot(); a.dropped[id] == 0 && a.orphanLocked(rec) && !rec.restricted() && !rec.closed() {
			roots = append(roots, s)
		}
	}
	a.unlandedMu.Lock()
	maps.DeleteFunc(a.unlandedSeen, func(id string, _ unlandedVerdict) bool { return a.sessions[id] == nil })
	a.unlandedMu.Unlock()
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.host.Own("close done sessions"), cleanupLimit)
	defer cancel()
	owners := map[string]map[string]bool{}
	running := map[string]map[string]bool{}
	for _, root := range roots {
		rec := root.snapshot()
		tree := a.subtree(root)
		stale := staleTree(tree, time.Now())
		ruleOf := func(s *session) settleRule {
			return settleRule{after: after, idleOK: s == root && rec.Run != nil, failedOK: stale}
		}
		if slices.ContainsFunc(tree, func(s *session) bool {
			return !s.settled(ruleOf(s), a.questions.Owed(s.snapshot().ID)) || a.gateBusy(ctx, s.snapshot())
		}) || !a.asidesSettled(tree, after) {
			continue
		}
		workspace := rec.Workspace
		if rec.Run != nil {
			if _, ok := running[workspace]; !ok {
				running[workspace] = a.graphs.Running(workspace)
			}
			if live := running[workspace]; live == nil || live[rec.Run.ID] {
				continue
			}
		}
		if _, ok := owners[workspace]; !ok {
			owners[workspace] = a.jobOwners(ctx, workspace)
		}
		if ownsJob(owners[workspace], tree) {
			continue
		}
		if slices.ContainsFunc(tree, func(s *session) bool { return a.queues.has(s.snapshot().ID) || !stale && a.unlanded(ctx, s.snapshot()) }) {
			continue
		}
		a.holdClose()
		for _, s := range tree {
			if !s.snapshot().closed() {
				rule := ruleOf(s)
				rule.evenAsking = s != root || rec.ParentSession != ""
				a.closeUnlessBusy(ctx, s, rule)
			}
		}
	}
}

func (a *app) holdClose() {
	if a.closeGate == "" {
		return
	}
	logError("close gate", os.WriteFile(a.closeGate+".held", nil, 0o600))
	t := time.NewTicker(closeGatePoll)
	defer t.Stop()
	for {
		if _, err := os.Stat(a.closeGate); err == nil {
			return
		}
		select {
		case <-a.quit:
			return
		case <-t.C:
		}
	}
}

func (a *app) gateBusy(ctx context.Context, rec record) bool {
	if rec.reviewRun(a.gateRunOpen) != "" {
		return true
	}
	gf := rec.GateFor
	return gf != nil && gf.Run != "" && !rec.closed() && a.graphs.GateRunning(ctx, gf.Run)
}

func (a *app) jobOwners(ctx context.Context, workspace string) map[string]bool {
	var cron struct {
		Jobs []ownedJob `json:"jobs"`
	}
	var triggers struct {
		Triggers []ownedJob `json:"triggers"`
	}
	if a.host.RunCommand(ctx, cmdid.CronList, workspace, struct{}{}, &cron) != nil || a.host.RunCommand(ctx, cmdid.TriggersList, workspace, struct{}{}, &triggers) != nil {
		return nil
	}
	owned := map[string]bool{}
	for _, j := range append(cron.Jobs, triggers.Triggers...) {
		owned[j.Owner] = true
	}
	return owned
}

func ownsJob(owned map[string]bool, tree []*session) bool {
	return owned == nil || slices.ContainsFunc(tree, func(s *session) bool { return owned[s.snapshot().ID] })
}

func (a *app) orphanLocked(rec record) bool {
	if rec.ParentSession == "" {
		return true
	}
	parent, ok := a.sessions[rec.ParentSession]
	return !ok || parent.snapshot().closed()
}

func (a *app) closeIfDone(ctx context.Context, root *session) bool {
	now := settleRule{after: time.Nanosecond, evenAsking: true}
	tree := a.subtree(root)
	busy := func(s *session) bool {
		rec := s.snapshot()
		return !s.settled(now, a.questions.Owed(rec.ID)) || a.gateBusy(ctx, rec) || a.queues.has(rec.ID) || a.unlanded(ctx, rec)
	}
	if slices.ContainsFunc(tree, busy) || !a.asidesSettled(tree, now.after) {
		return false
	}
	jobsCtx, cancel := context.WithTimeout(ctx, jobOwnersLimit)
	defer cancel()
	if ownsJob(a.jobOwners(jobsCtx, root.snapshot().Workspace), tree) {
		return false
	}
	for _, s := range tree {
		if !s.snapshot().closed() && !a.closeUnlessBusy(ctx, s, now) && s == root {
			return false
		}
	}
	return true
}

// settled takes the count of questions to people as a fact: they have a lock of their own.
func (s *session) settled(rule settleRule, asksPeople int) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec.closed() || !s.rec.Review && s.rec.OpenCount == 0 && !s.rec.connectWaits() && !s.rec.askWaits() && !s.rec.asksOwner() && !s.rec.askKeepsOpen(rule.evenAsking) && !asking.KeepsOpen(asksPeople, s.rec.Card != nil, rule.evenAsking) && !s.rec.gateWaits() && !s.rec.taskOpen() && !s.rec.talking() && s.idleLocked(rule) && (rule.evenAsking || s.rec.ParentSession != "" || !s.asksLocked())
}

func (a *app) asidesSettled(tree []*session, after time.Duration) bool {
	for _, s := range tree {
		if slices.ContainsFunc(a.asides(s.snapshot().ID), func(x *session) bool {
			return !x.settled(settleRule{after: after, idleOK: true}, a.questions.Owed(x.snapshot().ID))
		}) {
			return false
		}
	}
	return true
}

type unlandedVerdict struct {
	tips     string
	unlanded bool
}

func (a *app) unlanded(ctx context.Context, rec record) bool {
	if rec.closed() || rec.RepoPath != "" || rec.ParentSession == "" {
		a.unlandedMu.Lock()
		delete(a.unlandedSeen, rec.ID)
		a.unlandedMu.Unlock()
		return false
	}
	repo, tips, err := a.landTips(ctx, rec)
	if err != nil {
		return true
	}
	if tips == nil {
		return false
	}
	key := strings.Join(tips, " ")
	a.unlandedMu.Lock()
	v, ok := a.unlandedSeen[rec.ID]
	a.unlandedMu.Unlock()
	if ok && v.tips == key {
		return v.unlanded
	}
	out, err := gitrepo.Unlanded(ctx, repo, tips[0], slices.DeleteFunc(slices.Clone(tips[1:]), func(t string) bool { return t == "" })...)
	if err != nil {
		return true
	}
	a.unlandedMu.Lock()
	if a.unlandedSeen == nil {
		a.unlandedSeen = map[string]unlandedVerdict{}
	}
	a.unlandedSeen[rec.ID] = unlandedVerdict{tips: key, unlanded: out}
	a.unlandedMu.Unlock()
	return out
}

func (a *app) landTips(ctx context.Context, rec record) (string, []string, error) {
	t, err := a.childTree(ctx, rec)
	if err != nil || t == nil {
		return "", nil, err
	}
	parent, parentErr := a.parentBranch(ctx, rec, t)
	refs := []string{headsPrefix + t.own.Branch, headsPrefix + parent}
	if t.isDefault(parent) {
		refs = append(refs, originRefPrefix+parent)
	}
	tips, err := gitrepo.Tips(ctx, t.primary.Path, refs...)
	if err != nil || tips[0] == "" || tips[0] == rec.Fork {
		return "", nil, err
	}
	if parentErr != nil || parent == "" || parent == t.own.Branch {
		return "", nil, parentErr
	}
	if tips[1] == "" && t.defaultBranch != "" && t.defaultBranch != t.own.Branch {
		base, err := gitrepo.Tips(ctx, t.primary.Path, headsPrefix+t.defaultBranch, originRefPrefix+t.defaultBranch)
		if err != nil {
			return "", nil, err
		}
		tips = append(tips[:1], base...)
	}
	return t.primary.Path, tips, nil
}

func (a *app) childTree(ctx context.Context, rec record) (*taskTree, error) {
	if _, err := os.Stat(rec.Worktree); !errors.Is(err, os.ErrNotExist) {
		f, err := gitrepo.OpenFolder(ctx, rec.Worktree)
		if errors.Is(err, gitrepo.ErrNotRepo) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return taskTreeOf(ctx, f.Trees, f.Checkout), nil
	}
	top, ok := gitrepo.RepoRoot(rec.Worktree)
	if rec.ForkBranch == "" || !ok {
		return nil, nil
	}
	trees, err := gitrepo.Worktrees(ctx, top)
	if err != nil || len(trees) == 0 {
		return nil, err
	}
	return taskTreeOf(ctx, trees, gitrepo.Worktree{Path: rec.Worktree, Real: gitrepo.Canonical(rec.Worktree), Branch: rec.ForkBranch}), nil
}

func (a *app) parentBranch(ctx context.Context, rec record, t *taskTree) (string, error) {
	if p := a.session(rec.ParentSession); p != nil {
		prec := p.snapshot()
		if _, err := os.Stat(prec.Worktree); !errors.Is(err, os.ErrNotExist) {
			if w := gitrepo.Longest(t.trees, gitrepo.Canonical(prec.Worktree)); w != nil && w.Real != t.own.Real {
				return w.Branch, nil
			}
			return "", nil
		}
		if branch := cmp.Or(prec.ClosedBranch, prec.ForkBranch); branch != "" {
			return branch, nil
		}
	}
	if base := a.baseOf(ctx, rec); base != "" {
		return base, nil
	}
	return "", errParentBranch
}
