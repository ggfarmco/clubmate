package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

func sortGateRows(rows []gateRow) {
	slices.SortStableFunc(rows, func(x, y gateRow) int {
		return cmp.Or(gateOrder(x.gateConfig, y.gateConfig), cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)))
	})
}

func gateOrder(x, y gateConfig) int {
	return cmp.Or(cmp.Compare(pointOrder(x.Point), pointOrder(y.Point)), cmp.Compare(intoOrder(x.Into), intoOrder(y.Into)))
}

func intoOrder(into string) int {
	switch into {
	case gateIntoDefault:
		return 0
	case gateIntoBase:
		return 1
	case gateIntoAny:
		return 3
	}
	return 2
}

func (a *app) openRepoGate(ctx context.Context, workspaceID, repo string) error {
	gates, _, err := a.workspaceGates(ctx, workspaceID)
	if err != nil {
		return err
	}
	gates = slices.DeleteFunc(gates, func(g gateConfig) bool { return g.Repo != repo })
	if len(gates) == 0 {
		return nil
	}
	rows := make([]gateRow, 0, len(gates))
	for _, g := range gates {
		rows = append(rows, gateRow{gateConfig: g, Name: a.gateMatchName(ctx, g)})
	}
	sortGateRows(rows)
	return a.host.ShowPlace(ctx, workspaceID, routeGatesPage, sdui.Params{"gate": rows[0].ID})
}

func (a *app) gateMainView(ctx context.Context, workspace string, rows []gateRow, repos []gateRepo, selected, picked string, now time.Time, mac bool) sdui.Node {
	i := slices.IndexFunc(rows, func(r gateRow) bool { return r.ID == selected })
	if i < 0 {
		return gatesHelp(rows)
	}
	r := rows[i]
	repo := repos[slices.IndexFunc(repos, func(x gateRepo) bool { return x.Primary == r.Repo })]
	history := a.gateHistory(ctx, workspace, r.ID)
	sessions := map[string]bool{}
	for _, s := range a.workspaceSessions(workspace) {
		sessions[s.snapshot().ID] = true
	}
	lines := map[string]string{}
	for _, l := range r.Landings {
		if s := a.session(l.Reviewer); s != nil && l.State == gateStateReview {
			lines[l.Reviewer] = s.latestLine()
		}
	}
	asks := map[string]sdui.Node{}
	for _, l := range r.Landings {
		if l.Run == "" {
			continue
		}
		if card, ok := a.graphs.NeedCard(l.Run); ok {
			asks[l.Run] = card
		}
	}
	sc := gateScreen{Row: r, Repo: repo, History: history, Picked: picked, Sessions: sessions, Lines: lines, Asks: asks, Mac: mac, Now: now, Loc: time.Local}
	if r.Point == gatePointTool {
		sc.Ungated = liveAgentsWithout(a.workspaceSessions(workspace), func(c agentsapi.Can) bool { return c.CallGates })
	}
	if info, err := a.graphs.GateGraphInfo(ctx, r.Repo, r.Graph); err == nil {
		sc.Graph, sc.Runs = &info, rolesPart(a).reviewRuns(info.Nodes)
	} else {
		sc.GraphErr = err.Error()
	}
	if r.State == gateStateTrust {
		sc.Pinned = a.pinnedGraph(ctx, r.gateConfig)
	}
	return gateMain(sc)
}

func (a *app) gatesNewCommand(ctx context.Context, cmd pluginsdk.CommandRun, _ struct{}) (any, error) {
	if !a.userWord(cmd) {
		return nil, errGateUser
	}
	return nil, a.host.ShowPlace(ctx, cmd.WorkspaceID, routeGatesEdit, nil)
}

