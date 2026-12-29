package graphs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	reasonResume      = "continue failed: %v"
	resumeText        = "The run continues after it stopped. Your last turn did not finish: do it again."
	errResumeFinished = "the run finished: %s reported %s"
	errResumeTurns    = "the turn budget of %d is spent: run the graph again"
	errResumeSteps    = "the step budget of %d is spent: run the graph again"
	errResumeDeleted  = "the session of %s was deleted: run the graph again"
	errResumeWorktree = "the worktree %s is gone"
)

var (
	errResumeRunning = errors.New("the run is still running")
	errResumeGate    = errors.New("a land gate runs this graph: it can't be continued")
	errResumeOld     = errors.New("the run is too old to continue: run the graph again")
	errResumeCaller  = errors.New("the session that ran it is closed")
	errResumeStopped = errors.New("its steps are still stopping: try again")
	errResumeNothing = errors.New("nothing to continue: no step or turn failed or was cut")
	errResumeBusy    = errors.New("the run is already being continued")
	errResumeChanged = errors.New("the graph's steps changed since this run: run the graph again")
)

type resumeItem struct {
	move  int
	edges []int
}

func (r *Run) resumePlan() ([]resumeItem, error) {
	switch {
	case r.Status == statusRunning:
		return nil, errResumeRunning
	case r.Gate:
		return nil, errResumeGate
	case r.Spec == nil:
		return nil, errResumeOld
	}
	if i := r.endMove(); i >= 0 {
		return nil, fmt.Errorf(errResumeFinished, r.Moves[i].Node, r.Moves[i].End)
	}
	var plan []resumeItem
	seen := map[string]bool{}
	steps := false
	for i := len(r.Moves) - 1; i >= 0; i-- {
		m := r.Moves[i]
		n := r.Spec.node(m.Node)
		if n == nil || seen[m.Node] || m.Step != nil && m.Step.Reason == reasonMerged {
			continue
		}
		seen[m.Node] = true
		if m.Step != nil && m.Step.Status != stepFinished {
			return nil, errResumeStopped
		}
		if len(m.Fired) > 0 {
			continue
		}
		failed := m.Open || m.Failed
		if m.Step != nil {
			failed = m.Step.Outcome == onError
		}
		if !failed {
			if !m.Unsent {
				continue
			}
			edges, end := r.passOn(m)
			if end != "" {
				return nil, fmt.Errorf(errResumeFinished, m.Node, end)
			}
			if len(edges) > 0 {
				plan = append(plan, resumeItem{move: i, edges: edges})
				continue
			}
			if !r.Spec.hasEdge(m.Node, onOutcome) && len(n.End) == 0 {
				continue
			}
		}
		steps = steps || n.step()
		plan = append(plan, resumeItem{move: i})
	}
	switch {
	case len(plan) == 0:
		return nil, errResumeNothing
	case r.Turns >= r.MaxTurns:
		return nil, fmt.Errorf(errResumeTurns, r.MaxTurns)
	case steps && r.Steps >= r.MaxSteps:
		return nil, fmt.Errorf(errResumeSteps, r.MaxSteps)
	}
	slices.Reverse(plan)
	return plan, nil
}

func (r *Run) passOn(m Move) (edges []int, end string) {
	for e, edge := range r.Spec.Edges {
		if edge.From != m.Node {
			continue
		}
		switch {
		case m.Step != nil && stepEdgeMatches(edge, m.Step.Outcome),
			m.Step == nil && edge.On == onOutcome && edge.Outcome == m.Said,
			m.Step == nil && edgeMatchesTurn(r.Spec, edge, agentsapi.Turn{Status: "done", Asks: m.Asks}):
			edges = append(edges, e)
		}
	}
	said := m.Said
	if m.Step != nil {
		said = m.Step.Outcome
	}
	if n := r.Spec.node(m.Node); said != "" && slices.Contains(n.End, said) {
		end = said
	}
	return edges, end
}

func (r *Run) promptedBy(plan []resumeItem) []string {
	var nodes []string
	add := func(id string) {
		if n := r.node(id); n != nil && !n.Step && !slices.Contains(nodes, id) {
			nodes = append(nodes, id)
		}
	}
	for _, it := range plan {
		if len(it.edges) == 0 {
			add(r.Moves[it.move].Node)
		}
	}
	for _, e := range r.Edges {
		add(e.To)
	}
	return nodes
}

