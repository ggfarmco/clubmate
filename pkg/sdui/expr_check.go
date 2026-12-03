package sdui

import (
	"slices"
	"strconv"
)

type ExprType int

const (
	TypeAny ExprType = iota
	TypeNull
	TypeBool
	TypeNumber
	TypeString
	TypeList
)

func (t ExprType) String() string {
	switch t {
	case TypeNull:
		return "null"
	case TypeBool:
		return "bool"
	case TypeNumber:
		return "number"
	case TypeString:
		return "string"
	case TypeList:
		return "list"
	}
	return "any"
}

type TypeScope struct {
	State  map[string]ExprType
	Fields map[string]ExprType
	Item   bool
}

func (c *Compiled) Check(scope TypeScope, want ExprType) error {
	got, err := c.root.check(scope)
	if err != nil {
		return err
	}
	if !assignable(got, want) {
		return &ExprError{Msg: "expression is " + got.String() + ", " + want.String() + " expected"}
	}
	return nil
}

func (n *exprNode) check(scope TypeScope) (ExprType, error) {
	switch n.op {
	case "":
		return valueKind(n.val), nil
	case opLit:
		return TypeAny, nil
	case opState:
		t, ok := scope.State[n.name]
		if !ok {
			return TypeAny, n.fail("undeclared name " + n.name)
		}
		return t, nil
	case opEnv:
		return TypeString, nil
	case opItem:
		if !scope.Item {
			return TypeAny, n.fail("item is available only in a row action")
		}
		return TypeAny, nil
	}
	types := make([]ExprType, len(n.args))
	for i, a := range n.args {
		t, err := a.check(scope)
		if err != nil {
			return TypeAny, err
		}
		types[i] = t
	}
	if n.fn != nil {
		return n.checkCall(scope, types)
	}
	return n.checkOperator(types)
}

func (n *exprNode) checkOperator(types []ExprType) (ExprType, error) {
	switch n.op {
	case opNot, opAnd, opOr:
		return TypeBool, n.expect(types, TypeBool)
	case opNeg, opSub:
		return TypeNumber, n.expect(types, TypeNumber)
	case opLt, opLe, opGt, opGe:
		return TypeBool, n.expect(types, TypeNumber)
	case opEq, opNe:
		return TypeBool, nil
	case opAdd:
		return n.checkAdd(types[0], types[1])
	}
	if !assignable(types[0], TypeBool) {
		return TypeAny, n.fail("condition is " + types[0].String() + ", bool expected")
	}
	return unify(types[1], types[2]), nil
}

func (n *exprNode) checkAdd(l, r ExprType) (ExprType, error) {
	switch {
	case l == r && (l == TypeNumber || l == TypeString || l == TypeAny):
		return l, nil
	case l == TypeAny && (r == TypeNumber || r == TypeString):
		return r, nil
	case r == TypeAny && (l == TypeNumber || l == TypeString):
		return l, nil
	}
	return TypeAny, n.fail("+ takes two numbers or two strings, got " + l.String() + " and " + r.String())
}

func (n *exprNode) checkCall(scope TypeScope, types []ExprType) (ExprType, error) {
	for i, t := range types {
		var allowed []ExprType
		if i < len(n.fn.Args) {
			allowed = n.fn.Args[i]
		}
		if len(allowed) > 0 && t != TypeAny && !slices.Contains(allowed, t) {
			return TypeAny, n.fail(n.fn.Name + " argument " + strconv.Itoa(i+1) + " is " + t.String())
		}
	}
	switch n.fn.Name {
	case "field":
		id := n.args[0].val.(string)
		t, ok := scope.Fields[id]
		if !ok {
			return TypeAny, n.fail("undeclared field " + id)
		}
		return t, nil
	case "coalesce":
		return unify(types[0], types[1]), nil
	}
	return n.fn.Result, nil
}

func (n *exprNode) expect(types []ExprType, want ExprType) error {
	for _, t := range types {
		if !assignable(t, want) {
			return n.fail(n.op + " takes " + want.String() + ", got " + t.String())
		}
	}
	return nil
}

func (n *exprNode) fail(msg string) error {
	return &ExprError{Pos: n.pos, Msg: msg}
}

func assignable(got, want ExprType) bool {
	return want == TypeAny || got == TypeAny || got == want
}

func unify(a, b ExprType) ExprType {
	switch {
	case a == b:
		return a
	case a == TypeNull:
		return b
	case b == TypeNull:
		return a
	}
	return TypeAny
}
