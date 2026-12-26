package rpc

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/schema"
	"clubmate/internal/sdui"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
	pubsdui "clubmate/pkg/sdui"
)

const (
	notifyUIUpdated = "ui.updated"
	notifyUIFocus   = "ui.focus"

	parsedExprs = 4096
)

var (
	errNoUI           = errors.New("ui not configured")
	errUnknownSection = errors.New("unknown section")
	errUnknownCommand = errors.New("unknown command")
)

type Router interface {
	UIEvent(ctx context.Context, pluginID string, ev json.RawMessage) (json.RawMessage, error)
	Command(ctx context.Context, c Command, run json.RawMessage) (json.RawMessage, error)
	Commands() []Command
	Resolve(id string) (Command, bool)
	Available(pluginID string) bool
	Capabilities() map[string]string
	Pprof(ctx context.Context, pluginID string, params json.RawMessage, timeout time.Duration) (json.RawMessage, error)
	ScreenOpened(ctx context.Context, pluginID string, ev pubsdui.ScreenLifecycle) error
	ScreenClosed(ctx context.Context, pluginID string, ev pubsdui.ScreenLifecycle) error
	ScreenCall(ctx context.Context, pluginID, method string, params json.RawMessage) (json.RawMessage, error)
	ScreenLeft(ctx context.Context, pluginID, view string) error
}

type CommandDef struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Details     string         `json:"details,omitempty"`
	Hidden      bool           `json:"hidden"`
	Confirm     string         `json:"confirm"`
	Args        *schema.Object `json:"args,omitempty"`
	Result      *schema.Object `json:"result,omitempty"`
	Agent       bool           `json:"agent"`
	Remote      bool           `json:"remote"`
	Scope       string         `json:"scope,omitempty"`
	Destructive bool           `json:"destructive"`
	ReadOnly    bool           `json:"readOnly"`
	Hook        bool           `json:"hook,omitempty"`
	Provides    []string       `json:"provides,omitempty"`
	Handles     []string       `json:"handles,omitempty"`
	Aliases     []string       `json:"aliases,omitempty"`
	Timeout     int            `json:"timeout,omitempty"`
	Right       string         `json:"right,omitempty"`
	Needs       []string       `json:"needs,omitempty"`
	Repeat      string         `json:"repeat,omitempty"`
}

type Command struct {
	CommandDef
	Plugin     string `json:"plugin"`
	PluginName string `json:"pluginName,omitempty"`
	Running    bool   `json:"running"`
}

type uiState struct {
	store    *sdui.Store
	sections *sdui.Sections
	routes   *sdui.Routes
	screens  *sdui.ScreenStore
	live     *sdui.LiveStore
	legacy   *sdui.Adapter
	exprs    *pubsdui.ParseCache
	router   Router
}

type uiSubscribeParams struct {
	WorkspaceID string `json:"workspaceId"`
	Viewer      string `json:"viewer,omitempty"`
	Delta       bool   `json:"delta,omitempty"`
	Append      bool   `json:"append,omitempty"`
	Presence    *bool  `json:"presence,omitempty"`
	Keep        bool   `json:"keep,omitempty"`
}

type uiFocusParams struct {
	Subscription string `json:"subscription"`
	Section      string `json:"section"`
	Slot         string `json:"slot"`
	Field        bool   `json:"field,omitempty"`
	Node         string `json:"node,omitempty"`
	Root         string `json:"root,omitempty"`
	Direct       bool   `json:"direct,omitempty"`
}

type deliveredResult struct {
	Delivered int  `json:"delivered"`
	Offered   bool `json:"offered,omitempty"`
}

type revResult struct {
	Rev int64 `json:"rev"`
}

