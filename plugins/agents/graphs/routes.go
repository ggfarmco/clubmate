package graphs

import (
	"context"
	"encoding/json"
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
			if e.NodeID != listID && e.NodeID != historyID+onTouch || e.Item == "" {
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
		untrusted, sessions := a.untrustedGraphs(ctx, ws, dirs, files), a.sessionMap(ctx, ws)
		openGraph := map[string]sdui.Action{sdui.OnSelect: sdui.Push(p.page, map[string]any{"graph": sdui.X("item.id")}, sdui.X("item.label"))}
		openRun := map[string]sdui.Action{sdui.OnSelect: sdui.Push(p.page, map[string]any{"run": sdui.X("item.id")}, sdui.X("item.label"))}
		// One tree for the pointer: two would share the height, and the keys reach only one of them.
		tree := sidebarView(files, untrusted, runs, sessions)
		isRun := "contains(item.id, '" + runIDPrefix + "_') && !contains(item.id, '" + graphPrefix + "')"
		tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(p.page, map[string]any{"graph": sdui.X(isRun + " ? '' : item.id"), "run": sdui.X(isRun + " ? item.id : ''")}, sdui.X("item.label"))}
		touchFiles, touchRuns := touchLists(files, untrusted, runs, sessions)
		touchFiles.On, touchRuns.On = openGraph, openRun
		touch := sdui.VStack(touchFiles)
		if len(runs) > 0 {
			touch = sdui.VStack(touchFiles, touchRuns)
		}
		return sdui.Screen{Tree: sdui.VStack(automation.ForInput(tree, "pointer"), automation.ForInput(sdui.Scroll(touch), "touch"))}, nil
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
	case n.ID == graphRunsID, n.ID == graphRunsID+onTouch:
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
