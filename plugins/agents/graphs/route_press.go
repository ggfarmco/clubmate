package graphs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
)

// runPress is a press on the page of a run.
type runPress struct {
	pluginsdk.UIEvent
	id  string
	run *Run
	sel pick
}

type (
	graphPressFunc func(p routes, ctx context.Context, e pluginsdk.UIEvent, graph string) (sdui.Result, error)
	runPressFunc   func(p routes, ctx context.Context, e runPress) (sdui.Result, error)
)

// graphPresses are the actions on the page of a graph. All but actOpen are for the owner, and a gate's own graph has none of them.
var graphPresses = map[string]graphPressFunc{
	actOpen:          routes.openGraphNode,
	agentpick.Action: routes.pickAgent,
	actRun:           routes.startRun,
	actTrustConfirm:  routes.trustShown,
}

var runPresses = map[string]runPressFunc{
	actStop:       runCommand("agents.graph-stop"),
	actResume:     runCommand("agents.graph-resume"),
	actRemove:     routes.removeRun,
	actApprove:    routes.answerRun,
	actContinue:   routes.answerRun,
	actStepOutput: routes.openLiveOutput,
	actOpenEdge:   routes.openEdge,
	actOpen:       routes.openPicked,
	actOutput:     routes.openPicked,
	actOpenMove:   routes.openMove,
	actOpenTurn:   routes.openShown,
	actFullOutput: routes.openShown,
}

