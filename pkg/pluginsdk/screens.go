package pluginsdk

import (
	"context"
	"sync"

	"clubmate/pkg/sdui"
)

type ScreenRequest struct {
	WorkspaceID string
	Route       string
	Params      sdui.Params
	// Person is set on a screen that the manifest marks perPerson.
	Person string
	Gen    int64
}

type ScreenFunc func(ctx context.Context, r ScreenRequest) (sdui.Screen, error)

type ScreenCloseFunc func(ctx context.Context, r ScreenRequest)

type screens struct {
	ctx     context.Context
	mu      sync.Mutex
	funcs   map[string]ScreenFunc
	closers map[string]ScreenCloseFunc
	actions map[actionRef]ActionFunc
	routes  map[string]bool
	live    *live
	ready   chan struct{}
}

// started waits until Init is done: the core calls a plugin before Init has added its routes.
func (s *screens) started(ctx context.Context) {
	select {
	case <-s.ready:
	case <-ctx.Done():
	}
}

func (h *Host) OnClose(route string, fn ScreenCloseFunc) {
	s := h.screens
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closers == nil {
		s.closers = map[string]ScreenCloseFunc{}
	}
	s.closers[route] = fn
}

func (h *Host) Invalidate(ctx context.Context, workspaceID, route string, params sdui.Params) error {
	h.refreshLive(ctx, workspaceID, route, params, func(*liveScreen) {})
	return nil
}

type screenRef struct {
	workspace, viewer, route, params, person string
}
