package sdui

import (
	"maps"
	"slices"
	"strings"
)

func (c *compiler) action(a Action, item bool, depth int) (map[string]any, error) {
	allowed, ok := actionFields[a.Do]
	if !ok {
		return nil, c.fail("unknown action %q", a.Do)
	}
	if depth > maxSeqDepth {
		return nil, c.fail("actions nest deeper than %d", maxSeqDepth)
	}
	for _, name := range usedFields(a) {
		if !slices.Contains(allowed, name) {
			return nil, c.fail("%s does not take %s", a.Do, name)
		}
	}
	out := map[string]any{"do": a.Do}
	var err error
	switch a.Do {
	case DoEvent:
		err = c.event(a, item, out)
	case DoSet:
		err = c.set(a, item, out)
	case DoToggle:
		err = c.toggle(a, out)
	case DoPush, DoReplace, DoPresent:
		err = c.navigate(a, item, out)
	case DoCopy, DoOpenURL, DoShare:
		err = c.requiredPlace(a.Value, TypeString, item, out, "value")
	case DoFocus, DoScrollTo:
		err = c.nodeTarget(a, out)
	case DoNative:
		err = c.native(a, item, depth, out)
	case DoSeq:
		err = c.seq(a, item, depth, out)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func usedFields(a Action) []string {
	var used []string
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"action", a.Action != ""}, {"value", a.Value != nil}, {"target", a.Target != nil}, {"offline", a.Offline != ""},
		{"title", a.Title != nil}, {"confirm", a.Confirm != nil}, {"cant", a.Cant != nil}, {"secret", a.Secret}, {"optimistic", len(a.Optimistic) > 0},
		{"state", a.State != ""}, {"route", a.Route != ""}, {"params", len(a.Params) > 0}, {"kind", a.Kind != ""},
		{"then", a.Then != nil}, {"steps", len(a.Steps) > 0},
	} {
		if f.set {
			used = append(used, f.name)
		}
	}
	return used
}

func (c *compiler) requiredPlace(v any, want ExprType, item bool, out map[string]any, key string) error {
	if v == nil {
		return c.fail("%s is required", key)
	}
	return c.optionalPlace(v, want, item, out, key)
}

func (c *compiler) event(a Action, item bool, out map[string]any) error {
	if err := actionCheck(nil, a.Action); err != nil {
		return c.fail("action %q: %v", a.Action, err)
	}
	out["action"] = a.Action
	if a.Value != nil {
		v, err := jsonValue(a.Value)
		if err != nil {
			return c.fail("value: %v", err)
		}
		m, ok := v.(map[string]any)
		if !ok {
			return c.fail("an event value is an object")
		}
		vals, err := c.places(m, TypeAny, item)
		if err != nil {
			return err
		}
		out["value"] = vals
	}
	if err := c.offline(a, out, OfflineQueue, OfflineRefuse, OfflineRead); err != nil {
		return err
	}
	for _, p := range []struct {
		v   any
		key string
	}{{a.Target, "target"}, {a.Title, "title"}, {a.Confirm, "confirm"}, {a.Cant, "cant"}} {
		if err := c.optionalPlace(p.v, TypeString, item, out, p.key); err != nil {
			return err
		}
	}
	if a.Secret {
		if a.Offline == OfflineQueue {
			return c.fail("a secret action does not wait offline")
		}
		out["secret"] = true
	}
	return c.optimistic(a.Optimistic, item, out)
}

func (c *compiler) offline(a Action, out map[string]any, rules ...string) error {
	if a.Offline == "" {
		return nil
	}
	if !slices.Contains(rules, a.Offline) {
		return c.fail("offline %q is not %s", a.Offline, strings.Join(rules, " or "))
	}
	out["offline"] = a.Offline
	return nil
}

func (c *compiler) set(a Action, item bool, out map[string]any) error {
	t, err := c.stateKey(a.State)
	if err != nil {
		return err
	}
	out["state"] = a.State
	return c.requiredPlace(a.Value, t, item, out, "value")
}

func (c *compiler) toggle(a Action, out map[string]any) error {
	t, err := c.stateKey(a.State)
	if err != nil {
		return err
	}
	if t != TypeBool {
		return c.fail("state %s is a %s, toggle needs a bool", a.State, t)
	}
	out["state"] = a.State
	return nil
}

func (c *compiler) stateKey(name string) (ExprType, error) {
	t, ok := c.state[name]
	if !ok {
		return TypeAny, c.fail("state %q is not declared", name)
	}
	return t, nil
}

func (c *compiler) navigate(a Action, item bool, out map[string]any) error {
	if a.Route == "" {
		return c.fail("route is required")
	}
	if c.known != nil && !c.known(a.Route) {
		return c.fail("route %q is not known", a.Route)
	}
	out["route"] = a.Route
	if err := c.offline(a, out, OfflineRefuse); err != nil {
		return err
	}
	if len(a.Params) > 0 {
		params, err := c.places(a.Params, TypeString, item)
		if err != nil {
			return err
		}
		out["params"] = params
	}
	if err := c.optionalPlace(a.Cant, TypeString, item, out, "cant"); err != nil {
		return err
	}
	return c.optionalPlace(a.Title, TypeString, item, out, "title")
}

