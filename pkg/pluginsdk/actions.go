package pluginsdk

import (
	"context"
	"fmt"
	"sync"

	"clubmate/pkg/sdui"
)

type ActionFunc func(ctx context.Context, e UIEvent) (sdui.Result, error)

type actionRef struct {
	route, action string
}

type actReply struct {
	Result any                  `json:"result,omitempty"`
	Revs   map[string]screenRev `json:"revs,omitempty"`
	Nav    *sdui.Nav            `json:"nav,omitempty"`
}

type screenRev struct {
	Epoch string `json:"epoch"`
	Rev   int64  `json:"rev"`
}

type revsKey struct{}

type revRecorder struct {
	workspace string
	viewer    string
	mu        sync.Mutex
	revs      map[screenRef]screenRev
}

func (h *Host) On(route, action string, fn ActionFunc) {
	s := h.screens
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actions == nil {
		s.actions = map[actionRef]ActionFunc{}
	}
	s.actions[actionRef{route: route, action: action}] = fn
}

func (rt *runtime) act(ctx context.Context, h *Host, ev UIEvent) (any, error) {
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
	if fn == nil && rt.plugin.UIEvent == nil {
		return nil, methodNotFound("ui.event")
	}
	rec := &revRecorder{workspace: ev.WorkspaceID, viewer: ev.Viewer}
	ctx = context.WithValue(ctx, revsKey{}, rec)
	var reply actReply
	var err error
	if fn != nil {
		var res sdui.Result
		res, err = fn(ctx, ev)
		reply.Result, reply.Nav = res.Value, res.Nav
	} else {
		reply.Result, err = rt.plugin.UIEvent(ctx, h, ev)
	}
	if err != nil {
		return nil, err
	}
	reply.Revs = rec.take(rt.screens.varying())
	return reply, nil
}

func recorderFrom(ctx context.Context) *revRecorder {
	rec, _ := ctx.Value(revsKey{}).(*revRecorder)
	return rec
}

func withoutRecorder(ctx context.Context) context.Context {
	return context.WithValue(ctx, revsKey{}, (*revRecorder)(nil))
}

func (r *revRecorder) add(ref screenRef, rev screenRev) {
	if r == nil || rev.Epoch == "" || (ref.workspace != "" && ref.workspace != r.workspace) || (ref.viewer != "" && ref.viewer != r.viewer) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revs == nil {
		r.revs = map[screenRef]screenRev{}
	}
	if old := r.revs[ref]; old.Epoch != rev.Epoch || old.Rev < rev.Rev {
		r.revs[ref] = rev
	}
}

func (r *revRecorder) take(varies map[string]bool) map[string]screenRev {
	r.mu.Lock()
	defer r.mu.Unlock()
	var revs map[string]screenRev
	for ref, rev := range r.revs {
		if ref.viewer != r.viewer && varies[ref.route] {
			continue
		}
		key := ref.route
		if ref.params != "" {
			key += "?" + ref.params
		}
		if revs == nil {
			revs = map[string]screenRev{}
		}
		revs[key] = rev
	}
	r.revs = nil
	return revs
}

func (s *screens) varying() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for ref := range s.open {
		if ref.viewer != "" {
			out[ref.route] = true
		}
	}
	return out
}
