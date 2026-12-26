package sdui

import (
	"encoding/json"
	"maps"
	"slices"
)

const (
	missingNodeText = "Open on the Mac"
	fieldRight      = "right"
)

type newerNode struct {
	Type     string                     `json:"type"`
	Props    map[string]json.RawMessage `json:"props"`
	Children []json.RawMessage          `json:"children,omitempty"`
}

func ForEnv(k *Keyed, env Env, caps *Caps) *Keyed {
	return prune(k, pruner{env: env, caps: caps})
}

type View struct {
	Env    Env      `json:"env"`
	Caps   *Caps    `json:"caps,omitempty"`
	Rights []string `json:"rights"`
}

func (v View) Of(k *Keyed) *Keyed {
	return prune(k, pruner{env: v.Env, caps: v.Caps, rights: v.Rights, guarded: true})
}

func ForLegacy(k *Keyed, env Env) *Keyed {
	return prune(k, pruner{env: env, slot: true})
}

func prune(k *Keyed, p pruner) *Keyed {
	p.tree, p.gone = k, map[string]string{}
	k.Walk(p.visit)
	if len(p.removes) == 0 && len(p.swaps) == 0 && len(p.sets) == 0 {
		return k
	}
	out, err := Apply(k, p.ops())
	if err != nil {
		return k
	}
	return out
}

type swap struct {
	id, parent, next string
	node             json.RawMessage
}

type pruner struct {
	tree    *Keyed
	env     Env
	caps    *Caps
	slot    bool
	rights  []string
	guarded bool
	gone    map[string]string
	removes []string
	swaps   []swap
	sets    []Op
}

func (p *pruner) ops() []Op {
	ops := make([]Op, 0, len(p.removes)+2*len(p.swaps)+len(p.sets))
	for _, id := range p.removes {
		ops = append(ops, Op{Op: "remove", ID: id})
	}
	for _, s := range p.swaps {
		ops = append(ops, Op{Op: "remove", ID: s.id})
	}
	for _, s := range slices.Backward(p.swaps) {
		ops = append(ops, Op{Op: "insert", Parent: s.parent, Before: p.survivor(s.next), Node: s.node})
	}
	return append(ops, p.sets...)
}

func (p *pruner) survivor(id string) string {
	for id != "" {
		next, removed := p.gone[id]
		if !removed {
			break
		}
		id = next
	}
	return id
}

func (p *pruner) inner() pruner {
	return pruner{env: p.env, caps: p.caps, slot: p.slot, rights: p.rights, guarded: p.guarded}
}

func (p *pruner) mayGet(n KeyedNode) bool {
	raw := n.Fields[fieldRight]
	if !p.guarded || len(raw) == 0 {
		return true
	}
	var right string
	return json.Unmarshal(raw, &right) == nil && slices.Contains(p.rights, right)
}

func (p *pruner) visit(n KeyedNode) bool {
	if n.Parent != "" && !(p.mayGet(n) && p.whenMatches(n.Fields["when"])) {
		p.removes = append(p.removes, n.ID)
		p.gone[n.ID] = n.Next
		return false
	}
	if older, ok := p.olderForm(n); ok {
		p.swap(n, older)
		return false
	}
	if p.caps != nil {
		if !p.knownType(n.Type) {
			p.swap(n, n.Fields["fallback"])
			return false
		}
		if fb, ok := p.showIfFallback(n); ok {
			p.swap(n, fb)
			return false
		}
	}
	p.tidy(n)
	return true
}

func (p *pruner) olderForm(n KeyedNode) (json.RawMessage, bool) {
	if !p.slot || !AfterStore(n.Type) {
		return nil, false
	}
	var older map[string]json.RawMessage
	var props map[string]json.RawMessage
	if json.Unmarshal(n.Fields["fallback"], &older) != nil || older == nil {
		return nil, false
	}
	if raw := older["props"]; len(raw) > 0 && json.Unmarshal(raw, &props) != nil {
		return nil, false
	}
	props = ensure(props)
	children := p.tree.ChildrenJSON(n.ID)
	for i, c := range children {
		if k, err := IndexKeyed(c); err == nil {
			children[i] = prune(k, p.inner()).JSONWithoutAutoIDs()
		}
	}
	var err error
	if props[NewerProp], err = json.Marshal(newerNode{Type: n.Type, Props: ensure(n.Props), Children: children}); err != nil {
		return nil, false
	}
	if older["props"], err = json.Marshal(props); err != nil {
		return nil, false
	}
	out, err := json.Marshal(older)
	return out, err == nil
}

func (p *pruner) knownType(typ string) bool {
	sp, ok := catalog[typ]
	return ok && p.caps.Nodes[typ] >= sp.version
}

func (p *pruner) whenMatches(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var w When
	if json.Unmarshal(raw, &w) != nil {
		return true
	}
	return (w.Width == "" || w.Width == p.env.Width) && (w.Input == "" || w.Input == p.env.Input)
}

