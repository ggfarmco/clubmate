package sdui

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"clubmate/pkg/sdui"
)

var (
	ErrUnknownWorkspace = errors.New("unknown workspace")
	ErrStaleBase        = errors.New("delta base is not the slot's current rev")
)

const refusalShown = 200

type SlotView struct {
	WorkspaceID string          `json:"workspaceId"`
	Slot        string          `json:"slot"`
	Owner       string          `json:"owner"`
	Rev         int64           `json:"rev"`
	Tree        json.RawMessage `json:"tree,omitempty"`
	Base        int64           `json:"base,omitempty"`
	Delta       json.RawMessage `json:"delta,omitempty"`
	Removed     bool            `json:"removed,omitempty"`

	index *sdui.TreeIndex
}

type slotKey struct {
	workspace, slot string
}

type Store struct {
	mu    sync.Mutex
	slots map[slotKey]SlotView
	revs  map[slotKey]int64
	subs  map[*Subscription]struct{}
	empty json.RawMessage

	dropped map[string]struct{}
	faults  atomic.Pointer[map[string]func() error]
	onPut   func(SlotView)
	onWatch func(workspaceID string)
}

type Subscription struct {
	store     *Store
	workspace string
	ready     chan struct{}
	pending   []SlotView
	ended     bool
}

func NewStore() *Store {
	return &Store{
		slots: map[slotKey]SlotView{},
		revs:  map[slotKey]int64{},
		subs:  map[*Subscription]struct{}{},
		empty: json.RawMessage(`{"type":"empty","props":{"text":""}}`),

		dropped: map[string]struct{}{},
	}
}

func (s *Store) OnRender(slot string, fn func() error) (remove func()) {
	s.setFault(slot, fn)
	return func() { s.setFault(slot, nil) }
}

func (s *Store) OnPut(fn func(SlotView)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onPut = fn
}

func (s *Store) OnWatch(fn func(workspaceID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onWatch = fn
}

func (s *Store) setFault(slot string, fn func() error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[string]func() error{}
	if cur := s.faults.Load(); cur != nil {
		maps.Copy(next, *cur)
	}
	if fn == nil {
		delete(next, slot)
	} else {
		next[slot] = fn
	}
	if len(next) == 0 {
		s.faults.Store(nil)
		return
	}
	s.faults.Store(&next)
}

func (s *Store) fault(slot string) error {
	faults := s.faults.Load()
	if faults == nil {
		return nil
	}
	if fn := (*faults)[slot]; fn != nil {
		return fn()
	}
	return nil
}

func (s *Store) Render(ctx context.Context, workspaceID, slot, owner string, n sdui.Node) (int64, error) {
	if err := s.fault(slot); err != nil {
		return 0, err
	}
	if err := Validate(n); err != nil {
		return s.refuse(ctx, workspaceID, slot, owner, err)
	}
	tree, err := json.Marshal(n)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return s.put(ctx, SlotView{WorkspaceID: workspaceID, Slot: slot, Owner: owner, Tree: tree, index: indexOrNil(tree)}, 0)
}

func (s *Store) RenderJSON(ctx context.Context, workspaceID, slot, owner string, tree json.RawMessage) (int64, error) {
	if err := s.fault(slot); err != nil {
		return 0, err
	}
	return s.renderJSON(ctx, SlotView{WorkspaceID: workspaceID, Slot: slot, Owner: owner, Tree: tree}, 0)
}

func (s *Store) RenderDelta(ctx context.Context, workspaceID, slot, owner string, base int64, delta json.RawMessage) (int64, error) {
	if err := s.fault(slot); err != nil {
		return 0, err
	}
	s.mu.Lock()
	cur, ok := s.slots[slotKey{workspaceID, slot}]
	s.mu.Unlock()
	if !ok || cur.Rev != base || cur.Owner != owner || cur.index == nil {
		return 0, ErrStaleBase
	}
	tree, err := cur.index.Resolve(delta)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return s.renderJSON(ctx, SlotView{WorkspaceID: workspaceID, Slot: slot, Owner: owner, Tree: tree}, base)
}

func (s *Store) renderJSON(ctx context.Context, view SlotView, base int64) (int64, error) {
	var n sdui.Node
	if err := jsonv2.Unmarshal(view.Tree, &n, jsonv2.RejectUnknownMembers(true)); err != nil {
		return s.refuse(ctx, view.WorkspaceID, view.Slot, view.Owner, fmt.Errorf("%w: %v", ErrInvalidTree, err))
	}
	if err := Validate(n); err != nil {
		return s.refuse(ctx, view.WorkspaceID, view.Slot, view.Owner, err)
	}
	if bytes.IndexByte(view.Tree, '\n') >= 0 {
		var buf bytes.Buffer
		if err := json.Compact(&buf, view.Tree); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidTree, err)
		}
		view.Tree = buf.Bytes()
	}
	view.index = indexOrNil(view.Tree)
	return s.put(ctx, view, base)
}

