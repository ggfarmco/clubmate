package sdui

import (
	"encoding/json"
	"math"
	"strconv"
	"time"
)

type Env struct {
	Idiom string `json:"idiom"`
	Width string `json:"width"`
	Input string `json:"input"`
}

type Scope struct {
	State map[string]any
	Env   Env
	Field func(id string) any
	Item  map[string]any
	Now   time.Time
	Zone  *time.Location
}

func (c *Compiled) Eval(s Scope) any {
	return c.root.eval(&s)
}

func (n *exprNode) eval(s *Scope) any {
	switch n.op {
	case "", opLit:
		return n.val
	case opState:
		return normalize(s.State[n.name])
	case opItem:
		return normalize(s.Item[n.name])
	case opEnv:
		return n.env(s)
	case opNot:
		b, ok := n.args[0].eval(s).(bool)
		if !ok {
			return nil
		}
		return !b
	case opNeg:
		x, ok := n.args[0].eval(s).(float64)
		if !ok {
			return nil
		}
		return finite(-x)
	case opAnd, opOr:
		return n.logic(s)
	case opCond:
		c, ok := n.args[0].eval(s).(bool)
		switch {
		case !ok:
			return nil
		case c:
			return n.args[1].eval(s)
		}
		return n.args[2].eval(s)
	}
	if n.fn != nil {
		args := make([]any, len(n.args))
		for i, a := range n.args {
			args[i] = a.eval(s)
		}
		return n.fn.impl(s, args)
	}
	return n.binary(n.args[0].eval(s), n.args[1].eval(s))
}

func (n *exprNode) env(s *Scope) any {
	var v string
	switch n.name {
	case "width":
		v = s.Env.Width
	case "input":
		v = s.Env.Input
	case "idiom":
		v = s.Env.Idiom
	}
	if v == "" {
		return nil
	}
	return v
}

func (n *exprNode) logic(s *Scope) any {
	l, ok := n.args[0].eval(s).(bool)
	if !ok {
		return nil
	}
	if l == (n.op == opOr) {
		return l
	}
	r, ok := n.args[1].eval(s).(bool)
	if !ok {
		return nil
	}
	return r
}

func (n *exprNode) binary(l, r any) any {
	switch n.op {
	case opEq:
		return equal(l, r)
	case opNe:
		if eq, ok := equal(l, r).(bool); ok {
			return !eq
		}
		return nil
	case opAdd:
		if x, ok := l.(string); ok {
			y, ok := r.(string)
			if !ok {
				return nil
			}
			return x + y
		}
	}
	x, ok := l.(float64)
	y, okY := r.(float64)
	if !ok || !okY {
		return nil
	}
	switch n.op {
	case opLt:
		return x < y
	case opLe:
		return x <= y
	case opGt:
		return x > y
	case opGe:
		return x >= y
	case opAdd:
		return finite(x + y)
	case opSub:
		return finite(x - y)
	}
	return nil
}

func equal(a, b any) any {
	ka, kb := valueKind(a), valueKind(b)
	if ka != kb {
		return false
	}
	switch x := a.(type) {
	case nil:
		return true
	case bool:
		return x == b.(bool)
	case float64:
		return x == b.(float64)
	case string:
		return x == b.(string)
	}
	return nil
}

func valueKind(v any) ExprType {
	switch v.(type) {
	case nil:
		return TypeNull
	case bool:
		return TypeBool
	case float64:
		return TypeNumber
	case string:
		return TypeString
	case []any:
		return TypeList
	}
	return TypeAny
}

func finite(x float64) any {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return nil
	}
	return x
}

func normalize(v any) any {
	switch x := v.(type) {
	case nil, bool, string, []any, map[string]any:
		return x
	case float64:
		return finite(x)
	case float32:
		return finite(float64(x))
	case int:
		return float64(x)
	case int8:
		return float64(x)
	case int16:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint8:
		return float64(x)
	case uint16:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return nil
		}
		return finite(f)
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return nil
}
