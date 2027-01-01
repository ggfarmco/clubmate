package main

import (
	"context"
	"os"
	"slices"
	"time"

	"clubmate/plugins/agents/internal/neighbours"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/parallel"
)

const touchedAgeEnv = "CLUBMATE_AGENTS_TOUCHED_AGE"

func (a *app) neighbourCandidate(rec record) bool {
	return neighbours.Candidate(neighbours.Facts{
		Closed:   rec.closed(),
		Aside:    rec.isAside(),
		Gate:     rec.GateFor != nil,
		Unlisted: rec.unlisted(),
		GateRun:  rec.Run != nil && a.gateRunOpen(rec.Run.ID),
	})
}

func (a *app) neighbourSession(rec record) neighbours.Session {
	s := neighbours.Session{ID: rec.ID, Title: childName(rec), Worktree: rec.Worktree, Created: rec.CreatedAt}
	if rec.isAside() {
		return s
	}
	for r := range a.ancestry(rec) {
		if r.ID != rec.ID {
			s.Above = append(s.Above, r.ID)
		}
	}
	return s
}

func (a *app) treeState(ctx context.Context, rec record, exact bool) neighbours.State {
	if rec.closed() || rec.Worktree == "" {
		return neighbours.State{}
	}
	place, ok := a.overlaps.Place(ctx, rec.Worktree, sessionRepo(ctx, rec.Worktree), exact)
	if !ok {
		return neighbours.State{}
	}
	return place.State(ctx, a.baseOf(ctx, rec))
}

func (a *app) neighbours(ctx context.Context, rec record) []neighbours.Neighbour {
	if !a.neighbourCandidate(rec) {
		return nil
	}
	st := a.treeState(ctx, rec, true)
	if !st.OK {
		return nil
	}
	var set neighbours.Set
	if !st.OnBranch() {
		if set = a.overlapSet(ctx, gitrepo.Canonical(st.Repo)); !set.Pairs(st) {
			return nil
		}
	}
	t := a.overlaps.Touched(ctx, st, true)
	if !t.OK || len(t.Files) == 0 {
		return nil
	}
	if st.OnBranch() {
		set = a.overlapSet(ctx, gitrepo.Canonical(t.Repo))
	}
	return a.overlaps.Neighbours(ctx, set, a.neighbourSession(rec), t.Work, t.Files)
}

func (a *app) overlapSet(ctx context.Context, repo string) neighbours.Set {
	var recs []record
	var sessions []neighbours.Session
	for _, rec := range a.openRecords() {
		if a.neighbourCandidate(rec) && neighbours.SameRepo(sessionRepo(ctx, rec.Worktree), repo) {
			recs, sessions = append(recs, rec), append(sessions, a.neighbourSession(rec))
		}
	}
	states := make([]neighbours.State, len(recs))
	parallel.ForEach(len(recs), neighbours.Workers, func(i int) { states[i] = a.treeState(ctx, recs[i], false) })
	return a.overlaps.Compare(ctx, sessions, states)
}

func (a *app) markTold(ctx context.Context, s *session, keys []string) {
	if len(keys) == 0 {
		return
	}
	gone := map[string]bool{}
	for _, id := range neighbours.ToldIDs(slices.Concat(s.snapshot().NeighboursTold, keys)) {
		o := a.session(id)
		gone[id] = o == nil || o.snapshot().closed()
	}
	s.mu.Lock()
	s.rec.NeighboursTold = neighbours.Told(s.rec.NeighboursTold, keys, gone)
	s.mu.Unlock()
	a.notes.persist(ctx, s)
}

func (a *app) neighboursBlock(ctx context.Context, rec record, turn int) (string, []string) {
	if turn < 2 {
		return "", nil
	}
	return neighbours.ForSession(rec.NeighboursTold, a.neighbours(ctx, rec), rec.ParentSession != "")
}

func (a *app) childNeighbours(ctx context.Context, told []string, k record) (string, []string) {
	var ns []neighbours.Neighbour
	if _, err := os.Stat(k.Worktree); err == nil && !k.closed() {
		ns = a.neighbours(ctx, k)
	} else {
		ns = a.landedNeighbours(k)
	}
	return neighbours.ForParent(told, k.ID, ns)
}