func (p *pruner) showIfFallback(n KeyedNode) (json.RawMessage, bool) {
	raw := n.Fields["showIf"]
	if len(raw) == 0 || p.supported(raw) {
		return nil, false
	}
	fb := n.Fields["fallback"]
	return fb, len(fb) > 0
}

func (p *pruner) supported(ast json.RawMessage) bool {
	c, err := DecodeExpr(ast)
	if err != nil || p.caps.Expr < ExprOps {
		return false
	}
	for name, version := range c.Uses() {
		if p.caps.Fns[name] < version {
			return false
		}
	}
	return true
}

func (p *pruner) swap(n KeyedNode, fallback json.RawMessage) {
	repl, authored := replacement(n.ID, fallback)
	if authored {
		if k, err := IndexKeyed(repl); err == nil {
			repl = prune(k, p.inner()).JSON()
		}
	}
	p.swaps = append(p.swaps, swap{id: n.ID, parent: n.Parent, next: n.Next, node: repl})
}

func replacement(id string, fallback json.RawMessage) (json.RawMessage, bool) {
	var node map[string]json.RawMessage
	authored := len(fallback) > 0 && json.Unmarshal(fallback, &node) == nil && node != nil
	if !authored {
		node = map[string]json.RawMessage{
			"type":  json.RawMessage(`"text"`),
			"props": json.RawMessage(`{"style":"muted","text":"` + missingNodeText + `"}`),
		}
	}
	quoted, _ := json.Marshal(id)
	node["id"] = quoted
	out, _ := json.Marshal(node)
	return out, authored
}

func (p *pruner) tidy(n KeyedNode) {
	set := Op{Op: "set", ID: n.ID}
	drop := func(field string) {
		if set.Fields == nil {
			set.Fields = map[string]json.RawMessage{}
		}
		set.Fields[field] = json.RawMessage("null")
	}
	for _, field := range []string{"when", "fallback"} {
		if _, ok := n.Fields[field]; ok {
			drop(field)
		}
	}
	p.tidyRowMenu(n, &set)
	if p.caps != nil {
		if raw, ok := n.Fields["showIf"]; ok && !p.supported(raw) {
			drop("showIf")
		}
		p.tidyBind(n, &set)
		p.tidyOn(n, &set)
	}
	if set.Fields != nil || set.Props != nil {
		p.sets = append(p.sets, set)
	}
}

func (p *pruner) tidyRowMenu(n KeyedNode, set *Op) {
	var entries []map[string]json.RawMessage
	if json.Unmarshal(n.Props["rowMenu"], &entries) != nil {
		return
	}
	marked := false
	kept := slices.DeleteFunc(entries, func(entry map[string]json.RawMessage) bool {
		when, ok := entry["when"]
		marked = marked || ok
		delete(entry, "when")
		return !p.whenMatches(when)
	})
	if marked {
		set.Props = ensure(set.Props)
		set.Props["rowMenu"], _ = json.Marshal(kept)
	}
}

func (p *pruner) tidyBind(n KeyedNode, set *Op) {
	var bind map[string]json.RawMessage
	if json.Unmarshal(n.Fields["bind"], &bind) != nil || len(bind) == 0 {
		return
	}
	kept := maps.Clone(bind)
	for prop, ast := range bind {
		if !p.supported(ast) {
			delete(kept, prop)
		}
	}
	if len(kept) == len(bind) {
		return
	}
	set.Fields = ensure(set.Fields)
	if len(kept) == 0 {
		set.Fields["bind"] = json.RawMessage("null")
		return
	}
	set.Fields["bind"], _ = json.Marshal(kept)
}

func (p *pruner) tidyOn(n KeyedNode, set *Op) {
	var on map[string]json.RawMessage
	if json.Unmarshal(n.Fields["on"], &on) != nil || len(on) == 0 {
		return
	}
	kept := maps.Clone(on)
	for key, action := range on {
		if !p.actionSupported(action) {
			delete(kept, key)
		}
	}
	if len(kept) == len(on) {
		return
	}
	set.Fields = ensure(set.Fields)
	set.Props = ensure(set.Props)
	set.Props["disabled"] = json.RawMessage("true")
	if len(kept) == 0 {
		set.Fields["on"] = json.RawMessage("null")
		return
	}
	set.Fields["on"], _ = json.Marshal(kept)
}

func ensure(m map[string]json.RawMessage) map[string]json.RawMessage {
	if m == nil {
		return map[string]json.RawMessage{}
	}
	return m
}

func (p *pruner) actionSupported(raw json.RawMessage) bool {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	return p.valueSupported(v)
}

func (p *pruner) valueSupported(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		if ast, ok := v["$x"]; ok && len(v) == 1 {
			raw, err := json.Marshal(ast)
			return err == nil && p.supported(raw)
		}
		for _, e := range v {
			if !p.valueSupported(e) {
				return false
			}
		}
	case []any:
		for _, e := range v {
			if !p.valueSupported(e) {
				return false
			}
		}
	}
	return true
}
