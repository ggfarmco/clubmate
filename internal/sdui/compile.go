package sdui

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"clubmate/pkg/sdui"
)

const maxSeqDepth = 4

var (
	stateNamePattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	nativeKindPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*$`)
	reservedNames     = []string{"env", "item", "true", "false", "null"}
	stateTypes        = map[string]sdui.ExprType{
		"bool": sdui.TypeBool, "number": sdui.TypeNumber, "string": sdui.TypeString, "list": sdui.TypeList,
	}
	onKeys      = []string{sdui.OnTap, sdui.OnSelect, sdui.OnSubmit, sdui.OnChange, sdui.OnAppear}
	collections = []string{"list", "tree", "table"}
	rowOps      = []string{"patch", "set", "insert", "remove", "move"}
	whenWidths  = []string{"compact", "regular"}
	whenInputs  = []string{"touch", "pointer"}

	actionFields = map[string][]string{
		sdui.DoEvent:    {"action", "value", "target", "offline", "title", "confirm", "optimistic"},
		sdui.DoSet:      {"state", "value"},
		sdui.DoToggle:   {"state"},
		sdui.DoPush:     {"route", "params", "title"},
		sdui.DoReplace:  {"route", "params", "title"},
		sdui.DoPresent:  {"route", "params", "title"},
		sdui.DoPop:      nil,
		sdui.DoDismiss:  nil,
		sdui.DoCopy:     {"value"},
		sdui.DoOpenURL:  {"value"},
		sdui.DoShare:    {"value"},
		sdui.DoFocus:    {"target"},
		sdui.DoScrollTo: {"target"},
		sdui.DoNative:   {"kind", "then"},
		sdui.DoSeq:      {"steps"},
	}
)

type compiler struct {
	known  func(route string) bool
	cache  *sdui.ParseCache
	state  map[string]sdui.ExprType
	fields map[string]sdui.ExprType
	nodes  map[string]string
	at     string
}

func CompileScreen(sc sdui.Screen, known func(route string) bool, cache *sdui.ParseCache) (json.RawMessage, error) {
	if err := validateScreenTree(sc.Tree); err != nil {
		return nil, err
	}
	c := &compiler{known: known, cache: cache, fields: map[string]sdui.ExprType{}, nodes: map[string]string{}}
	state, err := c.declare(sc.State)
	if err != nil {
		return nil, err
	}
	c.index(sc.Tree)
	tree, err := c.node(sc.Tree)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"tree": tree, "meta": sc.Meta}
	if len(state) > 0 {
		out["state"] = state
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	return raw, nil
}

func (c *compiler) fail(format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidTree, c.at, fmt.Sprintf(format, args...))
}

func (c *compiler) wrap(err error) error {
	return fmt.Errorf("%w: %s: %w", ErrInvalidTree, c.at, err)
}

func (c *compiler) declare(defs map[string]sdui.StateDef) (map[string]any, error) {
	c.state = make(map[string]sdui.ExprType, len(defs))
	out := make(map[string]any, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		def := defs[name]
		c.at = "state " + name
		if !stateNamePattern.MatchString(name) || slices.Contains(reservedNames, name) {
			return nil, c.fail("invalid state name")
		}
		t, ok := stateTypes[def.Type]
		if !ok {
			return nil, c.fail("type %q is not bool, number, string or list", def.Type)
		}
		if !slices.Contains([]string{"", sdui.ScopeScreen, sdui.ScopeKept}, def.Scope) {
			return nil, c.fail("scope %q is not screen or kept", def.Scope)
		}
		entry := map[string]any{"type": def.Type}
		if def.Scope != "" {
			entry["scope"] = def.Scope
		}
		if def.Default != nil {
			v, err := jsonValue(def.Default)
			if err != nil {
				return nil, c.fail("default: %v", err)
			}
			if !literalFits(v, t) {
				return nil, c.fail("default is not a %s", def.Type)
			}
			entry["default"] = v
		}
		c.state[name] = t
		out[name] = entry
	}
	return out, nil
}

func (c *compiler) index(n sdui.Node) {
	if n.ID != "" {
		c.nodes[n.ID] = n.Type
		switch n.Type {
		case "textField", "select":
			c.fields[n.ID] = sdui.TypeString
		case "toggle":
			c.fields[n.ID] = sdui.TypeBool
		case "choice":
			c.fields[n.ID] = sdui.TypeString
			if n.Props["style"] == "check" {
				c.fields[n.ID] = sdui.TypeList
			}
		}
	}
	for _, ch := range n.Children {
		c.index(ch)
	}
	if n.Fallback != nil {
		c.index(*n.Fallback)
	}
}

func (c *compiler) node(n sdui.Node) (map[string]any, error) {
	label := n.Type
	if n.ID != "" {
		label += "#" + n.ID
	}
	c.at = label
	if err := c.windowed(n); err != nil {
		return nil, err
	}
	out := map[string]any{"type": n.Type}
	if n.ID != "" {
		out["id"] = n.ID
	}
	if len(n.Props) > 0 {
		out["props"] = n.Props
	}
	if err := c.when(n, out); err != nil {
		return nil, err
	}
	if n.ShowIf != "" {
		c.at = label + " showIf"
		ast, err := c.expr(n.ShowIf, sdui.TypeBool, false)
		if err != nil {
			return nil, err
		}
		out["showIf"] = ast
	}
	if err := c.bind(n, label, out); err != nil {
		return nil, err
	}
	if err := c.on(n, label, out); err != nil {
		return nil, err
	}
	if len(n.Children) > 0 {
		children := make([]any, len(n.Children))
		for i, ch := range n.Children {
			cn, err := c.node(ch)
			if err != nil {
				return nil, err
			}
			children[i] = cn
		}
		out["children"] = children
	}
	if n.Fallback != nil {
		fb, err := c.node(*n.Fallback)
		if err != nil {
			return nil, err
		}
		out["fallback"] = fb
	}
	return out, nil
}

func (c *compiler) windowed(n sdui.Node) error {
	switch {
	case n.Type != typeTranscript || n.Props[propWindowed] != true:
		return nil
	case n.ID == "":
		return c.fail("a windowed transcript needs an id")
	}
	for i, ch := range n.Children {
		if ch.ID == "" {
			return c.fail("child %d (%s) of a windowed transcript needs an id", i, ch.Type)
		}
	}
	return nil
}

func (c *compiler) when(n sdui.Node, out map[string]any) error {
	w := n.When
	if w == nil {
		return nil
	}
	c.at = n.Type + " when"
	switch {
	case w.Width == "" && w.Input == "":
		return c.fail("when needs width or input")
	case w.Width != "" && !slices.Contains(whenWidths, w.Width):
		return c.fail("width %q is not compact or regular", w.Width)
	case w.Input != "" && !slices.Contains(whenInputs, w.Input):
		return c.fail("input %q is not touch or pointer", w.Input)
	}
	out["when"] = w
	return nil
}

func (c *compiler) bind(n sdui.Node, label string, out map[string]any) error {
	if len(n.Bind) == 0 {
		return nil
	}
	bind := make(map[string]json.RawMessage, len(n.Bind))
	for _, prop := range slices.Sorted(maps.Keys(n.Bind)) {
		c.at = label + " bind." + prop
		want, ok := catalog[n.Type].bind[prop]
		if !ok {
			return c.fail("prop %s of %s cannot be bound", prop, n.Type)
		}
		ast, err := c.expr(n.Bind[prop], want, false)
		if err != nil {
			return err
		}
		bind[prop] = ast
	}
	out["bind"] = bind
	return nil
}

func (c *compiler) on(n sdui.Node, label string, out map[string]any) error {
	if len(n.On) == 0 {
		return nil
	}
	on := make(map[string]any, len(n.On))
	for _, key := range slices.Sorted(maps.Keys(n.On)) {
		c.at = label + " on." + key
		if !slices.Contains(onKeys, key) {
			return c.fail("unknown event %q", key)
		}
		item := key == sdui.OnSelect && slices.Contains(collections, n.Type)
		a, err := c.action(n.On[key], item, 0)
		if err != nil {
			return err
		}
		on[key] = a
	}
	out["on"] = on
	return nil
}

func (c *compiler) expr(src sdui.Expr, want sdui.ExprType, item bool) (json.RawMessage, error) {
	var compiled *sdui.Compiled
	var err error
	if c.cache != nil {
		compiled, err = c.cache.Parse(src)
	} else {
		compiled, err = sdui.ParseExpr(string(src))
	}
	if err != nil {
		return nil, c.wrap(err)
	}
	if err := compiled.Check(sdui.TypeScope{State: c.state, Fields: c.fields, Item: item}, want); err != nil {
		return nil, c.wrap(err)
	}
	return compiled.AST(), nil
}

func (c *compiler) place(v any, want sdui.ExprType, item bool) (any, error) {
	v, err := jsonValue(v)
	if err != nil {
		return nil, c.fail("%v", err)
	}
	if m, ok := v.(map[string]any); ok {
		if len(m) == 1 {
			if src, ok := m["$"].(string); ok {
				ast, err := c.expr(sdui.Expr(src), want, item)
				if err != nil {
					return nil, err
				}
				return map[string]json.RawMessage{"$x": ast}, nil
			}
		}
		if _, ok := m["$x"]; ok && want == sdui.TypeAny {
			return c.lit(m)
		}
	}
	if !literalFits(v, want) {
		return nil, c.fail("a %s is expected here", want)
	}
	return v, nil
}

func (c *compiler) lit(v any) (any, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, c.fail("%v", err)
	}
	ast := append(append([]byte(`["lit",`), body...), ']')
	compiled, err := sdui.DecodeExpr(ast)
	if err != nil {
		return nil, c.fail("%v", err)
	}
	return map[string]json.RawMessage{"$x": compiled.AST()}, nil
}

func (c *compiler) optionalPlace(v any, want sdui.ExprType, item bool, out map[string]any, key string) error {
	if v == nil {
		return nil
	}
	p, err := c.place(v, want, item)
	if err != nil {
		return err
	}
	out[key] = p
	return nil
}

func (c *compiler) places(m map[string]any, want sdui.ExprType, item bool) (map[string]any, error) {
	out := make(map[string]any, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		p, err := c.place(m[k], want, item)
		if err != nil {
			return nil, err
		}
		out[k] = p
	}
	return out, nil
}

func jsonValue(v any) (any, error) {
	if jsonNative(v) {
		return v, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func literalFits(v any, want sdui.ExprType) bool {
	if want == sdui.TypeAny {
		return true
	}
	switch v.(type) {
	case string:
		return want == sdui.TypeString
	case bool:
		return want == sdui.TypeBool
	case float64:
		return want == sdui.TypeNumber
	case []any:
		return want == sdui.TypeList
	}
	return false
}
