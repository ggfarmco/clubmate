package sdui

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
)

const rowOpOverhead = 24

const (
	opSet    = "set"
	opAppend = "append"
	opInsert = "insert"
	opRemove = "remove"
	opMove   = "move"
	opRows   = "rows"
	opPatch  = "patch"

	opTrim        = "trim"
	opChanged     = "changed"
	opGone        = "gone"
	opScreenState = "state"
	opScreenMeta  = "meta"
)

var ErrUnresolvedPatch = errors.New("patch does not resolve against its base")

type Op struct {
	Op     string                     `json:"op"`
	ID     string                     `json:"id,omitempty"`
	Parent string                     `json:"parent,omitempty"`
	Before string                     `json:"before,omitempty"`
	After  string                     `json:"after,omitempty"`
	First  string                     `json:"first,omitempty"`
	IDs    []string                   `json:"ids,omitempty"`
	Total  int                        `json:"total,omitempty"`
	Prop   string                     `json:"prop,omitempty"`
	Tail   string                     `json:"tail,omitempty"`
	Props  map[string]json.RawMessage `json:"props,omitempty"`
	Fields map[string]json.RawMessage `json:"fields,omitempty"`
	Node   json.RawMessage            `json:"node,omitempty"`
	Rows   []RowOp                    `json:"rows,omitempty"`
}

func (op Op) HasNode() bool {
	return op.Op == opInsert || op.Op == opSet && len(op.Node) > 0
}

func (op Op) Check() error {
	missing := false
	switch op.Op {
	case opSet, opAppend, opRows, opMove, opRemove, opChanged, opGone:
		missing = op.ID == ""
	case opTrim:
		missing = op.ID == "" || op.First == ""
	case opInsert, opScreenState, opScreenMeta:
		missing = len(op.Node) == 0
	default:
		return unresolved("unknown op %q", op.Op)
	}
	if missing {
		return unresolved("op %q lacks a field", op.Op)
	}
	return nil
}

type RowOp struct {
	Op     string                     `json:"op"`
	ID     string                     `json:"id,omitempty"`
	Before string                     `json:"before,omitempty"`
	After  string                     `json:"after,omitempty"`
	Row    json.RawMessage            `json:"row,omitempty"`
	Props  map[string]json.RawMessage `json:"props,omitempty"`
}

func Diff(base, next *Keyed) []Op {
	d := differ{base: base, next: next, ops: make([]Op, 0, 4)}
	d.match()
	if d.m[0] != 0 {
		return append(d.ops,
			Op{Op: opRemove, ID: base.nodes[0].id},
			Op{Op: opInsert, Node: next.appendNode(nil, 0, false)},
		)
	}
	if d.frozen[0] {
		return d.ops
	}
	d.lostTails()
	d.prune()
	d.removals(0)
	for _, j := range d.live {
		if d.kept[j] && !d.frozen[j] {
			d.node(j)
		}
	}
	return d.ops
}

func Apply(base *Keyed, ops []Op) (*Keyed, error) {
	p := patcher{ids: make(map[string]*draftNode, len(base.byID)), w: &valueWriter{}}
	p.root = base.draft(0, nil)
	p.remember(p.root)
	for i, op := range ops {
		if err := p.apply(op); err != nil {
			return nil, fmt.Errorf("op %d (%s): %w", i, op.Op, err)
		}
	}
	if p.root == nil {
		return nil, unresolved("the patch leaves no root")
	}
	return buildKeyed(p.root, base.inputLen)
}

type differ struct {
	base, next *Keyed
	m, r       []int32
	kept       []bool
	frozen     []bool
	live       []int32
	pos, seq   []int32
	ops        []Op
}

func (d *differ) match() {
	d.m = make([]int32, len(d.next.nodes))
	d.r = make([]int32, len(d.base.nodes))
	d.kept = make([]bool, len(d.next.nodes))
	d.frozen = make([]bool, len(d.next.nodes))
	for i := range d.m {
		d.m[i] = -1
	}
	for i := range d.r {
		d.r[i] = -1
	}
	d.visit(0)
}

