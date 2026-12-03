package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	ui2Version       = 2
	maxStreamScreens = 32
	maxDeviceScreens = 64
	maxAppUIEntries  = 64
	phoneMinInterval = 100
	appScope         = "app"
	screenErrorText  = "This section could not be shown"
)

type ui2Info struct {
	V      int               `json:"v"`
	Routes []json.RawMessage `json:"routes"`
}

type phoneUI struct {
	V       int            `json:"v"`
	Nodes   map[string]int `json:"nodes,omitempty"`
	Expr    int            `json:"expr,omitempty"`
	Fns     map[string]int `json:"fns,omitempty"`
	Natives []string       `json:"natives,omitempty"`
	Ops     []string       `json:"ops,omitempty"`
}

type screenCaps struct {
	Nodes map[string]int `json:"nodes,omitempty"`
	Expr  int            `json:"expr,omitempty"`
	Fns   map[string]int `json:"fns,omitempty"`
}

type routeInfo struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
}

type uiOpenRequest struct {
	Stream    string          `json:"stream"`
	SID       string          `json:"sid"`
	Workspace string          `json:"workspace"`
	Route     string          `json:"route"`
	Params    sdui.Params     `json:"params"`
	Env       sdui.Env        `json:"env"`
	Have      string          `json:"have"`
	Windows   json.RawMessage `json:"windows"`
}

type uiCloseRequest struct {
	Stream string `json:"stream"`
	SID    string `json:"sid"`
}

type uiActRequest struct {
	Workspace string          `json:"workspace"`
	Route     string          `json:"route"`
	Params    sdui.Params     `json:"params"`
	NodeID    string          `json:"nodeId"`
	Action    string          `json:"action"`
	Value     json.RawMessage `json:"value"`
	RequestID string          `json:"requestId"`
}

type uiActCall struct {
	WorkspaceID string          `json:"workspaceId"`
	Route       string          `json:"route"`
	Params      sdui.Params     `json:"params,omitempty"`
	NodeID      string          `json:"nodeId,omitempty"`
	Action      string          `json:"action"`
	Value       json.RawMessage `json:"value,omitempty"`
	RequestID   string          `json:"requestId,omitempty"`
	Device      string          `json:"device,omitempty"`
}

type windowRange struct {
	Node   string          `json:"node"`
	Before int             `json:"before,omitempty"`
	After  int             `json:"after,omitempty"`
	Tail   bool            `json:"tail,omitempty"`
	Trim   json.RawMessage `json:"trim,omitempty"`
}

type uiWindowRequest struct {
	Stream string `json:"stream"`
	SID    string `json:"sid"`
	windowRange
}

type uiWindowCall struct {
	Subscription string `json:"subscription"`
	windowRange
}

type phoneScreen struct {
	sub       string
	workspace string
	route     string
}

type screenSlot struct {
	st  *stream
	sid string
}

type screenFrame struct {
	sid   string
	sub   string
	frame json.RawMessage
}

type frameQueue struct {
	mu      sync.Mutex
	order   []string
	pending map[string]screenFrame
	ready   chan struct{}
}

type orphanFrames struct {
	opening int
	frames  map[string]json.RawMessage
}

type screenError struct {
	SID   string `json:"sid"`
	Error string `json:"error"`
}

func (s *server) ui2(ctx context.Context) *ui2Info {
	all, err := s.backend.UIScreens(ctx)
	if err != nil {
		logf("list screens for hello: %v", err)
		return nil
	}
	routes := make([]json.RawMessage, 0, len(all))
	for _, raw := range all {
		var r routeInfo
		if json.Unmarshal(raw, &r) == nil && r.Scope != appScope {
			routes = append(routes, raw)
		}
	}
	return &ui2Info{V: ui2Version, Routes: routes}
}

