package sdui

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
)

const viewPrefix = "view"

var ErrNotOpen = errors.New("screen is not open")

type LiveKey struct {
	Workspace, Route, Params, Person, Sees string
}

type Send func(frame json.RawMessage)

type LiveStore struct {
	routes *Routes
	closed func(plugin, view string)

	mu    sync.Mutex
	open  map[LiveKey]*liveView
	views map[string]*liveView
}

type liveView struct {
	id     string
	key    LiveKey
	plugin string
	rules  nodeRules
	busy   int
	subs   []*LiveSub
}

type LiveSub struct {
	store *LiveStore
	view  *liveView
	name  string
	send  Send
	busy  bool
}

func NewLiveStore(routes *Routes, closed func(plugin, view string)) *LiveStore {
	return &LiveStore{routes: routes, closed: closed, open: map[LiveKey]*liveView{}, views: map[string]*liveView{}}
}

func (s *LiveStore) Join(def ScreenRoute, at sdui.ScreenAt, sees sdui.View, send Send) (*LiveSub, error) {
	raw, err := json.Marshal(sees)
	if err != nil {
		return nil, err
	}
	key := LiveKey{Workspace: at.Workspace, Route: at.Route, Params: sdui.ParamsKey(at.Params), Person: at.Person, Sees: string(raw)}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.open[key]
	if v == nil {
		v = &liveView{id: id.New(viewPrefix), key: key, plugin: def.Plugin, rules: s.rules(def, sees.Rights)}
		s.open[key], s.views[v.id] = v, v
	}
	sub := &LiveSub{store: s, view: v, send: send, busy: true}
	v.busy++
	v.subs = append(v.subs, sub)
	return sub, nil
}

func (l *LiveSub) View() string { return l.view.id }

func (l *LiveSub) Plugin() string { return l.view.plugin }

func (l *LiveSub) Name(name string) {
	l.store.mu.Lock()
	l.name = name
	dropped := l.store.views[l.view.id] != l.view
	l.store.mu.Unlock()
	if dropped {
		sendAll([]target{{name: name, send: l.send}}, sdui.ViewFrame{Reset: true})
	}
}

// Reset tells the client that what it holds counts no more: it asks for the screen again.
func (l *LiveSub) Reset() {
	l.store.mu.Lock()
	to := target{name: l.name, send: l.send}
	l.store.mu.Unlock()
	sendAll([]target{to}, sdui.ViewFrame{Reset: true})
}

func (l *LiveSub) CheckRows(rows []json.RawMessage) error {
	for _, raw := range rows {
		var n wireNode
		if err := json.Unmarshal(raw, &n); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidTree, err)
		}
		if n.Type == "" {
			continue
		}
		if err := l.view.rules.check(n); err != nil {
			return err
		}
	}
	return nil
}

func (l *LiveSub) CheckOpened(o sdui.ViewOpened) error {
	return l.view.rules.answer(o.Reset, o.Ops)
}

func (l *LiveSub) Opened() {
	l.store.leave(l.view, func() {
		if l.busy {
			l.busy = false
			l.view.busy--
		}
	})
}

func (l *LiveSub) Leave() {
	l.store.leave(l.view, func() {
		l.view.subs = slices.DeleteFunc(l.view.subs, func(o *LiveSub) bool { return o == l })
	})
}

func (s *LiveStore) leave(v *liveView, change func()) {
	s.mu.Lock()
	change()
	over := v.busy == 0 && len(v.subs) == 0
	if over {
		s.dropLocked(v)
	}
	s.mu.Unlock()
	if over {
		s.closed(v.plugin, v.id)
	}
}

func (s *LiveStore) dropLocked(v *liveView) {
	delete(s.views, v.id)
	if s.open[v.key] == v {
		delete(s.open, v.key)
	}
}

func (s *LiveStore) Frame(plugin string, f sdui.ViewFrame) error {
	s.mu.Lock()
	v := s.views[f.View]
	if v == nil || v.plugin != plugin {
		s.mu.Unlock()
		return ErrNotOpen
	}
	subs := named(v.subs)
	s.mu.Unlock()
	err := v.rules.ops(f.Ops)
	if err == nil && !f.Reset && len(f.Ops) == 0 {
		err = fmt.Errorf("%w: a frame needs ops or reset", ErrInvalidTree)
	}
	if err != nil {
		f.Ops, f.Marks, f.Reset = nil, nil, true
	}
	if len(subs) > 0 {
		sendAll(subs, f)
	}
	return err
}

func (s *LiveStore) Restarted(plugin string) {
	s.mu.Lock()
	var gone []*liveView
	subs := map[*liveView][]target{}
	for _, v := range s.views {
		if v.plugin == plugin {
			gone = append(gone, v)
			subs[v] = named(v.subs)
		}
	}
	for _, v := range gone {
		s.dropLocked(v)
	}
	s.mu.Unlock()
	for _, v := range gone {
		sendAll(subs[v], sdui.ViewFrame{Reset: true})
	}
}

type target struct {
	name string
	send Send
}

func named(subs []*LiveSub) []target {
	out := make([]target, 0, len(subs))
	for _, sub := range subs {
		if sub.name != "" {
			out = append(out, target{name: sub.name, send: sub.send})
		}
	}
	return out
}