func (r *Run) causeOf(move int) ownedCause {
	m := r.Moves[move]
	var cause ownedCause
	if m.Cause >= 0 {
		c := r.Moves[m.Cause]
		cause.Reply = c.Reply
		if c.Step != nil {
			cause.Tail, cause.Outcome, cause.CheckFiles = c.Step.Tail, c.Step.Outcome, c.Step.CheckFiles
		}
	}
	if e := r.Spec.Edges[m.Edge]; e.On == onOutcome {
		cause.Outcome = e.Outcome
	}
	return cause
}

func (a *app) resumeRun(ctx context.Context, cmd pluginsdk.CommandRun) (*Run, error) {
	if err := a.notUser(ctx, cmd); err != nil {
		return nil, err
	}
	by := pluginsdk.AskedBy(ctx)
	if err := pluginsdk.NeedsKey(by, doingRun); err != nil {
		return nil, err
	}
	var args automation.IDArgs
	if err := cmd.DecodeNamed(&args); err != nil {
		return nil, err
	}
	a.mu.Lock()
	busy := a.resuming[args.ID]
	a.resuming[args.ID] = true
	a.mu.Unlock()
	if busy {
		return nil, errResumeBusy
	}
	defer func() {
		a.mu.Lock()
		delete(a.resuming, args.ID)
		a.mu.Unlock()
	}()
	r, err := a.lookup(cmd.WorkspaceID, args.ID)
	if err != nil {
		return nil, err
	}
	plan, err := r.resumePlan()
	if err != nil {
		return nil, err
	}
	closed, err := a.resumeChecks(ctx, r, plan)
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	x := &runner{call: a.runCommand, run: r}
	for _, session := range closed {
		if err := x.own(ctx, "agents.resume", sessionArgs{Session: session}); err != nil {
			return nil, fmt.Errorf("reopen session %s: %w", session, err)
		}
	}
	if err := errors.Join(x.unwind(ctx)...); err != nil {
		return nil, err
	}
	for i := range r.Edges {
		r.Edges[i].Trigger = ""
	}
	if err := x.connect(ctx, r.Spec); err != nil {
		logError(errors.Join(x.unwind(ctx)...))
		return nil, err
	}
	if err := a.continueRun(ctx, r, by); err != nil {
		return nil, err
	}
	a.flush(ctx)
	out, err := a.lookup(cmd.WorkspaceID, args.ID)
	if err != nil {
		return nil, err
	}
	out.Spec = nil
	return out, nil
}

func (a *app) resumeChecks(ctx context.Context, r *Run, plan []resumeItem) (closed []string, err error) {
	sessions, err := a.sessions(ctx, r.Workspace)
	if err != nil {
		return nil, err
	}
	if r.Agent && r.Caller != "" {
		if s, ok := agentcall.Find(sessions, r.Caller); !ok || s.Closed() {
			return nil, errResumeCaller
		}
	}
	r.followHandoffs(handoffsOf(sessions))
	dirs := []string{r.Dir}
	for _, it := range plan {
		if st := r.Moves[it.move].Step; st != nil && len(it.edges) == 0 {
			dirs = append(dirs, st.Dir)
		}
	}
	prompted := r.promptedBy(plan)
	for _, n := range r.Nodes {
		if n.Step {
			continue
		}
		s, ok := agentcall.Find(sessions, n.Session)
		needed := slices.Contains(prompted, n.ID)
		switch {
		case !ok && needed:
			return nil, fmt.Errorf(errResumeDeleted, n.Role)
		case ok && needed && s.Closed():
			closed = append(closed, s.ID)
		}
		dirs = append(dirs, s.Worktree)
	}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf(errResumeWorktree, dir)
		}
	}
	return closed, a.resumeTrust(ctx, r)
}

func (a *app) resumeTrust(ctx context.Context, r *Run) error {
	hash := stepsHash(r.Spec)
	if hash == "" {
		return nil
	}
	dirs := []string{r.Dir}
	if r.Dir == "" {
		var err error
		if dirs, err = a.graphDirs(ctx, r.Workspace, r.Agent, r.Caller); err != nil {
			return err
		}
	}
	g, _, err := loadGraph(dirs, a.home, r.Graph)
	if err != nil {
		return err
	}
	if stepsHash(g) != hash {
		return errResumeChanged
	}
	untrusted, _, err := a.trustState(ctx, rootOf(ctx, trustDir(dirs, r.Graph)), g)
	if err == nil && untrusted {
		err = fmt.Errorf(errUntrusted, r.Graph)
	}
	return err
}