func (s *server) uiOpen(ctx context.Context, d device, p uiOpenRequest) error {
	if !validRequestID(p.SID) {
		return &apiError{Code: codeInvalidParams, Message: "sid must be at most 64 letters, digits, '-' or '_'"}
	}
	if err := s.phoneRoute(ctx, p.Workspace, p.Route); err != nil {
		return err
	}
	if err := s.hub.screenRoom(d.ID, p.Stream, p.SID); err != nil {
		return err
	}
	s.hub.beginOpen()
	defer s.hub.endOpen()
	sub, err := s.backend.UIOpen(ctx, pluginsdk.UIOpen{
		WorkspaceID: p.Workspace,
		Route:       p.Route,
		Params:      p.Params,
		Env:         p.Env,
		Caps:        phoneCaps(d.App),
		Have:        p.Have,
		Windows:     p.Windows,
		MinInterval: phoneMinInterval,
	})
	if err != nil {
		return err
	}
	old, err := s.hub.addScreen(d.ID, p.Stream, p.SID, phoneScreen{sub: sub, workspace: p.Workspace, route: p.Route})
	if err != nil {
		s.closeScreens(ctx, []phoneScreen{{sub: sub, workspace: p.Workspace}})
		return err
	}
	spaces := []string{p.Workspace}
	if old != nil {
		s.closeScreens(ctx, []phoneScreen{*old})
		if old.workspace != p.Workspace {
			spaces = append(spaces, old.workspace)
		}
	}
	s.announceScreens(spaces...)
	return nil
}

func (s *server) uiClose(ctx context.Context, d device, p uiCloseRequest) error {
	scr, err := s.hub.removeScreen(d.ID, p.Stream, p.SID)
	if err != nil || scr == nil {
		return err
	}
	s.closeScreens(ctx, []phoneScreen{*scr})
	s.announceScreens(scr.workspace)
	return nil
}

func (s *server) uiAct(ctx context.Context, d device, p uiActRequest) (json.RawMessage, error) {
	if p.Action == "" {
		return nil, &apiError{Code: codeInvalidParams, Message: "action is required"}
	}
	if err := s.phoneRoute(ctx, p.Workspace, p.Route); err != nil {
		return nil, err
	}
	call := uiActCall{WorkspaceID: p.Workspace, Route: p.Route, Params: p.Params, NodeID: p.NodeID, Action: p.Action, Value: p.Value, RequestID: p.RequestID, Device: d.ID}
	if p.RequestID == "" {
		return s.sendUIAct(ctx, call)
	}
	if !validRequestID(p.RequestID) {
		return nil, &apiError{Code: codeInvalidParams, Message: "requestId must be at most 64 letters, digits, '-' or '_'"}
	}
	return s.requests.do(ctx, p.RequestID, func(ctx context.Context) (json.RawMessage, error) {
		return s.sendUIAct(ctx, call)
	})
}

func (s *server) sendUIAct(ctx context.Context, call uiActCall) (json.RawMessage, error) {
	out, err := s.backend.UIAct(ctx, call)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return out, nil
}

func (s *server) uiWindow(ctx context.Context, d device, p uiWindowRequest) (json.RawMessage, error) {
	sub, err := s.hub.screenSub(d.ID, p.Stream, p.SID)
	if err != nil {
		return nil, err
	}
	return s.backend.UIWindow(ctx, uiWindowCall{Subscription: sub, windowRange: p.windowRange})
}

func (s *server) uiFrame(f pluginsdk.UIFrame) {
	s.hub.deliverFrame(f.Subscription, f.Frame)
}

func (s *server) ackFrame(ctx context.Context, f screenFrame, rev int64) {
	if err := s.backend.UIFrameAck(ctx, f.sub, rev); err != nil {
		logf("ack screen frame %s: %v", f.sub, err)
	}
}

func (s *server) dropBrokenScreen(ctx context.Context, st *stream, f screenFrame) (string, bool) {
	logf("close screen %s: its frame has no rev or is not a JSON object", f.sub)
	scr, ok := s.hub.removeSub(st, f.sub)
	if !ok {
		return "", false
	}
	s.closeScreens(ctx, []phoneScreen{scr})
	s.announceScreens(scr.workspace)
	data, _ := json.Marshal(screenError{SID: f.sid, Error: screenErrorText})
	return "event: ui2\ndata: " + string(data) + "\n\n", true
}

func (s *server) closeScreens(ctx context.Context, screens []phoneScreen) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unwatchTimeout)
	defer cancel()
	for _, scr := range screens {
		if err := s.backend.UIClose(ctx, scr.sub); err != nil {
			logf("close screen %s: %v", scr.sub, err)
		}
	}
}

func (s *server) announceScreens(workspaces ...string) {
	s.uiMu.Lock()
	defer s.uiMu.Unlock()
	for _, ws := range workspaces {
		s.announce(ws)
	}
}

