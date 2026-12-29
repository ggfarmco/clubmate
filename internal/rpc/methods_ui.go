package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/schema"
	"clubmate/internal/sdui"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

const (
	notifyUIFocus = "ui.focus"
)

var (
	errNoUI           = errors.New("ui not configured")
	errUnknownCommand = errors.New("unknown command")
	// The same words for a workspace of others and for one that does not exist.
	errNoWorkspace = deniedError("you have no access to this workspace")
)

type Router interface {
	UIEvent(ctx context.Context, pluginID string, ev json.RawMessage) (json.RawMessage, error)
	Command(ctx context.Context, c Command, run json.RawMessage) (json.RawMessage, error)
	Commands() []Command
	Resolve(id string) (Command, bool)
	Available(pluginID string) bool
	Capabilities() map[string]string
	Pprof(ctx context.Context, pluginID string, params json.RawMessage, timeout time.Duration) (json.RawMessage, error)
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
	// Doing is needed with the team key, On with a right on a board. From names the plugins that alone call the command.
	Doing string       `json:"doing,omitempty"`
	On    *contract.On `json:"on,omitempty"`
	From  []string     `json:"from,omitempty"`
}

type Command struct {
	CommandDef
	Plugin     string `json:"plugin"`
	PluginName string `json:"pluginName,omitempty"`
	Running    bool   `json:"running"`
}

type uiState struct {
	sections *sdui.Sections
	routes   *sdui.Routes
	live     *sdui.LiveStore
	router   Router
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
	RequestID   string          `json:"requestId,omitempty"`
	passedOn
}

func (s *Server) SetUI(sections *sdui.Sections, routes *sdui.Routes, router Router) {
	s.ui.Store(&uiState{sections: sections, routes: routes, live: sdui.NewLiveStore(routes, s.viewLeft(router)), router: router})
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
		"ui.sections":          catalogMethod(s, s.uiSections),
		"ui.presence":          method(s.uiPresence),
		"ui.focus":             method(s.uiFocus),
		"ui.approve":           method(s.uiApprove),
		"command.list":         catalogMethod(s, s.commandList),
		"command.run":          method(s.commandRun),
		"command.capabilities": method(s.commandCapabilities),
		"command.broadcast":    method(s.commandBroadcast),
	}
}

// uiSections shows a section to a guest when its first page is in their catalog: a section itself names no right.
func (s *Server) uiSections(ctx context.Context, workspaceID string) ([]sdui.Section, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	guest := fromFar(ctx) && lineFrom(ctx).who().Person != contract.PersonOwner
	return lists.NonNil(slices.DeleteFunc(u.sections.List(), func(sec sdui.Section) bool {
		if !s.pluginEnabled(sec.Plugin) {
			return true
		}
		root, found := u.routes.Root(sec.ID)
		return guest && !(found && s.inCatalog(ctx, workspaceID, root.Scope, root.Right, root.On))
	})), nil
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
	if scope, _ := u.sections.Scope(p.Section); scope == sdui.ScopeApp {
		return deliveredResult{}, invalidParams(fmt.Sprintf("section %q is app-scope", p.Section))
	}
	if !slices.Contains(focusSlots(u.sections, p.Section), p.Slot) {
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
	if fromFar(ctx) {
		return deliveredResult{}, nil
	}
	if s.focusRoute(ctx, u, p) {
		return deliveredResult{Delivered: 1}, nil
	}
	return deliveredResult{}, nil
}

// focusRoute shows the first page of the section on a Mac that has live screens and no slots.
func (s *Server) focusRoute(ctx context.Context, u *uiState, p contract.FocusParams) bool {
	if p.Root != "" && p.Section == "editor-nvim" {
		return s.deliverNav(ctx, s.computer.Get().ID, contract.Place{Workspace: p.WorkspaceID, Route: "editor-nvim.pane", Params: map[string]string{"root": p.Root}, Node: p.Node}).Delivered
	}
	for _, route := range []string{p.Section + ".list", p.Section + ".home"} {
		if _, ok := u.routes.Def(route); ok {
			return s.deliverNav(ctx, s.computer.Get().ID, contract.Place{Workspace: p.WorkspaceID, Route: route, Node: p.Node}).Delivered
		}
	}
	return false
}

func (s *Server) commandList(ctx context.Context, workspaceID string) ([]Command, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	commands := append(primitiveCommands(), u.router.Commands()...)
	return slices.DeleteFunc(commands, func(c Command) bool { return !s.inCatalog(ctx, workspaceID, c.Scope, c.Right, c.On) }), nil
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
	if s.onlyReads(lineFrom(ctx)) && !(c.Agent && c.ReadOnly) {
		return nil, errUnclear
	}
	if fromFar(ctx) {
		p.Agent, p.Caller, p.Terminal = false, "", ""
	}
	by, through := s.actor(ctx, asked{By: p.By, Own: p.Own, Caller: p.Caller, Agent: p.Agent})
	if by, err = s.mayRun(ctx, by, through, commandSite(c, p.WorkspaceID, p.Args), commandDemand(c, p.Own)); err != nil {
		return nil, err
	}
	p.passedOn = passedOn{By: &by, Through: through}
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
	var check approvalCheck
	if p.Agent && c.Destructive {
		if p.Args, check, err = s.approve(ctx, c, scope, sessionArg(isPrimitive), p.Caller, p.Args); err != nil {
			return nil, err
		}
	}
	p.ID = c.ID
	req := commandRequest(p, c.ID, c.Repeat)
	req.beforeRun = check
	req.bind(ctx)
	if isPrimitive {
		if p.Agent {
			ctx = withAgentCall(ctx)
		}
		ctx = withOrigin(ctx, p.Caller, p.Terminal)
		return s.once(ctx, req, func(ctx context.Context) (json.RawMessage, error) {
			return s.runPrimitive(ctx, prim, p.WorkspaceID, p.Args)
		})
	}
	p.Via = viaOf(ctx)
	p.RequestID = req.pluginID()
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return s.once(ctx, req, func(ctx context.Context) (json.RawMessage, error) { return u.router.Command(ctx, c, raw) })
}

func commandDemand(c Command, own string) demand {
	return demand{what: c.ID, doing: c.Doing, right: c.Right, needs: c.Needs, on: c.On, from: c.From, own: own}
}

func commandSite(c Command, workspaceID string, args json.RawMessage) site {
	return site{workspace: workspaceID, app: c.Scope == sdui.ScopeApp, ids: inArgs(args)}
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

func (s *Server) requireWorkspace(ctx context.Context, workspaceID string) error {
	if err := requireID(workspacePrefix, workspaceID); err != nil {
		return err
	}
	if l := lineFrom(ctx); l != nil && !s.seesWorkspace(l.who().Person, workspaceID) {
		return errNoWorkspace
	}
	_, err := s.svc.GetWorkspace(ctx, workspaceID)
	return err
}

func focusSlots(sections *sdui.Sections, section string) []string {
	if !sections.InRail(section) {
		return nil
	}
	return []string{"", section + ".sidebar", section + ".main", section + ".chat"}
}
func invalidParams(msg string) error {
	return &jsonrpc2.Error{Code: codeInvalidParams, Message: msg}
}

func needsConfirmation(action string) error {
	return &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("action %q needs the user's confirmation", action)}
}

const viewerPlugin = "remote"

func viaOf(ctx context.Context) string {
	if farDevice(ctx) != "" {
		return viewerPlugin
	}
	return CallerFrom(ctx).PluginID
}
