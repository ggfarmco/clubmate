package pluginsdk

import (
	"context"
	"fmt"

	"clubmate/pkg/sdui"
)

type ActionFunc func(ctx context.Context, e UIEvent) (sdui.Result, error)

type actionRef struct {
	route, action string
}

type actReply struct {
	Result any       `json:"result,omitempty"`
	Nav    *sdui.Nav `json:"nav,omitempty"`
}

type revsKey struct{}

func (h *Host) On(route, action string, fn ActionFunc) {
	s := h.screens
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actions == nil {
		s.actions = map[actionRef]ActionFunc{}
	}
	s.actions[actionRef{route: route, action: action}] = fn
}

func (rt *runtime) act(ctx context.Context, ev UIEvent) (any, error) {
	find := func() (ActionFunc, bool) {
		rt.screens.mu.Lock()
		defer rt.screens.mu.Unlock()
		return rt.screens.actions[actionRef{route: ev.Route, action: ev.Action}], rt.screens.routes[ev.Route]
	}
	fn, routed := find()
	if fn == nil && ev.Route != "" {
		rt.screens.started(ctx)
		fn, routed = find()
	}
	if fn == nil && routed {
		return nil, fmt.Errorf("%s has no action %q: %w", ev.Route, ev.Action, ErrNotBuilt)
	}
	if fn == nil {
		return nil, methodNotFound("ui.act")
	}
	if err := rt.screens.admits(ctx, ev); err != nil {
		return nil, err
	}
	res, err := fn(context.WithValue(ctx, revsKey{}, true), ev)
	if err != nil {
		return nil, err
	}
	return actReply{Result: res.Value, Nav: res.Nav}, nil
}

func withoutRecorder(ctx context.Context) context.Context {
	return context.WithValue(ctx, revsKey{}, nil)
}
