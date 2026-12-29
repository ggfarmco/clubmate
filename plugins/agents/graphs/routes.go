package graphs

import (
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

type routes struct {
	a          *app
	list, page string
	turnRow    func(string, string, int) string
	gateRepo   func(context.Context, string, string, string) (string, error)
}

func (e *Engine) Routes(h *pluginsdk.Host, list, page string, root func(string) string, turnRow func(string, string, int) string, gateRepo func(context.Context, string, string, string) (string, error)) {
	p := routes{e.a, list, page, turnRow, gateRepo}
	screen := func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		return p.screen(context.WithValue(ctx, viewRoot{}, root), r)
	}
	h.Route(list, screen)
	h.Route(page, screen)
	for _, name := range []string{actStop, actRemove} {
		h.On(list, name, func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
			if e.NodeID != "history" || e.Item == "" {
				return sdui.Result{}, pluginsdk.ErrGone
			}
			e.Params = sdui.Params{"run": e.Item}
			res, err := p.press(ctx, e)
			res.Nav = nil
			return res, err
		})
	}
	h.On(page, automation.ActAsk, func(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
		if e.Params["graph"] != automation.HelpID || !e.IsOwnerHere() {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		if e.NodeID == automation.AskID {
			return sdui.Result{}, p.a.askAgent(ctx, e.WorkspaceID, "", true)
		}
		if e.NodeID != partsID {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		if e.Item != "" {
			e.Value, _ = json.Marshal(e.Item)
		}
		return sdui.Result{}, automation.AskFromRow(ctx, e, p.a.askAgent)
	})
	for _, name := range []string{actRun, actTrustConfirm, actOpen, actOpenMove, actOpenEdge, actOpenTurn, actOutput, actStepOutput, actFullOutput, actApprove, actContinue, actStop, actRemove, actResume, agentpick.Action} {
		h.On(page, name, p.press)
	}
	e.a.render = func(ctx context.Context, ws string) error {
		for _, route := range []string{list, page} {
			logError(h.Invalidate(ctx, ws, route, nil))
		}
		return nil
	}
}

func (p routes) screen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	a := p.a
	if err := a.waitReady(ctx); err != nil {
		return sdui.Screen{}, err
	}
	ws, name, id := r.WorkspaceID, r.Params["graph"], r.Params["run"]
	if id != "" {
		run, sel, err := p.run(ws, r.Params)
		if err != nil {
			return sdui.Screen{}, err
		}
		tree := mainView(run, a.sessionMap(ctx, ws), a.extras(run, sel))
		wire(&tree, run.Graph, id, "", p.page)
		return sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{Title: run.Title}}, nil
	}
	dirs, err := a.graphDirs(ctx, ws, false, "")
	if err != nil {
		return sdui.Screen{}, err
	}
	gate := r.Params["gate"]
	if gate != "" {
		repo, err := p.gateRepo(ctx, ws, gate, name)
		if err != nil {
			return sdui.Screen{}, err
		}
		dirs = gateDirs(repo)
	}
	files := listGraphsCached(dirs, a.home, &a.files)
	runs := a.workspaceRuns(ws, true)
	if r.Route == p.list {
		files = plainGraphs(files)
		tree := sidebarView(files, a.untrustedGraphs(ctx, ws, dirs, files), nil, "", nil, nil)
		tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(p.page, map[string]any{"graph": sdui.X("item.id")}, sdui.X("item.label"))}
		if len(runs) > 0 {
			history := sidebarView(nil, nil, runs, "", a.sessionMap(ctx, ws), map[string]bool{groupRuns: true})
			history.ID = "history"
			history.Props["items"] = history.Props["items"].([]sdui.TreeItem)[1:]
			history.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(p.page, map[string]any{"run": sdui.X("item.id")}, sdui.X("item.label"))}
			tree = sdui.VStack(tree, history)
		}
		return sdui.Screen{Tree: tree}, nil
	}
	if name == automation.HelpID {
		return sdui.Screen{Tree: helpView(yourGraphs(plainGraphs(files)))}, nil
	}
	name = strings.TrimPrefix(name, graphPrefix)
	i := slices.IndexFunc(files, func(f graphFile) bool { return f.Name == name })
	if i < 0 {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	f := files[i]
	nd := nodeDetail{node: r.Params["node"]}
	if nd.node != "" && (f.spec == nil || f.spec.node(nd.node) == nil) {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	if f.spec != nil && gate == "" {
		nd.cat = a.catalog(ctx, ws)
	}
	tv := trustView{}
	if gate == "" {
		tv = a.trustFor(ctx, ws, dirs, f, f.spec)
		tv.confirming = tv.untrusted
	}
	tree := graphView(f, f.spec, tv, nd)
	if gate == "" {
		tree.Children = append(tree.Children, runsOfGraph(name, runs))
	} else if f.spec != nil {
		tree.Children = tree.Children[1:]
		tree.Children = append([]sdui.Node{sdui.Header(f.Title, sdui.HeaderProps{Meta: name}), sdui.Text(f.Description)}, tree.Children...)
	}
	wire(&tree, name, "", tv.hash, p.page)
	return sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{Title: f.displayTitle()}, State: map[string]sdui.StateDef{"trusting": {Type: "bool", Default: false}}}, nil
}