type liveFrame struct {
	Epoch string          `json:"epoch"`
	Base  int64           `json:"base"`
	Rev   int64           `json:"rev"`
	Ops   json.RawMessage `json:"ops,omitempty"`
	Reset bool            `json:"reset,omitempty"`
	Marks json.RawMessage `json:"marks,omitempty"`
}

func sendAll(to []target, f sdui.ViewFrame) {
	rest, err := json.Marshal(liveFrame{Epoch: f.Epoch, Base: f.Base, Rev: f.Rev, Ops: f.Ops, Reset: f.Reset, Marks: f.Marks})
	if err != nil {
		return
	}
	for _, t := range to {
		out := make([]byte, 0, len(rest)+len(t.name)+16)
		out = append(append(append(out, `{"sub":"`...), t.name...), `",`...)
		t.send(append(out, rest[1:]...))
	}
}

type nodeRules struct {
	routes  *Routes
	rights  []string
	actions map[string]ActionDef
}

func (s *LiveStore) rules(def ScreenRoute, rights []string) nodeRules {
	return nodeRules{routes: s.routes, rights: rights, actions: def.Actions}
}

type wireNode struct {
	Type     string          `json:"type"`
	ID       string          `json:"id"`
	Right    string          `json:"right"`
	Props    json.RawMessage `json:"props"`
	On       json.RawMessage `json:"on"`
	Children []wireNode      `json:"children"`
}

func (r nodeRules) node(raw json.RawMessage) error {
	var n wireNode
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return r.check(n)
}

func (r nodeRules) check(n wireNode) error {
	if !sdui.KnownType(n.Type) || n.ID == "" {
		return fmt.Errorf("%w: node %q of type %q", ErrInvalidTree, n.ID, n.Type)
	}
	if err := errors.Join(r.right(n.Right), r.on(n.On)); err != nil {
		return fmt.Errorf("%w: node %q: %w", ErrInvalidTree, n.ID, err)
	}
	if n.Type == sdui.TypeScreen {
		if err := r.embedded(n); err != nil {
			return fmt.Errorf("%w: node %q: %w", ErrInvalidTree, n.ID, err)
		}
	}
	for _, c := range n.Children {
		if err := r.check(c); err != nil {
			return err
		}
	}
	return nil
}

func (r nodeRules) embedded(n wireNode) error {
	var at struct {
		Route  string      `json:"route"`
		Params sdui.Params `json:"params"`
	}
	if err := json.Unmarshal(n.Props, &at); err != nil {
		return err
	}
	def, ok := r.routes.Def(at.Route)
	if !ok {
		return fmt.Errorf("unknown screen %q", at.Route)
	}
	return def.CheckParams(at.Params)
}

func (r nodeRules) right(right string) error {
	if right != "" && !slices.Contains(r.rights, right) {
		return fmt.Errorf("the client has no right %q", right)
	}
	return nil
}

func (r nodeRules) on(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	return r.actionsIn(v)
}

func (r nodeRules) actionsIn(v any) error {
	switch v := v.(type) {
	case map[string]any:
		if err := r.action(v); err != nil {
			return err
		}
		for _, e := range v {
			if err := r.actionsIn(e); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range v {
			if err := r.actionsIn(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r nodeRules) action(v map[string]any) error {
	switch v["do"] {
	case sdui.DoPush, sdui.DoReplace, sdui.DoPresent:
		if route, _ := v["route"].(string); !r.routes.Known(route) {
			return fmt.Errorf("unknown screen %q", route)
		}
	case sdui.DoEvent:
		name, _ := v["action"].(string)
		def := r.actions[name]
		if v["offline"] == sdui.OfflineQueue && (def.Offline != sdui.OfflineQueue || def.Repeat == "") {
			return fmt.Errorf("action %q waits offline, so the manifest must say so and name its repeat: %s or %s", name, contract.RepeatSafe, contract.RepeatKeyed)
		}
		if secret := v["secret"] == true; secret != def.Secret {
			return fmt.Errorf("action %q takes a secret: the tree says %t, the manifest %t", name, secret, def.Secret)
		}
	}
	return nil
}

func (r nodeRules) ops(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var ops []sdui.Op
	if err := json.Unmarshal(raw, &ops); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return r.changes(ops)
}

func (r nodeRules) changes(ops []sdui.Op) error {
	for i, op := range ops {
		if err := r.change(op); err != nil {
			return fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	return nil
}

func (r nodeRules) change(op sdui.Op) error {
	if err := op.Check(); err != nil {
		return err
	}
	if op.HasNode() {
		return r.node(op.Node)
	}
	var right string
	if raw := op.Fields["right"]; len(raw) > 0 && json.Unmarshal(raw, &right) != nil {
		return fmt.Errorf("%w: right is not a string", ErrInvalidTree)
	}
	return errors.Join(r.right(right), r.on(op.Fields["on"]))
}

func (r nodeRules) answer(reset json.RawMessage, ops []sdui.Op) error {
	if len(reset) == 0 {
		return r.changes(ops)
	}
	var screen struct {
		Tree json.RawMessage `json:"tree"`
	}
	if err := json.Unmarshal(reset, &screen); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return r.node(screen.Tree)
}

func (s *LiveStore) CheckAnswer(def ScreenRoute, rights []string, a sdui.ViewAnswer) error {
	return s.rules(def, rights).answer(a.Reset, a.Ops)
}
