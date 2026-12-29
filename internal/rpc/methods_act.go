package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

type actParams struct {
	screenTarget
	NodeID    string          `json:"nodeId,omitempty"`
	Action    string          `json:"action"`
	Item      string          `json:"item,omitempty"`
	Value     json.RawMessage `json:"value"`
	State     json.RawMessage `json:"state,omitempty"`
	Seen      string          `json:"seen,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
	Device    string          `json:"device,omitempty"`
	Agent     bool            `json:"agent,omitempty"`
	Caller    string          `json:"caller,omitempty"`
	Modifiers []string        `json:"modifiers,omitempty"`
	Via       string          `json:"via,omitempty"`
	passedOn
}

type wireActParams struct {
	actParams
	Workspace string `json:"workspace"`
	Node      string `json:"node"`
}

func (s *Server) actMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.act": method(s.uiAct),
	}
}

func (s *Server) uiAct(ctx context.Context, wire wireActParams) (json.RawMessage, error) {
	p := wire.actParams
	p.WorkspaceID, p.NodeID = cmp.Or(p.WorkspaceID, wire.Workspace), cmp.Or(p.NodeID, wire.Node)
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	if p.Action == "" {
		return nil, invalidParams("action is required")
	}
	def, err := s.requireScreen(ctx, u, p.screenTarget)
	if err != nil {
		return nil, err
	}
	if !s.pluginEnabled(def.Plugin) {
		return nil, fmt.Errorf("%w: %s", ErrPluginDisabled, def.Plugin)
	}
	if fromFar(ctx) {
		p.Agent, p.Caller = false, ""
	}
	by, through := s.actor(ctx, asked{By: p.By, Own: p.Own, Caller: p.Caller, Agent: p.Agent})
	act, named := def.Actions[p.Action]
	right := cmp.Or(act.Right, def.Right)
	if !named && def.Right != "" {
		right = contract.RightOwner // what plugin.json does not name is open to the owner alone
	}
	asks := demand{
		what:  fmt.Sprintf("action %q of %s", p.Action, p.Route),
		doing: act.Doing, right: right, needs: slices.Concat(def.Needs, act.Needs), on: cmp.Or(act.On, def.On),
	}
	at := site{workspace: p.WorkspaceID, app: def.Scope == sdui.ScopeApp, ids: inParams(p.Params)}
	if by.Person != contract.PersonOwner {
		// An action is only on a screen that the person can open.
		if _, err := s.mayRun(ctx, by, through, at, demand{what: "screen " + p.Route, right: def.Right, on: def.On}); err != nil {
			return nil, err
		}
	}
	if by, err = s.mayRun(ctx, by, through, at, asks); err != nil {
		return nil, err
	}
	p.passedOn = passedOn{By: &by, Through: through}
	if p.NodeID == "" || len(p.State) > maxStateBytes {
		return nil, invalidParams(fmt.Sprintf("an action needs the id of its node and a state of at most %d bytes", maxStateBytes))
	}
	if !CallerFrom(ctx).IsPlugin() {
		p.Device = farDevice(ctx)
	}
	p.Via = ""
	if fromFar(ctx) {
		p.Via = viewerPlugin
	}
	req := actRequest(p, act)
	req.bind(ctx)
	if !act.Secret {
		p.RequestID = req.pluginID()
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	req.check = func(ctx context.Context, again bool) error { return s.liveAction(ctx, u, def, p, asks, again) }
	out, err := s.once(ctx, req, func(ctx context.Context) (json.RawMessage, error) {
		return u.router.UIEvent(ctx, def.Plugin, raw)
	})
	return acted(out, err)
}

func actRequest(p actParams, act sdui.ActionDef) request {
	requestID := p.RequestID
	if act.Secret {
		requestID = "" // the journal would keep a hash of the secret
	}
	return request{by: *p.By, id: requestID, repeat: act.Repeat, body: actParams{
		screenTarget: screenTarget{WorkspaceID: p.WorkspaceID, Route: p.Route, Params: p.Params},
		NodeID:       p.NodeID, Action: p.Action, Item: p.Item, Value: p.Value, State: p.State, Seen: p.Seen,
	}}
}

func acted(out json.RawMessage, err error) (json.RawMessage, error) {
	if refused, ok := errors.AsType[*PluginError](err); ok && refused.Reason != contract.ReasonUnknown {
		return json.Marshal(contract.ScreenActed{Code: cmp.Or(refused.Reason, "refused"), Message: refused.Message, Current: refused.Current})
	}
	if err != nil {
		return nil, err
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
		Nav    *pubsdui.Nav    `json:"nav"`
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return nil, fmt.Errorf("read the reply of an action: %w", err)
	}
	return json.Marshal(contract.ScreenActed{OK: true, Nav: reply.Nav, Current: reply.Result})
}
