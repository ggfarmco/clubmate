package pluginsdk

import (
	"context"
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
	mu        sync.Mutex
	revs      map[string]screenRev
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
	rt.screens.mu.Lock()
	fn := rt.screens.actions[actionRef{route: ev.Route, action: ev.Action}]
	rt.screens.mu.Unlock()
	if fn == nil && rt.plugin.UIEvent == nil {
		return nil, methodNotFound("ui.event")
	}
	rec := &revRecorder{workspace: ev.WorkspaceID}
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
	reply.Revs = rec.take()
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
	if r == nil || rev.Epoch == "" || (ref.workspace != "" && ref.workspace != r.workspace) {
		return
	}
	key := ref.route
	if ref.params != "" {
		key += "?" + ref.params
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revs == nil {
		r.revs = map[string]screenRev{}
	}
	if old := r.revs[key]; old.Epoch != rev.Epoch || old.Rev < rev.Rev {
		r.revs[key] = rev
	}
}

func (r *revRecorder) take() map[string]screenRev {
	r.mu.Lock()
	defer r.mu.Unlock()
	revs := r.revs
	r.revs = nil
	return revs
}
