package sdui

import (
	"bytes"
	"container/list"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ExprOps = 1

	maxExprBytes = 256
	maxExprNodes = 64
	maxExprDepth = 16
	maxASTBytes  = 16384
)

const (
	opState = "$"
	opEnv   = "env"
	opItem  = "item"
	opLit   = "lit"
	opNot   = "!"
	opNeg   = "neg"
	opAnd   = "&&"
	opOr    = "||"
	opEq    = "=="
	opNe    = "!="
	opLt    = "<"
	opLe    = "<="
	opGt    = ">"
	opGe    = ">="
	opAdd   = "+"
	opSub   = "-"
	opCond  = "?"
)

type Expr string

type WireExpr json.RawMessage

func (w WireExpr) MarshalJSON() ([]byte, error) {
	if len(w) == 0 {
		return []byte("null"), nil
	}
	return w, nil
}

func (w *WireExpr) UnmarshalJSON(data []byte) error {
	*w = append((*w)[:0], data...)
	return nil
}

func X(src string) map[string]Expr {
	return map[string]Expr{"$": Expr(src)}
}

type ExprError struct {
	Pos int
	Msg string
}

func (e *ExprError) Error() string {
	return "expr: " + e.Msg + " at " + strconv.Itoa(e.Pos)
}

type ExprDeps struct {
	State  []string
	Fields []string
	Item   bool
	Tick   time.Duration
}

type Compiled struct {
	root *exprNode
	ast  json.RawMessage
	deps ExprDeps
	uses map[string]int
}

func ParseExpr(src string) (*Compiled, error) {
	if len(src) > maxExprBytes {
		return nil, &ExprError{Pos: maxExprBytes, Msg: "expression is longer than 256 bytes"}
	}
	toks, err := lexExpr(src)
	if err != nil {
		return nil, err
	}
	p := exprParser{toks: toks}
	root, err := p.expr()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEOF {
		return nil, &ExprError{Pos: t.pos, Msg: "unexpected " + t.describe()}
	}
	return newCompiled(root)
}

func DecodeExpr(ast json.RawMessage) (*Compiled, error) {
	if len(ast) > maxASTBytes {
		return nil, &ExprError{Msg: "ast is longer than 16384 bytes"}
	}
	var v any
	if err := json.Unmarshal(ast, &v); err != nil {
		return nil, &ExprError{Msg: "ast is not JSON: " + err.Error()}
	}
	var b exprBuilder
	root, err := b.decode(v, 1)
	if err != nil {
		return nil, err
	}
	return newCompiled(root)
}

func (c *Compiled) AST() json.RawMessage {
	return slices.Clone(c.ast)
}

func (c *Compiled) Deps() ExprDeps {
	d := c.deps
	d.State = slices.Clone(d.State)
	d.Fields = slices.Clone(d.Fields)
	return d
}

func (c *Compiled) Uses() map[string]int {
	return maps.Clone(c.uses)
}

type ParseCache struct {
	mu    sync.Mutex
	limit int
	order *list.List
	items map[string]*list.Element
}

type parseCacheEntry struct {
	src      string
	compiled *Compiled
}

func NewParseCache(limit int) *ParseCache {
	return &ParseCache{
		limit: max(limit, 1),
		order: list.New(),
		items: make(map[string]*list.Element),
	}
}

func (pc *ParseCache) Parse(src Expr) (*Compiled, error) {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if el, ok := pc.items[string(src)]; ok {
		pc.order.MoveToFront(el)
		return el.Value.(*parseCacheEntry).compiled, nil
	}
	c, err := ParseExpr(string(src))
	if err != nil {
		return nil, err
	}
	pc.items[string(src)] = pc.order.PushFront(&parseCacheEntry{src: string(src), compiled: c})
	if pc.order.Len() > pc.limit {
		last := pc.order.Back()
		pc.order.Remove(last)
		delete(pc.items, last.Value.(*parseCacheEntry).src)
	}
	return c, nil
}

type exprNode struct {
	op    string
	val   any
	name  string
	args  []*exprNode
	fn    *exprFunc
	pos   int
	depth int
}

type exprBuilder struct {
	nodes int
}

func (b *exprBuilder) add(pos int, n *exprNode) (*exprNode, error) {
	b.nodes++
	if b.nodes > maxExprNodes {
		return nil, &ExprError{Pos: pos, Msg: "expression has more than 64 nodes"}
	}
	n.depth = 1
	for _, a := range n.args {
		n.depth = max(n.depth, a.depth+1)
	}
	if n.depth > maxExprDepth {
		return nil, &ExprError{Pos: pos, Msg: "expression is deeper than 16 levels"}
	}
	n.pos = pos
	return n, nil
}

