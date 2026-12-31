package main

import (
	"context"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	sampleBudget = 5 * time.Second
	sampleFresh  = 2 * refreshInterval
)

type group struct {
	ID          string
	WorkspaceID string
	Title       string
	Owner       string
}

type workspaceProcesses struct {
	sessions []group
	nodes    []pluginsdk.ProcessNode
}

type sample struct {
	groups []group
	nodes  []pluginsdk.ProcessNode
	core   []pluginsdk.ProcessNode
	at     time.Time
}

type sampling struct {
	done   chan struct{}
	sample *sample
	err    error
}

func (a *app) sampled(ctx context.Context, h *pluginsdk.Host, fresh time.Duration) (*sample, error) {
	a.mu.Lock()
	if a.last != nil && time.Since(a.last.at) < fresh {
		defer a.mu.Unlock()
		return a.last, nil
	}
	run := a.sampling
	if run == nil {
		run = &sampling{done: make(chan struct{})}
		a.sampling = run
		go a.take(context.WithoutCancel(ctx), h, run)
	}
	a.mu.Unlock()
	select {
	case <-run.done:
		return run.sample, run.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (a *app) take(ctx context.Context, h *pluginsdk.Host, run *sampling) {
	ctx, cancel := context.WithTimeout(ctx, sampleBudget)
	defer cancel()
	run.sample, run.err = takeSample(ctx, h)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sampling = nil
	if run.err == nil {
		a.last = run.sample
	}
	close(run.done)
}

func takeSample(ctx context.Context, h *pluginsdk.Host) (*sample, error) {
	nodes, err := h.ProcessTree(ctx, "", "")
	if err != nil {
		return nil, err
	}
	groups, err := listGroups(ctx, h, "")
	if err != nil {
		return nil, err
	}
	core, err := scanCore(nodes)
	logError("core processes", err)
	return &sample{groups: groups, nodes: nodes, core: core, at: time.Now()}, nil
}

func (a *app) coreNodes() []pluginsdk.ProcessNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last == nil {
		return nil
	}
	return a.last.core
}

func (s *sample) of(workspaceID string) workspaceProcesses {
	p := splitByWorkspace(s.groups, s.nodes)[workspaceID]
	p.sessions, p.nodes = withCore(workspaceID, p.sessions, p.nodes, s.core)
	return p
}

func (a *app) tick(ctx context.Context, h *pluginsdk.Host) {
	present, shown := a.looked()
	ids := slices.Compact(slices.Sorted(slices.Values(slices.Concat(present, shown))))
	if len(ids) == 0 {
		return
	}
	steps := a.stepsDue(len(shown) > 0)
	if steps == 0 {
		return
	}
	s, err := a.sampled(ctx, h, 0)
	if err != nil {
		logError("process sample", err)
		return
	}
	a.histMu.Lock()
	a.hist.recordSteps(steps, s.groups, s.nodes, s.core, ids, time.Now())
	a.histMu.Unlock()
	for _, id := range present {
		a.publishActivities(ctx, h, id, s.of(id).sessions)
	}
	for _, id := range shown {
		a.redraw(ctx, h, id)
	}
}

func (a *app) redraw(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	for _, route := range []string{routeList, routeProcess} {
		logError("draw "+route, h.Invalidate(ctx, workspaceID, route, nil))
	}
}

func (a *app) announce(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	s, err := a.sampled(ctx, h, 0)
	if err != nil {
		logError("process sample", err)
		return
	}
	a.publishActivities(ctx, h, workspaceID, s.of(workspaceID).sessions)
}

func (a *app) stepsDue(shown bool) int {
	a.skipped++
	if !shown && a.skipped < hiddenSteps {
		return 0
	}
	steps := a.skipped
	a.skipped = 0
	return steps
}

func withCore(id string, sessions []group, nodes, core []pluginsdk.ProcessNode) ([]group, []pluginsdk.ProcessNode) {
	if len(core) == 0 {
		return sessions, nodes
	}
	return append(slices.Clip(sessions), coreGroup(id)), slices.Concat(nodes, core)
}

func listGroups(ctx context.Context, h *pluginsdk.Host, workspaceID string) ([]group, error) {
	sessions, err := h.ListSessions(ctx, workspaceID, false)
	if err != nil {
		return nil, err
	}
	roots, err := h.ProcessRoots(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]group, 0, len(sessions)+len(roots))
	for _, s := range sessions {
		out = append(out, group{ID: s.ID, WorkspaceID: s.WorkspaceID, Title: s.Title, Owner: s.Owner})
	}
	for _, r := range roots {
		out = append(out, group{ID: r.ID, WorkspaceID: r.WorkspaceID, Title: r.Label, Owner: r.Owner})
	}
	return out, nil
}

func splitByWorkspace(sessions []group, nodes []pluginsdk.ProcessNode) map[string]workspaceProcesses {
	out := make(map[string]workspaceProcesses)
	for _, s := range sessions {
		p := out[s.WorkspaceID]
		p.sessions = append(p.sessions, s)
		out[s.WorkspaceID] = p
	}
	workspaceOf := sessionWorkspaces(sessions)
	for _, n := range nodes {
		id, ok := workspaceOf[n.SessionID]
		if !ok {
			continue
		}
		p := out[id]
		p.nodes = append(p.nodes, n)
		out[id] = p
	}
	return out
}

func sessionWorkspaces(sessions []group) map[string]string {
	workspaceOf := make(map[string]string, len(sessions))
	for _, s := range sessions {
		workspaceOf[s.ID] = s.WorkspaceID
	}
	return workspaceOf
}