func (s *Store) refuse(ctx context.Context, workspaceID, slot, owner string, cause error) (int64, error) {
	tree, err := json.Marshal(sdui.EmptyState(clipRefusal(cause.Error()), sdui.EmptyProps{Title: "This section could not be shown"}))
	if err != nil {
		return 0, cause
	}
	s.showUnlessShown(ctx, SlotView{WorkspaceID: workspaceID, Slot: slot, Owner: owner, Tree: tree, index: indexOrNil(tree)})
	return 0, cause
}

func (s *Store) showUnlessShown(ctx context.Context, view SlotView) {
	s.mu.Lock()
	_, shown := s.slots[slotKey{view.WorkspaceID, view.Slot}]
	var err error
	if !shown {
		view.Rev, err = s.putLocked(ctx, view, 0)
	}
	hook := s.onPut
	s.mu.Unlock()
	if !shown && err == nil && hook != nil {
		hook(view)
	}
}

func clipRefusal(text string) string {
	text, _, _ = strings.Cut(text, "\n")
	if r := []rune(text); len(r) > refusalShown {
		return string(r[:refusalShown-1]) + "…"
	}
	return text
}

func (s *Store) put(ctx context.Context, view SlotView, base int64) (int64, error) {
	s.mu.Lock()
	rev, err := s.putLocked(ctx, view, base)
	hook := s.onPut
	s.mu.Unlock()
	if err == nil && hook != nil {
		view.Rev = rev
		hook(view)
	}
	return rev, err
}

func (s *Store) putLocked(ctx context.Context, view SlotView, base int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if _, gone := s.dropped[view.WorkspaceID]; gone {
		return 0, ErrUnknownWorkspace
	}
	key := slotKey{view.WorkspaceID, view.Slot}
	if base > 0 && s.revs[key] != base {
		return 0, ErrStaleBase
	}
	s.revs[key]++
	view.Rev = s.revs[key]
	s.slots[key] = view
	s.notifyLocked(view)
	return view.Rev, nil
}

func (s *Store) Get(workspaceID string) []SlotView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewsLocked(workspaceID)
}

func (s *Store) View(workspaceID, slot string) (SlotView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	view, ok := s.slots[slotKey{workspaceID, slot}]
	return view, ok
}

func (s *Store) Watched(workspaceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.watchersLocked(workspaceID) > 0
}

func (s *Store) ClearOwner(owner string) {
	s.clear(func(_ slotKey, view SlotView) bool { return view.Owner == owner })
}

func (s *Store) Drop(workspaceID, slot string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := slotKey{workspaceID, slot}
	view, ok := s.slots[key]
	if !ok {
		return false
	}
	delete(s.slots, key)
	s.revs[key]++
	s.notifyLocked(SlotView{WorkspaceID: workspaceID, Slot: slot, Owner: view.Owner, Rev: s.revs[key], Removed: true})
	return true
}

func (s *Store) isDropped(workspaceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, gone := s.dropped[workspaceID]
	return gone
}

func (s *Store) DropWorkspace(workspaceID string) {
	s.mu.Lock()
	s.dropped[workspaceID] = struct{}{}
	s.mu.Unlock()
	s.clear(func(key slotKey, _ SlotView) bool { return key.workspace == workspaceID })
}

func (s *Store) Subscribe(workspaceID string) (*Subscription, error) {
	sub, hook := s.subscribe(workspaceID)
	if hook != nil {
		hook(workspaceID)
	}
	return sub, nil
}

