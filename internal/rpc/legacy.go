package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/bus"
	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
)

func (s *Server) dropMoved(adapter *sdui.Adapter, routes *sdui.Routes) {
	ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
	defer cancel()
	if err := adapter.DropMoved(ctx, routes); err != nil {
		s.logger.Warn("delete the choices of moved sections", "err", err)
	}
}

func (s *Server) keepLegacy(adapter *sdui.Adapter) {
	if !adapter.Active() {
		return
	}
	if s.bus == nil {
		s.syncLegacy(adapter)
		return
	}
	sub, err := s.bus.Subscribe(contract.TopicWorkspaceCreated, s.bus.Head())
	if err != nil {
		s.logger.Error("follow workspaces for legacy slots", "err", err)
		return
	}
	s.syncLegacy(adapter)
	go s.followWorkspaces(adapter, sub)
}

func (s *Server) followWorkspaces(adapter *sdui.Adapter, sub *bus.Subscription) {
	for {
		for ev := range sub.C() {
			var created contract.WorkspaceChanged
			if err := json.Unmarshal(ev.Payload, &created); err != nil {
				s.logger.Warn("bad workspace event", "err", err)
				continue
			}
			adapter.Sync(created.Workspace, "")
		}
		if !errors.Is(sub.Err(), bus.ErrSlowSubscriber) {
			return
		}
		var err error
		if sub, err = s.bus.Subscribe(contract.TopicWorkspaceCreated, s.bus.Head()); err != nil {
			return
		}
		s.syncLegacy(adapter)
	}
}

func (s *Server) syncLegacy(adapter *sdui.Adapter) {
	adapter.Sync("", "")
	workspaces, err := s.svc.ListWorkspaces(context.Background())
	if err != nil {
		s.logger.Error("list workspaces for legacy slots", "err", err)
		return
	}
	for _, w := range workspaces {
		adapter.Sync(w.ID, "")
	}
}

func (s *Server) legacyEvent(ctx context.Context, u *uiState, owner string, p uiEventParams) (json.RawMessage, error) {
	if p.Agent || strings.HasPrefix(p.Caller, agentSessionPrefix) {
		if tree, ok := u.legacy.ScreenTree(p.WorkspaceID, p.Slot); ok && treeGated(tree, p.Action) {
			return nil, needsConfirmation(p.Action)
		}
	}
	slot := p.Slot
	target, err := u.legacy.Event(ctx, p.WorkspaceID, p.Viewer, p.Pairing, slot, p.NodeID, p.Action, p.Value)
	if err != nil {
		return nil, err
	}
	if target.Handled {
		return json.RawMessage("null"), nil
	}
	pairing := p.Pairing
	p.Slot, p.Route, p.Params, p.Pairing = "", target.Route, target.Params, 0
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	reply, err := u.router.UIEvent(ctx, owner, raw)
	if err != nil {
		return nil, err
	}
	return u.legacy.Reply(ctx, p.WorkspaceID, p.Viewer, pairing, slot, reply)
}

func needsConfirmation(action string) error {
	return &jsonrpc2.Error{Code: codeDenied, Message: fmt.Sprintf("action %q needs the user's confirmation", action)}
}
