package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/runtime"
)

const (
	startPage     = "start"
	startSlot     = "agents.start"
	refusedTitle  = "%s can’t run here: this repo has Tool call gates"
	refusedText   = "The gates check each command before it runs. %s can’t be checked yet."
	refusedNote   = "⌘N still starts %s in your other repos."
	refusedNode   = "main/refused/"
	refusedStart  = "start"
	refusedCancel = "cancel"
)

var errStartKept = errors.New("the start was refused and its page is open")

type refusedNew struct {
	Agent string
	Root  string
}

type keptReply struct {
	Kept bool   `json:"kept"`
	Page string `json:"page,omitempty"`
}

type phoneStartReply struct {
	Open phoneStartOpen `json:"open"`
}

type phoneStartOpen struct {
	NewSession bool `json:"newSession"`
}

func (a *app) firstScreen(ctx context.Context, workspace pluginsdk.Workspace, empty, phone bool) firstScreen {
	sc := &a.setupChecks
	f := firstScreen{Home: workspace.Home, Phone: phone, Setup: sc.setupState(), Pick: a.pick()}
	f.Other = f.Pick
	if f.Pick == agentClaude {
		f.Other = otherAgent()
	}
	f.Claude, f.PickNow, f.OtherNow = a.factsNow(agentClaude), a.factsNow(f.Pick), a.factsNow(f.Other)
	f.Facts = runtime.FirstFacts{Setup: sc.setupFacts(), SigningIn: f.Claude.SignIn != runtime.SignInNone, Fresh: empty && (a.firstSteps.emptyFirst() || a.choiceOpen())}
	if f.Facts.Setup.SignedOut {
		f.Facts.Gated = a.gatedHere(ctx, workspace, f.Other)
	}
	return f
}

func otherAgent() string {
	ids := agent.IDs()
	if i := slices.IndexFunc(ids, func(id string) bool { return id != agentClaude }); i >= 0 {
		return ids[i]
	}
	return agentClaude
}

func (a *app) factsNow(agentID string) runtime.AgentFacts {
	_, ran := a.catalog.get(agentID)
	return a.agentFacts(agentID, a.agentInstalled(agentID), ran)
}

func (a *app) gatedHere(ctx context.Context, workspace pluginsdk.Workspace, agentID string) bool {
	root, _, err := workRoot(workspace)
	if err != nil {
		return false
	}
	agents := a.sidebarAgents(ctx, root)
	return slices.ContainsFunc(agents, func(e catalogEntry) bool { return e.Agent == agentID && e.Blocked != "" })
}

func (a *app) firstAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	what, agentID, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, firstNode), "/")
	switch what {
	case firstSignIn:
		return a.setupChecks.signInClaude()
	case firstCancel:
		a.setupChecks.work.CancelSignIn(agentClaude)
		return nil
	case firstStart:
		if err := a.pickFirst(ctx, agentID); err != nil {
			return err
		}
		sid, err := openedSession(ev)
		if err != nil {
			return err
		}
		return a.startIn(ctx, ev.WorkspaceID, newArgs{Session: sid, Agent: agentID})
	}
	return fmt.Errorf("%w: %q", errUnknownAction, ev.NodeID)
}

func (a *app) phoneStartEvent(ctx context.Context, ev pluginsdk.UIEvent) (any, error) {
	what, agentID, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, firstNode), "/")
	defer a.kick(ev.WorkspaceID)
	switch {
	case ev.Action == actNew:
		return phoneStartReply{Open: phoneStartOpen{NewSession: true}}, nil
	case ev.Action == actFirst && what == firstStart:
		if err := a.pickFirst(ctx, agentID); err != nil {
			return nil, err
		}
		return phoneStartReply{Open: phoneStartOpen{NewSession: true}}, nil
	case ev.Action == actFirst:
		return nil, a.firstAct(ctx, ev)
	}
	return nil, fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
}

func (a *app) pickFirst(ctx context.Context, agentID string) error {
	if err := a.setPick(ctx, agentID); err != nil {
		return err
	}
	a.setupChecks.work.CancelSignIn(agentClaude)
	return nil
}

func openedSession(ev pluginsdk.UIEvent) (string, error) {
	var opened struct {
		Session string `json:"session"`
	}
	if len(ev.Value) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(ev.Value, &opened); err != nil {
		return "", fmt.Errorf("new session value: %w", err)
	}
	return opened.Session, nil
}

