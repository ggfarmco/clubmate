package pluginsdk

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type ScreenRequest struct {
	WorkspaceID string
	Route       string
	Params      sdui.Params
	Viewer      string
	Gen         int64
}

type ScreenFunc func(ctx context.Context, r ScreenRequest) (sdui.Screen, error)

type UIOpen struct {
	WorkspaceID string          `json:"workspaceId"`
	Route       string          `json:"route"`
	Params      sdui.Params     `json:"params,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	Env         sdui.Env        `json:"env"`
	Caps        json.RawMessage `json:"caps,omitempty"`
	Have        string          `json:"have,omitempty"`
	Windows     json.RawMessage `json:"windows,omitempty"`
	MinInterval int             `json:"minInterval,omitempty"`
	Presence    *bool           `json:"presence,omitempty"`
}

type UIFrame struct {
	Subscription string          `json:"subscription"`
	Frame        json.RawMessage `json:"frame"`
}

type screenRenderParams struct {
	WorkspaceID string          `json:"workspaceId"`
	Route       string          `json:"route"`
	Params      sdui.Params     `json:"params,omitempty"`
	Viewer      string          `json:"viewer,omitempty"`
	Screen      json.RawMessage `json:"screen"`
}

type screenRef struct {
	workspace, viewer, route, params string
}

type openScreen struct {
	req   ScreenRequest
	sent  sentScreen
	dirty bool
	busy  bool
	next  *renderPass
}

type sentScreen struct {
	sum [sha256.Size]byte
	rev screenRev
}

type renderPass struct {
	done chan struct{}
	rev  screenRev
}

type ScreenCloseFunc func(ctx context.Context, r ScreenRequest)

type screens struct {
	ctx     context.Context
	mu      sync.Mutex
	funcs   map[string]ScreenFunc
	closers map[string]ScreenCloseFunc
	actions map[actionRef]ActionFunc
	routes  map[string]bool
	open    map[screenRef]*openScreen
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

func (h *Host) Screen(route string, fn ScreenFunc) {
	s := h.screens
	s.mu.Lock()
	if s.funcs == nil {
		s.funcs = map[string]ScreenFunc{}
	}
	s.funcs[route] = fn
	refs := s.matchLocked(func(ref screenRef) bool { return ref.route == route })
	s.mu.Unlock()
	for _, ref := range refs {
		go h.renderDetached(s.ctx, ref)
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
	return h.invalidate(ctx, workspaceID, route, params, func(screenRef) bool { return true })
}

func (h *Host) InvalidateFor(ctx context.Context, workspaceID, viewer, route string, params sdui.Params) error {
	return h.invalidate(ctx, workspaceID, route, params, func(ref screenRef) bool { return ref.viewer == viewer })
}

func (h *Host) invalidate(ctx context.Context, workspaceID, route string, params sdui.Params, match func(screenRef) bool) error {
	key := sdui.ParamsKey(params)
	h.screens.mu.Lock()
	refs := h.screens.matchLocked(func(ref screenRef) bool {
		return ref.workspace == workspaceID && ref.route == route && (params == nil || ref.params == key) && match(ref)
	})
	h.screens.mu.Unlock()
	h.refreshLive(ctx, workspaceID, route, params, func(*liveScreen) {})
	var errs []error
	for _, ref := range refs {
		errs = append(errs, h.renderScreen(ctx, ref))
	}
	return errors.Join(errs...)
}

func (h *Host) UIOpen(ctx context.Context, p UIOpen) (string, error) {
	var res contract.Subscription
	err := h.Call(ctx, "ui.open", p, &res)
	return res.Subscription, err
}

func (h *Host) UIClose(ctx context.Context, subscription string) error {
	return h.Call(ctx, "ui.close", contract.Subscription{Subscription: subscription}, nil)
}

func (h *Host) UIFrameAck(ctx context.Context, subscription string, rev int64) error {
	return h.Call(ctx, "ui.frame.ack", contract.FrameAckParams{Subscription: subscription, Rev: rev}, nil)
}

func (s *screens) matchLocked(match func(screenRef) bool) []screenRef {
	var refs []screenRef
	for ref := range s.open {
		if match(ref) {
			refs = append(refs, ref)
		}
	}
	return refs
}

func (rt *runtime) screenOpened(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	ev, ok := decodeLifecycle(req)
	if !ok {
		return
	}
	ref := refOf(ev)
	s := &rt.screens
	s.mu.Lock()
	if cur := s.open[ref]; cur != nil && ev.Gen <= cur.req.Gen {
		s.mu.Unlock()
		return
	}
	if s.open == nil {
		s.open = map[screenRef]*openScreen{}
	}
	s.open[ref] = &openScreen{req: ScreenRequest{WorkspaceID: ev.WorkspaceID, Route: ev.Route, Params: ev.Params, Viewer: ev.Viewer, Gen: ev.Gen}}
	s.mu.Unlock()
	go h.renderDetached(ctx, ref)
}

func (rt *runtime) screenClosed(ctx context.Context, req *jsonrpc2.Request) {
	ev, ok := decodeLifecycle(req)
	if !ok {
		return
	}
	ref := refOf(ev)
	s := &rt.screens
	s.mu.Lock()
	cur := s.open[ref]
	if cur == nil || ev.Gen < cur.req.Gen {
		s.mu.Unlock()
		return
	}
	delete(s.open, ref)
	fn := s.closers[ev.Route]
	s.mu.Unlock()
	if fn != nil {
		go fn(ctx, cur.req)
	}
}

func (h *Host) renderDetached(ctx context.Context, ref screenRef) {
	if err := h.renderScreen(ctx, ref); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "plugin:", err)
	}
}

func (h *Host) renderScreen(ctx context.Context, ref screenRef) error {
	rec := recorderFrom(ctx)
	s := h.screens
	s.mu.Lock()
	inst := s.open[ref]
	if inst == nil {
		s.mu.Unlock()
		return nil
	}
	inst.dirty = true
	if inst.busy {
		if rec == nil {
			s.mu.Unlock()
			return nil
		}
		if inst.next == nil {
			inst.next = &renderPass{done: make(chan struct{})}
		}
		pass := inst.next
		s.mu.Unlock()
		select {
		case <-pass.done:
			rec.add(ref, pass.rev)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	inst.busy = true
	s.mu.Unlock()
	var errs []error
	for {
		s.mu.Lock()
		fn := s.funcs[ref.route]
		if !inst.dirty || fn == nil || s.open[ref] != inst {
			inst.busy = false
			if inst.next != nil {
				close(inst.next.done)
				inst.next = nil
			}
			s.mu.Unlock()
			return errors.Join(errs...)
		}
		inst.dirty = false
		req, last, pass := inst.req, inst.sent, inst.next
		inst.next = nil
		s.mu.Unlock()
		sent, err := h.sendScreen(WithViewer(withoutRecorder(ctx), ref.viewer), fn, req, last)
		if err != nil {
			errs = append(errs, err)
			sent = last
		} else {
			rec.add(ref, sent.rev)
		}
		s.mu.Lock()
		inst.sent = sent
		s.mu.Unlock()
		if pass != nil {
			if err == nil {
				pass.rev = sent.rev
			}
			close(pass.done)
		}
	}
}

func (h *Host) sendScreen(ctx context.Context, fn ScreenFunc, req ScreenRequest, last sentScreen) (sentScreen, error) {
	screen, err := fn(ctx, req)
	if err != nil {
		return last, fmt.Errorf("render screen %s: %w", req.Route, err)
	}
	raw, err := json.Marshal(screen)
	if err != nil {
		return last, fmt.Errorf("encode screen %s: %w", req.Route, err)
	}
	sum := sha256.Sum256(raw)
	if sum == last.sum {
		return last, nil
	}
	var rev screenRev
	err = h.Call(ctx, "ui.screen.render", screenRenderParams{WorkspaceID: req.WorkspaceID, Route: req.Route, Params: req.Params, Viewer: req.Viewer, Screen: raw}, &rev)
	if rpcErr, ok := errors.AsType[*jsonrpc2.Error](err); ok && contract.ReasonIn(rpcErr.Data) == contract.ReasonNotOpen {
		return sentScreen{sum: last.sum}, nil
	}
	if err != nil {
		return last, fmt.Errorf("send screen %s: %w", req.Route, err)
	}
	return sentScreen{sum: sum, rev: rev}, nil
}

func (rt *runtime) uiFrame(ctx context.Context, h *Host, req *jsonrpc2.Request) {
	if rt.plugin.UIFrame == nil {
		return
	}
	var f UIFrame
	if err := decode(req, &f); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad ui.frame:", err)
		return
	}
	rt.plugin.UIFrame(ctx, h, f)
}

func decodeLifecycle(req *jsonrpc2.Request) (sdui.ScreenLifecycle, bool) {
	var ev sdui.ScreenLifecycle
	if err := decode(req, &ev); err != nil {
		fmt.Fprintln(os.Stderr, "plugin: bad", req.Method+":", err)
		return ev, false
	}
	return ev, true
}

func refOf(ev sdui.ScreenLifecycle) screenRef {
	return screenRef{workspace: ev.WorkspaceID, viewer: ev.Viewer, route: ev.Route, params: sdui.ParamsKey(ev.Params)}
}