func (b *exprBuilder) read(pos int, parts []string) (*exprNode, error) {
	switch {
	case len(parts) == 1 && parts[0] != opEnv && parts[0] != opItem:
		return b.add(pos, &exprNode{op: opState, name: parts[0]})
	case len(parts) == 2 && parts[0] == opEnv && slices.Contains(envNames, parts[1]):
		return b.add(pos, &exprNode{op: opEnv, name: parts[1]})
	case len(parts) == 2 && parts[0] == opItem:
		return b.add(pos, &exprNode{op: opItem, name: parts[1]})
	}
	return nil, &ExprError{Pos: pos, Msg: "unknown name " + strings.Join(parts, ".")}
}

func (b *exprBuilder) call(pos int, fn *exprFunc, args []*exprNode) (*exprNode, error) {
	if msg := fn.validate(args); msg != "" {
		return nil, &ExprError{Pos: pos, Msg: msg}
	}
	return b.add(pos, &exprNode{op: fn.Name, fn: fn, args: args})
}

func (b *exprBuilder) decode(v any, level int) (*exprNode, error) {
	if level > maxExprDepth {
		return nil, &ExprError{Msg: "expression is deeper than 16 levels"}
	}
	switch x := v.(type) {
	case nil, bool, float64, string:
		return b.add(0, &exprNode{val: x})
	case []any:
		return b.decodeOp(x, level)
	}
	return nil, &ExprError{Msg: "an object is a literal only inside lit"}
}

func (b *exprBuilder) decodeOp(v []any, level int) (*exprNode, error) {
	if len(v) == 0 {
		return nil, &ExprError{Msg: "empty operation"}
	}
	op, ok := v[0].(string)
	if !ok {
		return nil, &ExprError{Msg: "operation name is not a string"}
	}
	rest := v[1:]
	switch op {
	case opState, opEnv, opItem:
		name, ok := onlyString(rest)
		if !ok {
			return nil, &ExprError{Msg: op + " takes one name"}
		}
		parts := []string{name}
		if op != opState {
			parts = []string{op, name}
		}
		if !isIdent(name) {
			return nil, &ExprError{Msg: "bad name " + strconv.Quote(name)}
		}
		return b.read(0, parts)
	case opLit:
		if len(rest) != 1 {
			return nil, &ExprError{Msg: "lit takes one value"}
		}
		return b.add(0, &exprNode{op: opLit, val: rest[0]})
	}
	args := make([]*exprNode, 0, len(rest))
	for _, r := range rest {
		a, err := b.decode(r, level+1)
		if err != nil {
			return nil, err
		}
		args = append(args, a)
	}
	if fn := exprFuncByName[op]; fn != nil {
		return b.call(0, fn, args)
	}
	want, ok := operatorArity[op]
	if !ok {
		return nil, &ExprError{Msg: "unknown operation " + strconv.Quote(op)}
	}
	if len(args) != want {
		return nil, &ExprError{Msg: op + " takes " + strconv.Itoa(want) + " operands"}
	}
	return b.add(0, &exprNode{op: op, args: args})
}

var operatorArity = map[string]int{
	opNot: 1, opNeg: 1,
	opAnd: 2, opOr: 2, opEq: 2, opNe: 2, opLt: 2, opLe: 2, opGt: 2, opGe: 2, opAdd: 2, opSub: 2,
	opCond: 3,
}

var envNames = []string{"width", "input", "idiom"}

func onlyString(v []any) (string, bool) {
	if len(v) != 1 {
		return "", false
	}
	s, ok := v[0].(string)
	return s, ok
}

func newCompiled(root *exprNode) (*Compiled, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root.wire()); err != nil {
		return nil, &ExprError{Msg: "ast cannot be written: " + err.Error()}
	}
	c := &Compiled{
		root: root,
		ast:  bytes.TrimSuffix(buf.Bytes(), []byte("\n")),
		uses: make(map[string]int),
	}
	state := make(map[string]struct{})
	fields := make(map[string]struct{})
	root.walk(func(n *exprNode) {
		switch {
		case n.op == opState:
			state[n.name] = struct{}{}
		case n.op == opItem:
			c.deps.Item = true
		case n.fn != nil:
			c.uses[n.fn.Name] = n.fn.Version
			if n.fn.Tick > 0 && (c.deps.Tick == 0 || n.fn.Tick < c.deps.Tick) {
				c.deps.Tick = n.fn.Tick
			}
			if n.fn.literal {
				fields[n.args[0].val.(string)] = struct{}{}
			}
		}
	})
	c.deps.State = slices.Sorted(maps.Keys(state))
	c.deps.Fields = slices.Sorted(maps.Keys(fields))
	return c, nil
}