func (d *differ) visit(j int32) {
	d.live = append(d.live, j)
	n := &d.next.nodes[j]
	if b, ok := d.base.byID[n.id]; ok && d.base.nodes[b].typ == n.typ {
		d.m[j] = b
		d.r[b] = j
		d.kept[j] = true
		if d.base.nodes[b].sub == n.sub {
			d.frozen[j] = true
			return
		}
	}
	for _, c := range n.children {
		d.visit(c)
	}
}

func (d *differ) prune() {
	var queue []int32
	drop := func(j int32) {
		if d.kept[j] {
			d.kept[j] = false
			queue = append(queue, j)
		}
	}
	for _, j := range d.live[1:] {
		if d.kept[j] && !d.parentsKept(j) {
			drop(j)
		}
	}
	for len(queue) > 0 {
		j := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, c := range d.next.nodes[j].children {
			drop(c)
		}
		for _, c := range d.base.nodes[d.m[j]].children {
			if k := d.r[c]; k >= 0 {
				drop(k)
			}
		}
	}
}

func (d *differ) parentsKept(j int32) bool {
	if !d.kept[d.next.nodes[j].parent] {
		return false
	}
	k := d.r[d.base.nodes[d.m[j]].parent]
	return k >= 0 && d.kept[k]
}

func (d *differ) lostTails() {
	for _, j := range d.live[1:] {
		if !d.kept[j] || d.frozen[j] || d.next.above(j) == "" {
			continue
		}
		old := d.base.nodes[d.m[j]].children
		d.kept[j] = len(old) == 0 || slices.ContainsFunc(old, func(c int32) bool { return d.stays(c, j) })
	}
}

func (d *differ) stays(c, j int32) bool {
	k := d.r[c]
	return k >= 0 && d.kept[k] && d.next.nodes[k].parent == j
}

func (d *differ) removals(b int32) {
	children := d.base.nodes[b].children
	if j := d.r[b]; len(d.next.nodes[j].children) > 0 {
		was, above := d.base.above(b), d.next.above(j)
		first := slices.IndexFunc(children, func(c int32) bool { return d.stays(c, j) })
		if first > 0 && above != "" || was != above {
			d.ops = append(d.ops, Op{Op: opTrim, ID: d.base.nodes[b].id, First: d.next.nodes[d.next.nodes[j].children[0]].id})
		}
		if above != "" {
			children = children[max(first, 0):]
		}
	}
	for _, c := range children {
		switch k := d.r[c]; {
		case k < 0 || !d.kept[k]:
			d.ops = append(d.ops, Op{Op: opRemove, ID: d.base.nodes[c].id})
		case !d.frozen[k]:
			d.removals(c)
		}
	}
}

func (d *differ) node(j int32) {
	n := &d.next.nodes[j]
	b := &d.base.nodes[d.m[j]]
	set := Op{Op: opSet, ID: n.id}
	var rest []Op
	for _, k := range changedKeys(b.props, n.props) {
		o, hadOld := b.props[k]
		v, hasNew := n.props[k]
		if hasNew && hadOld {
			if tail, ok := growth(o, v); ok {
				rest = append(rest, Op{Op: opAppend, ID: n.id, Prop: k, Tail: tail})
				continue
			}
			if rows := diffRows(k, o, v); rows != nil {
				rest = append(rest, Op{Op: opRows, ID: n.id, Prop: k, Rows: rows, Total: countRows(v)})
				continue
			}
		}
		if set.Props == nil {
			set.Props = map[string]json.RawMessage{}
		}
		set.Props[k] = orNull(v, hasNew)
	}
	for _, k := range changedKeys(b.fields, n.fields) {
		if set.Fields == nil {
			set.Fields = map[string]json.RawMessage{}
		}
		v, ok := n.fields[k]
		set.Fields[k] = orNull(v, ok)
	}
	if set.Props != nil || set.Fields != nil {
		d.ops = append(d.ops, set)
	}
	d.ops = append(d.ops, rest...)
	d.children(j, n, b)
}

