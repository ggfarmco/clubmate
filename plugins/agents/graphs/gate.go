package graphs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/automation"
)

const (
	outApproved       = "approved"
	outChanges        = "changes"
	errGateUndecided  = "%s can't decide a landing: no node reports approved and changes"
	errGateOnly       = "%s is a gate graph: pick it for a land gate in the Gates sheet"
	errGateNoTest     = "this graph runs the gate's test command: set Test command"
	errLandOnly       = "%s is a gate graph: only a land gate runs it"
	reasonGateDeadEnd = "the round ended before it reached the verdict node"
)

var (
	ErrGateGraphChanged = errors.New("the gate's graph changed: waiting for the user to trust it")
	ErrGateNoTest       = errors.New(errGateNoTest)
	errGateNotRunning   = errors.New("the gate's run is not running")
)

type GateNode struct {
	Title   string
	Agent   string
	Run     string
	Model   string
	Effort  string
	Verdict bool
}

type GateRun struct {
	Workspace string
	Gate      string
	Graph     string
	Pin       string
	Repo      string
	Input     string
	Other     string
	Dir       string
	Test      string
	Tree      string
	NewNode   func(ctx context.Context, n GateNode) (string, error)
}

type GateCheck struct {
	Workspace string
	Run       string
	Graph     string
	Node      string
	Command   string
	Outcome   string
	ExitCode  int
	Tail      string
	Tree      string
	FirstFail *FirstFail
}

type GateStep struct {
	Node    string
	Command string
	Waiting bool
	Since   time.Time
}

func (e *Engine) GateGraph(_ context.Context, repo, name string) (string, bool, error) {
	key := e.GateGraphStamp(repo, name)
	if key == "" {
		key = "builtin\x00" + name
	}
	if hit, ok := e.a.files.gateGraph(key); ok {
		return hit.hash, hit.decides, nil
	}
	g, _, err := loadGraph(gateDirs(repo), e.a.home, name)
	if err != nil {
		return "", false, err
	}
	hit := gateGraph{hash: graphHash(g), decides: g.decides()}
	e.a.files.keepGateGraph(key, hit)
	return hit.hash, hit.decides, nil
}

func (e *Engine) LandOnly(_ context.Context, repo, name string) bool {
	g, _, err := loadGraph(gateDirs(repo), e.a.home, name)
	return err == nil && g.Gate
}

func LandOnlyGraph(name string) error {
	return fmt.Errorf(errLandOnly, name)
}

func (e *Engine) GateSteps(_ context.Context, repo, name string) bool {
	g, _, err := loadGraph(gateDirs(repo), e.a.home, name)
	return err == nil && slices.ContainsFunc(g.Nodes, func(n Node) bool { return n.step() })
}

func (e *Engine) GateUsesTest(_ context.Context, repo, name string) bool {
	g, _, err := loadGraph(gateDirs(repo), e.a.home, name)
	return err == nil && g.usesTest()
}

func (e *Engine) GateCheckNode(_ context.Context, repo, name string) string {
	g, _, err := loadGraph(gateDirs(repo), e.a.home, name)
	if err != nil {
		return ""
	}
	for _, n := range g.Nodes {
		if len(n.Decide) > 0 {
			return n.ID
		}
	}
	return ""
}

