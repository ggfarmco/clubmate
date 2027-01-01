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

func ForEnv(k *Keyed, env Env, caps *Caps) *Keyed {
	return prune(k, pruner{env: env, caps: caps})
}

type View struct {
	Device       string   `json:"device,omitempty"`
	Env          Env      `json:"env"`
	Caps         *Caps    `json:"caps,omitempty"`
	Rights       []string `json:"rights"`
	HiddenRoutes []string `json:"hiddenRoutes,omitempty"`
	Hides        []string `json:"hides,omitempty"`
	// Lacks are the actions this person has no right to. A menu leaves them out.
	Lacks []string `json:"lacks,omitempty"`
}

func (v View) Of(k *Keyed) *Keyed {
	return prune(k, pruner{device: v.Device, env: v.Env, caps: v.Caps, rights: v.Rights, hides: v.Hides, lacks: v.Lacks, hiddenRoutes: v.HiddenRoutes, guarded: true})
}

func prune(k *Keyed, p pruner) *Keyed {
	p.tree, p.gone = k, map[string]string{}
	k.Walk(p.visit)
	if len(p.removes) == 0 && len(p.swaps) == 0 && len(p.sets) == 0 {
		return k
	}
	out, err := Apply(k, p.ops())
	if err != nil {
		if p.guarded {
			// A failed patch must never disclose the unfiltered screen.
			hidden, _ := replacement(k.nodes[0].id, nil)
			safe, _ := IndexKeyed(hidden)
			return safe
		}
		return k
	}
	return out
}

type swap struct {
	id, parent, next string
	node             json.RawMessage
}

type pruner struct {
	device       string
	tree         *Keyed
	env          Env
	caps         *Caps
	rights       []string
	hides        []string
	lacks        []string
	hiddenRoutes []string
	guarded      bool
	gone         map[string]string
	removes      []string
	swaps        []swap
	sets         []Op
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
	return pruner{device: p.device, env: p.env, caps: p.caps, rights: p.rights, hides: p.hides, lacks: p.lacks, hiddenRoutes: p.hiddenRoutes, guarded: p.guarded}
}

func (p *pruner) mayGet(n KeyedNode) bool { return p.has(n.Fields[fieldRight]) }

func (p *pruner) has(raw json.RawMessage) bool {
	if !p.guarded || len(raw) == 0 {
		return true
	}
	var right string
	return json.Unmarshal(raw, &right) == nil && slices.Contains(p.rights, right)
}