func (p routes) press(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	if !e.IsPerson() {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	id := e.Params["run"]
	if id == "" {
		graph := strings.TrimPrefix(e.Params["graph"], graphPrefix)
		act := graphPresses[e.Action]
		if graph == "" || act == nil || e.Action != actOpen && (!e.IsOwnerHere() || e.Params["gate"] != "") {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		return act(p, ctx, e, graph)
	}
	run, sel, err := p.run(e.WorkspaceID, e.Params)
	if err != nil {
		return sdui.Result{}, err
	}
	act := runPresses[e.Action]
	if act == nil {
		return sdui.Result{}, fmt.Errorf("unknown graph action %q", e.Action)
	}
	return act(p, ctx, runPress{e, id, run, sel})
}

func (p routes) openGraphNode(_ context.Context, e pluginsdk.UIEvent, _ string) (sdui.Result, error) {
	var node string
	if json.Unmarshal(e.Value, &node) != nil || node == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return p.nodePage(e.Params, node, -1), nil
}

func (p routes) pickAgent(ctx context.Context, e pluginsdk.UIEvent, graph string) (sdui.Result, error) {
	owner, ok := agentpick.Target(e.NodeID)
	if !ok || owner != nodeOwner(graph, e.Params["node"]) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return sdui.Result{}, p.a.pickNodeAgent(ctx, e, owner)
}

func (p routes) startRun(ctx context.Context, e pluginsdk.UIEvent, graph string) (sdui.Result, error) {
	v, err := graphForm(e, graph)
	if err != nil {
		return sdui.Result{}, err
	}
	out, err := p.command(ctx, e, "agents.graph-run", runArgs{Graph: graph, Input: strings.TrimSpace(v.Input)})
	if err != nil {
		return sdui.Result{}, err
	}
	return pushed(p.page, sdui.Params{"graph": graph, "run": out.(*Run).ID}), nil
}

func (p routes) trustShown(ctx context.Context, e pluginsdk.UIEvent, graph string) (sdui.Result, error) {
	v, err := graphForm(e, graph)
	if err != nil {
		return sdui.Result{}, err
	}
	seen := cmp.Or(v.Seen, e.Seen)
	if seen == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	_, err = p.command(ctx, e, "agents.graph-trust", trustArgs{Graph: graph, Hash: seen})
	return sdui.Result{}, err
}

type graphValue struct{ Graph, Input, Seen string }

// graphForm reads what the page of a graph sent. The page must be the one of this graph.
func graphForm(e pluginsdk.UIEvent, graph string) (graphValue, error) {
	var v graphValue
	if json.Unmarshal(e.Value, &v) != nil || v.Graph != graph {
		return graphValue{}, pluginsdk.ErrGone
	}
	return v, nil
}

func runCommand(command string) runPressFunc {
	return func(p routes, ctx context.Context, e runPress) (sdui.Result, error) {
		_, err := p.command(ctx, e.UIEvent, command, automation.IDArgs{ID: e.id})
		return sdui.Result{}, err
	}
}

func (p routes) removeRun(ctx context.Context, e runPress) (sdui.Result, error) {
	if !e.IsOwnerHere() {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	if _, err := p.command(ctx, e.UIEvent, "agents.graph-delete", automation.IDArgs{ID: e.id}); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}

func (p routes) answerRun(ctx context.Context, e runPress) (sdui.Result, error) {
	return sdui.Result{}, p.a.answerNeed(ctx, e.UIEvent, e.id)
}

func (p routes) openLiveOutput(ctx context.Context, e runPress) (sdui.Result, error) {
	node := e.run.runningStep()
	if node == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return p.stepOutput(ctx, e, node)
}

func (p routes) openEdge(ctx context.Context, e runPress) (sdui.Result, error) {
	var edge string
	if json.Unmarshal(e.Value, &edge) != nil || edge == "" || e.run.Status != statusRunning || !slices.ContainsFunc(e.run.Edges, func(x RunEdge) bool { return x.Trigger == edge }) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return sdui.Result{}, automation.OpenPage(ctx, p.a.host, e.WorkspaceID, automation.RouteTrigger, edge)
}

// openPicked opens the node that the press names on the picture, or else the node that needs a look.
func (p routes) openPicked(ctx context.Context, e runPress) (sdui.Result, error) {
	node := ""
	if strings.HasSuffix(e.NodeID, graphSuffix) {
		if json.Unmarshal(e.Value, &node) != nil {
			return sdui.Result{}, pluginsdk.ErrGone
		}
	} else if n, _ := attentionNode(e.run, p.a.sessionMap(ctx, e.WorkspaceID)); n != nil {
		node = n.ID
	}
	return p.openNode(ctx, e, node, -1)
}

func (p routes) openMove(ctx context.Context, e runPress) (sdui.Result, error) {
	move := -1
	if json.Unmarshal(e.Value, &move) != nil || move < 0 || move >= len(e.run.Moves) {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	return p.openNode(ctx, e, e.run.Moves[move].Node, move)
}

func (p routes) openShown(ctx context.Context, e runPress) (sdui.Result, error) {
	node, move := e.run.shownMove(e.sel)
	return p.openNode(ctx, e, node, move)
}

// openNode shows a node of a run: the output or the page of a step, the page of a finished turn that is not on the screen yet, or
// the session.
func (p routes) openNode(ctx context.Context, e runPress, node string, move int) (sdui.Result, error) {
	n := e.run.node(node)
	switch {
	case n == nil:
		return sdui.Result{}, pluginsdk.ErrGone
	case n.Step && (e.Action == actOutput || e.Action == actFullOutput):
		return p.stepOutput(ctx, e, node)
	case n.Step:
		return p.nodePage(e.Params, node, move), nil
	}
	if move < 0 {
		move = e.run.lastTurn(node)
	}
	finished := move >= 0 && e.run.closedTurn(move)
	if finished && e.Action != actOpenTurn && e.Action != actOutput && (!e.sel.exact || e.sel.move != move) {
		return p.nodePage(e.Params, node, move), nil
	}
	if n.Session == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	params := sdui.Params{"session": n.Session}
	// Only the Mac consumes a transcript jump before opening the session.
	if turn := turnOf(e.run, move); finished && turn > 0 && e.IsOwnerHere() {
		if row := p.turnRow(e.WorkspaceID, n.Session, turn); row != "" {
			params["row"] = row
		}
	}
	return pushed("agents.session", params), nil
}

func turnOf(r *Run, move int) int {
	if move < 0 {
		return 0
	}
	return r.Moves[move].Turn
}

func (p routes) stepOutput(ctx context.Context, e runPress, node string) (sdui.Result, error) {
	if !e.IsOwnerHere() {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	out, err := p.a.fullOutput(ctx, e.UIEvent, e.id, node)
	return sdui.Result{Value: out}, err
}

func (p routes) nodePage(params sdui.Params, node string, move int) sdui.Result {
	params = maps.Clone(params)
	params["node"] = node
	delete(params, "move")
	if move >= 0 {
		params["move"] = strconv.Itoa(move)
	}
	return pushed(p.page, params)
}

func pushed(route string, params sdui.Params) sdui.Result {
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: params}}}
}

// command runs a command of the graphs for the person who pressed.
func (p routes) command(ctx context.Context, e pluginsdk.UIEvent, id string, args any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return p.a.command(ctx, nil, pluginsdk.CommandRun{ID: id, WorkspaceID: e.WorkspaceID, By: e.By, Via: e.Via, Through: e.Through, RequestID: e.RequestID, Args: raw})
}
