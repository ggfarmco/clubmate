package sdui

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
)

const (
	epochPrefix = "ep"

	screenRefused = "This section could not be shown"
)

var ErrNotOpen = errors.New("screen is not open")

type ScreenKey struct {
	Workspace, Viewer, Route, Params string
}

func NewScreenKey(workspace, viewer, route string, params sdui.Params) ScreenKey {
	return ScreenKey{Workspace: workspace, Viewer: viewer, Route: route, Params: sdui.ParamsKey(params)}
}

func (k ScreenKey) ParamsMap() sdui.Params {
	values, err := url.ParseQuery(k.Params)
	if err != nil || len(values) == 0 {
		return nil
	}
	out := make(sdui.Params, len(values))
	for name, v := range values {
		out[name] = v[0]
	}
	return out
}

type ScreenEvent struct {
	Key   ScreenKey
	Owner string
	Gen   int64
	Open  bool
}

type Rev struct {
	Epoch string `json:"epoch"`
	N     int64  `json:"rev"`
}

type OpenOpts struct {
	Owner       string
	Env         sdui.Env
	Caps        *sdui.Caps
	Have        string
	Windows     map[string]Window
	MinInterval time.Duration
	Quiet       bool
}

type ScreenStage func(*sdui.Keyed) *sdui.Keyed

type Frame struct {
	Epoch string          `json:"epoch"`
	Rev   int64           `json:"rev"`
	Base  int64           `json:"base,omitempty"`
	Hash  string          `json:"hash,omitempty"`
	Tree  json.RawMessage `json:"tree,omitempty"`
	State json.RawMessage `json:"state,omitempty"`
	Meta  json.RawMessage `json:"meta,omitempty"`
	Ops   []sdui.Op       `json:"ops,omitzero"`
	Same  bool            `json:"same,omitempty"`
	Gone  bool            `json:"gone,omitempty"`
	Stale *bool           `json:"stale,omitempty"`
	Error string          `json:"error,omitempty"`
}

type ScreenStore struct {
	mu        sync.Mutex
	epoch     string
	revs      map[ScreenKey]int64
	gens      map[ScreenKey]int64
	instances map[ScreenKey]*screenInstance
	stopped   map[string]struct{}
	dropped   map[string]struct{}

	changed   func(ScreenKey)
	lifecycle func(ScreenEvent)
	events    []ScreenEvent
	sending   bool
}

type screenContent struct {
	rev     int64
	tree    *sdui.Keyed
	state   json.RawMessage
	meta    json.RawMessage
	stale   bool
	failure string
	gone    bool
}

type screenInstance struct {
	screenContent
	key   ScreenKey
	owner string
	quiet bool
	gen   int64
	subs  map[*ScreenSub]struct{}
	views map[string]*envView
}

type envView struct {
	env   sdui.Env
	caps  *sdui.Caps
	users int

	mu       sync.Mutex
	from, to *sdui.Keyed
}

type ScreenSub struct {
	store    *ScreenStore
	inst     *screenInstance
	envKey   string
	stages   []ScreenStage
	windows  windowSet
	have     string
	interval time.Duration
	ready    chan struct{}

	sent     screenContent
	sentGen  int64
	awaiting bool
	awaited  int64
	sentAt   time.Time
	timer    *time.Timer
	ended    bool
}

func NewScreenStore() *ScreenStore {
	return &ScreenStore{
		epoch:     id.New(epochPrefix),
		revs:      map[ScreenKey]int64{},
		gens:      map[ScreenKey]int64{},
		instances: map[ScreenKey]*screenInstance{},
		stopped:   map[string]struct{}{},
		dropped:   map[string]struct{}{},
	}
}

func (s *ScreenStore) Open(key ScreenKey, opts OpenOpts) (*ScreenSub, bool) {
	envKey := envViewKey(opts.Env, opts.Caps)
	s.mu.Lock()
	defer s.mu.Unlock()
	in, found := s.instances[key]
	_, gone := s.dropped[key.Workspace]
	if !found {
		in = &screenInstance{key: key, owner: opts.Owner, quiet: opts.Quiet, subs: map[*ScreenSub]struct{}{}, views: map[string]*envView{}}
		in.gone = gone
		if !gone {
			s.instances[key] = in
			s.gens[key]++
			in.gen = s.gens[key]
			s.emitLocked(in, true)
		}
	}
	view := in.views[envKey]
	if view == nil {
		view = &envView{env: opts.Env, caps: opts.Caps}
		in.views[envKey] = view
	}
	view.users++
	sub := &ScreenSub{
		store:    s,
		inst:     in,
		envKey:   envKey,
		stages:   []ScreenStage{view.of},
		windows:  openWindows(opts.Windows),
		have:     opts.Have,
		interval: opts.MinInterval,
		ready:    make(chan struct{}, 1),
	}
	in.subs[sub] = struct{}{}
	sub.wakeLocked()
	return sub, !found && !gone
}

