package graphs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/internal/proc"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/editorapi"
)

const (
	reasonBudget    = "turn budget of %d reached"
	reasonCaller    = "the session that ran it is closed"
	reasonStopped   = "stopped"
	reasonKickoff   = "start failed: %v"
	reasonEnd       = "%s reported %s"
	reasonNodeError = "%s failed: %s"
	reasonNodeFail  = "%s failed"
	errorKeep       = 300
	callTimeout     = 30 * time.Second
	agentsTopics    = "agents.*"
	workspaceTopics = "workspace.*"
	outcomeTopics   = eventPrefix + graphTopic + "*"

	graphSuffix = "/graph"
	actOpenMove = "openMove"
	actOpenEdge = "openEdge"
)

var errNotYours = errors.New("this run was not started by this agent session or its child sessions")

type app struct {
	mu       sync.Mutex
	saveMu   sync.Mutex
	unsaved  map[string]unsavedRun
	runs     map[string]*Run
	dirty    map[string]bool
	flushing bool

	launching map[string]*Run
	resuming  map[string]bool

	lastSeq    atomic.Int64
	subs       map[string]string
	store      automation.Storage[*Run]
	host       *pluginsdk.Host
	ready      chan struct{}
	now        func() time.Time
	editors    func() editorapi.State
	runCommand func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error)
	sessions   func(ctx context.Context, workspace string) ([]agentsapi.Session, error)
	workspace  func(ctx context.Context, workspace string) (pluginsdk.Workspace, error)
	workspaces func(ctx context.Context) ([]pluginsdk.Workspace, error)
	render     func(ctx context.Context, workspace string) error

	proc       procRunner
	spawn      func(f func())
	background func(f func())
	pending    map[string]pendingStep

	untrusted map[string]bool
	pages     map[string]pageList
	refused   map[string]bool

	sentNeeds   map[string][]runNeed
	resync      bool
	callStep    func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error)
	kvGet       func(ctx context.Context, key string, out any) (bool, error)
	kvSet       func(ctx context.Context, key string, v any) error
	cancels     map[string]context.CancelFunc
	grace       time.Duration
	procStart   func(pid int) (time.Time, error)
	register    func(ctx context.Context, workspace string, pid int, label string)
	unregister  func(ctx context.Context, pid int)
	home        string
	files       graphCache
	managedPath string
	publish     func(ctx context.Context, topic string, payload any) error

	summarize    func(ctx context.Context, session, system, input string) (string, error)
	stepAgent    func(n StepAgent) (runs StepAgent, asked string)
	summarizing  map[string]bool
	needs        func(ctx context.Context, workspace string, needs []runNeed)
	onSubscribed func()
	showRun      func(ctx context.Context, workspace, run string) error
	changed      func(workspace string)
	gateEnded    func(workspace, run string)
	gateCheck    func(ctx context.Context, c GateCheck)
	resetGate    func(ctx context.Context, workspace, run, tree string) error
	testSlot     func(ctx context.Context, label string, note func(why string)) (func(pid int), func(), error)
	testLocks    map[string]chan struct{}
	checkMu      sync.Mutex
	stateDir     string
	startErr     error
	pruneAfter   time.Duration
	outcomeWait  time.Duration
	later        func(d time.Duration, f func())
}

type outcomePayload struct {
	Workspace string `json:"workspace"`
	By        string `json:"by"`
	Outcome   string `json:"outcome"`
}