func (c *compiler) nodeTarget(a Action, out map[string]any) error {
	id, ok := a.Target.(string)
	if !ok {
		return c.fail("target is the id of a node")
	}
	if _, ok := c.nodes[id]; !ok {
		return c.fail("target %q is not a node of the screen", id)
	}
	out["target"] = id
	return nil
}

func (c *compiler) native(a Action, item bool, depth int, out map[string]any) error {
	if !nativeKindPattern.MatchString(a.Kind) {
		return c.fail("native kind %q is not a name", a.Kind)
	}
	out["kind"] = a.Kind
	if a.Then == nil {
		return nil
	}
	if a.Then.Do != DoEvent {
		return c.fail("then of a native action is an event")
	}
	then, err := c.action(*a.Then, item, depth+1)
	if err != nil {
		return err
	}
	out["then"] = then
	return nil
}

func (c *compiler) seq(a Action, item bool, depth int, out map[string]any) error {
	if len(a.Steps) == 0 {
		return c.fail("seq has no steps")
	}
	steps := make([]any, len(a.Steps))
	for i, s := range a.Steps {
		step, err := c.action(s, item, depth+1)
		if err != nil {
			return err
		}
		steps[i] = step
	}
	out["steps"] = steps
	return nil
}

func (c *compiler) optimistic(ops []OptimisticOp, item bool, out map[string]any) error {
	if len(ops) == 0 {
		return nil
	}
	list := make([]any, len(ops))
	for i, op := range ops {
		var err error
		if list[i], err = c.optimisticOp(op, item); err != nil {
			return err
		}
	}
	out["optimistic"] = list
	return nil
}

func (c *compiler) optimisticOp(op OptimisticOp, item bool) (map[string]any, error) {
	typ, ok := c.nodes[op.ID]
	if !ok {
		return nil, c.fail("optimistic %s: %q is not a node of the screen", op.Op, op.ID)
	}
	out := map[string]any{"op": op.Op, "id": op.ID}
	switch op.Op {
	case "set":
		if len(op.Props) == 0 || op.Prop != "" || len(op.Rows) > 0 {
			return nil, c.fail("optimistic set takes props only")
		}
		for _, name := range slices.Sorted(maps.Keys(op.Props)) {
			if _, ok := catalog[typ].props[name]; !ok {
				return nil, c.fail("optimistic set: %s has no prop %s", typ, name)
			}
		}
		props, err := c.places(op.Props, TypeAny, item)
		if err != nil {
			return nil, err
		}
		out["props"] = props
	case "rows":
		if err := c.optimisticRows(op, typ, item, out); err != nil {
			return nil, err
		}
	default:
		return nil, c.fail("optimistic op %q is not set or rows", op.Op)
	}
	return out, nil
}

func (c *compiler) optimisticRows(op OptimisticOp, typ string, item bool, out map[string]any) error {
	if !slices.Contains(collections, typ) {
		return c.fail("optimistic rows: %q is a %s, not a list, tree or table", op.ID, typ)
	}
	if _, ok := catalog[typ].props[op.Prop]; !ok || (op.Prop != "items" && op.Prop != "rows") {
		return c.fail("optimistic rows: %s has no rows in prop %q", typ, op.Prop)
	}
	if len(op.Rows) == 0 || len(op.Props) > 0 {
		return c.fail("optimistic rows takes rows only")
	}
	out["prop"] = op.Prop
	rows := make([]any, len(op.Rows))
	for i, r := range op.Rows {
		row, err := c.optimisticRow(r, item)
		if err != nil {
			return err
		}
		rows[i] = row
	}
	out["rows"] = rows
	return nil
}

func (c *compiler) optimisticRow(r OptimisticRow, item bool) (map[string]any, error) {
	if !slices.Contains(rowOps, r.Op) {
		return nil, c.fail("row op %q is not one of %v", r.Op, rowOps)
	}
	out := map[string]any{"op": r.Op}
	needsID := r.Op != "insert"
	if needsID && r.ID == nil {
		return nil, c.fail("row op %s needs an id", r.Op)
	}
	if err := c.optionalPlace(r.ID, TypeString, item, out, "id"); err != nil {
		return nil, err
	}
	if r.Before != "" {
		out["before"] = r.Before
	}
	if (r.Op == "patch") != (len(r.Props) > 0) || ((r.Op == "set" || r.Op == "insert") != (len(r.Row) > 0)) {
		return nil, c.fail("row op %s has the wrong fields", r.Op)
	}
	if len(r.Props) > 0 {
		props, err := c.places(r.Props, TypeAny, item)
		if err != nil {
			return nil, err
		}
		out["props"] = props
	}
	if len(r.Row) > 0 {
		row, err := c.places(r.Row, TypeAny, item)
		if err != nil {
			return nil, err
		}
		out["row"] = row
	}
	return out, nil
}