type uiEventParams struct {
	WorkspaceID string          `json:"workspaceId"`
	Slot        string          `json:"slot"`
	NodeID      string          `json:"nodeId"`
	Action      string          `json:"action"`
	Value       json.RawMessage `json:"value"`
	Agent       bool            `json:"agent,omitempty"`
	Caller      string          `json:"caller,omitempty"`
	Modifiers   []string        `json:"modifiers,omitempty"`
	Front       string          `json:"front,omitempty"`
	Route       string          `json:"route,omitempty"`
	Params      pubsdui.Params  `json:"params,omitempty"`
	Via         string          `json:"via,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	Pairing     int64           `json:"pairing,omitempty"`
	passedOn
}

type capabilitiesResult struct {
	Capabilities map[string]string `json:"capabilities"`
}

type commandRunParams struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	Args        json.RawMessage `json:"args"`
	Agent       bool            `json:"agent,omitempty"`
	Caller      string          `json:"caller,omitempty"`
	Terminal    string          `json:"terminal,omitempty"`
	Via         string          `json:"via,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	RequestID   string          `json:"requestId,omitempty"`
	passedOn
}

func (s *Server) SetUI(store *sdui.Store, sections *sdui.Sections, routes *sdui.Routes, screens *sdui.ScreenStore, router Router) {
	screens.OnLifecycle(s.screenLifecycle(router))
	legacy := sdui.NewAdapter(store, screens, sections, routes, s.kv, s.logger)
	store.OnWatch(legacy.Sync)
	s.ui.Store(&uiState{store: store, sections: sections, routes: routes, screens: screens, live: sdui.NewLiveStore(routes, s.viewLeft(router)), legacy: legacy, exprs: pubsdui.NewParseCache(parsedExprs), router: router})
	s.dropMoved(legacy, routes)
	s.keepLegacy(legacy)
}

func (s *Server) viewLeft(router Router) func(plugin, view string) {
	return func(plugin, view string) {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
		defer cancel()
		if err := router.ScreenLeft(ctx, plugin, view); err != nil && !errors.Is(err, ErrPluginUnavailable) {
			s.logger.Warn("close a screen", "plugin", plugin, "err", err)
		}
	}
}

func (s *Server) uiMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.sections":          method(s.uiSections),
		"ui.get":               method(s.uiGet),
		"ui.subscribe":         method(s.uiSubscribe),
		"ui.unsubscribe":       method(s.uiUnsubscribe),
		"ui.presence":          method(s.uiPresence),
		"ui.focus":             method(s.uiFocus),
		"ui.render":            method(s.uiRender),
		"ui.drop":              method(s.uiDrop),
		"ui.approve":           method(s.uiApprove),
		"ui.event":             method(s.uiEvent),
		"command.list":         method(s.commandList),
		"command.run":          method(s.commandRun),
		"command.capabilities": method(s.commandCapabilities),
		"command.broadcast":    method(s.commandBroadcast),
	}
}

func (s *Server) uiSections(context.Context, empty) ([]sdui.Section, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	return lists.NonNil(slices.DeleteFunc(u.sections.List(), func(sec sdui.Section) bool { return !s.pluginEnabled(sec.Plugin) })), nil
}

func (s *Server) uiGet(ctx context.Context, p contract.UIGetParams) ([]sdui.SlotView, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	if err := optionalID(workspacePrefix, p.WorkspaceID); err != nil {
		return nil, err
	}
	viewer := viewerOf(ctx, p.Viewer, "", false)
	u.legacy.Await(ctx, p.WorkspaceID, viewer, p.Slots)
	return lists.NonNil(u.store.Get(p.WorkspaceID, viewer)), nil
}