func (p *pruner) visit(n KeyedNode) bool {
	if n.Parent != "" && !p.mayGet(n) && len(n.Fields["fallback"]) > 0 {
		p.swap(n, n.Fields["fallback"])
		return false
	}
	if n.Parent != "" && !(p.mayGet(n) && !p.hidden(n) && p.whenMatches(n.Fields["when"])) {
		p.removes = append(p.removes, n.ID)
		p.gone[n.ID] = n.Next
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
	if raw := n.Props["returned"]; p.guarded && len(raw) > 0 {
		set.Props = ensure(set.Props)
		set.Props["returned"] = returnedFor(raw, p.device)
	}
	p.tidyMenu(n, &set, "rowMenu", true)
	p.tidyMenu(n, &set, "menu", false)
	p.tidyHidden(n, &set)
	p.tidyOptions(n, &set)
	p.tidyModes(n, &set)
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

// Keep values intact, including numeric picks that cannot round-trip through float64.
func returnedFor(raw json.RawMessage, device string) json.RawMessage {
	var items []json.RawMessage
	if device == "" || json.Unmarshal(raw, &items) != nil {
		return json.RawMessage("null")
	}
	kept := slices.DeleteFunc(items, func(item json.RawMessage) bool {
		var target struct {
			Device string `json:"device"`
		}
		return json.Unmarshal(item, &target) != nil || target.Device != "" && target.Device != device
	})
	if len(kept) == 0 {
		return json.RawMessage("null")
	}
	out, _ := json.Marshal(kept)
	return out
}

// tidyMenu takes the entries out that are for a client of another class and, in the menu of a row, those that this person may not press.
func (p *pruner) tidyMenu(n KeyedNode, set *Op, menu string, rights bool) {
	var entries []map[string]json.RawMessage
	if json.Unmarshal(n.Props[menu], &entries) != nil {
		return
	}
	marked := false
	kept := slices.DeleteFunc(entries, func(entry map[string]json.RawMessage) bool {
		when, ok := entry["when"]
		hides := rights && p.hidesEntry(entry)
		marked = marked || ok || hides
		delete(entry, "when")
		return hides || !p.whenMatches(when)
	})
	if marked {
		set.Props = ensure(set.Props)
		set.Props[menu], _ = json.Marshal(kept)
	}
}

// tidyOptions takes the answers out that this person may not give. An answered card keeps them: it names the chosen one.
func (p *pruner) tidyOptions(n KeyedNode, set *Op) {
	var options []map[string]json.RawMessage
	if len(n.Props["outcome"]) > 0 || !slices.Contains(optionCards, n.Type) || json.Unmarshal(n.Props["options"], &options) != nil {
		return
	}
	kept := slices.DeleteFunc(slices.Clone(options), func(o map[string]json.RawMessage) bool { return !p.has(o[fieldRight]) })
	if len(kept) < len(options) {
		set.Props = ensure(set.Props)
		set.Props["options"], _ = json.Marshal(kept)
		if len(kept) == 0 && len(n.Props["note"]) > 0 {
			// The note speaks to the one who answers.
			set.Props["note"] = json.RawMessage("null")
		}
	}
}

// tidyModes leaves the mode as a plain word for a person who may not change it.
func (p *pruner) tidyModes(n KeyedNode, set *Op) {
	if p.has(n.Props["modesRight"]) {
		return
	}
	set.Props = ensure(set.Props)
	set.Props["modes"] = json.RawMessage("null")
	var chip []map[string]json.RawMessage
	if json.Unmarshal(n.Props["chip"], &chip) != nil {
		return
	}
	for _, part := range chip {
		if string(part["menu"]) == `"`+ChipMenuMode+`"` {
			delete(part, "menu")
		}
	}
	set.Props["chip"], _ = json.Marshal(chip)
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

var optionCards = []string{"permissionCard", "request.land"}

var controls = []string{"button", "form", "textField", "select", "toggle", "choice"}

// hidden tells of a control whose action this client may not run. A page with links stays: a press on such a link says why.
func (p *pruner) hidden(n KeyedNode) bool {
	if (len(p.hides) == 0 && len(p.hiddenRoutes) == 0) || !slices.Contains(controls, n.Type) {
		return false
	}
	var on map[string]Action
	_ = json.Unmarshal(n.Fields["on"], &on)
	return slices.ContainsFunc(slices.Collect(maps.Values(on)), p.hidesAction)
}

func (p *pruner) hidesAction(a Action) bool {
	switch a.Do {
	case DoPush, DoReplace, DoPresent:
		if slices.Contains(p.hiddenRoutes, a.Route) {
			return true
		}
	case DoEvent:
		if slices.Contains(p.hides, a.Action) {
			return true
		}
	}
	return slices.ContainsFunc(a.Steps, p.hidesAction) || a.Then != nil && p.hidesAction(*a.Then)
}

func (p *pruner) hidesEntry(entry map[string]json.RawMessage) bool {
	var action string
	return json.Unmarshal(entry["action"], &action) == nil && (slices.Contains(p.hides, action) || slices.Contains(p.lacks, action))
}

// lacksAdd tells of the button of a tree row whose action this person has no right to.
func (p *pruner) lacksAdd(row map[string]json.RawMessage) bool {
	var add struct {
		Action string `json:"action"`
	}
	return json.Unmarshal(row["add"], &add) == nil && slices.Contains(p.lacks, add.Action)
}

// tidyHidden takes the entries that this client may not run out of the menus of a header and of rows, and out of the actions of a tool card.
func (p *pruner) tidyHidden(n KeyedNode, set *Op) {
	if len(p.hides) == 0 && len(p.lacks) == 0 {
		return
	}
	props := []string{"menu", RowProps[n.Type], "historyMenus", "submenus"}
	if n.Type == "toolCard" {
		props = append(props, "actions")
	}
	for _, prop := range props {
		var rows []map[string]json.RawMessage
		if prop == "" || json.Unmarshal(n.Props[prop], &rows) != nil {
			continue
		}
		if kept, changed := p.withoutHidden(rows); changed {
			set.Props = ensure(set.Props)
			set.Props[prop], _ = json.Marshal(kept)
		}
	}
}

func (p *pruner) withoutHidden(rows []map[string]json.RawMessage) ([]map[string]json.RawMessage, bool) {
	changed := false
	kept := slices.DeleteFunc(rows, func(row map[string]json.RawMessage) bool {
		_, isRow := row["id"]
		if !isRow && p.hidesEntry(row) {
			changed = true
			return true
		}
		if p.lacksAdd(row) {
			changed = true
			delete(row, "add")
		}
		for _, name := range []string{"menu", "children"} {
			var inner []map[string]json.RawMessage
			if json.Unmarshal(row[name], &inner) != nil {
				continue
			}
			left, less := p.withoutHidden(inner)
			if !less {
				continue
			}
			changed = true
			if row[name], _ = json.Marshal(left); name == "children" && len(left) == 0 && !isRow {
				return true
			}
		}
		return false
	})
	return kept, changed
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