func newApp() *app {
	a := &app{
		runs:    map[string]*Run{},
		dirty:   map[string]bool{},
		unsaved: map[string]unsavedRun{},

		launching: map[string]*Run{},
		resuming:  map[string]bool{},

		subs:  map[string]string{},
		ready: make(chan struct{}),
		now:   func() time.Time { return time.Now().UTC() },
	}
	a.runCommand = a.callCommand
	a.editors = func() editorapi.State { return editorapi.NeovimState(true) }
	a.sessions = a.agentSessions
	a.workspace = a.getWorkspace
	a.workspaces = a.listWorkspaces
	a.grace = 5 * time.Second
	a.outcomeWait = 30 * time.Second
	a.later = func(d time.Duration, f func()) { time.AfterFunc(d, f) }
	a.procStart = proc.StartTime
	a.proc = shellRunner{grace: a.grace}
	a.pending = map[string]pendingStep{}
	a.pages = map[string]pageList{}
	a.untrusted = map[string]bool{}
	a.refused = map[string]bool{}
	a.sentNeeds = map[string][]runNeed{}
	a.callStep = func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		return automation.CallCommand(ctx, a.host, req)
	}
	a.kvGet = a.storageGet
	a.kvSet = a.storageSet
	a.cancels = map[string]context.CancelFunc{}
	a.register = a.registerProcess
	a.unregister = a.unregisterProcess
	a.home, _ = os.UserHomeDir()
	a.managedPath = managedPath
	a.spawn = func(f func()) { go f() }
	a.background = func(f func()) { go f() }
	a.publish = a.publishEvent
	a.summarize = func(context.Context, string, string, string) (string, error) { return "", harness.ErrAbsent }
	a.stepAgent = func(n StepAgent) (StepAgent, string) { return n, "" }
	a.summarizing = map[string]bool{}
	a.onSubscribed = func() {}
	a.showRun = func(context.Context, string, string) error { return nil }
	a.changed = func(string) {}
	a.gateEnded = func(string, string) {}
	a.needs = func(context.Context, string, []runNeed) {}
	return a
}

func (a *app) startEngine(ctx context.Context, after int64) error {
	st := &automation.Store[Run, *Run]{Host: a.host, Prefix: runPrefix, Noun: "graph run", Log: logError}
	runs, err := st.Load(ctx)
	if err != nil {
		return err
	}
	a.store = st
	a.mu.Lock()
	for _, r := range runs {
		a.runs[r.ID] = r
	}
	a.numberRuns()
	a.mu.Unlock()
	a.persistLogged(ctx)
	a.lastSeq.Store(after)
	for _, pattern := range []string{agentsTopics, workspaceTopics, outcomeTopics} {
		if err := a.subscribe(ctx, pattern, after); err != nil {
			return err
		}
	}
	a.onSubscribed()
	resume := a.recoverSteps(ctx)
	a.mu.Lock()
	a.resync = true
	a.mu.Unlock()
	close(a.ready)
	a.spawn(func() { resume(ctx) })
	a.renderAll(ctx)
	go a.followLive(ctx)
	a.spawn(func() { a.pruneLoop(ctx, a.pruneAfter) })
	return nil
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	select {
	case <-a.ready:
	case <-ctx.Done():
		return
	}
	a.lastSeq.Store(max(a.lastSeq.Load(), ev.Seq))
	switch ev.Topic {
	case agentsapi.TopicTurn:
		var p agentsapi.Turn
		if decode(ev, &p) {
			a.countTurn(ctx, p, ev.Source)
		}
	case agentsapi.TopicChanged:
		var p agentsapi.Changed
		if decode(ev, &p) {
			a.sessionChanged(ctx, p)
		}
	case agentsapi.TopicReady:
		a.readyAgain()
		a.renderAll(ctx)
	case automation.TopicWorkspaceCreated:
		var p contract.WorkspaceChanged
		if decode(ev, &p) {
			a.invalidate(p.Workspace)
			a.flush(ctx)
		}
	case automation.TopicWorkspaceDeleted:
		var p contract.WorkspaceDeleted
		if decode(ev, &p) {
			a.dropWorkspace(ctx, p.Workspace)
		}
	default:
		var p outcomePayload
		if run, node, ok := parseOutcomeTopic(ev.Topic); ok && decode(ev, &p) {
			a.reportOutcome(ctx, run, node, p, ev.Source)
		}
	}
}

func (a *app) busClosed(ctx context.Context, _ *pluginsdk.Host, sub string, cause error) {
	a.mu.Lock()
	pattern, ok := a.subs[sub]
	delete(a.subs, sub)
	a.mu.Unlock()
	logError(fmt.Errorf("bus subscription %s closed: %w", pattern, cause))
	if ok {
		logError(a.subscribe(ctx, pattern, a.lastSeq.Load()))
	}
}

func (a *app) subscribe(ctx context.Context, pattern string, after int64) error {
	sub, err := a.host.Subscribe(ctx, pattern, after)
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", pattern, err)
	}
	a.mu.Lock()
	a.subs[sub] = pattern
	a.mu.Unlock()
	return nil
}