func (s *Server) uiSubscribe(ctx context.Context, p uiSubscribeParams) (contract.Subscription, error) {
	u, err := s.uiState()
	if err != nil {
		return contract.Subscription{}, err
	}
	if p.WorkspaceID != "" {
		if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
			return contract.Subscription{}, err
		}
	}
	if err := checkViewer(p.Viewer); err != nil {
		return contract.Subscription{}, err
	}
	sub, err := u.store.Subscribe(p.WorkspaceID, viewerOf(ctx, p.Viewer, "", false))
	if err != nil {
		return contract.Subscription{}, err
	}
	leave := func() {}
	target := &focusTarget{conn: connFrom(ctx)}
	present := countsAsPresence(p.WorkspaceID, p.Presence)
	if present {
		leaveCount := s.presence.join(s.bus, s.logger, p.WorkspaceID)
		leave = func() {
			s.presence.dropTarget(p.WorkspaceID, target)
			leaveCount()
		}
	}
	sid, err := subscriptionsFrom(ctx).add(kindUI, sync.OnceFunc(func() {
		sub.Close()
		leave()
	}), forwardUI(ctx, connFrom(ctx), sub, p.Delta, sdui.DeltaOptions{Appends: p.Append, Keeps: p.Keep}))
	if err == nil && present {
		s.presence.addTarget(p.WorkspaceID, target, sid)
	}
	return contract.Subscription{Subscription: sid}, err
}

func (s *Server) uiPresence(context.Context, empty) ([]string, error) {
	return lists.NonNil(s.presence.workspaces()), nil
}

func (s *Server) uiFocus(ctx context.Context, p contract.FocusParams) (deliveredResult, error) {
	u, err := s.uiState()
	if err != nil {
		return deliveredResult{}, err
	}
	if _, err := s.svc.GetWorkspace(ctx, p.WorkspaceID); err != nil {
		if errors.Is(err, workspace.ErrNotFound) {
			return deliveredResult{}, invalidParams(fmt.Sprintf("unknown workspace: %q", p.WorkspaceID))
		}
		return deliveredResult{}, err
	}
	owner, ok := u.sections.Owner(p.Section)
	if !ok {
		return deliveredResult{}, invalidParams(fmt.Sprintf("unknown section: %q", p.Section))
	}
	if !s.pluginEnabled(owner) {
		return deliveredResult{}, fmt.Errorf("%w: %s", ErrPluginDisabled, owner)
	}
	if scope, _ := u.sections.SlotScope(p.Section + ".main"); scope == sdui.ScopeApp {
		return deliveredResult{}, invalidParams(fmt.Sprintf("section %q is app-scope", p.Section))
	}
	if !slices.Contains(focusSlots(u.sections, p.Section), p.Slot) && !u.sections.OwnsView(p.Section, p.Slot) {
		return deliveredResult{}, invalidParams(fmt.Sprintf("invalid slot: %q", p.Slot))
	}
	if p.Field && p.Slot != p.Section+".sidebar" {
		return deliveredResult{}, invalidParams(fmt.Sprintf("field needs slot %q", p.Section+".sidebar"))
	}
	if p.Node != "" && (p.Slot == "" || p.Field) {
		return deliveredResult{}, invalidParams("node needs a slot and no field")
	}
	if !slices.Contains([]string{"", contract.OpenedForEdit, contract.OpenedForReview}, p.OpenedFor) {
		return deliveredResult{}, invalidParams(fmt.Sprintf("openedFor must be %s or %s", contract.OpenedForEdit, contract.OpenedForReview))
	}
	if isAgentCall(ctx) || originFrom(ctx).caller != "" {
		return s.offerPlace(ctx, u, p)
	}
	if viewerFrom(ctx) != "" || viewerOf(ctx, p.Viewer, "", false) != "" {
		return deliveredResult{}, nil
	}
	token, err := s.expectSection(ctx, p.WorkspaceID, p.Section, p.OpenedFor)
	if err != nil {
		return deliveredResult{}, err
	}
	direct := !CallerFrom(ctx).IsPlugin()
	var wg sync.WaitGroup
	var delivered atomic.Int32
	for _, t := range s.presence.focusTargets(p.WorkspaceID) {
		wg.Go(func() {
			params := uiFocusParams{Subscription: t.sid, Section: p.Section, Slot: p.Slot, Field: p.Field, Node: p.Node, Root: p.Root, Direct: direct}
			if t.conn.Notify(ctx, notifyUIFocus, params) == nil {
				delivered.Add(1)
			}
		})
	}
	wg.Wait()
	if delivered.Load() == 0 && token != 0 {
		s.forgetSection(p.WorkspaceID, token)
	}
	return deliveredResult{Delivered: int(delivered.Load())}, nil
}

