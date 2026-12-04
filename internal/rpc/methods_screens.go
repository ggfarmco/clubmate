package rpc

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/sdui"
	pubsdui "clubmate/pkg/sdui"
)

const (
	notifyUIFrame = "ui.frame"

	maxConnScreens   = 32
	maxPluginScreens = 1024
	maxMinIntervalMS = 60_000
	maxOpenWindows   = 64

	lifecycleTimeout = 5 * time.Second
)

var (
	screenIdioms = []string{"phone", "pad", "desktop"}
	screenWidths = []string{"compact", "regular"}
	screenInputs = []string{"touch", "pointer"}
)

type screenTarget struct {
	WorkspaceID string         `json:"workspaceId"`
	Route       string         `json:"route"`
	Params      pubsdui.Params `json:"params,omitempty"`
}

type screenOpenParams struct {
	screenTarget
	Env         pubsdui.Env            `json:"env"`
	Caps        *sdui.Caps             `json:"caps,omitempty"`
	Have        string                 `json:"have,omitempty"`
	Windows     map[string]sdui.Window `json:"windows,omitempty"`
	MinInterval int                    `json:"minInterval,omitempty"`
	Presence    *bool                  `json:"presence,omitempty"`
}

type ScreenLifecycle struct {
	WorkspaceID string         `json:"workspaceId"`
	Route       string         `json:"route"`
	Params      pubsdui.Params `json:"params,omitempty"`
	Gen         int64          `json:"gen"`
}

type screenRenderParams struct {
	screenTarget
	Screen json.RawMessage `json:"screen"`
}

type frameAckParams struct {
	Subscription string `json:"subscription"`
	Rev          int64  `json:"rev"`
}

func (s *Server) screenMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.screens":       method(s.uiScreens),
		"ui.open":          method(s.uiOpen),
		"ui.frame.ack":     method(s.uiFrameAck),
		"ui.close":         method(s.uiClose),
		"ui.screen.render": method(s.uiScreenRender),
	}
}

func (s *Server) uiScreens(context.Context, empty) ([]sdui.ScreenRoute, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	return nonNil(slices.DeleteFunc(u.routes.List(), func(r sdui.ScreenRoute) bool { return !s.pluginEnabled(r.Plugin) })), nil
}

func (s *Server) uiOpen(ctx context.Context, p screenOpenParams) (subscriptionParams, error) {
	u, err := s.uiState()
	if err != nil {
		return subscriptionParams{}, err
	}
	owner, slot, err := s.requireOpenable(ctx, u, p.screenTarget)
	if err != nil {
		return subscriptionParams{}, err
	}
	if !slices.Contains(screenIdioms, p.Env.Idiom) || !slices.Contains(screenWidths, p.Env.Width) || !slices.Contains(screenInputs, p.Env.Input) {
		return subscriptionParams{}, invalidParams(fmt.Sprintf("env needs idiom %v, width %v and input %v", screenIdioms, screenWidths, screenInputs))
	}
	if p.MinInterval < 0 || p.MinInterval > maxMinIntervalMS {
		return subscriptionParams{}, invalidParams(fmt.Sprintf("minInterval is 0 to %d ms", maxMinIntervalMS))
	}
	if len(p.Windows) > maxOpenWindows {
		return subscriptionParams{}, invalidParams(fmt.Sprintf("windows names at most %d nodes", maxOpenWindows))
	}
	limit := screenLimit(ctx)
	if subscriptionsFrom(ctx).full(kindScreen, limit) {
		return subscriptionParams{}, tooManyScreens(limit)
	}
	leave := func() {}
	if countsAsPresence(p.WorkspaceID, p.Presence) {
		leave = s.presence.join(s.bus, s.logger, p.WorkspaceID)
	}
	sub := u.open(p, owner, slot)
	if !u.router.Available(owner) {
		u.screens.Refuse(p.key())
	}
	sid, err := subscriptionsFrom(ctx).addValue(kindScreen, sub, limit, sync.OnceFunc(func() {
		sub.Close()
		leave()
	}), s.forwardScreen(ctx, connFrom(ctx), sub))
	if errors.Is(err, errTooManySubscriptions) {
		return subscriptionParams{}, tooManyScreens(limit)
	}
	return subscriptionParams{Subscription: sid}, err
}

func (s *Server) uiFrameAck(ctx context.Context, p frameAckParams) (empty, error) {
	value, _ := subscriptionsFrom(ctx).value(kindScreen, p.Subscription)
	sub, ok := value.(*sdui.ScreenSub)
	if !ok {
		return empty{}, errUnknownSubscription
	}
	sub.Ack(p.Rev)
	return empty{}, nil
}

func (s *Server) uiClose(ctx context.Context, p subscriptionParams) (empty, error) {
	return empty{}, subscriptionsFrom(ctx).cancel(kindScreen, p.Subscription)
}