func (a *app) refuseStart(ctx context.Context, workspaceID string, args newArgs, err error) error {
	gated, ok := errors.AsType[toolGatedError](err)
	if !ok || !args.byUser || args.Agent != "" || args.via != "" || args.Background || args.Prompt != "" {
		return err
	}
	if err := a.selectPage(ctx, workspaceID, startPage); err != nil {
		return err
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	p.refused = refusedNew{Agent: gated.agent, Root: gated.root}
	a.uiMu.Unlock()
	a.kick(workspaceID)
	return a.host.Focus(ctx, workspaceID, sectionID, pageViewSlot(startPage))
}

func (a *app) refusedNew(workspaceID string) refusedNew {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return p.refused
}

func (a *app) startPageView(ctx context.Context, workspaceID string) sdui.Node {
	r := a.refusedNew(workspaceID)
	if r.Agent == "" {
		workspace, err := a.host.GetWorkspace(ctx, workspaceID)
		if err != nil {
			return sdui.Empty(err.Error())
		}
		return a.firstScreen(ctx, workspace, len(a.list(workspaceID)) == 0, false).node()
	}
	return r.node(a.factsNow(agentClaude))
}

func (r refusedNew) node(claude runtime.AgentFacts) sdui.Node {
	label := agentLabel(r.Agent)
	first, note, tone := firstScreen{Claude: claude}, fmt.Sprintf(refusedNote, label), ""
	cancel := refusedButton(refusedCancel, "Cancel", sdui.VariantGhost)
	switch {
	case claude.SignIn != runtime.SignInNone:
		return first.waiting()
	case claude.SignedOut:
		note, tone = first.signInNote(note)
		signIn := sdui.WithShortcut(firstButton(firstSignIn, signInAction, sdui.VariantPrimary), "cmd+return")
		return emptyScreen(refusedIcon, gatedTitle, fmt.Sprintf(gatedText, label), note, tone, signIn, cancel)
	}
	start := sdui.WithOpens(sdui.WithShortcut(refusedButton(refusedStart, "Start with "+agentLabel(agentClaude)+" instead", sdui.VariantPrimary), "cmd+return"), sdui.OpensSession)
	return emptyScreen(refusedIcon, fmt.Sprintf(refusedTitle, label), fmt.Sprintf(refusedText, label), note, tone, start, cancel)
}

func refusedButton(what, label, variant string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(refusedNode+what, label, ""), actRefused), variant)
}

func (a *app) refusedAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	r := a.refusedNew(ev.WorkspaceID)
	if strings.TrimPrefix(ev.NodeID, refusedNode) == refusedStart {
		sid, err := openedSession(ev)
		if err != nil {
			return err
		}
		if err := a.startIn(ctx, ev.WorkspaceID, newArgs{Agent: agentClaude, Session: sid, root: r.Root}); err != nil {
			return err
		}
	} else {
		p := a.workspaceState(ev.WorkspaceID)
		a.uiMu.Lock()
		back := p.back
		if a.session(back) != nil {
			p.focusAfter, p.focusFor = focusSession, back
		}
		a.uiMu.Unlock()
		if err := a.selectSession(ctx, ev.WorkspaceID, cmp.Or(back, startPage)); err != nil {
			return err
		}
	}
	p := a.workspaceState(ev.WorkspaceID)
	a.uiMu.Lock()
	p.refused = refusedNew{}
	a.uiMu.Unlock()
	return nil
}

func (a listRoutes) firstPress(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !ev.IsOwnerHere() {
		return sdui.Result{}, errUserAction
	}
	if ev.NodeID == setupFixNode {
		return sdui.Result{}, a.runSetupFix(ctx, ev.WorkspaceID)
	}
	if agentID, ok := strings.CutPrefix(ev.NodeID, firstNode+firstStart+"/"); ok {
		if err := a.pickFirst(ctx, agentID); err != nil {
			return sdui.Result{}, err
		}
		refreshNew(ctx, a.host, ev.WorkspaceID)
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeNew}}}, nil
	}
	return sdui.Result{}, a.firstAct(ctx, ev)
}

func firstActions(n *sdui.Node) {
	switch n.Props["action"] {
	case actNew:
		n.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoPresent, Route: routeNew}}
	case actFirst, actSetupFix:
		n.On = map[string]sdui.Action{sdui.OnTap: sdui.Event(actFirst)}
	}
	for i := range n.Children {
		firstActions(&n.Children[i])
	}
}

func refreshNew(ctx context.Context, h *pluginsdk.Host, ws string) {
	for _, route := range []string{routeNew, routeOffline} {
		logError("refresh New Session", h.Invalidate(ctx, ws, route, nil))
	}
}