func changedKeys(old, cur map[string]json.RawMessage) []string {
	var changed []string
	shared := 0
	for k, v := range cur {
		o, ok := old[k]
		if ok {
			shared++
		}
		if !ok || !bytes.Equal(o, v) {
			changed = append(changed, k)
		}
	}
	if shared < len(old) {
		for k := range old {
			if _, ok := cur[k]; !ok {
				changed = append(changed, k)
			}
		}
	}
	slices.Sort(changed)
	return changed
}

func orNull(v json.RawMessage, ok bool) json.RawMessage {
	if !ok {
		return json.RawMessage("null")
	}
	return v
}

func (d *differ) children(j int32, n, b *keyedNode) {
	if d.sameChildren(n.children, b.children) {
		return
	}
	if d.pos == nil {
		d.pos = make([]int32, len(d.next.nodes))
	}
	for i, c := range n.children {
		d.pos[c] = int32(i)
	}
	d.seq = d.seq[:0]
	for _, c := range b.children {
		if k := d.r[c]; k >= 0 && d.kept[k] && d.next.nodes[k].parent == j {
			d.seq = append(d.seq, d.pos[k])
		}
	}
	stay := stayMarks(d.seq, len(n.children))
	for i := len(n.children) - 1; i >= 0; i-- {
		if stay[i] {
			continue
		}
		c := n.children[i]
		before := ""
		if i+1 < len(n.children) {
			before = d.next.nodes[n.children[i+1]].id
		}
		after := d.next.above(j)
		if i > 0 {
			after = d.next.nodes[n.children[i-1]].id
		}
		if d.kept[c] {
			d.ops = append(d.ops, Op{Op: opMove, ID: d.next.nodes[c].id, Parent: n.id, Before: before, After: after})
			continue
		}
		d.ops = append(d.ops, Op{Op: opInsert, Parent: n.id, Before: before, After: after, Node: d.next.appendNode(nil, c, false)})
	}
}

func (d *differ) sameChildren(next, base []int32) bool {
	if len(next) != len(base) {
		return false
	}
	for i, c := range next {
		if d.m[c] != base[i] || !d.kept[c] {
			return false
		}
	}
	return true
}

func growth(old, cur json.RawMessage) (string, bool) {
	if len(old) < 3 || len(cur) <= len(old) || old[0] != '"' || cur[0] != '"' {
		return "", false
	}
	head := old[:len(old)-1]
	if !bytes.HasPrefix(cur, head) {
		return "", false
	}
	tailRaw := cur[len(head):]
	var tail string
	if json.Unmarshal(append([]byte{'"'}, tailRaw...), &tail) != nil {
		return "", false
	}
	if !bytes.Equal(appendQuoted(nil, tail)[1:], tailRaw) {
		return "", false
	}
	return tail, true
}

type rowSet struct {
	ids  []string
	rows []json.RawMessage
}

func parseRows(raw json.RawMessage) (rowSet, bool) {
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil {
		return rowSet{}, false
	}
	rs := rowSet{ids: make([]string, len(rows)), rows: rows}
	seen := make(map[string]bool, len(rows))
	for i, row := range rows {
		id, ok := rowID(row)
		if !ok || seen[id] {
			return rowSet{}, false
		}
		seen[id] = true
		rs.ids[i] = id
	}
	return rs, true
}

func rowID(row json.RawMessage) (string, bool) {
	var head struct {
		ID string `json:"id"`
	}
	if len(row) == 0 || row[0] != '{' || json.Unmarshal(row, &head) != nil {
		return "", false
	}
	return head.ID, head.ID != ""
}

func (rs *rowSet) indexOf(id string) int {
	return slices.Index(rs.ids, id)
}