func (s *ScreenStore) Render(ctx context.Context, key ScreenKey, owner string, screen json.RawMessage) (Rev, error) {
	var parts struct {
		Tree  jsontext.Value `json:"tree"`
		State jsontext.Value `json:"state"`
		Meta  jsontext.Value `json:"meta"`
	}
	if err := jsonv2.Unmarshal(screen, &parts); err != nil {
		return Rev{}, fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	tree, err := sdui.IndexKeyed(parts.Tree)
	if err != nil {
		return Rev{}, fmt.Errorf("%w: %w", ErrInvalidTree, err)
	}
	return s.commit(ctx, key, owner, screenContent{tree: tree, state: json.RawMessage(parts.State), meta: json.RawMessage(parts.Meta)})
}

func (s *ScreenStore) commit(ctx context.Context, key ScreenKey, owner string, content screenContent) (Rev, error) {
	rev, err := s.replace(ctx, key, owner, content)
	if err == nil {
		s.notifyChanged(key)
	}
	return rev, err
}

func (s *ScreenStore) replace(ctx context.Context, key ScreenKey, owner string, content screenContent) (Rev, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Rev{}, err
	}
	if _, gone := s.dropped[key.Workspace]; gone {
		return Rev{}, ErrUnknownWorkspace
	}
	in := s.instances[key]
	if in == nil || in.owner != owner {
		return Rev{}, ErrNotOpen
	}
	s.revs[key]++
	content.rev = s.revs[key]
	_, content.stale = s.stopped[owner]
	in.screenContent = content
	in.wakeLocked()
	return Rev{Epoch: s.epoch, N: in.rev}, nil
}

func (s *ScreenStore) Refuse(key ScreenKey) {
	if s.fail(key) {
		s.notifyChanged(key)
	}
}

func (s *ScreenStore) ClearOwner(owner string) {
	for _, key := range s.stale(owner) {
		s.notifyChanged(key)
	}
}

func (s *ScreenStore) OnChange(fn func(ScreenKey)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = fn
}

func (s *ScreenStore) MarkRunning(owner string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, restarted := s.stopped[owner]
	delete(s.stopped, owner)
	for _, key := range s.ownedLocked(owner) {
		in := s.instances[key]
		if restarted {
			s.gens[key]++
			in.gen = s.gens[key]
		}
		s.emitLocked(in, true)
	}
}

func (s *ScreenStore) OnLifecycle(fn func(ScreenEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lifecycle = fn
}

func (s *ScreenStore) DropWorkspace(workspaceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropped[workspaceID] = struct{}{}
	for key, in := range s.instances {
		if key.Workspace == workspaceID {
			delete(s.instances, key)
			in.gone = true
			in.wakeLocked()
			s.emitLocked(in, false)
		}
	}
}

func (s *ScreenStore) OpenKeys(owner string) []ScreenKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ownedLocked(owner)
}

func (s *ScreenStore) fail(key ScreenKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.instances[key]
	if in == nil || in.tree != nil {
		return false
	}
	in.failure = screenRefused
	in.wakeLocked()
	return true
}

func (s *ScreenStore) stale(owner string) []ScreenKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped[owner] = struct{}{}
	keys := s.ownedLocked(owner)
	for _, key := range keys {
		in := s.instances[key]
		in.stale = true
		in.wakeLocked()
	}
	return keys
}

func (s *ScreenStore) notifyChanged(key ScreenKey) {
	s.mu.Lock()
	changed := s.changed
	s.mu.Unlock()
	if changed != nil {
		changed(key)
	}
}

func (s *ScreenStore) ownedLocked(owner string) []ScreenKey {
	var keys []ScreenKey
	for key, in := range s.instances {
		if in.owner == owner {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b ScreenKey) int {
		return cmp.Or(strings.Compare(a.Workspace, b.Workspace), strings.Compare(a.Route, b.Route), strings.Compare(a.Params, b.Params), strings.Compare(a.Viewer, b.Viewer))
	})
	return keys
}

