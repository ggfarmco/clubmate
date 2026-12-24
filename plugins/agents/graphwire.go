package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/claudecli"
	"clubmate/plugins/internal/editorapi"
)

const (
	graphCommandPrefix = "agents.graph-"
	graphStartCommand  = "agents.graph-start"
	graphsSlotPrefix   = "agents.graphs."
	graphPrefix        = "graph:"
	gatePrefix         = "gate:"
	openGraph          = "graph"
	openGate           = "gate"
)

func (a *app) newGraphs(h *pluginsdk.Host) *graphs.Engine {
	return graphs.New(graphs.Deps{
		Host:       h,
		Ask:        a.askClaude,
		StateDir:   filepath.Join(a.stateDir, "graphs"),
		Sessions:   a.graphSessions,
		Needs:      a.setRunNeeds,
		ShowRun:    a.showRun,
		Changed:    a.graphsChanged,
		PruneAfter: envDelay(runDeleteAfterEnv, runDeleteAfter),
		GateEnded:  a.gateRunEnded,
		GateCheck:  a.gateCheckVerdict,
		ResetGate:  a.resetGateTree,
		Editors:    func() editorapi.State { return a.editors.State() },
		TestSlot: func(ctx context.Context, label string, note func(string)) (func(int), func(), error) {
			return a.resources.AcquireStep(ctx, resources.KindTest, "", label, note)
		},
	})
}

func (a *app) askClaude(ctx context.Context, system, input string) (string, error) {
	return a.setupChecks.claude.Ask(ctx, claudecli.Haiku, system, input)
}

func (a *app) startGraphs(ctx context.Context, after int64) {
	if err := a.graphs.Start(ctx, after); err != nil {
		fmt.Fprintln(os.Stderr, "agents: start graphs:", err)
	}
	a.resumeHolds()
	a.news.Again()
}

func (a *app) graphSessions(_ context.Context, workspace string) ([]agentsapi.Session, error) {
	recs := a.refs(workspace)
	out := make([]agentsapi.Session, 0, len(recs))
	for _, rec := range recs {
		out = append(out, graphSession(rec))
	}
	for _, info := range a.needRows(workspace, recs) {
		out = append(out, graphSession(info.record))
	}
	return out, nil
}

func graphSession(rec *record) agentsapi.Session {
	return agentsapi.Session{ID: rec.ID, Workspace: rec.Workspace, Worktree: rec.Worktree, Title: rec.Title, ParentSession: rec.ParentSession, HandoffFrom: rec.HandoffFrom, Status: rec.Status, Reminding: rec.Reminding, Mode: rec.Mode, CronJob: rec.CronJob, Trigger: rec.Trigger}
}

func graphCommand(id string) bool {
	return strings.HasPrefix(id, graphCommandPrefix) && id != graphStartCommand
}

func openDockCommand(dock string) func(*app, context.Context, pluginsdk.CommandRun, struct{}) (any, error) {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, _ struct{}) (any, error) {
		p := a.workspaceState(cmd.WorkspaceID)
		a.uiMu.Lock()
		p.dock = dock
		a.uiMu.Unlock()
		if err := a.render(ctx, cmd.WorkspaceID); err != nil {
			return nil, err
		}
		return nil, a.host.Focus(ctx, cmd.WorkspaceID, sectionID, sidebarSlot)
	}
}

func graphsSlot(slot string) bool {
	return strings.HasPrefix(slot, graphsSlotPrefix)
}

type graphState struct {
	runs   []agentsapi.RunRow
	dock   []agentsapi.DockRow
	defs   []graphs.Definition
	gates  []gateRow
	queues []queueRow
	now    time.Time
}

func (a *app) graphState(ctx context.Context, workspace string, l listRows, runs []graphs.RunSnapshot) graphState {
	var service []sessionInfo
	asking := 0
	for _, info := range l.infos {
		if info.Service && !info.closed() {
			service = append(service, info)
		}
		if info.GateFor != nil && info.NeedsYou && !info.closed() {
			asking++
		}
	}
	gates, _, err := a.workspaceGates(ctx, workspace)
	logError("land gates", err)
	rows := make([]gateRow, 0, len(gates))
	for _, g := range gates {
		rows = append(rows, a.gateRow(ctx, workspace, g))
	}
	sortGateRows(rows)
	defs := a.graphs.Definitions(ctx, workspace)
	queues := a.queueTrees(workspace, l.recs)
	return graphState{runs: runRows(runs, stepInfos(runs, l)), dock: dockRows(service, gateCounts(rows, queues, asking), defs), defs: defs, gates: rows, queues: queues, now: time.Now()}
}