func (n *exprNode) wire() any {
	switch n.op {
	case "":
		return n.val
	case opState, opEnv, opItem:
		return []any{n.op, n.name}
	case opLit:
		return []any{opLit, n.val}
	}
	out := make([]any, 0, len(n.args)+1)
	out = append(out, n.op)
	for _, a := range n.args {
		out = append(out, a.wire())
	}
	return out
}

func (n *exprNode) walk(visit func(*exprNode)) {
	visit(n)
	for _, a := range n.args {
		a.walk(visit)
	}
}

type tokKind int

const (
	tokEOF tokKind = iota + 1
	tokNum
	tokStr
	tokIdent
	tokPunct
)

type token struct {
	kind tokKind
	text string
	num  float64
	pos  int
}

func (t token) describe() string {
	switch t.kind {
	case tokEOF:
		return "end of expression"
	case tokStr:
		return "string"
	case tokNum:
		return "number " + t.text
	}
	return strconv.Quote(t.text)
}

func lexExpr(src string) ([]token, error) {
	if !utf8.ValidString(src) {
		return nil, &ExprError{Pos: invalidUTF8At(src), Msg: "invalid UTF-8"}
	}
	toks := make([]token, 0, 16)
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case isDigit(c):
			tok, end, err := lexNumber(src, i)
			if err != nil {
				return nil, err
			}
			toks, i = append(toks, tok), end
		case isIdentStart(c):
			end := i + 1
			for end < len(src) && isIdentPart(src[end]) {
				end++
			}
			toks, i = append(toks, token{kind: tokIdent, text: src[i:end], pos: i}), end
		case c == '\'':
			text, end, err := lexString(src, i)
			if err != nil {
				return nil, err
			}
			toks, i = append(toks, token{kind: tokStr, text: text, pos: i}), end
		default:
			text := lexPunct(src, i)
			if text == "" {
				return nil, &ExprError{Pos: i, Msg: "unexpected character"}
			}
			toks, i = append(toks, token{kind: tokPunct, text: text, pos: i}), i+len(text)
		}
	}
	return append(toks, token{kind: tokEOF, pos: len(src)}), nil
}

func lexNumber(src string, start int) (token, int, error) {
	i := start
	for i < len(src) && isDigit(src[i]) {
		i++
	}
	if i < len(src) && src[i] == '.' {
		if i+1 >= len(src) || !isDigit(src[i+1]) {
			return token{}, 0, &ExprError{Pos: i, Msg: "digit expected after '.'"}
		}
		i++
		for i < len(src) && isDigit(src[i]) {
			i++
		}
	}
	n, err := strconv.ParseFloat(src[start:i], 64)
	if err != nil || math.IsInf(n, 0) {
		return token{}, 0, &ExprError{Pos: start, Msg: "number is out of range"}
	}
	return token{kind: tokNum, text: src[start:i], num: n, pos: start}, i, nil
}

func lexString(src string, start int) (string, int, error) {
	var sb strings.Builder
	for i := start + 1; i < len(src); i++ {
		switch c := src[i]; c {
		case '\'':
			return sb.String(), i + 1, nil
		case '\\':
			i++
			if i >= len(src) || (src[i] != '\'' && src[i] != '\\') {
				return "", 0, &ExprError{Pos: i - 1, Msg: "bad escape, only \\' and \\\\ are allowed"}
			}
			sb.WriteByte(src[i])
		default:
			sb.WriteByte(c)
		}
	}
	return "", 0, &ExprError{Pos: start, Msg: "string is not closed"}
}

func lexPunct(src string, i int) string {
	if i+1 < len(src) {
		switch two := src[i : i+2]; two {
		case "&&", "||", "==", "!=", "<=", ">=":
			return two
		}
	}
	if strings.IndexByte("!<>+-?:(),.", src[i]) >= 0 {
		return src[i : i+1]
	}
	return ""
}

func invalidUTF8At(s string) int {
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && w == 1 {
			return i
		}
		i += w
	}
	return len(s)
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || isDigit(c)
}

func isIdent(s string) bool {
	if s == "" || !isIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isIdentPart(s[i]) {
			return false
		}
	}
	return true
}