func (rs *rowSet) place(id, before string, row json.RawMessage) bool {
	at := len(rs.ids)
	if before != "" {
		if at = rs.indexOf(before); at < 0 {
			return false
		}
	}
	rs.ids = slices.Insert(rs.ids, at, id)
	rs.rows = slices.Insert(rs.rows, at, row)
	return true
}

func (rs *rowSet) take(id string) (json.RawMessage, bool) {
	at := rs.indexOf(id)
	if at < 0 {
		return nil, false
	}
	row := rs.rows[at]
	rs.ids = slices.Delete(rs.ids, at, at+1)
	rs.rows = slices.Delete(rs.rows, at, at+1)
	return row, true
}

func (rs *rowSet) json() json.RawMessage {
	out := []byte{'['}
	for i, row := range rs.rows {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, row...)
	}
	return append(out, ']')
}

func diffRows(prop string, old, cur json.RawMessage) []RowOp {
	if prop != "items" && prop != "rows" {
		return nil
	}
	o, ok := parseRows(old)
	if !ok {
		return nil
	}
	c, ok := parseRows(cur)
	if !ok {
		return nil
	}
	oldAt := positions(o.ids)
	ops := c.changes(o.ids, 0, len(c.ids), "", false, func(i int) bool { return bytes.Equal(o.rows[oldAt[c.ids[i]]], c.rows[i]) })
	cost := 0
	for _, op := range ops {
		cost += rowOpOverhead + len(op.ID) + len(op.Before) + len(op.Row)
	}
	if len(ops) == 0 || cost >= len(cur) {
		return nil
	}
	return ops
}