type resumePrompt struct {
	session string
	text    string
}

func (a *app) continueRun(ctx context.Context, connected *Run, by string) error {
	sessions := a.sessionMap(ctx, connected.Workspace)
	a.mu.Lock()
	r := a.runs[connected.ID]
	var plan []resumeItem
	err := unknownRun(connected.ID)
	if r != nil {
		plan, err = r.resumePlan()
	}
	if err != nil {
		a.mu.Unlock()
		x := &runner{call: a.runCommand, run: connected}
		logError(errors.Join(x.unwind(ctx)...))
		return err
	}
	now := a.now()
	for i := range r.Nodes {
		r.Nodes[i].Session, r.Nodes[i].HandedOff = connected.Nodes[i].Session, connected.Nodes[i].HandedOff
	}
	for i := range r.Edges {
		r.Edges[i].Trigger = connected.Edges[i].Trigger
	}
	r.Status, r.End, r.Reason, r.StoppedAt, r.By = statusRunning, "", "", nil, by
	x := &runner{call: a.runCommand, run: r}
	var owed []delivery
	var prompts []resumePrompt
	for _, it := range plan {
		m := &r.Moves[it.move]
		if len(it.edges) > 0 {
			m.Unsent = false
			if m.Step == nil && !m.User {
				r.Turns++
			}
			cause := ownedCause{Reply: m.Reply}
			if st := m.Step; st != nil {
				cause = ownedCause{Tail: st.Tail, Outcome: st.Outcome, CheckFiles: st.CheckFiles}
			}
			for _, e := range it.edges {
				if r.Edges[e].On == onOutcome {
					cause.Outcome = r.Edges[e].Outcome
				}
				r.fire(it.move, e, now)
				owed = append(owed, delivery{run: r.ID, edge: e, move: len(r.Moves) - 1, cause: cause})
			}
			continue
		}
		node := r.node(m.Node)
		if !node.Step && m.Open && !m.Held {
			if s := sessions[node.Session].Status; s == statusRunning || s == "waiting" {
				continue
			}
		}
		for j := range it.move {
			if o := &r.Moves[j]; o.Node == m.Node && o.Open {
				o.Open, o.Held, o.Ended = false, false, now
			}
		}
		*m = Move{Node: m.Node, Cause: m.Cause, Edge: m.Edge, User: m.User, At: now, Open: true}
		switch {
		case m.Edge >= 0:
			owed = append(owed, delivery{run: r.ID, edge: m.Edge, move: it.move, cause: r.causeOf(it.move)})
		default:
			spec := r.Spec.node(m.Node)
			text := x.wrap(r.Spec, m.Node, resumeText)
			if spec.Start && !m.User {
				text = x.kickoffText(spec)
			}
			prompts = append(prompts, resumePrompt{session: node.Session, text: text})
		}
	}
	x.run = cloneRun(r)
	a.touch(r.Workspace)
	a.save(r)
	a.mu.Unlock()
	err = a.persist(ctx)
	for _, p := range prompts {
		err = errors.Join(err, x.do(ctx, "agents.prompt", promptArgs{Session: p.session, Text: p.text}, nil))
	}
	for _, d := range owed {
		err = errors.Join(err, a.deliver(ctx, d))
	}
	if err == nil {
		return nil
	}
	a.mu.Lock()
	a.stop(r, EndFailed, fmt.Sprintf(reasonResume, err), a.now())
	a.touch(r.Workspace)
	a.save(r)
	stopped := cloneRun(r)
	a.mu.Unlock()
	a.persistLogged(ctx)
	a.finish(ctx, stopped)
	a.flush(ctx)
	return err
}

func resumable(r *Run) bool {
	_, err := r.resumePlan()
	return err == nil
}

func handoffsOf(sessions []agentsapi.Session) map[string]string {
	next := map[string]string{}
	for _, s := range sessions {
		if s.HandoffFrom != "" {
			next[s.HandoffFrom] = s.ID
		}
	}
	return next
}

func (r *Run) followHandoffs(next map[string]string) (moved []string) {
	for i := range r.Nodes {
		n := &r.Nodes[i]
		was := n.Session
		for range len(next) {
			to, ok := next[n.Session]
			if !ok {
				break
			}
			n.Session, n.HandedOff = to, true
		}
		if n.Session != was {
			moved = append(moved, n.ID)
		}
	}
	return moved
}
