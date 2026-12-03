package sdui

import (
	"encoding/json"
	"slices"
	"time"

	"clubmate/pkg/sdui"
)

var (
	nodeEvents = []string{sdui.OnTap, sdui.OnSubmit, sdui.OnChange}
	zeroState  = map[string]any{"bool": false, "number": 0.0, "string": "", "list": []any{}}
)

type wireAction struct {
	Do      string          `json:"do"`
	Action  string          `json:"action"`
	Route   string          `json:"route"`
	Confirm json.RawMessage `json:"confirm"`
	Steps   []wireAction    `json:"steps"`
}

type lowering struct {
	scope    sdui.Scope
	selected map[string]string
	removes  []sdui.Op
	sets     []sdui.Op
}

func Downlevel(tree *sdui.Keyed, state json.RawMessage, now time.Time, selected map[string]string) ([]byte, error) {
	view := ForEnv(tree, legacyEnv, nil)
	defaults, err := stateDefaults(state)
	if err != nil {
		return nil, err
	}
	fields := fieldValues(view)
	l := lowering{
		scope:    sdui.Scope{State: defaults, Env: legacyEnv, Now: now, Zone: time.Local, Field: func(id string) any { return fields[id] }},
		selected: selected,
	}
	view.Walk(l.visit)
	if ops := append(l.removes, l.sets...); len(ops) > 0 {
		if view, err = sdui.Apply(view, ops); err != nil {
			return nil, err
		}
	}
	return view.JSONWithoutAutoIDs(), nil
}

func (l *lowering) visit(n sdui.KeyedNode) bool {
	if raw := n.Fields["showIf"]; n.Parent != "" && len(raw) > 0 && l.eval(raw) != true {
		l.removes = append(l.removes, sdui.Op{Op: "remove", ID: n.ID})
		return false
	}
	set := sdui.Op{Op: "set", ID: n.ID}
	for name := range n.Fields {
		set.Fields = ensure(set.Fields)
		set.Fields[name] = json.RawMessage("null")
	}
	l.bind(n, &set)
	l.act(n, &set)
	for detail, row := range l.selected {
		if _, ok := selectsInto(n, detail); ok && row != "" {
			putProp(&set, "selected", row)
		}
	}
	if set.Fields != nil || set.Props != nil {
		l.sets = append(l.sets, set)
	}
	return true
}

func (l *lowering) bind(n sdui.KeyedNode, set *sdui.Op) {
	var bind map[string]json.RawMessage
	if json.Unmarshal(n.Fields["bind"], &bind) != nil {
		return
	}
	for prop, ast := range bind {
		want, ok := catalog[n.Type].bind[prop]
		if v := l.eval(ast); ok && v != nil && literalFits(v, want) {
			putProp(set, prop, v)
		}
	}
}

func (l *lowering) act(n sdui.KeyedNode, set *sdui.Op) {
	keys := nodeEvents
	if slices.Contains(collections, n.Type) {
		keys = []string{sdui.OnSelect}
	}
	props := catalog[n.Type].props
	on := actionsOf(n)
	for _, key := range keys {
		event, ok := on[key].event()
		if !ok {
			continue
		}
		if _, takes := props["action"]; !takes {
			return
		}
		if len(event.Confirm) > 0 {
			text, _ := l.value(event.Confirm).(string)
			if _, takes := props["confirm"]; !takes || text == "" {
				return
			}
			putProp(set, "confirm", text)
		}
		if _, named := n.Props["action"]; !named && key == sdui.OnSelect && event.Action == selectAction {
			return
		}
		putProp(set, "action", event.Action)
		return
	}
}

func (l *lowering) value(raw json.RawMessage) any {
	var expr struct {
		X json.RawMessage `json:"$x"`
	}
	if json.Unmarshal(raw, &expr) == nil && len(expr.X) > 0 {
		return l.eval(expr.X)
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

func (l *lowering) eval(ast json.RawMessage) any {
	compiled, err := sdui.DecodeExpr(ast)
	if err != nil {
		return nil
	}
	return compiled.Eval(l.scope)
}

func (a wireAction) event() (wireAction, bool) {
	if a.Do == sdui.DoEvent {
		return a, true
	}
	for _, step := range a.Steps {
		if found, ok := step.event(); ok {
			return found, true
		}
	}
	return wireAction{}, false
}

func (a wireAction) opens(route string) bool {
	switch a.Do {
	case sdui.DoPush, sdui.DoReplace, sdui.DoPresent:
		return a.Route == route
	}
	return slices.ContainsFunc(a.Steps, func(step wireAction) bool { return step.opens(route) })
}

func actionsOf(n sdui.KeyedNode) map[string]wireAction {
	var on map[string]wireAction
	if raw := n.Fields["on"]; len(raw) > 0 && json.Unmarshal(raw, &on) != nil {
		return nil
	}
	return on
}

func selectsInto(n sdui.KeyedNode, detail string) (wireAction, bool) {
	if !slices.Contains(collections, n.Type) {
		return wireAction{}, false
	}
	on := actionsOf(n)[sdui.OnSelect]
	return on, on.opens(detail)
}

func stateDefaults(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var defs map[string]sdui.StateDef
	if err := json.Unmarshal(raw, &defs); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(defs))
	for name, def := range defs {
		out[name] = def.Default
		if def.Default == nil {
			out[name] = zeroState[def.Type]
		}
	}
	return out, nil
}

func fieldValues(tree *sdui.Keyed) map[string]any {
	values := map[string]any{}
	tree.Walk(func(n sdui.KeyedNode) bool {
		switch n.Type {
		case "textField", "select":
			values[n.ID] = stringProp(n, "value", "")
		case "toggle":
			values[n.ID] = string(n.Props["value"]) == "true"
		case "choice":
			values[n.ID] = choiceValue(n)
		}
		return true
	})
	return values
}

func choiceValue(n sdui.KeyedNode) any {
	var options []sdui.ChoiceOption
	_ = json.Unmarshal(n.Props["options"], &options)
	picked := []any{}
	for _, o := range options {
		if o.On {
			picked = append(picked, o.Value)
		}
	}
	if stringProp(n, "style", "") == "check" {
		return picked
	}
	if value := stringProp(n, "value", ""); value != "" || len(picked) == 0 {
		return value
	}
	return picked[0]
}

func stringProp(n sdui.KeyedNode, name, fallback string) string {
	var s string
	if json.Unmarshal(n.Props[name], &s) != nil || s == "" {
		return fallback
	}
	return s
}

func putProp(set *sdui.Op, name string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	set.Props = ensure(set.Props)
	set.Props[name] = raw
}