func (s *Server) uiUnsubscribe(ctx context.Context, p contract.Subscription) (empty, error) {
	return empty{}, subscriptionsFrom(ctx).cancel(kindUI, p.Subscription)
}

func (s *Server) uiRender(ctx context.Context, p contract.RenderParams) (revResult, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return revResult{}, invalidParams("ui.render requires a plugin caller")
	}
	u, err := s.uiState()
	if err != nil {
		return revResult{}, err
	}
	if !u.sections.Known(p.Slot) {
		return revResult{}, invalidParams(fmt.Sprintf("invalid slot: %q", p.Slot))
	}
	if owner, _ := u.sections.SlotOwner(p.Slot); owner != caller.PluginID {
		return revResult{}, invalidParams(fmt.Sprintf("slot %q is not owned by plugin %q", p.Slot, caller.PluginID))
	}
	if err := s.requireSlotScope(ctx, u, p.Slot, p.WorkspaceID); err != nil {
		return revResult{}, err
	}
	if p.Delta == nil {
		rev, err := u.store.RenderJSON(ctx, p.WorkspaceID, p.Slot, p.Viewer, caller.PluginID, p.Tree)
		return revResult{Rev: rev}, err
	}
	if p.Tree != nil || p.Base <= 0 {
		return revResult{}, invalidParams("ui.render takes either tree or base with delta")
	}
	rev, err := u.store.RenderDelta(ctx, p.WorkspaceID, p.Slot, p.Viewer, caller.PluginID, p.Base, p.Delta)
	return revResult{Rev: rev}, err
}

func (s *Server) uiDrop(ctx context.Context, p contract.SlotParams) (empty, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return empty{}, invalidParams("ui.drop requires a plugin caller")
	}
	u, err := s.uiState()
	if err != nil {
		return empty{}, err
	}
	if !u.sections.Known(p.Slot) {
		return empty{}, invalidParams(fmt.Sprintf("invalid slot: %q", p.Slot))
	}
	if owner, _ := u.sections.SlotOwner(p.Slot); owner != caller.PluginID {
		return empty{}, invalidParams(fmt.Sprintf("slot %q is not owned by plugin %q", p.Slot, caller.PluginID))
	}
	if err := s.requireSlotScope(ctx, u, p.Slot, p.WorkspaceID); err != nil {
		return empty{}, err
	}
	u.store.Drop(p.WorkspaceID, p.Slot, p.Viewer)
	return empty{}, nil
}