func (a *app) landedNeighbours(k record) []neighbours.Neighbour {
	var out []neighbours.Neighbour
	for _, e := range k.LandOverlap {
		if s := a.session(e.Session); s != nil && !s.snapshot().closed() {
			out = append(out, neighbours.Neighbour{Session: a.neighbourSession(s.snapshot()), Branch: e.Branch, Files: e.Files})
		}
	}
	return out
}

func landKey(args landGateArgs) neighbours.LandKey {
	return neighbours.LandKey{Lander: args.Session, Old: args.Old, Tree: args.Tree}
}

func (a *app) landNeighbours(ctx context.Context, args landGateArgs) string {
	s := a.session(args.Session)
	if s == nil {
		return ""
	}
	f, err := gitrepo.OpenFolder(ctx, args.Target)
	if err != nil {
		return ""
	}
	files, err := diffFiles(ctx, args.Target, args.Old, args.Tree)
	if err != nil {
		return ""
	}
	slices.Sort(files)
	lander, tree := s.snapshot(), gitrepo.Canonical(args.Worktree)
	owner := s
	if gitrepo.Canonical(lander.Worktree) != tree {
		owner = a.worktreeOwner(lander.Workspace, tree)
	}
	var self neighbours.Session
	if owner != nil {
		self = a.neighbourSession(owner.snapshot())
	}
	work := neighbours.Work{Repo: f.Trees[0].Real, Tree: tree, Branch: args.Source, Base: args.Into}
	ns := a.overlaps.Neighbours(ctx, a.overlapSet(ctx, gitrepo.Canonical(work.Repo)), self, work, files)
	note, keys := neighbours.ForLander(s.snapshot().NeighboursTold, ns)
	a.overlaps.Remember(landKey(args), neighbours.Landing{Owner: self.ID, Overlap: neighbours.Entries(ns), Keys: keys})
	return note
}

func (a *app) worktreeOwner(workspaceID, real string) *session {
	for _, s := range a.workspaceSessions(workspaceID) {
		if rec := s.snapshot(); !rec.closed() && !rec.isAside() && gitrepo.Canonical(rec.Worktree) == real {
			return s
		}
	}
	return nil
}

func (a *app) setOverlaps(workspaceID string, infos []sessionInfo) {
	var ids []string
	for i := range infos {
		if !infos[i].closed() && infos[i].Kind == "" {
			ids = append(ids, infos[i].ID)
		}
	}
	lists, refresh := a.overlaps.Listed(workspaceID, ids)
	for i := range infos {
		infos[i].Overlaps = lists[infos[i].ID]
	}
	if refresh {
		go a.refreshOverlaps(workspaceID)
	}
}

func (a *app) refreshOverlaps(workspaceID string) {
	defer a.overlaps.Passed(workspaceID, time.Now())
	ctx, cancel := context.WithTimeout(a.host.Own("compare the open worktrees"), cleanupLimit)
	defer cancel()
	changed := false
	set := a.overlapSet(ctx, "")
	for _, rec := range a.openRecords() {
		if rec.Workspace != workspaceID {
			continue
		}
		var ns []neighbours.Neighbour
		if m, ok := set.Of(rec.ID); ok && m.Touched.OK {
			ns = a.overlaps.Neighbours(ctx, set, m.Session, m.Touched.Work, m.Touched.Files)
		}
		if a.overlaps.Keep(rec.ID, ns) {
			changed = true
		}
	}
	a.pruneOverlaps()
	if changed {
		a.kick(workspaceID)
	}
}

func (a *app) pruneOverlaps() {
	open, gone := map[string]string{}, map[string]bool{}
	for _, rec := range a.openRecords() {
		open[rec.ID] = rec.Worktree
	}
	for _, id := range a.overlaps.Landers() {
		gone[id] = a.session(id) == nil
	}
	a.overlaps.Prune(open, gone)
}