func (a *app) countTurn(ctx context.Context, p agentsapi.Turn, source string) {
	if source != agentsSource {
		return
	}
	a.mu.Lock()
	var spent []*Run
	var owed []delivery
	var due []string
	type erroredMove struct {
		run  string
		move int
	}
	var errored []erroredMove
	type closed struct {
		run  string
		move int
		node RunNode
	}
	var ended []closed
	for _, r := range a.runs {
		n := r.nodeBySession(p.Session)
		if r.Workspace != p.Workspace || n == nil {
			continue
		}
		if r.Status != statusRunning {
			if !turnOver(p) {
				continue
			}
			if i := r.closeMove(n.ID, p.Turn, a.now()); i >= 0 {
				m := &r.Moves[i]
				m.Reply, m.Asks, m.Failed = clip(p.Reply, replyKeep), p.Asks, p.Status != "done"
				m.Unsent = !r.Gate && !m.Failed && len(m.Fired) == 0 && m.End == ""
				ended = append(ended, closed{r.ID, i, *n})
				a.touch(r.Workspace)
				a.save(r)
			}
			continue
		}
		before := len(r.Moves)
		failed, failedMove := "", -1
		if i := r.endTurn(p, a.now()); i >= 0 {
			if !r.Moves[i].User {
				r.Turns++
			}
			r.Moves[i].Reply = clip(p.Reply, replyKeep)
			ended = append(ended, closed{r.ID, i, *n})
			if r.errorEnded(i) {
				failed, failedMove = failureReason(n.ID, p.Reply), i
			}
		}
		owed = append(owed, r.owedSince(before, ownedCause{Reply: p.Reply})...)
		a.touch(r.Workspace)
		switch {
		case r.Turns >= r.MaxTurns:
			a.stop(r, EndFailed, fmt.Sprintf(reasonBudget, r.MaxTurns), a.now())
			spent = append(spent, cloneRun(r))
		case failed != "" && r.outcomeDue(a.now(), a.outcomeWait) > 0:
			r.Moves[failedMove].Recheck = true
			errored = append(errored, erroredMove{r.ID, failedMove})
		case failed != "":
			a.stop(r, EndFailed, failed, a.now())
			spent = append(spent, cloneRun(r))
		case r.gateDeadEnd() && r.gateOutcomeDue():
			due = append(due, r.ID)
		case r.gateDeadEnd():
			a.stop(r, EndFailed, reasonGateDeadEnd, a.now())
			spent = append(spent, cloneRun(r))
		}
		a.save(r)
	}
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, id := range due {
		a.later(a.outcomeWait, func() { a.recheckDeadEnd(a.host.Own("look at a node with no outcome again"), id) })
	}
	for _, e := range errored {
		a.later(a.outcomeWait, func() { a.recheckError(a.host.Own("look at a node with no outcome again"), e.run, e.move) })
	}
	for _, c := range ended {
		a.queueSummary(c.run, c.move, p.Session, agentSummaryPrompt, a.turnInput(p.Workspace, p.Session, p.Turn, c.node))
	}
	for _, r := range spent {
		a.finish(ctx, r)
	}
	for _, d := range owed {
		logError(a.deliver(ctx, d))
	}
	a.flush(ctx)
}

func (a *app) reportOutcome(ctx context.Context, runID, nodeID string, p outcomePayload, source string) {
	if source != triggersSource {
		return
	}
	a.mu.Lock()
	r := a.runs[runID]
	if r == nil || r.Workspace != p.Workspace || r.Spec == nil {
		a.mu.Unlock()
		return
	}
	n, spec := r.node(nodeID), r.Spec.node(nodeID)
	if n == nil || spec == nil || spec.step() || p.By == "" || n.Session != p.By {
		a.mu.Unlock()
		return
	}
	if r.Status != statusRunning {
		if i := r.oldestOpen(nodeID); i >= 0 && !r.Gate {
			r.Moves[i].Said = p.Outcome
			a.save(r)
		}
		a.mu.Unlock()
		a.persistLogged(ctx)
		return
	}
	before := len(r.Moves)
	r.outcome(nodeID, p.Outcome, a.now(), a.outcomeWait)
	owed := r.owedSince(before, ownedCause{Outcome: p.Outcome})
	var ended *Run
	if !r.Gate && slices.Contains(spec.End, p.Outcome) {
		a.stop(r, endOf(p.Outcome), fmt.Sprintf(reasonEnd, nodeID, p.Outcome), a.now())
		ended = cloneRun(r)
	}
	a.touch(r.Workspace)
	a.save(r)
	a.mu.Unlock()
	a.persistLogged(ctx)
	if ended != nil {
		a.finish(ctx, ended)
	}
	for _, d := range owed {
		logError(a.deliver(ctx, d))
	}
	a.flush(ctx)
}

