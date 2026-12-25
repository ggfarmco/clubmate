package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	popupPattern   = "*.popup"
	popupSuffix    = ".popup"
	maxWatchSlots  = 64
	maxSlotName    = 96
	workspaceScope = "workspace"
	unwatchTimeout = 10 * time.Second
)

var (
	pairWait = 5 * time.Second
	openWait = 10 * time.Second

	errOpenLate = errors.New("the Mac did not answer in time; try again")
)

var (
	resendAfter  = []time.Duration{time.Second, 4 * time.Second}
	clearedTree  = mustTree(sdui.Empty(""))
	nullTreeJSON = []byte("null")
)

type spaceKey struct {
	workspace, device string
}

type earlyUpdates struct {
	opening int
	views   map[string]map[string]pluginsdk.SlotView
	frames  map[string]json.RawMessage
}

type space struct {
	sub      string
	token    string
	presence bool
	views    map[string]pluginsdk.SlotView
}

type uiQueue struct {
	mu      sync.Mutex
	order   []string
	pending map[string]pluginsdk.SlotView
	ready   chan struct{}
}

type uiGetRequest struct {
	Workspace string   `json:"workspace"`
	Slots     []string `json:"slots"`
}

type uiEventRequest struct {
	Workspace string          `json:"workspace"`
	Slot      string          `json:"slot"`
	NodeID    string          `json:"nodeId"`
	Action    string          `json:"action"`
	Value     json.RawMessage `json:"value"`
	RequestID string          `json:"requestId"`
}

type uiWatchRequest struct {
	Stream    string   `json:"stream"`
	Workspace string   `json:"workspace"`
	Slots     []string `json:"slots"`
}

type sectionScope struct {
	Scope string `json:"scope"`
}

type streamFrame struct {
	ID string `json:"id"`
}

func (s *server) uiSections(ctx context.Context) ([]json.RawMessage, error) {
	all, err := s.backend.UISections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, 0, len(all))
	for _, raw := range all {
		var sec sectionScope
		if err := json.Unmarshal(raw, &sec); err != nil {
			return nil, err
		}
		if sec.Scope == "" || sec.Scope == workspaceScope {
			out = append(out, raw)
		}
	}
	return out, nil
}

func (s *server) uiGet(ctx context.Context, d device, p uiGetRequest) ([]pluginsdk.SlotView, error) {
	if err := validWatch(p.Workspace, p.Slots); err != nil {
		return nil, err
	}
	views, err := s.backend.UIGet(ctx, p.Workspace, d.ID, p.Slots...)
	if err != nil {
		return nil, err
	}
	out := make([]pluginsdk.SlotView, 0, len(views))
	for _, v := range views {
		if watches(p.Slots, v.Slot) {
			out = append(out, v)
		}
	}
	missing := slices.DeleteFunc(slices.Clone(p.Slots), func(slot string) bool {
		return slices.ContainsFunc(out, func(v pluginsdk.SlotView) bool { return v.Slot == slot })
	})
	if len(missing) > 0 {
		for _, wait := range resendAfter {
			time.AfterFunc(wait, func() { s.hub.resend(spaceKey{p.Workspace, d.ID}, missing) })
		}
	}
	return out, nil
}

func (s *server) uiEvent(ctx context.Context, d device, p uiEventRequest) (json.RawMessage, error) {
	if p.Workspace == "" {
		return nil, &apiError{Code: codeInvalidParams, Message: "workspace is required"}
	}
	if !s.hub.watchedBy(d, p.Workspace, p.Slot) {
		logEvent("uiwatch refused", "device", logID(d.ID), "slot", p.Slot)
		return nil, &apiError{Code: codeNotAllowed, Message: "this screen isn't connected to the Mac yet; try again, or reopen it"}
	}
	if p.RequestID == "" {
		return s.sendUIEvent(ctx, d, p)
	}
	if !validRequestID(p.RequestID) {
		return nil, &apiError{Code: codeInvalidParams, Message: "requestId must be at most 64 letters, digits, '-' or '_'"}
	}
	return s.requests.do(ctx, p.RequestID, func(ctx context.Context) (json.RawMessage, error) {
		return s.sendUIEvent(ctx, d, p)
	})
}

func (s *server) sendUIEvent(ctx context.Context, d device, p uiEventRequest) (json.RawMessage, error) {
	if !s.devices.valid(d) {
		return nil, &apiError{Code: codeUnauthorized, Message: "unknown or revoked device token"}
	}
	out, err := s.backend.UIEvent(ctx, pluginsdk.UIEvent{WorkspaceID: p.Workspace, Slot: p.Slot, NodeID: p.NodeID, Action: p.Action, Value: p.Value, Viewer: d.ID, Pairing: d.Pairing})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return out, nil
}