func (sub *ScreenSub) Ready() <-chan struct{} {
	return sub.ready
}

func (sub *ScreenSub) Take() (Frame, bool) {
	now, windows, ok := sub.claim()
	if !ok {
		return Frame{}, false
	}
	frame, sent, sliced := sub.compose(now, windows)
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	if sub.ended {
		return Frame{}, false
	}
	sub.sent = sent
	sub.sentGen = windows.gen
	if sub.windows.gen == windows.gen {
		sub.windows.nodes = sliced
	}
	sub.sentAt = time.Now()
	return frame, true
}

func (sub *ScreenSub) Ack(rev int64) {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	if !sub.awaiting || rev != sub.awaited {
		return
	}
	sub.awaiting = false
	sub.wakeLocked()
}

func (sub *ScreenSub) Window(r WindowRequest) (more bool, err error) {
	if err := r.check(); err != nil {
		return false, err
	}
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	st, ok := sub.windows.nodes[r.Node]
	if !ok || !st.shown {
		return false, fmt.Errorf("%w: %q is not a windowed collection of this screen", ErrWindow, r.Node)
	}
	next, changed, more := st.apply(r)
	if changed {
		sub.windows = sub.windows.with(r.Node, next)
		sub.wakeLocked()
	}
	return more, nil
}

func (sub *ScreenSub) Close() {
	s := sub.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub.ended {
		return
	}
	sub.ended = true
	if sub.timer != nil {
		sub.timer.Stop()
	}
	close(sub.ready)
	in := sub.inst
	delete(in.subs, sub)
	if view := in.views[sub.envKey]; view != nil {
		if view.users--; view.users == 0 {
			delete(in.views, sub.envKey)
		}
	}
	if len(in.subs) == 0 && s.instances[in.key] == in {
		delete(s.instances, in.key)
		s.emitLocked(in, false)
	}
}

func (s *ScreenStore) emitLocked(in *screenInstance, open bool) {
	if s.lifecycle == nil || in.quiet {
		return
	}
	s.events = append(s.events, ScreenEvent{Key: in.key, Owner: in.owner, Gen: in.gen, Open: open})
	if !s.sending {
		s.sending = true
		go s.sendEvents()
	}
}