func (a *app) sessionChanged(ctx context.Context, p agentsapi.Changed) {
	if p.Session == "" {
		return
	}
	a.mu.Lock()
	var callers, involved bool
	for _, r := range a.runs {
		if r.Workspace != p.Workspace {
			continue
		}
		if n := r.nodeBySession(p.Session); n != nil {
			involved = true
			if r.Status == statusRunning && p.Kind == agentsapi.ChangeStatus && p.Status == statusRunning && !n.Began.After(r.lastEnded(n.ID)) {
				n.Began = a.now()
				a.save(r)
			}
		}
		if r.Status == statusRunning && r.Caller == p.Session {
			callers = true
		}
	}
	if involved || callers {
		a.touch(p.Workspace)
	}
	a.mu.Unlock()
	a.persistLogged(ctx)
	if callers {
		a.checkCaller(ctx, p)
	}
	if p.Kind == agentsapi.ChangeCreated {
		a.followHandoffs(ctx, p.Workspace)
	}
	a.flush(ctx)
}

func (a *app) followHandoffs(ctx context.Context, workspace string) {
	if !a.hasLiveRun(workspace) {
		return
	}
	sessions, err := a.sessions(ctx, workspace)
	if err != nil {
		logError(err)
		return
	}
	next := handoffsOf(sessions)
	a.mu.Lock()
	var moved []*Run
	for _, r := range a.runs {
		if r.Workspace != workspace || r.Status != statusRunning || r.Spec == nil {
			continue
		}
		changed := r.followHandoffs(next)
		for _, id := range changed {
			if r.oldestOpen(id) < 0 {
				r.startMove(id, a.now())
			}
		}
		if len(changed) > 0 {
			a.touch(workspace)
			a.save(r)
			moved = append(moved, cloneRun(r))
		}
	}
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, r := range moved {
		x := &runner{call: a.runCommand, run: r}
		logError(errors.Join(x.repoint(ctx)...))
	}
}

func (a *app) hasLiveRun(workspace string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.runs {
		if r.Workspace == workspace && r.Status == statusRunning && r.Spec != nil {
			return true
		}
	}
	return false
}

func (a *app) checkCaller(ctx context.Context, p agentsapi.Changed) {
	if p.Kind != agentsapi.ChangeDeleted {
		sessions, err := a.sessions(ctx, p.Workspace)
		if err != nil {
			logError(err)
			return
		}
		if s, ok := agentcall.Find(sessions, p.Session); ok && !s.Closed() {
			return
		}
	}
	a.mu.Lock()
	var stopped []string
	for _, r := range a.runs {
		if r.Workspace == p.Workspace && r.Status == statusRunning && r.Caller == p.Session {
			a.stop(r, EndStopped, reasonCaller, a.now())
			a.save(r)
			stopped = append(stopped, r.ID)
		}
	}
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, id := range stopped {
		a.cancelSteps(ctx, id)
	}
}

func (a *app) dropWorkspace(ctx context.Context, workspace string) {
	workspaces, err := a.workspaces(ctx)
	if err != nil {
		logError(fmt.Errorf("check deleted workspace %s: %w", workspace, err))
		return
	}
	if slices.ContainsFunc(workspaces, func(p pluginsdk.Workspace) bool { return p.ID == workspace }) {
		return
	}
	a.mu.Lock()
	var dropped []string
	for id, r := range a.runs {
		if r.Workspace == workspace {
			delete(a.runs, id)
			a.unstore(r)
			dropped = append(dropped, id)
			a.removeOutput(id)
		}
	}
	delete(a.dirty, workspace)
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, id := range dropped {
		a.cancelSteps(ctx, id)
	}
}

func (a *app) graphDirs(ctx context.Context, workspace string, agent bool, caller string) ([]string, error) {
	if agent && caller != "" {
		sessions, err := a.sessions(ctx, workspace)
		if err != nil {
			return nil, err
		}
		if s, ok := agentcall.Find(sessions, caller); ok && s.Worktree != "" {
			return []string{s.Worktree}, nil
		}
	}
	p, err := a.workspace(ctx, workspace)
	if err != nil {
		return nil, err
	}
	return p.Paths(), nil
}