func (s *server) uiWatch(ctx context.Context, d device, p uiWatchRequest) error {
	if err := validWatch(p.Workspace, p.Slots); err != nil {
		return err
	}
	if len(p.Slots) > 0 {
		known, err := s.knownWorkspace(ctx, p.Workspace)
		if err != nil {
			return err
		}
		if !known {
			return &apiError{Code: codeInvalidParams, Message: "unknown workspace: " + p.Workspace}
		}
	}
	if !s.hub.watch(d, p.Stream, p.Workspace, p.Slots) {
		return &apiError{Code: codeInvalidParams, Message: "unknown event stream: " + p.Stream}
	}
	return s.reconcile(ctx, spaceKey{p.Workspace, d.ID})
}

func (s *server) uiUpdated(ev pluginsdk.UIUpdate) {
	if len(ev.View.Tree) == 0 || bytes.Equal(ev.View.Tree, nullTreeJSON) {
		ev.View.Tree = clearedTree
	}
	s.hub.deliver(ev.Subscription, ev.View)
}

func (s *server) closeStream(ctx context.Context, st *stream) {
	watched, screens := s.hub.close(st)
	s.closeScreens(ctx, screens)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unwatchTimeout)
	defer cancel()
	for _, ws := range watched {
		if err := s.reconcile(ctx, spaceKey{ws, st.device}); err != nil {
			logf("stop watching %s: %v", ws, err)
		}
	}
	var spaces []string
	for _, scr := range screens {
		if !slices.Contains(watched, scr.workspace) && !slices.Contains(spaces, scr.workspace) {
			spaces = append(spaces, scr.workspace)
		}
	}
	s.announceScreens(spaces...)
}

func (s *server) reconcile(ctx context.Context, key spaceKey) error {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	defer s.announce(key.workspace)
	watched, presence := s.hub.wants(key)
	cur, ok := s.hub.space(key)
	if !watched {
		if !ok {
			return nil
		}
		s.hub.dropSpace(key)
		return s.unsubscribe(ctx, cur.sub)
	}
	token := s.devices.tokenHash(key.device)
	if ok && cur.presence == presence && cur.token == token {
		return nil
	}
	s.hub.beginOpen()
	defer s.hub.endOpen()
	sid, err := openHeld(ctx, func(ctx context.Context) (string, error) {
		return s.backend.UISubscribe(ctx, pluginsdk.UISubscribe{WorkspaceID: key.workspace, Viewer: key.device, Presence: presence})
	}, s.unsubscribe)
	if err != nil {
		return err
	}
	s.hub.setSpace(key, sid, token, presence)
	if ok {
		return s.unsubscribe(ctx, cur.sub)
	}
	return nil
}

func (s *server) unsubscribe(ctx context.Context, sub string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unwatchTimeout)
	defer cancel()
	return s.backend.UIUnsubscribe(ctx, sub)
}

func openHeld(ctx context.Context, open func(context.Context) (string, error), shut func(context.Context, string) error) (string, error) {
	type opened struct {
		sub string
		err error
	}
	ctx = context.WithoutCancel(ctx)
	done := make(chan opened, 1)
	go func() {
		sub, err := open(ctx)
		done <- opened{sub, err}
	}()
	late := time.NewTimer(openWait)
	defer late.Stop()
	select {
	case got := <-done:
		return got.sub, got.err
	case <-late.C:
		go func() {
			if got := <-done; got.err == nil {
				if err := shut(ctx, got.sub); err != nil {
					logf("close the late subscription %s: %v", got.sub, err)
				}
			}
		}()
		return "", errOpenLate
	}
}

func (s *server) forgetViewer(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unwatchTimeout)
	defer cancel()
	for _, ws := range s.hub.unwatch(id) {
		if err := s.reconcile(ctx, spaceKey{ws, id}); err != nil {
			logf("stop watching %s: %v", ws, err)
		}
	}
	if err := s.backend.ForgetViewer(ctx, id, s.devices.lastPairing()); err != nil {
		return err
	}
	return s.devices.kv.StorageDelete(ctx, forgetPrefix+id)
}

func (s *server) forgetRevoked(ctx context.Context) error {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	keys, err := s.devices.kv.StorageList(ctx, forgetPrefix)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		errs = append(errs, s.finishRevoke(ctx, strings.TrimPrefix(key, forgetPrefix)))
	}
	return errors.Join(errs...)
}

