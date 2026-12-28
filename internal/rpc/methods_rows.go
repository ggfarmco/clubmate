package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"clubmate/internal/access"
	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

const (
	voicePlugin    = "voice"
	maxReadScreens = 16
	maxReadTime    = 10 * time.Second
	maxRowIDs      = 500
	maxStateBytes  = 64 << 10
)

var errNoScreenLine = invalidParams("a screen without a legacy slot opens on a client's own line")

type stoppedError struct {
	plugin string
}

func (e stoppedError) Error() string { return "the plugin " + e.plugin + " is not running" }

func (stoppedError) Is(target error) bool { return target == ErrPluginUnavailable }

func (s *Server) rowMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.rows": method(s.uiRows),
		"ui.read": method(s.uiRead),
	}
}

func (s *Server) liveRoute(ctx context.Context, u *uiState, by contract.Subject, at pubsdui.ScreenAt) (sdui.ScreenRoute, error) {
	def, err := s.requireScreen(ctx, u, screenTarget{WorkspaceID: at.Workspace, Route: at.Route, Params: at.Params})
	if err != nil {
		return def, err
	}
	if err := s.mayRun(ctx, by, "", "screen "+at.Route, def.Right, def.Needs); err != nil {
		return def, err
	}
	if !s.pluginEnabled(def.Plugin) {
		return def, stoppedError{plugin: def.Plugin}
	}
	return def, nil
}

func (u *uiState) sees(by contract.Subject, def sdui.ScreenRoute, env pubsdui.Env, caps *pubsdui.Caps) (pubsdui.View, error) {
	if err := checkEnv(env); err != nil {
		return pubsdui.View{}, err
	}
	rights := slices.Clone(by.Rights)
	slices.Sort(rights)
	var hides []string
	for _, name := range slices.Sorted(maps.Keys(def.Actions)) {
		if errors.Is(access.Check(by, contract.RightNone, def.Actions[name].Needs), access.ErrLocal) {
			hides = append(hides, name)
		}
	}
	view := pubsdui.View{Env: env, Caps: caps, Rights: rights, Hides: hides}
	for _, target := range u.routes.List() {
		if errors.Is(access.Check(by, contract.RightNone, target.Needs), access.ErrLocal) {
			view.HiddenRoutes = append(view.HiddenRoutes, target.ID)
		}
	}
	if by.Person == contract.PersonOwner && (by.Kind == contract.KindApp || by.Kind == contract.KindCLI) {
		view.Device = by.Device
	}
	return view, nil
}

func placeOf(def sdui.ScreenRoute, by contract.Subject, at pubsdui.ScreenAt) pubsdui.ScreenAt {
	at.Person = ""
	if def.PerPerson {
		at.Person = by.Person
	}
	return at
}

// reader is the person that ui.read answers: the one on the line, or the one that the plugin voice speaks for.
func (s *Server) reader(ctx context.Context, by *contract.Subject) (contract.Subject, error) {
	if l := lineFrom(ctx); l != nil {
		return l.who(), nil
	}
	if by == nil || CallerFrom(ctx).PluginID != voicePlugin {
		return contract.Subject{}, errNoScreenLine
	}
	who, _ := s.actor(ctx, asked{By: by})
	return who, nil
}

func (s *Server) openLive(ctx context.Context, p contract.ScreenOpen) (contract.ScreenOpened, error) {
	var none contract.ScreenOpened
	u, err := s.uiState()
	if err != nil {
		return none, err
	}
	if queueFrom(ctx) == nil {
		return none, errNoScreenLine
	}
	at := pubsdui.ScreenAt{Workspace: p.Workspace, Route: p.Route, Params: p.Params}
	by := lineFrom(ctx).who()
	def, err := s.liveRoute(ctx, u, by, at)
	if err != nil {
		return none, err
	}
	at = placeOf(def, by, at)
	sees, err := u.sees(by, def, p.Env, p.Caps)
	if err != nil {
		return none, err
	}
	conn, lineCtx := connFrom(ctx), context.WithoutCancel(ctx)
	live, err := u.live.Join(def, at, sees, func(frame json.RawMessage) { _ = conn.Notify(lineCtx, notifyUIFrame, frame) })
	if err != nil {
		return none, err
	}
	defer live.Opened()
	leave := func() {}
	if p.Presence && p.Workspace != "" {
		leave = s.presence.join(s.bus, s.logger, p.Workspace)
	}
	shown := liveScreen{sub: live, at: contract.Place{Workspace: p.Workspace, Route: p.Route, Params: p.Params}, hidden: !p.Presence}
	sid, err := subscriptionsFrom(ctx).addValue(kindScreen, shown, maxConnScreens, sync.OnceFunc(func() {
		live.Leave()
		leave()
	}), func(_ string, done <-chan struct{}) { <-done })
	if errors.Is(err, errTooManySubscriptions) {
		return none, tooManyScreens(maxConnScreens)
	}
	if err != nil {
		return none, err
	}
	live.Name(sid)
	var got pubsdui.ViewOpened
	err = askPlugin(ctx, u, def.Plugin, pubsdui.MethodViewOpen, pubsdui.ViewOpen{ScreenAt: at, View: live.View(), For: sees, Have: p.Have}, &got)
	if err == nil {
		err = live.CheckOpened(got)
	}
	if err != nil {
		_ = subscriptionsFrom(ctx).cancel(kindScreen, sid)
		return none, err
	}
	return contract.ScreenOpened{Sub: sid, Epoch: got.Epoch, Rev: got.Rev, Reset: got.Reset, Ops: got.Ops, Marks: got.Marks}, nil
}