func stepInfos(runs []graphs.RunSnapshot, l listRows) map[string]sessionInfo {
	out := map[string]sessionInfo{}
	if len(runs) == 0 {
		return out
	}
	index, byID := infoIndex(l.infos), recordsByID(l.recs)
	add := func(id string) (sessionInfo, bool) {
		if i, ok := index[id]; ok {
			out[id] = l.infos[i]
			return out[id], true
		}
		rec, ok := byID[id]
		if !ok {
			return sessionInfo{}, false
		}
		info := baseInfo(rec, l.nests)
		info.Aside = asideViewOf(*rec)
		out[id] = info
		return info, true
	}
	for _, r := range runs {
		for _, n := range r.Nodes {
			if info, ok := add(n.Session); ok {
				add(info.ParentSession)
			}
		}
	}
	return out
}

func infoIndex(infos []sessionInfo) map[string]int {
	out := make(map[string]int, len(infos))
	for i := range infos {
		out[infos[i].ID] = i
	}
	return out
}

func (st graphState) plus(open string, collapsed map[string]bool) sidebarPlus {
	plus := sidebarPlus{runs: st.runs, dock: st.dock, open: open, gates: gateDock(st.gates, st.queues, st.now, gatesMoreUnfolded(collapsed))}
	plus.graphs = append(plus.graphs, sdui.TreeItem{ID: dockGraphHelp, Label: "How graphs work", Icon: "info.circle", Open: openGraph})
	for _, d := range st.defs {
		item := sdui.TreeItem{ID: graphPrefix + d.Name, Label: cmp.Or(d.Title, d.Name), Icon: "doc", Detail: strconv.Itoa(d.Nodes) + " nodes", Open: openGraph}
		switch {
		case d.Untrusted:
			item.Detail, item.DetailTone = gateToTrust, statusTones[statusWaiting]
		case d.Builtin:
			item.Detail = "built in"
		}
		plus.graphs = append(plus.graphs, item)
	}
	return plus
}

func (a *app) shownPage(workspace string) (string, bool) {
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return p.selected, pageID(p.selected) && !p.queue
}

func (a *app) deadPage(ctx context.Context, workspace, id string) bool {
	if run, ok := strings.CutPrefix(id, runPrefix); ok {
		running := a.graphs.Running(workspace)
		return running != nil && !slices.ContainsFunc(a.graphs.Runs(workspace), func(r graphs.RunSnapshot) bool { return r.ID == runOf(run) })
	}
	if strings.HasPrefix(id, askPrefix) {
		return a.askPageDead(workspace, id)
	}
	if gate, ok := strings.CutPrefix(id, gatePrefix); ok {
		all, err := a.gates(ctx)
		return err == nil && !slices.ContainsFunc(all, func(g gateConfig) bool { return g.ID == gate })
	}
	return false
}

func pageID(id string) bool {
	return strings.HasPrefix(id, runPrefix) || strings.HasPrefix(id, graphPrefix) || strings.HasPrefix(id, gatePrefix) || strings.HasPrefix(id, askPrefix) || timesPageOf(id) || id == awayPageID || id == dockGraphHelp || id == dockGateHelp || id == startPage
}

func (a *app) selectPage(ctx context.Context, workspace, id string) error {
	if strings.HasPrefix(id, runPrefix) {
		id = runPrefix + runOf(id)
	}
	row := id
	if run, ok := strings.CutPrefix(id, runPrefix); ok {
		if gate, pick, ok := a.gateRunLanding(workspace, run); ok {
			p := a.workspaceState(workspace)
			a.uiMu.Lock()
			p.gate, p.gatePick = gate, pick
			a.uiMu.Unlock()
			id = gatePrefix + gate
		}
	}
	if run, ok := strings.CutPrefix(id, runPrefix); ok {
		for _, r := range a.graphs.Runs(workspace) {
			if r.ID == run && r.Status != graphRunning {
				if err := a.setCollapsed(ctx, workspace, map[string]bool{expandPrefix + id: true}); err != nil {
					return err
				}
			}
		}
	}
	p := a.workspaceState(workspace)
	a.uiMu.Lock()
	if sid, _, ok := parseAskNode(id); ok {
		p.back = sid
	} else if !pageID(p.selected) {
		p.back = p.selected
	}
	a.uiMu.Unlock()
	if err := a.selectSession(ctx, workspace, id); err != nil {
		return err
	}
	return a.unfoldOver(ctx, workspace, row)
}

const (
	actBack       = "back"
	backNode      = "back"
	graphsMainOld = graphsSlotPrefix + "main"
)

func (a *app) showRun(ctx context.Context, workspace, run string) error {
	if err := a.selectPage(ctx, workspace, runPrefix+run); err != nil {
		return err
	}
	a.kick(workspace)
	return a.host.Focus(ctx, workspace, sectionID, pageViewSlot(runPrefix+run))
}

