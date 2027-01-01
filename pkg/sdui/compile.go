package sdui

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
)

const (
	maxSeqDepth = 4
	stateObject = "object"
	propSecure  = "secure"
)

var (
	stateNamePattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	nativeKindPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9]*$`)
	reservedNames     = []string{"env", "item", "true", "false", "null"}
	stateTypes        = map[string]ExprType{
		"bool": TypeBool, "number": TypeNumber, "string": TypeString, "list": TypeList, stateObject: TypeAny,
	}
	onKeys      = []string{OnTap, OnSelect, OnSubmit, OnChange, OnAppear, OnExpand, OnCollapse, OnSort, OnDrop, OnMenu, OnTook}
	rowKeys     = []string{OnSelect, OnExpand, OnCollapse, OnDrop, OnMenu}
	collections = []string{"list", "tree", "table"}
	rowOps      = []string{"patch", "set", "insert", "remove", "move"}
	whenWidths  = []string{"compact", "regular"}
	whenInputs  = []string{"touch", "pointer"}

	actionFields = map[string][]string{
		DoEvent:    {"action", "value", "target", "offline", "title", "confirm", "cant", "secret", "optimistic"},
		DoSet:      {"state", "value"},
		DoToggle:   {"state"},
		DoPush:     {"route", "params", "title", "cant", "offline"},
		DoReplace:  {"route", "params", "title", "cant", "offline"},
		DoPresent:  {"route", "params", "title", "cant", "offline"},
		DoPop:      nil,
		DoDismiss:  nil,
		DoCopy:     {"value"},
		DoOpenURL:  {"value"},
		DoShare:    {"value"},
		DoFocus:    {"target"},
		DoScrollTo: {"target"},
		DoNative:   {"kind", "then"},
		DoSeq:      {"steps"},
	}
)

type compiler struct {
	known  func(route string) bool
	cache  *ParseCache
	state  map[string]ExprType
	fields map[string]ExprType
	nodes  map[string]string
	at     string
	inside bool
	backup bool

	embeds  bool
	submits Action
}

func CompileScreen(sc Screen, known func(route string) bool, cache *ParseCache) (json.RawMessage, error) {
	if err := validateScreenTree(sc.Tree); err != nil {
		return nil, err
	}
	c := &compiler{known: known, cache: cache, fields: map[string]ExprType{}, nodes: map[string]string{}}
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

func (c *compiler) declare(defs map[string]StateDef) (map[string]any, error) {
	c.state = make(map[string]ExprType, len(defs))
	out := make(map[string]any, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		def := defs[name]
		c.at = "state " + name
		if !stateNamePattern.MatchString(name) || slices.Contains(reservedNames, name) {
			return nil, c.fail("invalid state name")
		}
		t, ok := stateTypes[def.Type]
		if !ok {
			return nil, c.fail("type %q is not bool, number, string, list or object", def.Type)
		}
		if !slices.Contains([]string{"", ScopeScreen, ScopeKept}, def.Scope) {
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
			if _, object := v.(map[string]any); !literalFits(v, t) || object != (def.Type == stateObject) {
				return nil, c.fail("default is not a %s", def.Type)
			}
			entry["default"] = v
		}
		c.state[name] = t
		out[name] = entry
	}
	return out, nil
}

func (c *compiler) index(n Node) {
	if n.ID != "" {
		c.nodes[n.ID] = n.Type
		switch n.Type {
		case "textField", "select":
			if n.Props[propSecure] != true {
				c.fields[n.ID] = TypeString
			}
		case "toggle":
			c.fields[n.ID] = TypeBool
		case "choice":
			c.fields[n.ID] = TypeString
			if n.Props["style"] == "check" {
				c.fields[n.ID] = TypeList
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

func (c *compiler) node(n Node) (map[string]any, error) {
	label := n.Type
	if n.ID != "" {
		label += "#" + n.ID
	}
	c.at = label
	if err := c.secret(n); err != nil {
		return nil, err
	}
	if n.Type == TypeScreen && c.embeds {
		return nil, c.fail("a screen in a screen: one level only")
	}
	embeds, submits := c.embeds, c.submits
	c.embeds = c.embeds || n.Type == TypeScreen
	if n.Type == "form" {
		c.submits = n.On[OnSubmit]
	}
	defer func() { c.embeds, c.submits = embeds, submits }()
	inside := c.inside
	c.inside = true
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
	if n.Right != "" {
		if !inside || c.backup {
			return nil, c.fail("a root or a fallback takes no right: put it on the route or on the node")
		}
		out[fieldRight] = n.Right
	}
	if err := c.when(n, out); err != nil {
		return nil, err
	}
	if n.ShowIf != "" {
		c.at = label + " showIf"
		ast, err := c.expr(n.ShowIf, TypeBool, false)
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
		outer := c.backup
		c.backup = true
		fb, err := c.node(*n.Fallback)
		if err != nil {
			return nil, err
		}
		c.backup = outer
		out["fallback"] = fb
	}
	return out, nil
}

// secret keeps a typed secret out of everything that is written down: only the action that takes it gets it.
func (c *compiler) secret(n Node) error {
	if n.Type != "textField" || n.Props[propSecure] != true {
		return nil
	}
	if value, _ := n.Props["value"].(string); value != "" || len(n.Bind) > 0 {
		return c.fail("a secure field has no value and no bind")
	}
	takes := c.submits
	if own, ok := n.On[OnChange]; ok {
		takes = own
	}
	if !takesSecret(takes) {
		return c.fail("the action that takes a secure field needs secret")
	}
	return nil
}

func takesSecret(a Action) bool {
	return a.Do == DoEvent && a.Secret || slices.ContainsFunc(a.Steps, takesSecret)
}

func (c *compiler) windowed(n Node) error {
	switch {
	case n.Type != TypeTranscript || n.Props[PropWindowed] != true && n.Props[PropAbove] == nil:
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

func (c *compiler) when(n Node, out map[string]any) error {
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

func (c *compiler) bind(n Node, label string, out map[string]any) error {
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

func (c *compiler) on(n Node, label string, out map[string]any) error {
	if len(n.On) == 0 {
		return nil
	}
	on := make(map[string]any, len(n.On))
	for _, key := range slices.Sorted(maps.Keys(n.On)) {
		c.at = label + " on." + key
		if !slices.Contains(onKeys, key) {
			return c.fail("unknown event %q", key)
		}
		item := slices.Contains(rowKeys, key) && (slices.Contains(collections, n.Type) || n.Type == "tabs")
		a, err := c.action(n.On[key], item, 0)
		if err != nil {
			return err
		}
		on[key] = a
	}
	out["on"] = on
	return nil
}

func (c *compiler) expr(src Expr, want ExprType, item bool) (json.RawMessage, error) {
	var compiled *Compiled
	var err error
	if c.cache != nil {
		compiled, err = c.cache.Parse(src)
	} else {
		compiled, err = ParseExpr(string(src))
	}
	if err != nil {
		return nil, c.wrap(err)
	}
	if err := compiled.Check(TypeScope{State: c.state, Fields: c.fields, Item: item}, want); err != nil {
		return nil, c.wrap(err)
	}
	return compiled.AST(), nil
}

func (c *compiler) place(v any, want ExprType, item bool) (any, error) {
	v, err := jsonValue(v)
	if err != nil {
		return nil, c.fail("%v", err)
	}
	if m, ok := v.(map[string]any); ok {
		if len(m) == 1 {
			if src, ok := m["$"].(string); ok {
				ast, err := c.expr(Expr(src), want, item)
				if err != nil {
					return nil, err
				}
				return map[string]json.RawMessage{"$x": ast}, nil
			}
		}
		if _, ok := m["$x"]; ok && want == TypeAny {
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
	compiled, err := DecodeExpr(ast)
	if err != nil {
		return nil, c.fail("%v", err)
	}
	return map[string]json.RawMessage{"$x": compiled.AST()}, nil
}

func (c *compiler) optionalPlace(v any, want ExprType, item bool, out map[string]any, key string) error {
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

func (c *compiler) places(m map[string]any, want ExprType, item bool) (map[string]any, error) {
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

func literalFits(v any, want ExprType) bool {
	if want == TypeAny {
		return true
	}
	switch v.(type) {
	case string:
		return want == TypeString
	case bool:
		return want == TypeBool
	case float64:
		return want == TypeNumber
	case []any:
		return want == TypeList
	}
	return false
}
