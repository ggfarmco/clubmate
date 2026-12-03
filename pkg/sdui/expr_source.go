package sdui

import (
	"encoding/json"
	"strconv"
	"strings"
)

func (c *Compiled) Source() string {
	var b strings.Builder
	c.root.source(&b)
	return b.String()
}

func (n *exprNode) source(b *strings.Builder) {
	switch {
	case n.op == "":
		writeLiteral(b, n.val)
	case n.op == opState:
		b.WriteString(n.name)
	case n.op == opEnv || n.op == opItem:
		b.WriteString(n.op + "." + n.name)
	case n.op == opLit:
		raw, _ := json.Marshal(n.val)
		b.WriteString("lit(" + string(raw) + ")")
	case n.fn != nil:
		b.WriteString(n.op + "(")
		for i, a := range n.args {
			if i > 0 {
				b.WriteString(", ")
			}
			a.source(b)
		}
		b.WriteByte(')')
	case n.op == opNot:
		b.WriteByte('!')
		n.args[0].operand(b)
	case n.op == opNeg:
		b.WriteByte('-')
		n.args[0].operand(b)
	case n.op == opCond:
		n.args[0].operand(b)
		b.WriteString(" ? ")
		n.args[1].operand(b)
		b.WriteString(" : ")
		n.args[2].operand(b)
	default:
		n.args[0].operand(b)
		b.WriteString(" " + n.op + " ")
		n.args[1].operand(b)
	}
}

func (n *exprNode) operand(b *strings.Builder) {
	if n.fn != nil || len(n.args) == 0 {
		n.source(b)
		return
	}
	b.WriteByte('(')
	n.source(b)
	b.WriteByte(')')
}

func writeLiteral(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case float64:
		b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
	case string:
		b.WriteByte('\'')
		b.WriteString(strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(x))
		b.WriteByte('\'')
	}
}