func (p agentPages) gateDraft(ctx context.Context, workspaceID, edit string) (gateDraft, error) {
	a := p.a
	gates, _, err := a.workspaceGates(ctx, workspaceID)
	if err != nil {
		return gateDraft{}, err
	}
	d := gateDraft{Rounds: gateRoundsDefault, Graph: gateGraphDefault, Gates: gates}
	if edit != "" {
		i := slices.IndexFunc(gates, func(g gateConfig) bool { return g.ID == edit })
		if i < 0 {
			return gateDraft{}, pluginsdk.ErrGone
		}
		g := gates[i]
		d.Edit, d.Point, d.Repo, d.Into, d.Graph, d.Rounds, d.Paused, d.Test = g.ID, g.Point, g.Repo, g.Into, g.Graph, g.Rounds, g.Paused, g.Test
		d.Repos = []gateRepo{a.gateRepo(ctx, g.Repo)}
		d.Name = gateNameOf(g.Into, d.branch())
		d.Like = !slices.Contains([]string{gateIntoDefault, gateIntoBase, gateIntoAny}, g.Into)
		if g.Point == gatePointTool {
			d.Name, d.Like = toolGateName(g), false
			d.Call = gateCallOf(g)
			if d.Call == gateCallCustom {
				d.Tool, d.How, d.Text = g.Tool, g.How, g.Text
			}
		}
		if g.Point == gatePointTurn {
			d.Name, d.Like = doneGateName(g.Wrote), false
			d.Sessions, d.WroteMode = slices.Clone(g.Sessions), wroteMode(g.Wrote)
			if d.WroteMode == gateWroteLike {
				d.WroteLike = strings.Join(g.Wrote, ", ")
			}
		}
	} else {
		w, err := a.host.GetWorkspace(ctx, workspaceID)
		if err != nil {
			return gateDraft{}, err
		}
		d.Repos = a.workspaceRepos(ctx, w)
		if len(d.Repos) > 0 {
			d.Repo = d.Repos[0].Path
		}
		d.Point, d.Into = gatePointLand, d.freeInto()
	}
	if root := d.primary(); root != "" && (edit == "" || d.Point == gatePointTool) {
		for _, s := range a.workspaceSessions(workspaceID) {
			rec, live, dir, _ := s.hookView()
			if live && dir == "" && !rec.closed() && hookable(rec) && (rec.RepoPath == root || rec.Worktree == root) && s.working() && a.hooksLater(s) {
				d.Unhooked++
			}
		}
	}
	d.ByRepo = make(map[string][]graphs.GateGraphInfo)
	for _, repo := range d.Repos {
		d.ByRepo[repo.Primary] = a.graphs.GateGraphChoices(ctx, repo.Primary)
	}
	d.Choices = d.ByRepo[d.primary()]
	return d, nil
}

func gateOpens(ev pluginsdk.UIEvent) (string, error) {
	if sid, fromButton := automation.ActionTarget(ev.NodeID, ev.Action); fromButton {
		return sid, nil
	}
	var row string
	if err := json.Unmarshal(ev.Value, &row); err != nil {
		return "", fmt.Errorf("%s value: %w", ev.Action, err)
	}
	return gateRowSession(row), nil
}

func (a *app) saveGateDraft(ctx context.Context, d gateDraft) (string, error) {
	if d.Edit == "" {
		args := gateAddArgs{Repo: d.Repo, Point: cmp.Or(d.Point, gatePointLand), Into: d.Into, Graph: d.Graph, Rounds: d.Rounds}
		switch d.Point {
		case gatePointTurn:
			args.Sessions, args.Wrote = d.Sessions, d.wrote()
		case gatePointTool:
			t, err := d.toolConfig()
			if err != nil {
				return "", err
			}
			args.Tool, args.How, args.Text = t.Tool, t.How, t.Text
		default:
			args.Test = d.Test
		}
		g, err := a.addGate(ctx, args)
		if err == nil {
			a.gatesChanged()
		}
		return g.ID, err
	}
	args := gateUpdateArgs{ID: d.Edit, Paused: &d.Paused, Rounds: &d.Rounds, Graph: &d.Graph}
	if d.Point == gatePointTool {
		t, err := d.toolConfig()
		if err != nil {
			return d.Edit, err
		}
		if i := slices.IndexFunc(d.Gates, func(g gateConfig) bool { return g.ID == d.Edit }); i < 0 || !sameTool(d.Gates[i], t) {
			args.Tool, args.How, args.Text = &t.Tool, &t.How, &t.Text
		}
	} else if d.Point != gatePointTurn {
		args.Into, args.Test = &d.Into, &d.Test
	} else if i := slices.IndexFunc(d.Gates, func(g gateConfig) bool { return g.ID == d.Edit }); i < 0 || !sameDone(d.Gates[i], gateConfig{Sessions: slices.Sorted(slices.Values(d.Sessions)), Wrote: d.wrote()}) {
		wrote := d.wrote()
		args.Sessions, args.Wrote = &d.Sessions, &wrote
	}
	return d.Edit, a.updateGate(ctx, args)
}

func gateName(g gateConfig) string {
	return filepath.Base(g.Repo)
}

type agentPages struct{ a *app }

