package claudehooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var errNotObject = errors.New("the file is not a JSON object")

type node struct {
	kind    byte
	start   int
	end     int
	members []member
	elems   []*node
}

type member struct {
	key string
	ks  int
	ke  int
	val *node
}

type span struct{ s, e int }

type doc struct {
	data []byte
	root *node
	st   style
}

type style struct {
	eol       string
	indent    string
	colon     string
	multiline bool
}

func parseDoc(data []byte) (*doc, error) {
	if !json.Valid(data) {
		return nil, errors.New("the file is not valid JSON")
	}
	p := &parser{data: data}
	p.skip()
	root := p.value()
	if root.kind != '{' {
		return nil, errNotObject
	}
	d := &doc{data: data, root: root}
	d.st = d.detectStyle()
	return d, nil
}

type parser struct {
	data []byte
	pos  int
}

func (p *parser) skip() {
	for p.pos < len(p.data) && strings.IndexByte(" \t\r\n", p.data[p.pos]) >= 0 {
		p.pos++
	}
}

func (p *parser) value() *node {
	n := &node{start: p.pos}
	switch p.data[p.pos] {
	case '{':
		n.kind = '{'
		p.pos++
		p.skip()
		for p.data[p.pos] != '}' {
			ks := p.pos
			key := p.str()
			ke := p.pos
			p.skip()
			p.pos++
			p.skip()
			m := member{key: key, ks: ks, ke: ke, val: p.value()}
			n.members = append(n.members, m)
			p.skip()
			if p.data[p.pos] == ',' {
				p.pos++
				p.skip()
			}
		}
		p.pos++
	case '[':
		n.kind = '['
		p.pos++
		p.skip()
		for p.data[p.pos] != ']' {
			n.elems = append(n.elems, p.value())
			p.skip()
			if p.data[p.pos] == ',' {
				p.pos++
				p.skip()
			}
		}
		p.pos++
	case '"':
		n.kind = 's'
		p.str()
	default:
		n.kind = 'v'
		for p.pos < len(p.data) && strings.IndexByte(",]} \t\r\n", p.data[p.pos]) < 0 {
			p.pos++
		}
	}
	n.end = p.pos
	return n
}

func (p *parser) str() string {
	start := p.pos
	p.pos++
	for p.data[p.pos] != '"' {
		if p.data[p.pos] == '\\' {
			p.pos++
		}
		p.pos++
	}
	p.pos++
	var s string
	if err := json.Unmarshal(p.data[start:p.pos], &s); err != nil {
		return ""
	}
	return s
}

func (n *node) get(key string) *node {
	var found *node
	for _, m := range n.members {
		if m.key == key {
			found = m.val
		}
	}
	return found
}

func (n *node) index(key string) int {
	idx := -1
	for i, m := range n.members {
		if m.key == key {
			idx = i
		}
	}
	return idx
}

func (n *node) count() int {
	if n.kind == '{' {
		return len(n.members)
	}
	return len(n.elems)
}

func (n *node) item(i int) span {
	if n.kind == '{' {
		return span{n.members[i].ks, n.members[i].val.end}
	}
	return span{n.elems[i].start, n.elems[i].end}
}

func (d *doc) text(n *node) string {
	return string(d.data[n.start:n.end])
}

func (d *doc) str(n *node) (string, bool) {
	if n == nil || n.kind != 's' {
		return "", false
	}
	var s string
	if json.Unmarshal(d.data[n.start:n.end], &s) != nil {
		return "", false
	}
	return s, true
}

func (d *doc) detectStyle() style {
	st := style{eol: "\n", indent: "  ", colon: ": ", multiline: true}
	if bytes.Contains(d.data, []byte("\r\n")) {
		st.eol = "\r\n"
	}
	root := d.root
	if len(root.members) == 0 {
		return st
	}
	first := root.members[0]
	st.colon = string(d.data[first.ke:first.val.start])
	lead := string(d.data[root.start+1 : first.ks])
	if !strings.Contains(string(d.data[root.start:root.end]), "\n") {
		st.multiline = false
		return st
	}
	if i := strings.LastIndexByte(lead, '\n'); i >= 0 {
		st.indent = lead[i+1:]
	}
	return st
}

func (d *doc) wsBefore(pos int) string {
	i := pos
	for i > 0 && strings.IndexByte(" \t\r\n", d.data[i-1]) >= 0 {
		i--
	}
	return string(d.data[i:pos])
}

func (d *doc) lineIndent(pos int) string {
	i := pos
	for i > 0 && d.data[i-1] != '\n' {
		i--
	}
	j := i
	for j < len(d.data) && (d.data[j] == ' ' || d.data[j] == '\t') {
		j++
	}
	return string(d.data[i:j])
}

func (d *doc) itemIndent(c *node) string {
	if c.count() > 0 {
		ws := d.wsBefore(c.item(0).s)
		if i := strings.LastIndexByte(ws, '\n'); i >= 0 {
			return ws[i+1:]
		}
	}
	return d.lineIndent(c.start) + d.st.indent
}

func (d *doc) splice(s, e int, repl string) []byte {
	out := make([]byte, 0, len(d.data)-(e-s)+len(repl))
	out = append(out, d.data[:s]...)
	out = append(out, repl...)
	out = append(out, d.data[e:]...)
	return out
}

type field struct {
	k string
	v any
}

type object []field

func quote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return strconv.Quote(s)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (d *doc) render(v any, ind string) string {
	switch x := v.(type) {
	case string:
		return quote(x)
	case int:
		return strconv.Itoa(x)
	case bool:
		return strconv.FormatBool(x)
	case json.RawMessage:
		return string(x)
	case []any:
		return d.renderList('[', ']', len(x), ind, func(i int) string { return d.render(x[i], ind+d.st.indent) })
	case object:
		return d.renderList('{', '}', len(x), ind, func(i int) string {
			return quote(x[i].k) + d.st.colon + d.render(x[i].v, ind+d.st.indent)
		})
	}
	panic(fmt.Sprintf("claudehooks: cannot render %T", v))
}

func (d *doc) renderList(open, closer byte, n int, ind string, item func(int) string) string {
	if n == 0 {
		return string([]byte{open, closer})
	}
	var b strings.Builder
	b.WriteByte(open)
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		if d.st.multiline {
			b.WriteString(d.st.eol + ind + d.st.indent)
		}
		b.WriteString(item(i))
	}
	if d.st.multiline {
		b.WriteString(d.st.eol + ind)
	}
	b.WriteByte(closer)
	return b.String()
}
