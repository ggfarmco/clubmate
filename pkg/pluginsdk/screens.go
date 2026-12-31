package pluginsdk

import (
	"context"
	"reflect"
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

	by *Subject
}

// as gives the context in which the plugin draws. A perPerson screen is drawn as its person, so nested reads follow their
// rights. A shared one is drawn as the plugin, also when a press of somebody made it draw: all who look see one tree.
func (r ScreenRequest) as(ctx context.Context) context.Context {
	if r.by != nil {
		return WithSubject(ctx, *r.by)
	}
	return AsPlugin(ctx, "show the screen "+r.Route)
}

func sameRights(a, b *Subject) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Person == b.Person && reflect.DeepEqual(a.Rights, b.Rights) && reflect.DeepEqual(a.Boards, b.Boards)
}

type ScreenFunc func(ctx context.Context, r ScreenRequest) (sdui.Screen, error)

type ScreenCloseFunc func(ctx context.Context, r ScreenRequest)

// ScreenOpenFunc gets the view that opened the screen. It must not wait for a draw of that screen.
type ScreenOpenFunc func(ctx context.Context, r ScreenRequest, by sdui.View)

type screens struct {
	ctx     context.Context
	mu      sync.Mutex
	funcs   map[string]ScreenFunc
	closers map[string]ScreenCloseFunc
	openers map[string]ScreenOpenFunc
	actions map[actionRef]ActionFunc
	routes  map[string]bool
	live    *live
	admit   func(ctx context.Context, ev UIEvent) error
	ready   chan struct{}
}

// started waits until Init is done: the core calls a plugin before Init has added its routes.
func (s *screens) started(ctx context.Context) {
	select {
	case <-s.ready:
	case <-ctx.Done():
	}
}

func (s *screens) admits(ctx context.Context, ev UIEvent) error {
	if s.admit == nil {
		return nil
	}
	return s.admit(ctx, ev)
}

func (s *screens) admitsScreen(ctx context.Context, r ScreenRequest) error {
	return s.admits(r.as(ctx), UIEvent{WorkspaceID: r.WorkspaceID, Route: r.Route, Params: r.Params})
}

// OnOpen runs each time a client opens the screen, also when another client has it open and nothing is drawn.
func (h *Host) OnOpen(route string, fn ScreenOpenFunc) {
	s := h.screens
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.openers == nil {
		s.openers = map[string]ScreenOpenFunc{}
	}
	s.openers[route] = fn
}

func (s *screens) opened(ctx context.Context, r ScreenRequest, by sdui.View) {
	s.mu.Lock()
	fn := s.openers[r.Route]
	s.mu.Unlock()
	if fn != nil {
		fn(r.as(ctx), r, by)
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
	workspace, route, params, person string
}