func (s *server) clearWatching(ctx context.Context) error {
	workspaces, err := s.backend.Workspaces(ctx)
	if err != nil {
		return err
	}
	for _, w := range workspaces {
		s.watching(contract.RemoteWatching{Workspace: w.ID, Sections: []string{}})
	}
	return nil
}

func (s *server) announce(ws string) {
	cur := s.hub.sections(ws)
	if slices.Equal(cur, s.sections[ws]) {
		return
	}
	if len(cur) == 0 {
		delete(s.sections, ws)
	} else {
		if s.sections == nil {
			s.sections = map[string][]string{}
		}
		s.sections[ws] = cur
	}
	s.watching(contract.RemoteWatching{Workspace: ws, Sections: cur})
}

func (s *server) knownWorkspace(ctx context.Context, id string) (bool, error) {
	workspaces, err := s.backend.Workspaces(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(workspaces, func(w pluginsdk.Workspace) bool { return w.ID == id }), nil
}

func (h *hub) watch(d device, id, ws string, slots []string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.streamLocked(id)
	if st == nil || !st.of(d.ID, d.TokenHash) {
		return false
	}
	old := st.watch[ws]
	if len(slots) == 0 {
		delete(st.watch, ws)
		return true
	}
	st.watch[ws] = slices.Clone(slots)
	sp := h.spaceOfLocked(spaceKey{ws, d.ID}, d.TokenHash)
	if sp == nil {
		return true
	}
	for _, slot := range slices.Sorted(maps.Keys(sp.views)) {
		if watches(slots, slot) && !watches(old, slot) {
			st.ui.push(sp.views[slot])
		}
	}
	return true
}

func (h *hub) deliver(sub string, view pluginsdk.SlotView) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, sp := range h.spaces {
		if sp.sub == sub {
			h.deliverLocked(key, sp, view)
			return
		}
	}
	h.early.putView(sub, view)
}

func (h *hub) deliverLocked(key spaceKey, sp *space, view pluginsdk.SlotView) {
	if cur, ok := sp.views[view.Slot]; ok && cur.Rev >= view.Rev {
		return
	}
	sp.views[view.Slot] = view
	h.pushLocked(key, sp.token, view)
}

func (h *hub) pushLocked(key spaceKey, token string, view pluginsdk.SlotView) {
	for st := range h.streams {
		if st.of(key.device, token) && watches(st.watch[key.workspace], view.Slot) {
			st.ui.push(view)
		}
	}
}

func (h *hub) resend(key spaceKey, slots []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sp := h.spaces[key]
	if sp == nil {
		return
	}
	for _, slot := range slots {
		if view, ok := sp.views[slot]; ok {
			h.pushLocked(key, sp.token, view)
		}
	}
}