func (s *ScreenStore) sendEvents() {
	for {
		s.mu.Lock()
		batch, send := s.events, s.lifecycle
		s.events = nil
		if len(batch) == 0 || send == nil {
			s.sending = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		for _, ev := range batch {
			send(ev)
		}
	}
}

func (f Frame) AppendJSON(dst []byte) ([]byte, error) {
	dst = slices.Grow(dst, len(f.Tree)+len(f.State)+len(f.Meta)+160)
	dst = append(dst, `{"epoch":`...)
	dst, _ = jsontext.AppendQuote(dst, f.Epoch)
	dst = append(dst, `,"rev":`...)
	dst = strconv.AppendInt(dst, f.Rev, 10)
	if f.Base != 0 {
		dst = append(dst, `,"base":`...)
		dst = strconv.AppendInt(dst, f.Base, 10)
	}
	if f.Hash != "" {
		dst = append(dst, `,"hash":`...)
		dst, _ = jsontext.AppendQuote(dst, f.Hash)
	}
	dst = appendRaw(dst, `,"tree":`, f.Tree)
	dst = appendRaw(dst, `,"state":`, f.State)
	dst = appendRaw(dst, `,"meta":`, f.Meta)
	if f.Ops != nil {
		ops, err := json.Marshal(f.Ops)
		if err != nil {
			return nil, fmt.Errorf("marshal ops: %w", err)
		}
		dst = appendRaw(dst, `,"ops":`, ops)
	}
	if f.Same {
		dst = append(dst, `,"same":true`...)
	}
	if f.Gone {
		dst = append(dst, `,"gone":true`...)
	}
	if f.Stale != nil {
		dst = append(dst, `,"stale":`...)
		dst = strconv.AppendBool(dst, *f.Stale)
	}
	if f.Error != "" {
		dst = append(dst, `,"error":`...)
		dst, _ = jsontext.AppendQuote(dst, f.Error)
	}
	return append(dst, '}'), nil
}

func (in *screenInstance) wakeLocked() {
	for sub := range in.subs {
		sub.wakeLocked()
	}
}

func (sub *ScreenSub) wakeLocked() {
	if sub.ended || sub.awaiting || !sub.pendingLocked() {
		return
	}
	if wait := sub.waitLocked(); wait > 0 {
		if sub.timer == nil {
			sub.timer = time.AfterFunc(wait, sub.intervalPassed)
		}
		return
	}
	select {
	case sub.ready <- struct{}{}:
	default:
	}
}

func (sub *ScreenSub) intervalPassed() {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	sub.timer = nil
	sub.wakeLocked()
}

func (sub *ScreenSub) waitLocked() time.Duration {
	if sub.sentAt.IsZero() {
		return 0
	}
	return sub.interval - time.Since(sub.sentAt)
}

func (sub *ScreenSub) pendingLocked() bool {
	in := sub.inst
	switch {
	case in.gone:
		return !sub.sent.gone
	case in.stale != sub.sent.stale:
		return true
	case in.failure != "":
		return in.failure != sub.sent.failure
	}
	return in.tree != nil && sub.outdated(in.screenContent, sub.windows.gen)
}

func (sub *ScreenSub) outdated(now screenContent, windows int64) bool {
	return sub.sent.tree == nil || sub.sent.rev != now.rev || sub.sentGen != windows
}

func (sub *ScreenSub) claim() (screenContent, windowSet, bool) {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	if sub.ended || sub.awaiting || !sub.pendingLocked() {
		return screenContent{}, windowSet{}, false
	}
	if sub.waitLocked() > 0 {
		sub.wakeLocked()
		return screenContent{}, windowSet{}, false
	}
	sub.awaiting = true
	sub.awaited = sub.inst.rev
	return sub.inst.screenContent, sub.windows, true
}

func (sub *ScreenSub) compose(now screenContent, windows windowSet) (Frame, screenContent, map[string]windowState) {
	next, sliced := sub.sent, windows.nodes
	frame := Frame{Epoch: sub.store.epoch, Rev: now.rev}
	switch {
	case now.gone:
		frame.Gone = true
		next.gone = true
		return frame, next, sliced
	case now.failure != "":
		if now.failure != next.failure {
			frame.Error = now.failure
			next = screenContent{stale: next.stale, failure: now.failure}
		}
	case now.tree != nil && sub.outdated(now, windows.gen):
		next, sliced = sub.content(&frame, now, windows.nodes)
	}
	if now.stale != sub.sent.stale {
		frame.Stale = &now.stale
		next.stale = now.stale
	}
	return frame, next, sliced
}

func (sub *ScreenSub) content(frame *Frame, now screenContent, windows map[string]windowState) (screenContent, map[string]windowState) {
	view := now.tree
	for _, stage := range sub.stages {
		view = stage(view)
	}
	view, windows = sliceWindows(view, windows)
	frame.Hash = viewHash(view, now.state, now.meta)
	prev := sub.sent
	switch {
	case prev.tree != nil:
		frame.Base = prev.rev
		frame.Ops = sdui.Diff(prev.tree, view)
		frame.State = changedPart(prev.state, now.state)
		frame.Meta = changedPart(prev.meta, now.meta)
	case sub.have == frame.Hash:
		frame.Same = true
	default:
		frame.Tree, frame.State, frame.Meta = view.JSON(), now.state, now.meta
	}
	return screenContent{rev: now.rev, tree: view, state: now.state, meta: now.meta, stale: prev.stale}, windows
}

func (v *envView) of(tree *sdui.Keyed) *sdui.Keyed {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.from != tree {
		v.from, v.to = tree, ForEnv(tree, v.env, v.caps)
	}
	return v.to
}

func envViewKey(env sdui.Env, caps *sdui.Caps) string {
	raw, _ := json.Marshal(struct {
		Env  sdui.Env   `json:"env"`
		Caps *sdui.Caps `json:"caps"`
	}{env, caps})
	return string(raw)
}

func viewHash(view *sdui.Keyed, state, meta json.RawMessage) string {
	h := sha256.New()
	for _, part := range [][]byte{view.JSON(), state, meta} {
		h.Write(part)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func changedPart(old, cur json.RawMessage) json.RawMessage {
	switch {
	case bytes.Equal(old, cur):
		return nil
	case len(cur) == 0:
		return json.RawMessage("null")
	}
	return cur
}

func appendRaw(dst []byte, name string, value []byte) []byte {
	if len(value) == 0 {
		return dst
	}
	return append(append(dst, name...), value...)
}