func (a *app) pageView(ctx context.Context, workspace, id, back string, infos []sessionInfo, crumbRow func(...sdui.Node) sdui.Node) sdui.Node {
	if strings.HasPrefix(id, askPrefix) {
		return a.askPage(ctx, workspace, id, infos)
	}
	if id == startPage {
		return a.startPageView(ctx, workspace)
	}
	if id == awayPageID {
		return a.awayPageOf(workspace, false, back, infos).view()
	}
	var page sdui.Node
	crumb := "Agents"
	switch {
	case strings.HasPrefix(id, gatePrefix), id == dockGateHelp:
		p := a.workspaceState(workspace)
		a.uiMu.Lock()
		picked := p.gatePick
		a.uiMu.Unlock()
		node, err := a.gatePage(ctx, workspace, strings.TrimPrefix(id, gatePrefix), picked)
		if err != nil {
			return sdui.Empty(err.Error())
		}
		page, crumb = node, crumb+" / Gates"+a.gateCrumb(ctx, strings.TrimPrefix(id, gatePrefix))
	default:
		engineID := id
		if run, ok := strings.CutPrefix(id, runPrefix); ok {
			engineID = run
			for _, r := range a.graphs.Runs(workspace) {
				if r.ID == run {
					if branch := a.runBranch(ctx, workspace, r); branch != "" {
						crumb += " / " + branch
					}
					crumb += " / " + cmp.Or(r.Title, r.Graph)
					if r.Number > 0 {
						crumb += " · #" + strconv.Itoa(r.Number)
					}
				}
			}
		} else {
			crumb += " / Graphs"
		}
		if id == dockGraphHelp {
			engineID = automation.HelpID
		}
		page = a.graphs.Page(ctx, workspace, engineID)
	}
	bar := []sdui.Node{sdui.MutedText(crumb)}
	if back != "" {
		bar = append([]sdui.Node{sdui.WithShortcut(sdui.WithAction(sdui.Button(backNode, "Back to the session", "chevron.left"), actBack), "cmd+[")}, bar...)
	}
	if page.Type == "stack" && page.Props["direction"] == "vertical" {
		return sdui.VStack(append([]sdui.Node{crumbRow(bar...)}, page.Children...)...)
	}
	return sdui.VStack(crumbRow(bar...), page)
}

func (a *app) pageEvent(ctx context.Context, ev pluginsdk.UIEvent, selected string) (any, error) {
	if selected == decidePage {
		return a.flowEvent(ctx, ev, flowMac)
	}
	if strings.HasPrefix(selected, askPrefix) {
		return a.askPageEvent(ctx, ev)
	}
	if selected == awayPageID {
		return a.awayEvent(ctx, ev, false)
	}
	if timesPageOf(selected) {
		return a.timesEvent(ctx, ev, timesPlace{page: selected})
	}
	if strings.HasPrefix(selected, gatePrefix) || selected == dockGateHelp {
		ev.Slot = gatesMainSlot
		if ev.Agent || a.session(ev.Caller) != nil {
			return nil, errUserAction
		}
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		p.gate = strings.TrimPrefix(selected, gatePrefix)
		a.uiMu.Unlock()
		err := a.gatesAct(ctx, ev)
		a.kick(ev.WorkspaceID)
		return nil, err
	}
	ev.Slot = graphsMainOld
	return a.graphs.PageEvent(ctx, ev)
}

func (a *app) runBranch(ctx context.Context, workspace string, r graphs.RunSnapshot) string {
	worktree := r.Dir
	for _, n := range r.Nodes {
		if s := a.session(n.Session); n.Session != "" && s != nil && !s.snapshot().closed() {
			worktree = s.snapshot().Worktree
			break
		}
	}
	if worktree == "" {
		return ""
	}
	return cmp.Or(repocache.Label(a.branches.Name(ctx, workspace, worktree)), filepath.Base(worktree))
}

func (a *app) graphsChanged(workspace string) {
	a.kick(workspace)
	a.news.RunsChanged(workspace)
	sigs := map[string]string{dockGraphs: strconv.Itoa(a.graphs.Refused(workspace))}
	for _, r := range a.graphs.Runs(workspace) {
		raw, err := json.Marshal(r)
		if err == nil {
			sigs[r.ID] = string(raw)
		}
	}
	a.runSigsMu.Lock()
	if a.runSigs == nil {
		a.runSigs = map[string]map[string]string{}
	}
	prev, seen := a.runSigs[workspace]
	a.runSigs[workspace] = sigs
	a.runSigsMu.Unlock()
	if !seen || a.host == nil {
		return
	}
	var changed []string
	for id, sig := range sigs {
		if prev[id] != sig {
			changed = append(changed, id)
		}
	}
	for id := range prev {
		if _, ok := sigs[id]; !ok {
			changed = append(changed, id)
		}
	}
	for _, id := range changed {
		_, err := a.host.Publish(context.Background(), agentsapi.TopicChanged, agentsapi.Changed{Workspace: workspace, Session: id, Kind: agentsapi.ChangeStatus})
		logError("publish run change", err)
	}
}