func (h *hub) unwatch(device string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	found := map[string]bool{}
	for st := range h.streams {
		if st.device != device {
			continue
		}
		for ws := range st.watch {
			found[ws] = true
		}
		clear(st.watch)
	}
	for key := range h.spaces {
		if key.device == device {
			found[key.workspace] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func (h *hub) wants(key spaceKey) (watched, presence bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.streams {
		if st.device != key.device || st.stopped() {
			continue
		}
		for _, slot := range st.watch[key.workspace] {
			watched = true
			presence = presence || !strings.HasSuffix(slot, popupSuffix)
		}
	}
	return watched, presence
}

func (h *hub) watchedBy(d device, ws, slot string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.spaceOfLocked(spaceKey{ws, d.ID}, d.TokenHash) == nil {
		return false
	}
	for st := range h.streams {
		if st.of(d.ID, d.TokenHash) && watches(st.watch[ws], slot) {
			return true
		}
	}
	return false
}

func (h *hub) sections(ws string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []string{}
	for st := range h.streams {
		for _, slot := range st.watch[ws] {
			if i := strings.LastIndex(slot, "."); i > 0 && !strings.HasSuffix(slot, popupSuffix) {
				out = append(out, slot[:i])
			}
		}
		out = append(out, st.screenSectionsLocked(ws)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (h *hub) space(key spaceKey) (space, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sp := h.spaces[key]
	if sp == nil {
		return space{}, false
	}
	return space{sub: sp.sub, token: sp.token, presence: sp.presence}, true
}

func (h *hub) spaceOfLocked(key spaceKey, token string) *space {
	if sp := h.spaces[key]; sp != nil && sp.token == token {
		return sp
	}
	return nil
}

func (h *hub) setSpace(key spaceKey, sub, token string, presence bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sp := h.spaceOfLocked(key, token)
	if sp == nil {
		sp = &space{views: map[string]pluginsdk.SlotView{}}
		h.spaces[key] = sp
	}
	sp.sub, sp.token, sp.presence = sub, token, presence
	early := h.early.views[sub]
	delete(h.early.views, sub)
	for _, slot := range slices.Sorted(maps.Keys(early)) {
		h.deliverLocked(key, sp, early[slot])
	}
}

func (h *hub) dropSpace(key spaceKey) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.spaces, key)
}

func (h *hub) beginOpen() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.early.opening++
}

func (h *hub) endOpen() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.early.opening--
	if h.early.opening == 0 {
		h.early = earlyUpdates{}
	}
}

func (e *earlyUpdates) putView(sub string, view pluginsdk.SlotView) {
	if e.opening == 0 {
		return
	}
	if e.views == nil {
		e.views = map[string]map[string]pluginsdk.SlotView{}
	}
	if e.views[sub] == nil {
		e.views[sub] = map[string]pluginsdk.SlotView{}
	}
	if cur, ok := e.views[sub][view.Slot]; !ok || cur.Rev < view.Rev {
		e.views[sub][view.Slot] = view
	}
}

func (e *earlyUpdates) putFrame(sub string, frame json.RawMessage) {
	if e.opening == 0 {
		return
	}
	if e.frames == nil {
		e.frames = map[string]json.RawMessage{}
	}
	e.frames[sub] = frame
}

func mustTree(n sdui.Node) json.RawMessage {
	raw, err := json.Marshal(n)
	if err != nil {
		panic(err)
	}
	return raw
}

func (h *hub) streamLocked(id string) *stream {
	for st := range h.streams {
		if st.id == id {
			return st
		}
	}
	return nil
}

func newUIQueue() *uiQueue {
	return &uiQueue{pending: map[string]pluginsdk.SlotView{}, ready: make(chan struct{}, 1)}
}

func (q *uiQueue) push(view pluginsdk.SlotView) {
	key := view.WorkspaceID + "\x00" + view.Slot
	q.mu.Lock()
	if _, ok := q.pending[key]; !ok {
		q.order = append(q.order, key)
	}
	q.pending[key] = view
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *uiQueue) take() []pluginsdk.SlotView {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]pluginsdk.SlotView, 0, len(q.order))
	for _, key := range q.order {
		out = append(out, q.pending[key])
	}
	q.order = nil
	clear(q.pending)
	return out
}

func validWatch(ws string, slots []string) error {
	if ws == "" {
		return &apiError{Code: codeInvalidParams, Message: "workspace is required"}
	}
	if len(slots) > maxWatchSlots {
		return &apiError{Code: codeInvalidParams, Message: "at most 64 slots"}
	}
	for _, slot := range slots {
		if !validSlot(slot) {
			return &apiError{Code: codeInvalidParams, Message: "invalid slot: " + slot}
		}
	}
	return nil
}

func validSlot(slot string) bool {
	if slot == popupPattern {
		return true
	}
	section, name, ok := strings.Cut(slot, ".")
	return ok && section != "" && name != "" && len(slot) <= maxSlotName && !strings.Contains(slot, "*")
}

func watches(patterns []string, slot string) bool {
	for _, p := range patterns {
		if p == slot || (p == popupPattern && strings.HasSuffix(slot, popupSuffix)) {
			return true
		}
	}
	return false
}

func uiSSEFrame(view pluginsdk.SlotView) []byte {
	b := make([]byte, 0, len(view.Tree)+len(view.WorkspaceID)+len(view.Slot)+64)
	b = append(b, "event: ui\ndata: {\"workspace\":"...)
	b, _ = jsontext.AppendQuote(b, view.WorkspaceID)
	b = append(b, `,"slot":`...)
	b, _ = jsontext.AppendQuote(b, view.Slot)
	b = append(b, `,"rev":`...)
	b = strconv.AppendInt(b, view.Rev, 10)
	b = append(b, `,"tree":`...)
	b, ok := appendCompact(b, view.Tree)
	if !ok {
		return nil
	}
	return append(b, "}\n\n"...)
}

func appendCompact(b []byte, raw json.RawMessage) ([]byte, bool) {
	if len(raw) == 0 {
		return append(b, "null"...), true
	}
	buf := bytes.NewBuffer(b)
	if json.Compact(buf, raw) != nil {
		return b, false
	}
	return buf.Bytes(), true
}

func streamSSEFrame(id string) string {
	data, _ := json.Marshal(streamFrame{ID: id})
	return "event: stream\ndata: " + string(data) + "\n\n"
}