func (s *server) phoneRoute(ctx context.Context, ws, route string) error {
	if ws == "" {
		return &apiError{Code: codeInvalidParams, Message: "workspace is required"}
	}
	all, err := s.backend.UIScreens(ctx)
	if err != nil {
		return err
	}
	for _, raw := range all {
		var r routeInfo
		if json.Unmarshal(raw, &r) != nil || r.ID != route {
			continue
		}
		if r.Scope == appScope {
			return &apiError{Code: codeNotAllowed, Message: fmt.Sprintf("screen %q is app-scope; the phone shows only workspace screens", route)}
		}
		return nil
	}
	return &apiError{Code: codeInvalidParams, Message: fmt.Sprintf("unknown screen: %q", route)}
}

func (h *hub) screenRoom(device, id, sid string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.deviceStreamLocked(device, id)
	if err != nil {
		return err
	}
	return h.roomLocked(st, sid)
}

func (h *hub) addScreen(device, id, sid string, scr phoneScreen) (*phoneScreen, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.deviceStreamLocked(device, id)
	if err != nil {
		return nil, err
	}
	if err := h.roomLocked(st, sid); err != nil {
		return nil, err
	}
	old, replaced := st.screens[sid]
	if replaced {
		delete(h.subs, old.sub)
		st.ui2.drop(sid)
	}
	st.screens[sid] = scr
	h.subs[scr.sub] = screenSlot{st: st, sid: sid}
	if frame, ok := h.orphans.take(scr.sub); ok {
		st.ui2.push(screenFrame{sid: sid, sub: scr.sub, frame: frame})
	}
	if replaced {
		return &old, nil
	}
	return nil, nil
}

func (h *hub) removeScreen(device, id, sid string) (*phoneScreen, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.deviceStreamLocked(device, id)
	if err != nil {
		return nil, err
	}
	scr, ok := st.screens[sid]
	if !ok {
		return nil, nil
	}
	delete(st.screens, sid)
	delete(h.subs, scr.sub)
	st.ui2.drop(sid)
	return &scr, nil
}

func (h *hub) removeSub(st *stream, sub string) (phoneScreen, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	slot, ok := h.subs[sub]
	if !ok || slot.st != st {
		return phoneScreen{}, false
	}
	scr := st.screens[slot.sid]
	delete(st.screens, slot.sid)
	delete(h.subs, sub)
	st.ui2.drop(slot.sid)
	return scr, true
}

func (h *hub) beginOpen() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.orphans.opening++
}

func (h *hub) endOpen() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.orphans.opening--
	if h.orphans.opening == 0 {
		clear(h.orphans.frames)
	}
}

func (h *hub) screenSub(device, id, sid string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.deviceStreamLocked(device, id)
	if err != nil {
		return "", err
	}
	scr, ok := st.screens[sid]
	if !ok {
		return "", &apiError{Code: codeInvalidParams, Message: "unknown screen: " + sid}
	}
	return scr.sub, nil
}

func (h *hub) deliverFrame(sub string, frame json.RawMessage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	slot, ok := h.subs[sub]
	if !ok {
		h.orphans.put(sub, frame)
		return
	}
	slot.st.ui2.push(screenFrame{sid: slot.sid, sub: sub, frame: frame})
}

func (h *hub) dropScreensLocked(st *stream) []phoneScreen {
	out := make([]phoneScreen, 0, len(st.screens))
	for _, sid := range slices.Sorted(maps.Keys(st.screens)) {
		scr := st.screens[sid]
		delete(h.subs, scr.sub)
		out = append(out, scr)
	}
	clear(st.screens)
	return out
}

func (h *hub) deviceStreamLocked(device, id string) (*stream, error) {
	st := h.streamLocked(id)
	if st == nil || st.device != device {
		return nil, &apiError{Code: codeInvalidParams, Message: "unknown event stream: " + id}
	}
	return st, nil
}

func (h *hub) roomLocked(st *stream, sid string) error {
	if _, ok := st.screens[sid]; ok {
		return nil
	}
	if len(st.screens) >= maxStreamScreens {
		return &apiError{Code: codeInvalidParams, Message: fmt.Sprintf("a stream keeps at most %d open screens", maxStreamScreens)}
	}
	open := 0
	for other := range h.streams {
		if other.device == st.device {
			open += len(other.screens)
		}
	}
	if open >= maxDeviceScreens {
		return &apiError{Code: codeInvalidParams, Message: fmt.Sprintf("a device keeps at most %d open screens", maxDeviceScreens)}
	}
	return nil
}