func (s *Server) uiEvent(ctx context.Context, p uiEventParams) (json.RawMessage, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	if p.Action == "" {
		return nil, invalidParams("action is required")
	}
	p.Route, p.Params = "", nil
	p.Via = viaOf(ctx)
	p.passedOn = s.passOn(ctx, asked{By: p.By, Viewer: p.Viewer, Caller: p.Caller, Agent: p.Agent})
	p.Viewer = viewerOf(ctx, p.Viewer, p.Caller, p.Agent)
	if !u.sections.Known(p.Slot) {
		return nil, invalidParams(fmt.Sprintf("invalid slot: %q", p.Slot))
	}
	owner, ok := u.sections.SlotOwner(p.Slot)
	if !ok {
		section, _ := u.sections.SlotSection(p.Slot)
		return nil, fmt.Errorf("%w: %s", errUnknownSection, section)
	}
	if err := s.requireSlotScope(ctx, u, p.Slot, p.WorkspaceID); err != nil {
		return nil, err
	}
	if p.Agent && confirmGated(u.store.Get(p.WorkspaceID, ""), p.Slot, p.Action) {
		return nil, needsConfirmation(p.Action)
	}
	if u.legacy.Backs(p.Slot) {
		return s.legacyEvent(ctx, u, owner, p)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return u.router.UIEvent(ctx, owner, raw)
}

func (s *Server) commandList(context.Context, empty) ([]Command, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	return append(primitiveCommands(), u.router.Commands()...), nil
}

func (s *Server) commandRun(ctx context.Context, p commandRunParams) (json.RawMessage, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	prim, isPrimitive := primitives[p.ID]
	c := prim.cmd
	if !isPrimitive {
		var ok bool
		if c, ok = u.router.Resolve(p.ID); !ok {
			return nil, fmt.Errorf("%w: %q", errUnknownCommand, p.ID)
		}
	}
	if fromFar(ctx) {
		p.Agent, p.Caller, p.Terminal = false, "", ""
	}
	p.passedOn = s.passOn(ctx, asked{By: p.By, Viewer: p.Viewer, Caller: p.Caller, Agent: p.Agent})
	if err := s.mayRun(ctx, *p.By, p.Through, p.ID, c.Right, c.Needs); err != nil {
		return nil, err
	}
	if fromSessionConn(ctx) {
		switch {
		case !strings.HasPrefix(p.Caller, agentSessionPrefix):
			return nil, fmt.Errorf("%w: a call from an agent session must name its session in caller ($CLUBMATE_AGENT_SESSION)", ErrDenied)
		case !s.svc.RootsHost(sessionConnRoots(ctx), p.Caller):
			return nil, fmt.Errorf("%w: this call does not come from under the agent process of session %s; a call from an agent session may name only the session that runs that process", ErrDenied, p.Caller)
		case c.Agent:
			p.Agent = true
		case !c.Hook:
			return nil, fmt.Errorf("%w: only the user may run %q; this call comes from an agent session", ErrDenied, p.ID)
		}
	}
	if p.Agent && !c.Agent {
		return nil, fmt.Errorf("%w: %q", errUnknownCommand, p.ID)
	}
	if p.Agent && prim.agentScoped {
		prim.needsWorkspace, prim.params = true, withWorkspace
	}
	needsWorkspace := prim.needsWorkspace
	if !isPrimitive {
		needsWorkspace = c.Scope != sdui.ScopeApp
	}
	scope := ""
	if needsWorkspace {
		if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
			return nil, err
		}
		scope = p.WorkspaceID
	}
	if err := schema.Validate(c.Args, p.Args); err != nil {
		return nil, invalidParams(err.Error())
	}
	if p.Agent {
		if err := s.requireCallerIn(ctx, p.Caller, p.WorkspaceID, c.ReadOnly); err != nil {
			return nil, err
		}
		if p.Args, err = exactArgs(c, p.Args); err != nil {
			return nil, err
		}
	}
	if isPrimitive && prim.scope != nil {
		if scope, err = prim.scope(ctx, s.svc, p.WorkspaceID, p.Args); err != nil {
			return nil, err
		}
		if p.Agent && scope != p.WorkspaceID {
			if err := s.requireScopeIn(ctx, c, p.Caller, p.WorkspaceID); err != nil {
				return nil, err
			}
		}
	}
	if p.Agent && c.Destructive {
		if p.Args, err = s.approve(ctx, c, scope, sessionArg(isPrimitive), p.Caller, p.Args); err != nil {
			return nil, err
		}
	}
	p.Viewer = viewerOf(ctx, p.Viewer, p.Caller, p.Agent)
	if isPrimitive {
		ctx = withViewer(ctx, p.Viewer)
		if p.Agent {
			ctx = withAgentCall(ctx)
		}
		ctx = withOrigin(ctx, p.Caller, p.Terminal)
		return s.once(ctx, commandRequest(p, p.ID, c.Repeat), func(ctx context.Context) (json.RawMessage, error) {
			return s.runPrimitive(ctx, prim, p.WorkspaceID, p.Args)
		})
	}
	p.ID = c.ID
	p.Via = viaOf(ctx)
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return s.once(ctx, commandRequest(p, c.ID, c.Repeat), func(ctx context.Context) (json.RawMessage, error) {
		return u.router.Command(ctx, c, raw)
	})
}