func (s *Server) uiScreenRender(ctx context.Context, p screenRenderParams) (sdui.Rev, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return sdui.Rev{}, invalidParams("ui.screen.render requires a plugin caller")
	}
	u, err := s.uiState()
	if err != nil {
		return sdui.Rev{}, err
	}
	def, err := s.requireScreen(ctx, u, p.screenTarget)
	if err != nil {
		return sdui.Rev{}, err
	}
	if def.Plugin != caller.PluginID {
		return sdui.Rev{}, invalidParams(fmt.Sprintf("screen %q is not owned by plugin %q", p.Route, caller.PluginID))
	}
	compiled, err := u.compileScreen(p.Screen)
	if err != nil {
		u.screens.Refuse(p.key())
		return sdui.Rev{}, err
	}
	rev, err := u.screens.Render(ctx, p.key(), caller.PluginID, compiled)
	if errors.Is(err, sdui.ErrInvalidTree) {
		u.screens.Refuse(p.key())
	}
	return rev, err
}

func (s *Server) requireScreen(ctx context.Context, u *uiState, t screenTarget) (sdui.ScreenRoute, error) {
	def, ok := u.routes.Def(t.Route)
	if !ok {
		return def, invalidParams(fmt.Sprintf("unknown screen: %q", t.Route))
	}
	if err := def.CheckParams(t.Params); err != nil {
		return def, invalidParams(err.Error())
	}
	if def.Scope != sdui.ScopeApp {
		return def, s.requireWorkspace(ctx, t.WorkspaceID)
	}
	if t.WorkspaceID != "" {
		return def, invalidParams(fmt.Sprintf("screen %q is app-scope and takes an empty workspaceId", t.Route))
	}
	return def, nil
}

func (s *Server) requireOpenable(ctx context.Context, u *uiState, t screenTarget) (owner string, slot bool, err error) {
	if _, declared := u.routes.Def(t.Route); declared || !u.sections.Known(t.Route) {
		def, err := s.requireScreen(ctx, u, t)
		return def.Plugin, false, err
	}
	owner, ok := u.sections.SlotOwner(t.Route)
	if !ok {
		return "", true, invalidParams(fmt.Sprintf("unknown screen: %q", t.Route))
	}
	if len(t.Params) > 0 {
		return "", true, invalidParams(fmt.Sprintf("slot %q takes no params", t.Route))
	}
	return owner, true, s.requireSlotScope(ctx, u, t.Route, t.WorkspaceID)
}

func (u *uiState) open(p screenOpenParams, owner string, slot bool) *sdui.ScreenSub {
	opts := sdui.OpenOpts{
		Owner:       owner,
		Env:         p.Env,
		Caps:        p.Caps,
		Have:        p.Have,
		Windows:     p.Windows,
		MinInterval: time.Duration(p.MinInterval) * time.Millisecond,
	}
	if slot {
		return u.legacy.OpenSlot(p.WorkspaceID, p.Route, owner, opts)
	}
	sub, _ := u.screens.Open(p.key(), opts)
	return sub
}

func (s *Server) forwardScreen(ctx context.Context, conn *jsonrpc2.Conn, sub *sdui.ScreenSub) forwardFunc {
	return func(sid string, done <-chan struct{}) {
		for {
			select {
			case <-done:
				return
			case _, open := <-sub.Ready():
				if !open {
					return
				}
				frame, ok := sub.Take()
				if !ok {
					continue
				}
				params, err := uiScreenFrame(sid, frame)
				if err != nil {
					s.logger.Error("encode screen frame", "subscription", sid, "err", err)
					return
				}
				if err := conn.Notify(ctx, notifyUIFrame, params); err != nil {
					return
				}
			}
		}
	}
}

func (s *Server) screenLifecycle(router Router) func(sdui.ScreenEvent) {
	return func(ev sdui.ScreenEvent) {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
		defer cancel()
		note := ScreenLifecycle{WorkspaceID: ev.Key.Workspace, Route: ev.Key.Route, Params: ev.Key.ParamsMap(), Gen: ev.Gen}
		send := router.ScreenClosed
		if ev.Open {
			send = router.ScreenOpened
		}
		if err := send(ctx, ev.Owner, note); err != nil && !errors.Is(err, ErrPluginUnavailable) {
			s.logger.Warn("send screen lifecycle", "plugin", ev.Owner, "route", ev.Key.Route, "open", ev.Open, "err", err)
		}
	}
}

func (u *uiState) compileScreen(raw json.RawMessage) (json.RawMessage, error) {
	var screen pubsdui.Screen
	if err := jsonv2.Unmarshal(raw, &screen, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: %v", sdui.ErrInvalidTree, err)
	}
	return sdui.CompileScreen(screen, u.routes.Known, u.exprs)
}

func screenLimit(ctx context.Context) int {
	if CallerFrom(ctx).IsPlugin() {
		return maxPluginScreens
	}
	return maxConnScreens
}

func tooManyScreens(limit int) error {
	return invalidParams(fmt.Sprintf("a connection keeps at most %d open screens", limit))
}

func (t screenTarget) key() sdui.ScreenKey {
	return sdui.NewScreenKey(t.WorkspaceID, t.Route, t.Params)
}

func uiScreenFrame(sid string, frame sdui.Frame) (json.RawMessage, error) {
	b := make([]byte, 0, len(frame.Tree)+len(sid)+256)
	b = append(b, `{"subscription":`...)
	b, _ = jsontext.AppendQuote(b, sid)
	b = append(b, `,"frame":`...)
	b, err := frame.AppendJSON(b)
	if err != nil {
		return nil, err
	}
	return append(b, '}'), nil
}
