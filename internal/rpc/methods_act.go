package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sourcegraph/jsonrpc2"
)

type actParams struct {
	screenTarget
	NodeID    string          `json:"nodeId,omitempty"`
	Action    string          `json:"action"`
	Value     json.RawMessage `json:"value"`
	RequestID string          `json:"requestId,omitempty"`
	Device    string          `json:"device,omitempty"`
	Agent     bool            `json:"agent,omitempty"`
	Caller    string          `json:"caller,omitempty"`
	Modifiers []string        `json:"modifiers,omitempty"`
}

func (s *Server) actMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.act": method(s.uiAct),
	}
}

func (s *Server) uiAct(ctx context.Context, p actParams) (json.RawMessage, error) {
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
	p.Viewer = viewerOf(ctx, p.Viewer, p.Caller, p.Agent)
	if p.Agent || strings.HasPrefix(p.Caller, agentSessionPrefix) {
		tree, ok := u.screens.Tree(p.key(def))
		if !ok {
			return nil, &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("screen %q is not open: an agent acts only on an open screen", p.Route)}
		}
		if treeGated(tree, p.Action) {
			return nil, &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("action %q needs the user's confirmation", p.Action)}
		}
	}
	if !CallerFrom(ctx).IsPlugin() {
		p.Device = ""
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return u.router.UIEvent(ctx, def.Plugin, raw)
}
