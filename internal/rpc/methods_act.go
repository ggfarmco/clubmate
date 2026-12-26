package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sourcegraph/jsonrpc2"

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
	p.passedOn = s.passOn(ctx, asked{By: p.By, Viewer: p.Viewer, Caller: p.Caller, Agent: p.Agent})
	act := def.Actions[p.Action]
	right, needs := cmp.Or(act.Right, def.Right), slices.Concat(def.Needs, act.Needs)
	if err := s.mayRun(ctx, *p.By, p.Through, fmt.Sprintf("action %q of %s", p.Action, p.Route), right, needs); err != nil {
		return nil, err
	}
	p.Viewer = viewerOf(ctx, p.Viewer, p.Caller, p.Agent)
	if def.Live() && (p.NodeID == "" || len(p.State) > maxStateBytes) {
		return nil, invalidParams(fmt.Sprintf("an action needs the id of its node and a state of at most %d bytes", maxStateBytes))
	}
	if !def.Live() && (p.Agent || strings.HasPrefix(p.Caller, agentSessionPrefix)) {
		tree, ok := u.screens.Tree(p.key(def))
		if !ok {
			return nil, &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("screen %q is not open: an agent acts only on an open screen", p.Route)}
		}
		if treeGated(tree, p.Action) {
			return nil, &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("action %q needs the user's confirmation", p.Action)}
		}
	}
	if !CallerFrom(ctx).IsPlugin() {
		p.Device = farDevice(ctx)
	}
	p.Via = ""
	if fromFar(ctx) {
		p.Via = viewerPlugin
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	req := actRequest(p, act)
	if def.Live() {
		req.check = func(ctx context.Context, again bool) error { return s.liveAction(ctx, u, def, p, needs, again) }
	}
	out, err := s.once(ctx, req, func(ctx context.Context) (json.RawMessage, error) {
		return u.router.UIEvent(ctx, def.Plugin, raw)
	})
	if !def.Live() {
		return out, err
	}
	return acted(out, err)
}

func actRequest(p actParams, act sdui.ActionDef) request {
	return request{by: *p.By, id: p.RequestID, repeat: act.Repeat, body: actParams{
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