func commandRequest(p commandRunParams, id, repeat string) request {
	return request{by: *p.By, id: p.RequestID, repeat: repeat, body: commandRunParams{ID: id, WorkspaceID: p.WorkspaceID, Args: p.Args}}
}

func (s *Server) commandCapabilities(context.Context, empty) (capabilitiesResult, error) {
	u, err := s.uiState()
	if err != nil {
		return capabilitiesResult{}, err
	}
	caps := u.router.Capabilities()
	for name := range caps {
		if _, ok := primitives[name]; ok {
			caps[name] = name
		}
	}
	return capabilitiesResult{Capabilities: caps}, nil
}

func (s *Server) uiState() (*uiState, error) {
	u := s.ui.Load()
	if u == nil {
		return nil, errNoUI
	}
	return u, nil
}

func (s *Server) requireSlotScope(ctx context.Context, u *uiState, slot, workspaceID string) error {
	scope, _ := u.sections.SlotScope(slot)
	if scope != sdui.ScopeApp {
		return s.requireWorkspace(ctx, workspaceID)
	}
	if workspaceID != "" {
		return invalidParams(fmt.Sprintf("slot %q is app-scope and takes an empty workspaceId", slot))
	}
	return nil
}

func (s *Server) requireWorkspace(ctx context.Context, workspaceID string) error {
	if err := requireID(workspacePrefix, workspaceID); err != nil {
		return err
	}
	_, err := s.svc.GetWorkspace(ctx, workspaceID)
	return err
}

func countsAsPresence(workspaceID string, presence *bool) bool {
	return workspaceID != "" && (presence == nil || *presence)
}

func focusSlots(sections *sdui.Sections, section string) []string {
	var slots []string
	rail := sections.InRail(section)
	if rail {
		slots = append(slots, "", section+".sidebar", section+".main", section+".chat")
	}
	for _, sec := range sections.List() {
		if sec.ID != section {
			continue
		}
		for _, name := range sec.Slots {
			if rail || name == "popup" {
				slots = append(slots, section+"."+name)
			}
		}
	}
	return slots
}

func forwardUI(ctx context.Context, conn *jsonrpc2.Conn, sub *sdui.Subscription, delta bool, opts sdui.DeltaOptions) forwardFunc {
	return func(sid string, done <-chan struct{}) {
		var tracker *sdui.DeltaTracker
		if delta {
			tracker = sdui.NewDeltaTracker(opts)
		}
		for {
			select {
			case <-done:
				return
			case <-sub.Ready():
				views, ok := sub.Take()
				if !ok {
					return
				}
				for _, view := range views {
					if tracker != nil {
						view = tracker.Frame(view)
					}
					if !queueFrom(ctx).notify(ctx, done, conn, notifyUIUpdated, uiUpdatedFrame(sid, view)) {
						return
					}
				}
				if !queueFrom(ctx).awaitSent(done) {
					return
				}
			}
		}
	}
}

func uiUpdatedFrame(sid string, view sdui.SlotView) json.RawMessage {
	b := make([]byte, 0, len(view.Tree)+len(view.Delta)+len(sid)+224)
	b = append(b, `{"subscription":`...)
	b, _ = jsontext.AppendQuote(b, sid)
	b = append(b, `,"view":`...)
	b = view.AppendJSON(b)
	return append(b, '}')
}

func invalidParams(msg string) error {
	return &jsonrpc2.Error{Code: codeInvalidParams, Message: msg}
}