func wire(n *sdui.Node, graph, run, hash, page string) {
	name, _ := n.Props["action"].(string)
	a := sdui.Action{Do: sdui.DoEvent, Action: name, Offline: sdui.OfflineRefuse, Confirm: n.Props["confirm"], Value: map[string]any{"graph": graph, "run": run}}
	event := sdui.OnTap
	switch {
	case n.Type == "graph":
		event = ""
		n.On = map[string]sdui.Action{sdui.OnSelect: sdui.Event(actOpen)}
		if run != "" {
			n.On[sdui.OnTap] = sdui.Event(actOpenMove)
			n.On[sdui.OnChange] = sdui.Event(actOpenEdge)
			n.On[sdui.OnMenu] = sdui.Event(actOutput)
		}
	case n.ID == graphRunsID:
		event = sdui.OnSelect
		a = sdui.Push(page, map[string]any{"graph": graph, "run": sdui.X("item.id")}, nil)
	case n.Type == "sheet":
		n.ShowIf = "trusting"
		event = ""
	case name == actTrust || name == actTrustCancel:
		a = sdui.Action{Do: sdui.DoSet, State: "trusting", Value: name == actTrust}
	case name == actTrustConfirm:
		a.Value = map[string]any{"graph": graph, "seen": hash}
	case name == actCloseNode:
		a = sdui.Action{Do: sdui.DoPop}
	case name == actRun:
		event = sdui.OnSubmit
	case name == actApprove || name == agentpick.Action || name == "":
		event = ""
	}
	if event != "" {
		if name == actTrustCancel {
			// The sheet finds Cancel by action. Its click must resolve to
			// the local tap on this button even when Esc sent it.
			n.ID = name
		} else if a.Do != sdui.DoEvent {
			delete(n.Props, "action")
		}
		n.On = map[string]sdui.Action{event: a}
	}
	for i := range n.Children {
		wire(&n.Children[i], graph, run, hash, page)
	}
}

func (p routes) run(ws string, params sdui.Params) (*Run, pick, error) {
	r, err := p.a.find(ws, params["run"], true)
	if err != nil || params["graph"] != "" && params["graph"] != r.Graph {
		return nil, pick{}, pluginsdk.ErrGone
	}
	sel := pick{node: params["node"]}
	if sel.node != "" && r.node(sel.node) == nil {
		return nil, pick{}, pluginsdk.ErrGone
	}
	if v := params["move"]; v != "" {
		i, err := strconv.Atoi(v)
		if err != nil || i < 0 || i >= len(r.Moves) || r.Moves[i].Node != sel.node {
			return nil, pick{}, pluginsdk.ErrGone
		}
		sel.move, sel.exact = i, true
	}
	return r, sel, nil
}