func (st *stream) screenSectionsLocked(ws string) []string {
	var out []string
	for _, scr := range st.screens {
		if i := strings.LastIndex(scr.route, "."); scr.workspace == ws && i > 0 {
			out = append(out, scr.route[:i])
		}
	}
	return out
}

func newFrameQueue() *frameQueue {
	return &frameQueue{pending: map[string]screenFrame{}, ready: make(chan struct{}, 1)}
}

func (q *frameQueue) push(f screenFrame) {
	q.mu.Lock()
	if _, ok := q.pending[f.sid]; !ok {
		q.order = append(q.order, f.sid)
	}
	q.pending[f.sid] = f
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *frameQueue) drop(sid string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.pending[sid]; !ok {
		return
	}
	delete(q.pending, sid)
	q.order = slices.DeleteFunc(q.order, func(s string) bool { return s == sid })
}

func (q *frameQueue) take() []screenFrame {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]screenFrame, 0, len(q.order))
	for _, sid := range q.order {
		out = append(out, q.pending[sid])
	}
	q.order = nil
	clear(q.pending)
	return out
}

func (o *orphanFrames) put(sub string, frame json.RawMessage) {
	if o.opening == 0 {
		return
	}
	if o.frames == nil {
		o.frames = map[string]json.RawMessage{}
	}
	o.frames[sub] = frame
}

func (o *orphanFrames) take(sub string) (json.RawMessage, bool) {
	frame, ok := o.frames[sub]
	if ok {
		delete(o.frames, sub)
	}
	return frame, ok
}

func phoneCaps(app *phoneApp) json.RawMessage {
	if app == nil || app.UI == nil {
		return nil
	}
	raw, err := json.Marshal(screenCaps{Nodes: app.UI.Nodes, Expr: app.UI.Expr, Fns: app.UI.Fns})
	if err != nil {
		return nil
	}
	return raw
}

func validPhoneUI(ui *phoneUI) bool {
	if ui == nil {
		return true
	}
	return validUIMap(ui.Nodes) && validUIMap(ui.Fns) && validUIList(ui.Natives) && validUIList(ui.Ops)
}

func validUIMap(m map[string]int) bool {
	if len(m) > maxAppUIEntries {
		return false
	}
	for k := range m {
		if len(k) > maxDeviceField {
			return false
		}
	}
	return true
}

func validUIList(list []string) bool {
	return len(list) <= maxAppUIEntries && !slices.ContainsFunc(list, func(s string) bool { return len(s) > maxDeviceField })
}

func samePhoneUI(a, b *phoneUI) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.V == b.V && a.Expr == b.Expr && maps.Equal(a.Nodes, b.Nodes) && maps.Equal(a.Fns, b.Fns) && slices.Equal(a.Natives, b.Natives) && slices.Equal(a.Ops, b.Ops)
}

func frameRev(frame json.RawMessage) (int64, bool) {
	dec := jsontext.NewDecoder(bytes.NewReader(frame))
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return 0, false
	}
	for dec.PeekKind() == '"' {
		name, err := dec.ReadToken()
		if err != nil {
			return 0, false
		}
		if name.String() != "rev" {
			if dec.SkipValue() != nil {
				return 0, false
			}
			continue
		}
		v, err := dec.ReadToken()
		if err != nil || v.Kind() != '0' {
			return 0, false
		}
		rev, err := v.Int()
		return rev, err == nil
	}
	return 0, false
}

func ui2SSEFrame(f screenFrame) (string, bool) {
	body := bytes.TrimSpace(f.frame)
	if bytes.ContainsAny(body, "\r\n") {
		var buf bytes.Buffer
		if json.Compact(&buf, body) != nil {
			return "", false
		}
		body = buf.Bytes()
	}
	if len(body) < 2 || body[0] != '{' || body[len(body)-1] != '}' {
		return "", false
	}
	inner := bytes.TrimSpace(body[1 : len(body)-1])
	b := make([]byte, 0, len(inner)+len(f.sid)+32)
	b = append(b, "event: ui2\ndata: {\"sid\":"...)
	b, _ = jsontext.AppendQuote(b, f.sid)
	if len(inner) > 0 {
		b = append(b, ',')
		b = append(b, inner...)
	}
	b = append(b, "}\n\n"...)
	return string(b), true
}