func askPlugin(ctx context.Context, u *uiState, pluginID, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	out, err := u.router.ScreenCall(ctx, pluginID, method, raw)
	if err != nil {
		if errors.Is(err, ErrPluginUnavailable) && !u.router.Available(pluginID) {
			return stoppedError{plugin: pluginID}
		}
		return err
	}
	if err := json.Unmarshal(out, result); err != nil {
		return fmt.Errorf("read the reply of plugin %s to %s: %w", pluginID, method, err)
	}
	return nil
}

func (s *Server) screenFrame(ctx context.Context, f pubsdui.ViewFrame) (empty, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return empty{}, invalidParams("only a plugin sends frames of its screens")
	}
	u, err := s.uiState()
	if err != nil {
		return empty{}, err
	}
	if err := u.live.Frame(caller.PluginID, f); err != nil && !errors.Is(err, sdui.ErrNotOpen) {
		s.logger.Warn("refused a screen frame", "plugin", caller.PluginID, "err", err)
	}
	return empty{}, nil
}

func (s *Server) uiRows(ctx context.Context, p contract.RowsParams) (contract.RowsResult, error) {
	var none contract.RowsResult
	u, err := s.uiState()
	if err != nil {
		return none, err
	}
	sub, err := subscriptionsFrom(ctx).live(p.Sub)
	if err != nil {
		return none, err
	}
	asks := 0
	for _, given := range []bool{p.Before != "", p.After != "", len(p.IDs) > 0} {
		if given {
			asks++
		}
	}
	if p.List == "" || asks > 1 || len(p.IDs) > maxRowIDs {
		return none, invalidParams(fmt.Sprintf("ui.rows needs a list and at most one of before, after and ids (up to %d)", maxRowIDs))
	}
	var page contract.RowsResult
	ask := pubsdui.ViewRows{View: sub.View(), List: p.List, Have: p.Have, RowsAsk: pubsdui.RowsAsk{Before: p.Before, After: p.After, IDs: p.IDs, Count: p.Count}}
	if err := askPlugin(ctx, u, sub.Plugin(), pubsdui.MethodViewRows, ask, &page); err != nil {
		return none, err
	}
	return page, sub.CheckRows(page.Rows)
}

func (s *Server) uiRead(ctx context.Context, p contract.ReadParams) (contract.ReadResult, error) {
	out := contract.ReadResult{Screens: []contract.ReadAnswer{}}
	u, err := s.uiState()
	if err != nil {
		return out, err
	}
	by, err := s.reader(ctx, p.By)
	if err != nil {
		return out, err
	}
	size, started := 0, time.Now()
	for i, sc := range p.Screens {
		if i == maxReadScreens || i > 0 && time.Since(started) > maxReadTime {
			break
		}
		a, err := s.readLive(ctx, u, pubsdui.ScreenAt{Workspace: p.Workspace, Route: sc.Route, Params: sc.Params}, by, p, sc.Have)
		if err != nil && i == 0 {
			return out, err
		}
		if err != nil {
			break
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return out, err
		}
		if size += len(raw); i > 0 && size > pubsdui.MaxFrame {
			break
		}
		out.Screens = append(out.Screens, a)
	}
	out.Next = len(out.Screens)
	return out, nil
}

func (s *Server) readLive(ctx context.Context, u *uiState, at pubsdui.ScreenAt, by contract.Subject, p contract.ReadParams, have *contract.ScreenHave) (contract.ReadAnswer, error) {
	var a contract.ReadAnswer
	def, err := s.liveRoute(ctx, u, by, at)
	if err != nil {
		return a, err
	}
	sees, err := u.sees(by, def, p.Env, p.Caps)
	if err != nil {
		return a, err
	}
	err = askPlugin(ctx, u, def.Plugin, pubsdui.MethodViewRead, pubsdui.ViewRead{ScreenAt: placeOf(def, by, at), For: sees, Have: have}, &a.ViewAnswer)
	if refused, ok := errors.AsType[*PluginError](err); ok && refused.Reason == contract.ReasonGone {
		return contract.ReadAnswer{Gone: true}, nil
	}
	if err != nil {
		return a, err
	}
	return a, u.live.CheckAnswer(def, sees.Rights, a.ViewAnswer)
}

func (s *Server) liveAction(ctx context.Context, u *uiState, def sdui.ScreenRoute, p actParams, needs []string, again bool) error {
	agent := p.Agent || p.By.Kind == contract.KindAgent
	ask := pubsdui.ViewAction{
		ScreenAt: placeOf(def, *p.By, pubsdui.ScreenAt{Workspace: p.WorkspaceID, Route: p.Route, Params: p.Params}),
		Node:     p.NodeID, Action: p.Action, Item: p.Item, Whole: agent,
	}
	var found pubsdui.ViewActionFound
	err := askPlugin(ctx, u, def.Plugin, pubsdui.MethodViewAction, ask, &found)
	if again && (err != nil || !found.Found) {
		return nil
	}
	if err != nil {
		return err
	}
	if agent {
		if !found.Open {
			return deniedError(fmt.Sprintf("screen %q is not open: an agent acts only on an open screen", p.Route))
		}
		if treeGated(found.Tree, p.Action) {
			return needsConfirmation(p.Action)
		}
	}
	if !found.Found {
		return &PluginError{PluginID: def.Plugin, Method: "ui.act", Reason: contract.ReasonGone, Message: "This is no longer on the screen."}
	}
	for _, right := range found.Rights {
		if err := s.mayRun(ctx, *p.By, p.Through, fmt.Sprintf("action %q of %s", p.Action, p.Route), right, needs); err != nil {
			return err
		}
	}
	return nil
}
