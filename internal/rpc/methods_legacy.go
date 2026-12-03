package rpc

import (
	"context"
	"errors"

	"clubmate/internal/sdui"
)

type legacySeedParams struct {
	WorkspaceID string `json:"workspaceId"`
	Slot        string `json:"slot"`
	Row         string `json:"row"`
}

type legacySeedResult struct {
	Seeded bool `json:"seeded"`
}

func (s *Server) legacyMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.legacy.seed": method(s.uiLegacySeed),
	}
}

func (s *Server) uiLegacySeed(ctx context.Context, p legacySeedParams) (legacySeedResult, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return legacySeedResult{}, invalidParams("ui.legacy.seed requires a plugin caller")
	}
	u, err := s.uiState()
	if err != nil {
		return legacySeedResult{}, err
	}
	seeded, err := u.legacy.Seed(ctx, p.WorkspaceID, p.Slot, caller.PluginID, p.Row)
	if errors.Is(err, sdui.ErrNotLegacyOwner) || errors.Is(err, sdui.ErrScreenParams) {
		return legacySeedResult{}, invalidParams(err.Error())
	}
	return legacySeedResult{Seeded: seeded}, err
}
