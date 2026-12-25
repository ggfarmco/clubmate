package graphs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

type runArgs struct {
	Graph   string `json:"graph"`
	Input   string `json:"input"`
	CronJob string `json:"cronJob"`
}

type listResult struct {
	Graphs []graphFile `json:"graphs"`
	Runs   []runRow    `json:"runs"`
}

type runRow struct {
	ID        string `json:"id"`
	Graph     string `json:"graph"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Turns     int    `json:"turns"`
	MaxTurns  int    `json:"maxTurns"`
	StartedAt string `json:"startedAt"`
}

type shownRun struct {
	*Run
	Nodes     []shownNode `json:"nodes"`
	CanResume bool        `json:"canResume,omitempty"`
}

type shownNode struct {
	RunNode
	Title      string       `json:"title,omitempty"`
	Status     string       `json:"status"`
	Command    string       `json:"command,omitempty"`
	Outcomes   []string     `json:"outcomes,omitempty"`
	End        []string     `json:"end,omitempty"`
	Outcome    string       `json:"outcome,omitempty"`
	DurationMs int64        `json:"durationMs,omitempty"`
	StartedAt  *time.Time   `json:"startedAt,omitempty"`
	Last       *StepMove    `json:"last,omitempty"`
	Pending    *pendingInfo `json:"pending,omitempty"`
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if err := a.waitReady(ctx); err != nil {
		return nil, err
	}
	defer a.flush(ctx)
	switch cmd.ID {
	case "agents.graph-list":
		return a.list(ctx, cmd)
	case "agents.graph-run":
		return a.start(ctx, cmd)
	case "agents.graph-show":
		return a.show(ctx, cmd)
	case "agents.graph-stop":
		return a.stopRun(ctx, cmd, false)
	case "agents.graph-delete":
		_, err := a.stopRun(ctx, cmd, true)
		return nil, err
	case "agents.graph-reveal":
		return nil, a.reveal(ctx, cmd)
	case "agents.graph-new":
		return nil, a.askAgent(ctx, cmd.WorkspaceID, "", cmd.ByUser(pluginsdk.ViaRemote))
	case "agents.graph-approve":
		return nil, a.approveStep(ctx, cmd)
	case "agents.graph-continue":
		return nil, a.continueEdge(ctx, cmd)
	case "agents.graph-trust":
		return nil, a.trustGraph(ctx, cmd)
	case "agents.graph-trusted":
		return a.trustedIn(ctx, cmd)
	case "agents.graph-rerun":
		return a.rerun(ctx, cmd)
	case "agents.graph-resume":
		return a.resumeRun(ctx, cmd)
	}
	return nil, fmt.Errorf("%w: %q", agentcall.ErrUnknownCommand, cmd.ID)
}

func (a *app) list(ctx context.Context, cmd pluginsdk.CommandRun) (listResult, error) {
	dirs, err := a.graphDirs(ctx, cmd.WorkspaceID, cmd.Agent, cmd.Caller)
	if err != nil {
		return listResult{}, err
	}
	res := listResult{Graphs: plainGraphs(listGraphs(dirs, a.home))}
	roots := map[string]func() string{}
	for i := range res.Graphs {
		f := &res.Graphs[i]
		if f.Error != "" {
			continue
		}
		if g, _, err := loadGraph(dirs, a.home, f.Name); err == nil {
			dir := trustDir(dirs, f.Name)
			root, ok := roots[dir]
			if !ok {
				root = rootOf(ctx, dir)
				roots[dir] = root
			}
			f.Hash = stepsHash(g)
			f.Untrusted, f.Changed, err = a.trustState(ctx, root, g)
			logError(err)
			if !f.Untrusted {
				continue
			}
			if last, ok, err := a.lastTrusted(ctx, root(), f.Name); ok {
				f.Trusted = &last
			} else {
				logError(err)
			}
		}
	}
	for _, r := range a.workspaceRuns(cmd.WorkspaceID, true) {
		res.Runs = append(res.Runs, runRow{
			ID:        r.ID,
			Graph:     r.Graph,
			Title:     r.Title,
			Status:    r.Status,
			Reason:    r.Reason,
			Turns:     r.Turns,
			MaxTurns:  r.MaxTurns,
			StartedAt: r.StartedAt.UTC().Format(timeLayout),
		})
	}
	res.Graphs, res.Runs = lists.NonNil(res.Graphs), lists.NonNil(res.Runs)
	return res, nil
}

func (a *app) start(ctx context.Context, cmd pluginsdk.CommandRun) (*Run, error) {
	var args runArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	if args.CronJob != "" && cmd.Via != cronPlugin {
		return nil, errCronOnly
	}
	caller := ""
	if cmd.Agent {
		caller = cmd.Caller
	}
	dirs, err := a.graphDirs(ctx, cmd.WorkspaceID, cmd.Agent, caller)
	if err != nil {
		return nil, err
	}
	return a.startIn(ctx, cmd, caller, dirs, args)
}

func (a *app) rerun(ctx context.Context, cmd pluginsdk.CommandRun) (*Run, error) {
	if err := a.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	r, err := a.lookup(cmd.WorkspaceID, args.ID)
	if err != nil {
		return nil, err
	}
	if r.Status == statusRunning {
		return nil, errors.New("the run is still running")
	}
	dirs, err := a.rerunDirs(ctx, r)
	if err != nil {
		return nil, err
	}
	return a.startIn(ctx, pluginsdk.CommandRun{ID: cmd.ID, WorkspaceID: cmd.WorkspaceID}, "", dirs, runArgs{Graph: r.Graph, Input: r.Input})
}

func (a *app) rerunDirs(ctx context.Context, r *Run) ([]string, error) {
	sessions, err := a.sessions(ctx, r.Workspace)
	if err != nil {
		return nil, err
	}
	for _, n := range r.Nodes {
		if s, ok := agentcall.Find(sessions, n.Session); ok && n.Session != "" && s.Worktree != "" {
			return []string{s.Worktree}, nil
		}
	}
	if len(r.Starts) > 0 {
		return []string{r.Starts[0].Dir}, nil
	}
	return a.graphDirs(ctx, r.Workspace, false, "")
}

func (a *app) startIn(ctx context.Context, cmd pluginsdk.CommandRun, caller string, dirs []string, args runArgs) (*Run, error) {
	g, from, err := loadGraph(dirs, a.home, args.Graph)
	if err != nil {
		return nil, err
	}
	if g.Gate {
		return nil, fmt.Errorf(errGateOnly, args.Graph)
	}
	root := rootOf(ctx, trustDir(dirs, args.Graph))
	switch untrusted, _, err := a.trustState(ctx, root, g); {
	case err != nil:
		return nil, err
	case untrusted:
		a.mu.Lock()
		a.refused[trustWaitKey(cmd.WorkspaceID, args.Graph, stepsHash(g))] = true
		a.touch(cmd.WorkspaceID)
		a.mu.Unlock()
		return nil, fmt.Errorf(errUntrusted, args.Graph)
	}
	if from != fromProject {
		if err := missingScript(root(), g); err != nil {
			return nil, err
		}
	}
	r, err := newRun(g, cmd.WorkspaceID, args.Input, cmd.Agent, caller, a.now())
	if err != nil {
		return nil, err
	}
	r.CronJob = args.CronJob
	r.Builtin, r.User = from == fromBuiltin, from == fromUser
	r.Dir = graphDir(dirs, args.Graph)
	r.Starts = a.startCommits(ctx, cmd.WorkspaceID, append(dirs, r.Dir))
	x := &runner{call: a.runCommand, run: r, started: a.nodeStarted(r.ID), live: a.running(r), stopped: a.stoppedLaunching(r.ID)}
	a.launch(r)
	defer a.launched(r.ID)
	if err := x.start(ctx, g); err != nil {
		x.abandon(ctx)
		return nil, err
	}
	if err := a.put(ctx, r); err != nil {
		x.abandon(ctx)
		return nil, err
	}
	if err := x.kickoff(ctx, g); errors.Is(err, errRunStopped) {
		return nil, fmt.Errorf(errStoppedStarting, r.ID)
	} else if err != nil {
		a.mu.Lock()
		a.stop(r, EndFailed, fmt.Sprintf(reasonKickoff, err), a.now())
		a.touch(r.Workspace)
		a.save(r)
		a.mu.Unlock()
		a.persistLogged(ctx)
		logError(errors.Join(x.unwind(context.WithoutCancel(ctx))...))
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return publicRun(r), nil
}

func (a *app) show(ctx context.Context, cmd pluginsdk.CommandRun) (shownRun, error) {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return shownRun{}, err
	}
	r, err := a.find(cmd.WorkspaceID, args.ID, true)
	if err != nil {
		return shownRun{}, err
	}
	sessions := a.sessionMap(ctx, cmd.WorkspaceID)
	spec := r.Spec
	out := shownRun{Run: r, CanResume: resumable(r)}
	r.Spec = nil
	a.mu.Lock()
	pending := maps.Clone(a.pending)
	a.mu.Unlock()
	for _, n := range r.Nodes {
		shown := shownNode{RunNode: n}
		var node *Node
		if spec != nil {
			node = spec.node(n.ID)
		}
		if node != nil {
			shown.Outcomes, shown.End = node.Outcomes, node.End
		}
		if n.Step {
			last := r.lastStep(n.ID)
			shown.Status, shown.Last = stepStatus(last), last
			if node != nil {
				shown.Command = cmpCommand(node)
			}
			if p, ok := pending[r.ID+"/"+n.ID]; ok {
				shown.Pending = pendingOf(p)
			}
			out.Nodes = append(out.Nodes, shown)
			continue
		}
		s := sessions[n.Session]
		shown.Title, shown.Status = s.Title, nodeStatus(s, sessions != nil)
		if n.Session == "" {
			shown.Status = "starting"
		}
		outcome, spent, open := r.agentMoves(n.ID)
		shown.DurationMs = spent.Milliseconds()
		switch shown.Status {
		case "running":
			if !open.IsZero() {
				shown.StartedAt = &open
			}
		case "waiting", "error":
		default:
			shown.Outcome = outcome
		}
		out.Nodes = append(out.Nodes, shown)
	}
	return out, nil
}

func (a *app) stopRun(ctx context.Context, cmd pluginsdk.CommandRun, forget bool) (*Run, error) {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	r, err := a.find(cmd.WorkspaceID, args.ID, true)
	if err != nil {
		return nil, err
	}
	if err := a.authorize(ctx, cmd, r); err != nil {
		return nil, err
	}
	a.mu.Lock()
	live, ok := a.runs[r.ID]
	if !ok {
		defer a.mu.Unlock()
		return a.stopLaunching(r.ID, forget)
	}
	if live.Status == statusRunning {
		a.stop(live, EndStopped, reasonStopped, a.now())
		a.touch(r.Workspace)
		a.save(live)
	}
	stopped := cloneRun(live)
	a.mu.Unlock()
	saveErr := a.persist(ctx)
	a.cancelSteps(context.WithoutCancel(ctx), r.ID)
	x := &runner{call: a.runCommand, run: stopped}
	if err := errors.Join(x.unwind(ctx)...); err != nil {
		return nil, fmt.Errorf(errTriggersLeft, r.ID, err)
	}
	if saveErr != nil {
		return nil, saveErr
	}
	if !forget {
		return publicRun(stopped), nil
	}
	a.mu.Lock()
	live, ok = a.runs[r.ID]
	if !ok {
		a.mu.Unlock()
		return nil, nil
	}
	delete(a.runs, r.ID)
	delete(a.stepSel, r.ID)
	a.touch(r.Workspace)
	a.removeOutput(r.ID)
	a.unstore(live)
	a.mu.Unlock()
	return nil, a.persist(ctx)
}

func (a *app) launch(r *Run) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r.Number = a.nextNumber(r)
	a.launching[r.ID] = cloneRun(r)
}

func (a *app) nodeStarted(id string) func(int, string) {
	return func(node int, session string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if l, ok := a.launching[id]; ok {
			l.Nodes[node].Session = session
		}
	}
}

func (a *app) stoppedLaunching(id string) func() bool {
	return func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.stoppedWhileLaunching(id)
	}
}

func (a *app) running(r *Run) func() bool {
	return func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return r.Status == statusRunning
	}
}

func (a *app) stopLaunching(id string, forget bool) (*Run, error) {
	l, ok := a.launching[id]
	if !ok {
		return nil, unknownRun(id)
	}
	if l.Status == statusRunning {
		a.stop(l, EndStopped, reasonStopped, a.now())
	}
	if forget {
		return nil, nil
	}
	return publicRun(l), nil
}

func (a *app) launched(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.launching, id)
}

func (a *app) put(ctx context.Context, r *Run) error {
	a.mu.Lock()
	if a.stoppedWhileLaunching(r.ID) {
		a.mu.Unlock()
		return fmt.Errorf(errStoppedStarting, r.ID)
	}
	if r.Number == 0 {
		r.Number = a.nextNumber(r)
	}
	a.mu.Unlock()
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	if err := a.store.Save(ctx, cloneRun(r)); err != nil {
		return err
	}
	a.mu.Lock()
	if a.stoppedWhileLaunching(r.ID) {
		a.mu.Unlock()
		logError(a.store.Remove(ctx, r))
		return fmt.Errorf(errStoppedStarting, r.ID)
	}
	a.runs[r.ID] = r
	a.touch(r.Workspace)
	a.mu.Unlock()
	return nil
}

func (a *app) stoppedWhileLaunching(id string) bool {
	l, ok := a.launching[id]
	return ok && l.Status == statusStopped
}

func (a *app) nextNumber(r *Run) int {
	n := 0
	for _, o := range slices.Concat(slices.Collect(maps.Values(a.runs)), slices.Collect(maps.Values(a.launching))) {
		if o.Workspace == r.Workspace && o.Graph == r.Graph {
			n = max(n, o.Number)
		}
	}
	return n + 1
}

func (a *app) numberRuns() {
	runs := slices.Collect(maps.Values(a.runs))
	slices.SortFunc(runs, func(x, y *Run) int { return cmp.Or(x.StartedAt.Compare(y.StartedAt), cmp.Compare(x.ID, y.ID)) })
	for _, r := range runs {
		if r.Number == 0 {
			r.Number = a.nextNumber(r)
			a.save(r)
		}
	}
}

func (a *app) lookup(workspace, id string) (*Run, error) {
	return a.find(workspace, id, false)
}

func (a *app) find(workspace, id string, launching bool) (*Run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.runs[id]
	if !ok && launching {
		r, ok = a.launching[id]
	}
	if !ok || r.Workspace != workspace {
		return nil, unknownRun(id)
	}
	return cloneRun(r), nil
}

func nodeStatus(s agentsapi.Session, known bool) string {
	switch {
	case !known:
		return "unknown"
	case s.ID == "":
		return "gone"
	}
	return cmp.Or(s.Status, "idle")
}

func (a *app) reveal(ctx context.Context, cmd pluginsdk.CommandRun) error {
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return err
	}
	if _, err := a.lookup(cmd.WorkspaceID, args.ID); err != nil {
		return err
	}
	if cmd.Viewer != "" {
		return nil
	}
	if err := a.host.StorageSet(ctx, selectedPrefix+cmd.WorkspaceID, args.ID); err != nil {
		return err
	}
	a.unfoldRunsFor(cmd.WorkspaceID, args.ID)
	a.invalidate(cmd.WorkspaceID)
	a.flush(ctx)
	return a.showRun(ctx, cmd.WorkspaceID, args.ID)
}

func unknownRun(id string) error {
	return fmt.Errorf("unknown graph run %q", id)
}

func cloneRun(r *Run) *Run {
	c := *r
	c.Nodes = slices.Clone(r.Nodes)
	c.Edges = slices.Clone(r.Edges)
	c.Moves = slices.Clone(r.Moves)
	for i := range c.Moves {
		c.Moves[i].Fired = slices.Clone(c.Moves[i].Fired)
		if st := c.Moves[i].Step; st != nil {
			copied := *st
			c.Moves[i].Step = &copied
		}
	}
	c.Held = slices.Clone(r.Held)
	c.Extra = maps.Clone(r.Extra)
	return &c
}

func publicRun(r *Run) *Run {
	c := cloneRun(r)
	c.Spec = nil
	return c
}

func sortRuns(runs []*Run) {
	slices.SortFunc(runs, func(x, y *Run) int {
		return cmp.Or(y.StartedAt.Compare(x.StartedAt), cmp.Compare(x.ID, y.ID))
	})
}