type exprParser struct {
	toks []token
	i    int
	b    exprBuilder
}

func (p *exprParser) expr() (*exprNode, error) {
	cond, err := p.or()
	if err != nil || !p.isPunct("?") {
		return cond, err
	}
	pos := p.next().pos
	yes, err := p.expr()
	if err != nil {
		return nil, err
	}
	if err := p.expect(":"); err != nil {
		return nil, err
	}
	no, err := p.expr()
	if err != nil {
		return nil, err
	}
	return p.b.add(pos, &exprNode{op: opCond, args: []*exprNode{cond, yes, no}})
}

func (p *exprParser) or() (*exprNode, error) {
	return p.binary(p.and, false, opOr)
}

func (p *exprParser) and() (*exprNode, error) {
	return p.binary(p.eq, false, opAnd)
}

func (p *exprParser) eq() (*exprNode, error) {
	return p.binary(p.rel, true, opEq, opNe)
}

func (p *exprParser) rel() (*exprNode, error) {
	return p.binary(p.add, true, opLt, opLe, opGt, opGe)
}

func (p *exprParser) add() (*exprNode, error) {
	return p.binary(p.unary, false, opAdd, opSub)
}

func (p *exprParser) binary(
	operand func() (*exprNode, error), once bool, ops ...string,
) (*exprNode, error) {
	left, err := operand()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind != tokPunct || !slices.Contains(ops, t.text) {
			return left, nil
		}
		p.next()
		right, err := operand()
		if err != nil {
			return nil, err
		}
		left, err = p.b.add(t.pos, &exprNode{op: t.text, args: []*exprNode{left, right}})
		if err != nil || once {
			return left, err
		}
	}
}

func (p *exprParser) unary() (*exprNode, error) {
	t := p.peek()
	if t.kind != tokPunct || (t.text != "!" && t.text != "-") {
		return p.primary()
	}
	p.next()
	arg, err := p.unary()
	if err != nil {
		return nil, err
	}
	op := opNot
	if t.text == "-" {
		op = opNeg
	}
	return p.b.add(t.pos, &exprNode{op: op, args: []*exprNode{arg}})
}

func (p *exprParser) primary() (*exprNode, error) {
	t := p.next()
	switch t.kind {
	case tokNum:
		return p.b.add(t.pos, &exprNode{val: t.num})
	case tokStr:
		return p.b.add(t.pos, &exprNode{val: t.text})
	case tokIdent:
		return p.identifier(t)
	case tokPunct:
		if t.text == "(" {
			inner, err := p.expr()
			if err != nil {
				return nil, err
			}
			return inner, p.expect(")")
		}
	}
	return nil, &ExprError{Pos: t.pos, Msg: "unexpected " + t.describe()}
}

func (p *exprParser) identifier(t token) (*exprNode, error) {
	switch t.text {
	case "true":
		return p.b.add(t.pos, &exprNode{val: true})
	case "false":
		return p.b.add(t.pos, &exprNode{val: false})
	case "null":
		return p.b.add(t.pos, &exprNode{})
	}
	if p.isPunct("(") {
		return p.callArgs(t)
	}
	parts := []string{t.text}
	for p.isPunct(".") {
		p.next()
		part := p.next()
		if part.kind != tokIdent {
			return nil, &ExprError{Pos: part.pos, Msg: "name expected after '.'"}
		}
		parts = append(parts, part.text)
	}
	return p.b.read(t.pos, parts)
}

func (p *exprParser) callArgs(name token) (*exprNode, error) {
	fn := exprFuncByName[name.text]
	if fn == nil {
		return nil, &ExprError{Pos: name.pos, Msg: "unknown function " + name.text}
	}
	p.next()
	var args []*exprNode
	for !p.isPunct(")") {
		if len(args) > 0 {
			if err := p.expect(","); err != nil {
				return nil, err
			}
		}
		a, err := p.expr()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
	}
	p.next()
	return p.b.call(name.pos, fn, args)
}

func (p *exprParser) peek() token {
	return p.toks[p.i]
}

func (p *exprParser) next() token {
	t := p.toks[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

func (p *exprParser) isPunct(s string) bool {
	t := p.peek()
	return t.kind == tokPunct && t.text == s
}

func (p *exprParser) expect(s string) error {
	t := p.peek()
	if t.kind != tokPunct || t.text != s {
		return &ExprError{Pos: t.pos, Msg: "expected " + strconv.Quote(s) + ", got " + t.describe()}
	}
	p.next()
	return nil
}