func positions(ids []string) map[string]int {
	at := make(map[string]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	return at
}

func (rs *rowSet) changes(old []string, lo, hi int, above string, whole bool, same func(i int) bool) []RowOp {
	oldAt, newAt := positions(old), positions(rs.ids)
	held := func(id string) bool {
		i, ok := newAt[id]
		return ok && i >= lo && i < hi
	}
	var ops []RowOp
	seq := make([]int32, 0, len(old))
	for _, id := range old {
		if !held(id) {
			ops = append(ops, RowOp{Op: opRemove, ID: id})
			continue
		}
		seq = append(seq, int32(newAt[id]))
	}
	stay := stayMarks(seq, len(rs.ids))
	fresh := make([]bool, len(rs.ids))
	for i := lo; i < hi; i++ {
		switch _, ok := oldAt[rs.ids[i]]; {
		case !ok || whole && !same(i):
			stay[i], fresh[i] = false, true
		case !same(i):
			ops = append(ops, RowOp{Op: opSet, ID: rs.ids[i], Row: rs.rows[i]})
		}
	}
	for i := hi - 1; i >= lo; i-- {
		if stay[i] {
			continue
		}
		before, after := "", above
		if i+1 < len(rs.ids) {
			before = rs.ids[i+1]
		}
		if i > 0 {
			after = rs.ids[i-1]
		}
		if !fresh[i] {
			ops = append(ops, RowOp{Op: opMove, ID: rs.ids[i], Before: before, After: after})
			continue
		}
		ops = append(ops, RowOp{Op: opInsert, Before: before, After: after, Row: rs.rows[i]})
	}
	return ops
}

func stayMarks(seq []int32, n int) []bool {
	stay := make([]bool, n)
	if len(seq) == 0 {
		return stay
	}
	tails := make([]int, 0, len(seq))
	prev := make([]int, len(seq))
	for i, v := range seq {
		at, _ := slices.BinarySearchFunc(tails, v, func(t int, v int32) int {
			return cmp.Compare(seq[t], v)
		})
		prev[i] = -1
		if at > 0 {
			prev[i] = tails[at-1]
		}
		if at == len(tails) {
			tails = append(tails, i)
		} else {
			tails[at] = i
		}
	}
	for i := tails[len(tails)-1]; i >= 0; i = prev[i] {
		stay[seq[i]] = true
	}
	return stay
}

type patcher struct {
	root *draftNode
	ids  map[string]*draftNode
	w    *valueWriter
}

func (p *patcher) apply(op Op) error {
	switch op.Op {
	case opSet:
		return p.set(op)
	case opAppend:
		return p.appendTail(op)
	case opInsert:
		return p.insert(op)
	case opRemove:
		return p.remove(op)
	case opMove:
		return p.move(op)
	case opRows:
		return p.rows(op)
	}
	return unresolved("unknown op %q", op.Op)
}

func (p *patcher) set(op Op) error {
	n, err := p.node(op.ID)
	if err != nil {
		return err
	}
	props, err := p.patchMap(n.props, op.Props)
	if err != nil {
		return err
	}
	fields, err := p.patchMap(n.fields, op.Fields)
	if err != nil {
		return err
	}
	n.props, n.fields = props, fields
	return nil
}

func (p *patcher) patchMap(cur, changes map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	if len(changes) == 0 {
		return cur, nil
	}
	out := maps.Clone(cur)
	if out == nil {
		out = map[string]json.RawMessage{}
	}
	for k, v := range changes {
		c, err := p.w.canonical(v)
		if err != nil {
			return nil, unresolved("%q: %v", k, err)
		}
		if string(c) == "null" {
			delete(out, k)
			continue
		}
		out[k] = c
	}
	return nilIfEmpty(out), nil
}

func (p *patcher) appendTail(op Op) error {
	n, err := p.node(op.ID)
	if err != nil {
		return err
	}
	cur := n.props[op.Prop]
	if len(cur) < 2 || cur[0] != '"' {
		return unresolved("prop %q of %q is not a string", op.Prop, op.ID)
	}
	props := maps.Clone(n.props)
	props[op.Prop] = append(slices.Clone(cur[:len(cur)-1]), appendQuoted(nil, op.Tail)[1:]...)
	n.props = props
	return nil
}

func (p *patcher) insert(op Op) error {
	node, err := p.parseInsert(op.Node)
	if err != nil {
		return err
	}
	if op.Parent == "" {
		if p.root != nil {
			return unresolved("the tree already has a root")
		}
		p.root = node
		return p.remember(node)
	}
	parent, err := p.node(op.Parent)
	if err != nil {
		return err
	}
	at, err := childPosition(parent, op.Before)
	if err != nil {
		return err
	}
	if err := p.remember(node); err != nil {
		return err
	}
	node.parent = parent
	parent.children = slices.Insert(parent.children, at, node)
	return nil
}

func (p *patcher) remove(op Op) error {
	n, err := p.node(op.ID)
	if err != nil {
		return err
	}
	if n.parent == nil {
		p.root = nil
	} else {
		at := slices.Index(n.parent.children, n)
		n.parent.children = slices.Delete(n.parent.children, at, at+1)
	}
	p.forget(n)
	return nil
}

func (p *patcher) move(op Op) error {
	n, err := p.node(op.ID)
	if err != nil {
		return err
	}
	parent, err := p.node(op.Parent)
	if err != nil {
		return err
	}
	if n.parent == nil || op.Before == op.ID {
		return unresolved("cannot move %q", op.ID)
	}
	for a := parent; a != nil; a = a.parent {
		if a == n {
			return unresolved("cannot move %q into its own subtree", op.ID)
		}
	}
	from := slices.Index(n.parent.children, n)
	n.parent.children = slices.Delete(n.parent.children, from, from+1)
	at, err := childPosition(parent, op.Before)
	if err != nil {
		return err
	}
	n.parent = parent
	parent.children = slices.Insert(parent.children, at, n)
	return nil
}

func (p *patcher) rows(op Op) error {
	n, err := p.node(op.ID)
	if err != nil {
		return err
	}
	rs, ok := parseRows(n.props[op.Prop])
	if !ok {
		return unresolved("prop %q of %q is not an array of rows with ids", op.Prop, op.ID)
	}
	for _, ro := range op.Rows {
		if err := applyRow(&rs, p.w, ro); err != nil {
			return err
		}
	}
	props := maps.Clone(n.props)
	props[op.Prop] = rs.json()
	n.props = props
	return nil
}

func applyRow(rs *rowSet, w *valueWriter, ro RowOp) error {
	switch ro.Op {
	case opRemove:
		if _, ok := rs.take(ro.ID); !ok {
			return unresolved("unknown row %q", ro.ID)
		}
	case opMove:
		row, ok := rs.take(ro.ID)
		if !ok || ro.Before == ro.ID || !rs.place(ro.ID, ro.Before, row) {
			return unresolved("cannot move row %q before %q", ro.ID, ro.Before)
		}
	case opSet, opInsert:
		row, err := w.canonical(ro.Row)
		if err != nil {
			return unresolved("row: %v", err)
		}
		id, ok := rowID(row)
		if !ok || (ro.Op == opSet && id != ro.ID) {
			return unresolved("row has no usable id")
		}
		if ro.Op == opSet {
			at := rs.indexOf(id)
			if at < 0 {
				return unresolved("unknown row %q", id)
			}
			rs.rows[at] = row
			return nil
		}
		if rs.indexOf(id) >= 0 || !rs.place(id, ro.Before, row) {
			return unresolved("cannot insert row %q before %q", id, ro.Before)
		}
	case opPatch:
		at := rs.indexOf(ro.ID)
		if at < 0 {
			return unresolved("unknown row %q", ro.ID)
		}
		row, err := patchRow(w, rs.rows[at], ro.Props)
		if err != nil {
			return err
		}
		rs.rows[at] = row
	default:
		return unresolved("unknown row op %q", ro.Op)
	}
	return nil
}

func patchRow(w *valueWriter, row json.RawMessage, changes map[string]json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(row, &fields); err != nil {
		return nil, unresolved("row is not an object")
	}
	for k, v := range changes {
		c, err := w.canonical(v)
		if err != nil {
			return nil, unresolved("row prop %q: %v", k, err)
		}
		if k == "id" {
			return nil, unresolved("a patch cannot change the id of a row")
		}
		if string(c) == "null" {
			delete(fields, k)
			continue
		}
		fields[k] = c
	}
	return append(appendMap([]byte{'{'}, fields), '}'), nil
}

func (p *patcher) node(id string) (*draftNode, error) {
	n, ok := p.ids[id]
	if !ok {
		return nil, unresolved("unknown id %q", id)
	}
	return n, nil
}

func (p *patcher) remember(n *draftNode) error {
	if _, ok := p.ids[n.id]; ok {
		return unresolved("id %q already exists", n.id)
	}
	p.ids[n.id] = n
	for _, c := range n.children {
		if err := p.remember(c); err != nil {
			return err
		}
	}
	return nil
}

func (p *patcher) forget(n *draftNode) {
	delete(p.ids, n.id)
	for _, c := range n.children {
		p.forget(c)
	}
}

func childPosition(parent *draftNode, before string) (int, error) {
	if before == "" {
		return len(parent.children), nil
	}
	for i, c := range parent.children {
		if c.id == before {
			return i, nil
		}
	}
	return 0, unresolved("%q is not a child of %q", before, parent.id)
}

func (p *patcher) parseInsert(raw json.RawMessage) (*draftNode, error) {
	dec := newTreeDecoder(raw)
	node, err := readDraft(dec, p.w)
	if err != nil {
		return nil, unresolved("node: %v", err)
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, unresolved("node: %v", errTrailingData)
	}
	if node.id == "" {
		return nil, unresolved("node has no id")
	}
	if err := assignIDs(node, false); err != nil {
		return nil, unresolved("node: %v", err)
	}
	return node, nil
}

func nilIfEmpty(props map[string]json.RawMessage) map[string]json.RawMessage {
	if len(props) == 0 {
		return nil
	}
	return props
}

func unresolved(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnresolvedPatch, fmt.Sprintf(format, args...))
}