func (a *app) fromSession(ctx context.Context, workspace, caller string) bool {
	if caller == "" {
		return false
	}
	sessions, err := a.sessions(ctx, workspace)
	if err != nil {
		return true
	}
	_, ok := agentcall.Find(sessions, caller)
	return ok
}

func (a *app) notUser(ctx context.Context, cmd pluginsdk.CommandRun) error {
	if cmd.Agent || a.fromSession(ctx, cmd.WorkspaceID, cmd.Caller) {
		return fmt.Errorf("%w: %q", agentcall.ErrUnknownCommand, cmd.ID)
	}
	return nil
}

func (a *app) authorize(ctx context.Context, cmd pluginsdk.CommandRun, r *Run) error {
	if !cmd.Agent {
		return nil
	}
	if cmd.Caller == "" {
		return errNotYours
	}
	if r.Caller == cmd.Caller {
		return nil
	}
	sessions, err := a.sessions(ctx, cmd.WorkspaceID)
	if err != nil {
		return err
	}
	if agentcall.Descends(r.Caller, cmd.Caller, agentcall.Parents(sessions)) {
		return nil
	}
	return errNotYours
}

func (a *app) renderAll(ctx context.Context) {
	workspaces, err := a.workspaces(ctx)
	if err != nil {
		logError(fmt.Errorf("render graphs sections: %w", err))
		return
	}
	ids := make([]string, 0, len(workspaces))
	for _, p := range workspaces {
		ids = append(ids, p.ID)
	}
	a.invalidate(ids...)
	a.flush(ctx)
}

func (a *app) invalidate(workspaces ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ws := range workspaces {
		a.touch(ws)
	}
}

func (a *app) touch(workspace string) {
	if workspace != "" {
		a.dirty[workspace] = true
	}
}

func (a *app) flush(ctx context.Context) {
	a.mu.Lock()
	if a.flushing || len(a.dirty) == 0 {
		a.mu.Unlock()
		return
	}
	a.flushing = true
	a.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	a.background(func() {
		for {
			a.mu.Lock()
			dirty := a.dirty
			a.dirty = map[string]bool{}
			if len(dirty) == 0 {
				a.flushing = false
				a.mu.Unlock()
				return
			}
			a.mu.Unlock()
			for ws := range dirty {
				if a.render != nil {
					logError(a.render(ctx, ws))
				}
				a.feedNeeds(ctx, ws)
				a.changed(ws)
			}
		}
	})
}

func (a *app) sessionMap(ctx context.Context, workspace string) map[string]agentsapi.Session {
	sessions, err := a.sessions(ctx, workspace)
	if err != nil {
		logError(err)
		return nil
	}
	m := make(map[string]agentsapi.Session, len(sessions))
	for _, s := range sessions {
		m[s.ID] = s
	}
	return m
}

func (a *app) workspaceRuns(workspace string, launching bool) []*Run {
	a.mu.Lock()
	defer a.mu.Unlock()
	var runs []*Run
	for _, r := range a.runs {
		if r.Workspace == workspace {
			runs = append(runs, cloneRun(r))
		}
	}
	for id, r := range a.launching {
		if _, put := a.runs[id]; launching && !put && r.Workspace == workspace {
			runs = append(runs, cloneRun(r))
		}
	}
	sortRuns(runs)
	return runs
}

func (a *app) callCommand(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return automation.CallCommand(ctx, a.host, req)
}

func (a *app) agentSessions(ctx context.Context, workspace string) ([]agentsapi.Session, error) {
	return agentcall.Sessions(ctx, a.host, workspace)
}

func (a *app) getWorkspace(ctx context.Context, workspace string) (pluginsdk.Workspace, error) {
	return a.host.GetWorkspace(ctx, workspace)
}

func (a *app) listWorkspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	return a.host.ListWorkspaces(ctx)
}

func decode(ev pluginsdk.Event, v any) bool {
	if err := json.Unmarshal(ev.Payload, v); err != nil {
		logError(fmt.Errorf("decode %s: %w", ev.Topic, err))
		return false
	}
	return true
}

func logError(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "graphs:", strings.TrimSpace(err.Error()))
	}
}