func (p routes) press(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	var res sdui.Result
	if !e.IsPerson() {
		return res, pluginsdk.ErrGone
	}
	name, id := strings.TrimPrefix(e.Params["graph"], graphPrefix), e.Params["run"]
	a := p.a
	cmd := pluginsdk.CommandRun{WorkspaceID: e.WorkspaceID, By: e.By, Via: e.Via, Through: e.Through, RequestID: e.RequestID}
	inspect := func(node string, move int) (sdui.Result, error) {
		params := maps.Clone(e.Params)
		params["node"] = node
		delete(params, "move")
		if move >= 0 {
			params["move"] = strconv.Itoa(move)
		}
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: p.page, Params: params}}}, nil
	}
	if id == "" {
		if name == "" {
			return res, pluginsdk.ErrGone
		}
		if e.Action == actOpen {
			var node string
			if json.Unmarshal(e.Value, &node) != nil || node == "" {
				return res, pluginsdk.ErrGone
			}
			return inspect(node, -1)
		}
		if !e.IsOwnerHere() || e.Params["gate"] != "" {
			return res, pluginsdk.ErrGone
		}
		if e.Action == agentpick.Action {
			owner, ok := agentpick.Target(e.NodeID)
			if !ok || owner != nodeOwner(name, e.Params["node"]) {
				return res, pluginsdk.ErrGone
			}
			return res, a.pickNodeAgent(ctx, e, owner)
		}
		var v struct{ Graph, Input, Seen string }
		if json.Unmarshal(e.Value, &v) != nil || v.Graph != name {
			return res, pluginsdk.ErrGone
		}
		switch e.Action {
		case actRun:
			cmd.ID = "agents.graph-run"
			cmd.Args, _ = json.Marshal(runArgs{Graph: name, Input: strings.TrimSpace(v.Input)})
		case actTrustConfirm:
			if v.Seen == "" {
				v.Seen = e.Seen
			}
			if v.Seen == "" {
				return res, pluginsdk.ErrGone
			}
			cmd.ID = "agents.graph-trust"
			cmd.Args, _ = json.Marshal(trustArgs{Graph: name, Hash: v.Seen})
		default:
			return res, pluginsdk.ErrGone
		}
		out, err := a.command(ctx, nil, cmd)
		if err == nil && e.Action == actRun {
			res.Nav = &sdui.Nav{Push: &sdui.NavTarget{Route: p.page, Params: sdui.Params{"graph": name, "run": out.(*Run).ID}}}
		}
		return res, err
	}
	r, sel, err := p.run(e.WorkspaceID, e.Params)
	if err != nil {
		return res, err
	}
	cmd.Args, _ = json.Marshal(automation.IDArgs{ID: id})
	switch e.Action {
	case actStop:
		cmd.ID = "agents.graph-stop"
	case actResume:
		cmd.ID = "agents.graph-resume"
	case actRemove:
		if !e.IsOwnerHere() {
			return res, pluginsdk.ErrGone
		}
		cmd.ID = "agents.graph-delete"
	case actApprove, actContinue:
		return res, a.answerNeed(ctx, e, id)
	case actStepOutput:
		if !e.IsOwnerHere() || r.runningStep() == "" {
			return res, pluginsdk.ErrGone
		}
		res.Value, err = a.fullOutput(ctx, e, id, r.runningStep())
		return res, err
	case actOpenEdge:
		var edge string
		if json.Unmarshal(e.Value, &edge) != nil || edge == "" || r.Status != statusRunning || !slices.ContainsFunc(r.Edges, func(x RunEdge) bool { return x.Trigger == edge }) {
			return res, pluginsdk.ErrGone
		}
		return res, automation.OpenPage(ctx, a.host, e.WorkspaceID, automation.RouteTrigger, edge)
	case actOpen, actOpenMove, actOutput, actOpenTurn, actFullOutput:
		node, move := "", -1
		switch e.Action {
		case actOpenMove:
			if json.Unmarshal(e.Value, &move) != nil || move < 0 || move >= len(r.Moves) {
				return res, pluginsdk.ErrGone
			}
			node = r.Moves[move].Node
		case actOpenTurn, actFullOutput:
			node, move = r.shownMove(sel)
		default:
			if strings.HasSuffix(e.NodeID, graphSuffix) {
				if json.Unmarshal(e.Value, &node) != nil {
					return res, pluginsdk.ErrGone
				}
			} else if n, _ := attentionNode(r, a.sessionMap(ctx, e.WorkspaceID)); n != nil {
				node = n.ID
			}
		}
		n := r.node(node)
		if n == nil {
			return res, pluginsdk.ErrGone
		}
		if n.Step {
			if e.Action == actOutput || e.Action == actFullOutput {
				if !e.IsOwnerHere() {
					return res, pluginsdk.ErrGone
				}
				res.Value, err = a.fullOutput(ctx, e, id, node)
				return res, err
			}
			return inspect(node, move)
		}
		if move < 0 {
			move = r.lastTurn(node)
		}
		if move >= 0 && r.closedTurn(move) && e.Action != actOpenTurn && e.Action != actOutput && (!sel.exact || sel.move != move) {
			return inspect(node, move)
		}
		if n.Session == "" {
			return res, pluginsdk.ErrGone
		}
		params := sdui.Params{"session": n.Session}
		// Only the Mac consumes a transcript jump before opening the session.
		if e.IsOwnerHere() && move >= 0 && r.closedTurn(move) && r.Moves[move].Turn > 0 {
			if row := p.turnRow(e.WorkspaceID, n.Session, r.Moves[move].Turn); row != "" {
				params["row"] = row
			}
		}

		res.Nav = &sdui.Nav{Push: &sdui.NavTarget{Route: "agents.session", Params: params}}
		return res, nil
	default:
		return res, fmt.Errorf("unknown graph action %q", e.Action)
	}
	_, err = a.command(ctx, nil, cmd)
	if err == nil && e.Action == actRemove {
		res.Nav = &sdui.Nav{Pop: true}
	}
	return res, err
}

// Gate cards reuse the run's approval controls. Bind them to the live landing as well as the run.
func (e *Engine) GateActions(h *pluginsdk.Host, route string, belongs func(string, string, string) bool) {
	for _, name := range []string{actApprove, actContinue} {
		h.On(route, name, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
			id, _, ok := strings.Cut(ev.NodeID, "/")
			if !ok || !ev.IsPerson() || id == "" || !belongs(ev.WorkspaceID, ev.Params["gate"], id) {
				return sdui.Result{}, pluginsdk.ErrGone
			}
			return sdui.Result{}, e.a.answerNeed(ctx, ev, id)
		})
	}
}