func (s *Store) subscribe(workspaceID string) (*Subscription, func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := &Subscription{store: s, workspace: workspaceID, ready: make(chan struct{}, 1)}
	s.subs[sub] = struct{}{}
	for _, view := range s.viewsLocked(workspaceID) {
		sub.pushLocked(view)
	}
	if s.watchersLocked(workspaceID) > 1 {
		return sub, nil
	}
	return sub, s.onWatch
}

func (v SlotView) AppendJSON(dst []byte) []byte {
	dst = slices.Grow(dst, len(v.Tree)+len(v.Delta)+len(v.WorkspaceID)+len(v.Slot)+len(v.Owner)+96)
	dst = append(dst, `{"workspaceId":`...)
	dst, _ = jsontext.AppendQuote(dst, v.WorkspaceID)
	dst = append(dst, `,"slot":`...)
	dst, _ = jsontext.AppendQuote(dst, v.Slot)
	dst = append(dst, `,"owner":`...)
	dst, _ = jsontext.AppendQuote(dst, v.Owner)
	dst = append(dst, `,"rev":`...)
	dst = strconv.AppendInt(dst, v.Rev, 10)
	if v.Removed {
		return append(dst, `,"tree":null,"removed":true}`...)
	}
	if len(v.Delta) > 0 {
		dst = append(dst, `,"base":`...)
		dst = strconv.AppendInt(dst, v.Base, 10)
		dst = append(dst, `,"delta":`...)
		return append(append(dst, v.Delta...), '}')
	}
	dst = append(dst, `,"tree":`...)
	if len(v.Tree) == 0 {
		dst = append(dst, "null"...)
	} else {
		dst = append(dst, v.Tree...)
	}
	return append(dst, '}')
}

func (v SlotView) Node() (sdui.Node, error) {
	var n sdui.Node
	err := json.Unmarshal(v.Tree, &n)
	return n, err
}

func (sub *Subscription) Ready() <-chan struct{} {
	return sub.ready
}

func (sub *Subscription) Take() ([]SlotView, bool) {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	if sub.ended {
		return nil, false
	}
	views := sub.pending
	sub.pending = nil
	return views, true
}

func (sub *Subscription) Close() {
	if hook := sub.end(); hook != nil {
		hook(sub.workspace)
	}
}

func (sub *Subscription) end() func(string) {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	if sub.ended {
		return nil
	}
	sub.ended = true
	sub.pending = nil
	delete(sub.store.subs, sub)
	close(sub.ready)
	if sub.store.watchersLocked(sub.workspace) > 0 {
		return nil
	}
	return sub.store.onWatch
}

func (s *Store) clear(match func(slotKey, SlotView) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cleared []SlotView
	for key, view := range s.slots {
		if !match(key, view) {
			continue
		}
		delete(s.slots, key)
		s.revs[key]++
		cleared = append(cleared, SlotView{
			WorkspaceID: key.workspace,
			Slot:        key.slot,
			Owner:       view.Owner,
			Rev:         s.revs[key],
			Tree:        s.empty,
		})
	}
	slices.SortFunc(cleared, func(a, b SlotView) int {
		return strings.Compare(a.WorkspaceID+"\x00"+a.Slot, b.WorkspaceID+"\x00"+b.Slot)
	})
	for _, view := range cleared {
		s.notifyLocked(view)
	}
}

func (s *Store) watchersLocked(workspaceID string) int {
	n := 0
	for sub := range s.subs {
		if sub.workspace == workspaceID {
			n++
		}
	}
	return n
}

func (s *Store) viewsLocked(workspaceID string) []SlotView {
	views := []SlotView{}
	for key, view := range s.slots {
		if key.workspace == workspaceID {
			views = append(views, view)
		}
	}
	slices.SortFunc(views, func(a, b SlotView) int { return strings.Compare(a.Slot, b.Slot) })
	return views
}

func (s *Store) notifyLocked(view SlotView) {
	for sub := range s.subs {
		if sub.workspace == view.WorkspaceID {
			sub.pushLocked(view)
		}
	}
}

func (sub *Subscription) pushLocked(view SlotView) {
	sub.pending = slices.DeleteFunc(sub.pending, func(v SlotView) bool { return v.Slot == view.Slot })
	sub.pending = append(sub.pending, view)
	select {
	case sub.ready <- struct{}{}:
	default:
	}
}

func indexOrNil(tree []byte) *sdui.TreeIndex {
	ix, err := sdui.IndexTree(tree)
	if err != nil {
		return nil
	}
	return ix
}