func (p agentPages) register(h *pluginsdk.Host) {
	for _, route := range []string{routeGatesList, routeGatesPage, routeGatesEdit} {
		h.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			return p.gateScreen(ctx, r)
		})
	}
	h.On(routeGatesEdit, actGateSave, p.gatePress)
	for _, name := range []string{actGateEdit, actGatePause, actGateResume, actGateDelete} {
		h.On(routeGatesList, name, p.gateMenuPress)
	}
	p.a.graphs.GateActions(h, routeGatesPage, func(ws, gate, run string) bool {
		for _, l := range p.a.gateLandings(ws, gate) {
			if l.Run == run {
				return true
			}
		}
		return false
	})
	for _, name := range []string{actGatePause, actGateResume, actGateDelete, actGateTrust, actGateReview, actGateLanding} {
		h.On(routeGatesPage, name, p.gatePress)
	}
	p.a.graphs.Routes(h, routeGraphsList, routeGraphsPage, func(path string) string {
		if v, ok := p.a.gateRepos.Load(path); ok && v.(gateRepo).Primary != "" {
			return v.(gateRepo).Primary
		}
		return path
	}, func(ws, sid string, turn int) string {
		s, err := p.a.lookup(ws, sid)
		if err == nil {
			if en := s.turnPrompt(turn); en != nil {
				return entryNodeID(sid, en)
			}
		}
		return ""
	}, func(ctx context.Context, ws, id, name string) (string, error) {
		gates, _, err := p.a.workspaceGates(context.WithValue(ctx, cachedRepoOnly{}, id), ws)
		if err != nil {
			return "", err
		}
		for _, g := range gates {
			if g.ID == id && g.Graph == name {
				return g.Repo, nil
			}
		}
		return "", pluginsdk.ErrGone
	})
	p.registerReports(h)
}

// The compiler checks both input layouts and their fallback rows in one ID space.
func prefixTouchIDs(n *sdui.Node) {
	if n.ID != "" {
		n.ID = "touch/" + n.ID
	}
	if n.Fallback != nil {
		prefixTouchIDs(n.Fallback)
	}
	for i := range n.Children {
		prefixTouchIDs(&n.Children[i])
	}
}

func pageNodes(n *sdui.Node, visit func(*sdui.Node, string)) {
	action, _ := n.Props["action"].(string)
	visit(n, action)
	for i := range n.Children {
		pageNodes(&n.Children[i], visit)
	}
}

func pageEventAction(name string, value any) sdui.Action {
	return sdui.Action{Do: sdui.DoEvent, Action: name, Value: value, Offline: sdui.OfflineRefuse}
}

type gateRevision struct{}
type formPin struct{ repo, name, hash string }

var errGateChanged = fmt.Errorf("The gate changed. Reopen it before saving.")

func gateSeen(g gateConfig) string { v, _ := pluginsdk.Seen(g); return v }

func (p agentPages) gateScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	id := strings.TrimPrefix(r.Params["gate"], gateTrustPrefix)
	ctx = context.WithValue(ctx, cachedRepoOnly{}, id)
	if r.Route == routeGatesEdit {
		d, err := p.gateDraft(ctx, r.WorkspaceID, id)
		if err != nil {
			return sdui.Screen{}, err
		}
		return sdui.Screen{Tree: gateForm(d)}, nil
	}
	gates, repos, err := p.a.workspaceGates(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	var rows []gateRow
	for _, g := range gates {
		if r.Route == routeGatesList || id == gateHelpID || g.ID == id {
			rows = append(rows, p.a.gateRow(ctx, r.WorkspaceID, g))
		}
	}
	sortGateRows(rows)
	now := time.Now()
	if r.Route == routeGatesList {
		tree := gatesSidebar(rows, "", now)
		tree.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routeGatesPage, map[string]any{"gate": sdui.X("item.id")}, sdui.X("item.label"))}
		return sdui.Screen{Tree: tree}, nil
	}
	if id != gateHelpID && len(rows) == 0 {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	tree := p.a.gateMainView(ctx, r.WorkspaceID, rows, repos, id, r.Params["row"], now, true)
	var g gateConfig
	if id != gateHelpID {
		g = rows[0].gateConfig
	}
	pageNodes(&tree, func(n *sdui.Node, name string) {
		var action sdui.Action
		switch name {
		case actSelect:
			if n.ID != gateVerdictsID {
				return
			}
			n.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoReplace, Route: routeGatesPage, Params: map[string]any{"gate": id, "row": sdui.X("item.id")}}}
			return
		case actGateOpenGraph:
			action = sdui.Push(routeGraphsPage, map[string]any{"graph": g.Graph, "gate": id}, g.Graph)
		case actGateEdit, actGateNew:
			action = sdui.Action{Do: sdui.DoPresent, Route: routeGatesEdit, Offline: sdui.OfflineRefuse}
			if name == actGateEdit {
				action.Params = map[string]any{"gate": id}
			}
		case actGateReview, actGateLanding:
			sid, ok := automation.ActionTarget(n.ID, name)
			if !ok {
				return
			}
			action = sdui.Push(routeSession, map[string]any{"session": sid}, nil)
		case actGatePause, actGateResume, actGateDelete, actGateTrust:
			action = pageEventAction(name, map[string]any{"seen": gateSeen(g), "gate": id})
			action.Confirm = n.Props["confirm"]
		default:
			return
		}
		if action.Do != sdui.DoEvent {
			delete(n.Props, "action")
		}
		n.On = map[string]sdui.Action{sdui.OnTap: action}
	})
	return sdui.Screen{Tree: tree}, nil
}