func (e *Engine) GateStepOpen(ctx context.Context, run string) (GateStep, bool) {
	a := e.a
	select {
	case <-a.ready:
	case <-ctx.Done():
		return GateStep{}, false
	default:
		return GateStep{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	if r == nil || !r.Gate || r.Status != statusRunning || r.Spec == nil || r.GateRound > len(r.Moves) {
		return GateStep{}, false
	}
	for _, m := range r.Moves[r.GateRound:] {
		n := r.Spec.node(m.Node)
		if !m.Open || n == nil || len(n.Decide) == 0 {
			continue
		}
		st := GateStep{Node: n.ID, Command: r.stepCommand(n), Since: m.At}
		if m.Step != nil {
			st.Waiting = strings.HasPrefix(m.Step.Note, noteWaiting)
		}
		return st, true
	}
	return GateStep{}, false
}

func GateUndecided(name string) error {
	return fmt.Errorf(errGateUndecided, name)
}

func BuiltinHash(name string) string {
	data, err := builtinGraphs.ReadFile(builtinPath(name))
	if err != nil {
		return ""
	}
	g, err := parseGraph(name, data)
	if err != nil {
		return ""
	}
	return graphHash(g)
}

func (e *Engine) StartGate(ctx context.Context, gr GateRun) (string, string, error) {
	a := e.a
	if err := a.waitReady(ctx); err != nil {
		return "", "", err
	}
	defer a.flush(ctx)
	g, from, err := loadGraph(gateDirs(gr.Repo), a.home, gr.Graph)
	if err != nil {
		return "", "", err
	}
	if graphHash(g) != gr.Pin {
		return "", "", ErrGateGraphChanged
	}
	if !g.decides() {
		return "", "", GateUndecided(gr.Graph)
	}
	if g.usesTest() && gr.Test == "" {
		return "", "", ErrGateNoTest
	}
	r, err := newRun(g, gr.Workspace, "", false, "", a.now())
	if err != nil {
		return "", "", err
	}
	r.Input, r.Gate, r.GateDir, r.Builtin, r.User, r.Dir = gr.Input, true, gr.Dir, from == fromBuiltin, from == fromUser, graphDir(gateDirs(gr.Repo), gr.Graph)
	r.GatePin, r.GateOther, r.GateID, r.GateTest, r.GateTree = gr.Pin, gr.Other, gr.Gate, gr.Test, gr.Tree
	for i := range r.Edges {
		r.Edges[i].Owned = true
	}
	x := &runner{call: a.runCommand, run: r, started: a.nodeStarted(r.ID), live: a.running(r), stopped: a.stoppedLaunching(r.ID), newNode: gr.NewNode}
	a.launch(r)
	defer a.launched(r.ID)
	if err := x.start(ctx, g); err != nil {
		x.abandon(ctx)
		return "", "", err
	}
	if err := a.put(ctx, r); err != nil {
		x.abandon(ctx)
		return "", "", err
	}
	if err := x.kickoff(ctx, g); err != nil {
		a.mu.Lock()
		if r.Status == statusRunning {
			a.stop(r, EndFailed, fmt.Sprintf(reasonKickoff, err), a.now())
		}
		a.touch(r.Workspace)
		a.save(r)
		a.mu.Unlock()
		a.persistLogged(ctx)
		x.abandon(ctx)
		return "", "", err
	}
	a.mu.Lock()
	steps := r.startSteps(0)
	verdict := r.verdictSession()
	a.mu.Unlock()
	a.runSteps(ctx, r.ID, steps)
	return r.ID, verdict, nil
}

type stepAt struct {
	node string
	move int
}

func (r *Run) startSteps(from int) []stepAt {
	var out []stepAt
	for i := from; i < len(r.Moves); i++ {
		if n := r.Spec.node(r.Moves[i].Node); n != nil && n.Start && n.step() && r.Moves[i].Open && r.Moves[i].Cause < 0 {
			out = append(out, stepAt{node: n.ID, move: i})
		}
	}
	return out
}

func (a *app) runSteps(ctx context.Context, run string, steps []stepAt) {
	bg := context.WithoutCancel(ctx)
	for _, s := range steps {
		a.spawn(func() { a.startStep(bg, run, s.node, s.move) })
	}
}

func (e *Engine) PromptGate(ctx context.Context, run, verdictText, otherText, tree string) error {
	a := e.a
	if err := a.waitReady(ctx); err != nil {
		return err
	}
	defer a.flush(ctx)
	a.mu.Lock()
	r := a.runs[run]
	if r == nil || !r.Gate || r.Status != statusRunning || r.Spec == nil {
		a.mu.Unlock()
		return errGateNotRunning
	}
	r.Input, r.GateOther, r.GateRound = verdictText, otherText, len(r.Moves)
	if tree != "" {
		r.GateTree = tree
	}
	var starts []promptArgs
	for _, n := range r.Nodes {
		if n.Start && n.Step {
			r.startMove(n.ID, a.now())
			continue
		}
		if !n.Start || n.Session == "" {
			continue
		}
		r.startMove(n.ID, a.now())
		text := otherText
		if spec := r.Spec.node(n.ID); spec != nil && spec.decides() {
			text = verdictText
		}
		starts = append(starts, promptArgs{Session: n.Session, Text: text})
	}
	steps := r.startSteps(r.GateRound)
	a.touch(r.Workspace)
	a.save(r)
	x := &runner{call: a.runCommand, run: cloneRun(r)}
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, p := range starts {
		if err := x.do(ctx, "agents.prompt", p, nil); err != nil {
			return err
		}
	}
	a.runSteps(ctx, run, steps)
	return nil
}

func (e *Engine) GateRunOf(ctx context.Context, run, graph, pin string) bool {
	a := e.a
	if a.waitReady(ctx) != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	return r != nil && r.Gate && r.Graph == graph && r.GatePin == pin
}

func (e *Engine) GateSessions(ctx context.Context, run string) []string {
	a := e.a
	if a.waitReady(ctx) != nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	if r == nil || !r.Gate {
		return nil
	}
	var out []string
	for _, n := range r.Nodes {
		if !n.Step {
			out = append(out, n.Session)
		}
	}
	return out
}

func (e *Engine) StopGate(ctx context.Context, run string) error {
	a := e.a
	if err := a.waitReady(ctx); err != nil {
		return err
	}
	a.mu.Lock()
	r := a.runs[run]
	if r == nil || !r.Gate || r.Status != statusRunning {
		a.mu.Unlock()
		return nil
	}
	a.stop(r, EndStopped, reasonStopped, a.now())
	a.touch(r.Workspace)
	a.save(r)
	stopped := cloneRun(r)
	a.mu.Unlock()
	err := a.persist(ctx)
	a.finish(context.WithoutCancel(ctx), stopped)
	a.flush(ctx)
	return err
}

func (e *Engine) GateRunning(ctx context.Context, run string) bool {
	running, _ := e.GateRunState(ctx, run)
	return running
}

func (e *Engine) GateRunState(ctx context.Context, run string) (bool, error) {
	a := e.a
	if err := a.waitReady(ctx); err != nil {
		return false, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	return r != nil && r.Gate && r.Status == statusRunning, nil
}

func (e *Engine) GateStepsIdle(ctx context.Context, run string) bool {
	a := e.a
	if a.waitReady(ctx) != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	return r != nil && !slices.ContainsFunc(r.Moves, func(m Move) bool {
		n := r.node(m.Node)
		return m.Open && n != nil && n.Step
	})
}

func (e *Engine) GateOutcome(ctx context.Context, run, session, outcome string) {
	a := e.a
	a.mu.Lock()
	r := a.runs[run]
	if r == nil || !r.Gate || r.Status != statusRunning || r.Spec == nil {
		a.mu.Unlock()
		return
	}
	n := r.nodeBySession(session)
	if n == nil {
		a.mu.Unlock()
		return
	}
	before := len(r.Moves)
	r.outcome(n.ID, outcome, a.now(), a.outcomeWait)
	owed := r.owedSince(before, ownedCause{Outcome: outcome})
	a.touch(r.Workspace)
	a.save(r)
	a.mu.Unlock()
	a.persistLogged(ctx)
	for _, d := range owed {
		logError(a.deliver(ctx, d))
	}
	a.flush(ctx)
}

func (a *app) stop(r *Run, end, reason string, now time.Time) {
	r.stop(end, reason, now)
	if r.Gate {
		workspace, id := r.Workspace, r.ID
		a.spawn(func() { a.gateEnded(workspace, id) })
	}
}

func (r *Run) gateDeadEnd() bool {
	if !r.Gate || r.Status != statusRunning || r.Spec == nil || len(r.Held) > 0 || r.GateRound > len(r.Moves) {
		return false
	}
	return !slices.ContainsFunc(r.Moves[r.GateRound:], func(m Move) bool {
		n := r.Spec.node(m.Node)
		return m.Open || n == nil || n.decides() || m.Step != nil && slices.Contains(n.Decide, m.Step.Outcome)
	})
}

func (r *Run) gateOutcomeDue() bool {
	if r.Spec == nil || r.GateRound > len(r.Moves) {
		return false
	}
	return slices.ContainsFunc(r.Moves[r.GateRound:], func(m Move) bool {
		n := r.Spec.node(m.Node)
		return !m.Open && n != nil && !n.step() && r.Spec.hasEdge(m.Node, onOutcome) && r.moveOutcome(m) == ""
	})
}

func (a *app) recheckDeadEnd(ctx context.Context, run string) {
	a.mu.Lock()
	r := a.runs[run]
	if r == nil || !r.gateDeadEnd() {
		a.mu.Unlock()
		return
	}
	a.stop(r, EndFailed, reasonGateDeadEnd, a.now())
	a.touch(r.Workspace)
	a.save(r)
	stopped := cloneRun(r)
	a.mu.Unlock()
	a.persistLogged(ctx)
	a.finish(ctx, stopped)
	a.flush(ctx)
}

func (r *Run) verdictSession() string {
	if r.Spec == nil {
		return ""
	}
	for i, n := range r.Spec.Nodes {
		if n.decides() && !n.step() && i < len(r.Nodes) {
			return r.Nodes[i].Session
		}
	}
	return ""
}

func (g *Graph) deciders() []string {
	var out []string
	for _, n := range g.Nodes {
		if n.decides() {
			out = append(out, n.ID)
		}
	}
	return out
}

func (g *Graph) decides() bool {
	return slices.ContainsFunc(g.Nodes, func(n Node) bool { return n.decides() })
}

func (n *Node) decides() bool {
	if n.step() {
		return slices.Contains(n.Decide, outPass) && slices.Contains(n.Decide, outFail)
	}
	return slices.Contains(n.Outcomes, outApproved) && slices.Contains(n.Outcomes, outChanges)
}

func gateDirs(repo string) []string {
	if repo == "" {
		return nil
	}
	return []string{repo}
}

func graphHash(g *Graph) string {
	data, _ := json.Marshal(g)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func NeedAction(action string) bool {
	return action == actApprove || action == actContinue
}

func (e *Engine) NeedCard(run string) (sdui.Node, bool) {
	a := e.a
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.runs[run]
	if r == nil || !r.Gate {
		return sdui.Node{}, false
	}
	need := r.need()
	switch {
	case need == nil:
		return sdui.Node{}, false
	case need.Kind == needCap:
		cont := automation.ActionNode(needTarget(r.ID, need), automation.DetailAction{Action: actContinue, Label: "Continue", Icon: "play.fill", Variant: sdui.VariantPrimary, Shortcut: "cmd+return"})
		return sdui.VStack(capCard(r, need), sdui.HStack(sdui.Spacer(), cont)), true
	}
	var p *pendingInfo
	if ps, ok := a.pending[r.ID+"/"+need.Node]; ok {
		p = pendingOf(ps)
	}
	return approvalCard(r, need, p, a.home), true
}

func (a *app) recheckError(ctx context.Context, run string, move int) {
	a.mu.Lock()
	r := a.runs[run]
	if r == nil || r.Status != statusRunning {
		a.mu.Unlock()
		return
	}
	if !r.errorEnded(move) {
		if move >= 0 && move < len(r.Moves) && r.Moves[move].Recheck {
			r.Moves[move].Recheck = false
			a.save(r)
		}
		a.mu.Unlock()
		a.persistLogged(ctx)
		return
	}
	if wait := r.outcomeDue(a.now(), a.outcomeWait); wait > 0 {
		a.mu.Unlock()
		a.later(wait, func() { a.recheckError(a.host.Own("look at a failed node again"), run, move) })
		return
	}
	a.stop(r, EndFailed, failureReason(r.Moves[move].Node, r.Moves[move].Reply), a.now())
	a.touch(r.Workspace)
	a.save(r)
	stopped := cloneRun(r)
	a.mu.Unlock()
	a.persistLogged(ctx)
	a.finish(ctx, stopped)
	a.flush(ctx)
}