func (p agentPages) gatePress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	var result sdui.Result
	if !e.IsPerson() {
		return result, errUserAction
	}
	id := strings.TrimPrefix(e.Params["gate"], gateTrustPrefix)
	if id == "" && e.Action != actGateSave {
		return result, pluginsdk.ErrGone
	}
	if e.Action == actGateReview || e.Action == actGateLanding {
		gates, _, err := p.a.workspaceGates(ctx, e.WorkspaceID)
		if err != nil {
			return result, err
		}
		if !slices.ContainsFunc(gates, func(g gateConfig) bool { return g.ID == id }) {
			return result, pluginsdk.ErrGone
		}
		sid, err := gateOpens(e)
		if err != nil {
			return result, err
		}
		linked := slices.ContainsFunc(p.a.gateHistory(ctx, e.WorkspaceID, id), func(v gateVerdict) bool { return v.Reviewer == sid || v.Lander == sid }) || slices.ContainsFunc(p.a.gateLandings(e.WorkspaceID, id), func(l gateLanding) bool { return l.Reviewer == sid || l.Lander == sid })
		if _, err = p.a.lookup(e.WorkspaceID, sid); !linked || err != nil {
			return result, pluginsdk.ErrGone
		}
		result.Nav = &sdui.Nav{Push: &sdui.NavTarget{Route: routeSession, Params: sdui.Params{"session": sid}}}
		return result, nil
	}
	if !e.IsOwnerHere() {
		return result, errUserAction
	}
	d, err := p.gateDraft(ctx, e.WorkspaceID, id)
	if err != nil {
		return result, err
	}
	var fields map[string]any
	if err = json.Unmarshal(e.Value, &fields); err != nil {
		return result, err
	}
	seen, _ := fields["seen"].(string)
	if seen == "" {
		seen = e.Seen
	}
	expected := d.revision()
	if e.Action == actGateSave {
		expected = d.formRevision()
	}
	if seen == "" || seen != expected || e.Seen != "" && e.Seen != seen || fields["gate"] != id {
		return result, errGateChanged
	}
	ctx = context.WithValue(ctx, gateRevision{}, d.revision())
	switch e.Action {
	case actGateSave:
		if err = d.fill(fields); err != nil {
			return result, err
		}
		selected, ok := d.choice()
		if !ok || selected.Hash == "" {
			return result, errGateChanged
		}
		ctx = context.WithValue(ctx, formPin{}, formPin{d.primary(), d.Graph, selected.Hash})
		id, err = p.a.saveGateDraft(ctx, d)
		if err == nil {
			result.Nav = &sdui.Nav{Replace: &sdui.NavTarget{Route: routeGatesPage, Params: sdui.Params{"gate": id}}}
		}
	case actGatePause, actGateResume:
		paused := e.Action == actGatePause
		err = p.a.updateGate(ctx, gateUpdateArgs{ID: id, Paused: &paused})
	case actGateTrust:
		target, ok := automation.ActionTarget(e.NodeID, e.Action)
		gate, hash, found := strings.Cut(target, "@")
		if !ok || !found || gate != id {
			return result, errTrustStale
		}
		err = p.a.updateGate(ctx, gateUpdateArgs{ID: id, Trust: &hash})
	case actGateDelete:
		err = p.a.deleteGate(ctx, e.WorkspaceID, id)
		if err == nil {
			result.Nav = &sdui.Nav{Pop: true}
		}
	default:
		return result, pluginsdk.ErrGone
	}
	return result, err
}

func (p agentPages) gateMenuPress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	if !e.IsOwnerHere() || e.NodeID != gatesTreeID || e.Item == "" {
		return sdui.Result{}, pluginsdk.ErrGone
	}
	d, err := p.gateDraft(ctx, e.WorkspaceID, e.Item)
	if err != nil {
		return sdui.Result{}, err
	}
	e.Params = sdui.Params{"gate": e.Item}
	if e.Action == actGateEdit {
		return pushPage(routeGatesEdit, e.Params), nil
	}
	e.Value, _ = json.Marshal(map[string]string{"gate": e.Item, "seen": d.revision()})
	result, err := p.gatePress(ctx, e)
	result.Nav = nil
	return result, err
}
