package sdui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"maps"
	"slices"
)

const (
	TypeTranscript = "transcript"
	PropWindowed   = "windowed"
	PropAbove      = "above"

	PartState = "state"
	PartMeta  = "meta"

	MaxFrame = 256 << 10

	markBytes = 8
)

var RowProps = map[string]string{"list": "items", "tree": "items", "table": "rows"}

type HaveRow struct {
	ID   string `json:"id"`
	Mark string `json:"mark"`
}

type HaveList struct {
	Rows  []HaveRow `json:"rows"`
	Start bool      `json:"start"`
	End   bool      `json:"end"`
}

type ScreenHave struct {
	Parts map[string]string   `json:"parts,omitempty"`
	Lists map[string]HaveList `json:"lists,omitempty"`
}

type Marks struct {
	Parts map[string]string            `json:"parts,omitempty"`
	Rows  map[string]map[string]string `json:"rows,omitempty"`
}

type Live struct {
	Tree  *Keyed
	state json.RawMessage
	meta  json.RawMessage
	parts map[string]string
	lists map[string]*liveList
}

type liveList struct {
	rowSet
	marks []string
	above string
}

type LiveScreen struct {
	Tree  *Keyed
	State json.RawMessage
	Meta  json.RawMessage
}

func ReadLive(compiled []byte) (LiveScreen, error) {
	var parts struct {
		Tree  json.RawMessage `json:"tree"`
		State json.RawMessage `json:"state"`
		Meta  json.RawMessage `json:"meta"`
	}
	if err := jsonv2.Unmarshal(compiled, &parts); err != nil {
		return LiveScreen{}, fmt.Errorf("%w: %v", ErrInvalidTree, err)
	}
	tree, err := IndexKeyed(parts.Tree)
	if err != nil {
		return LiveScreen{}, fmt.Errorf("%w: %w", ErrInvalidTree, err)
	}
	return LiveScreen{Tree: tree, State: parts.State, Meta: parts.Meta}, nil
}

func (sc LiveScreen) For(v View, prev *Live) *Live {
	return sc.Show(v.Of(sc.Tree), prev)
}

func (sc LiveScreen) Show(tree *Keyed, prev *Live) *Live {
	same := prev != nil && prev.Tree == tree
	if same && bytes.Equal(prev.state, sc.State) && bytes.Equal(prev.meta, sc.Meta) {
		return prev
	}
	l := &Live{Tree: tree, state: sc.State, meta: sc.Meta}
	if same {
		l.parts, l.lists = maps.Clone(prev.parts), prev.lists
	} else {
		l.parts, l.lists = map[string]string{}, map[string]*liveList{}
		l.frame(prev)
	}
	l.parts[PartMeta] = markOf(sc.Meta)
	delete(l.parts, PartState)
	if len(sc.State) > 0 {
		l.parts[PartState] = markOf(sc.State)
	}
	return l
}

func markOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:markBytes])
}

func isList(typ string) bool {
	return typ == TypeTranscript || RowProps[typ] != ""
}

func (k *Keyed) above(i int32) string {
	raw := k.nodes[i].props[PropAbove]
	if len(raw) == 0 || k.nodes[i].typ != TypeTranscript || len(k.nodes[i].children) == 0 {
		return ""
	}
	var id string
	_ = json.Unmarshal(raw, &id)
	return id
}

func (k *Keyed) outer() (chain []int32) {
	for i := int32(0); ; i = k.nodes[i].children[0] {
		if isList(k.nodes[i].typ) {
			return chain
		}
		chain = append(chain, i)
		if len(k.nodes[i].children) != 1 {
			return chain
		}
	}
}

func (l *Live) frame(prev *Live) {
	chain := l.Tree.outer()
	for _, i := range chain {
		l.parts[l.Tree.nodes[i].id] = markOf(l.own(nil, i))
	}
	inner := []int32{0}
	if len(chain) > 0 {
		inner = l.Tree.nodes[chain[len(chain)-1]].children
	}
	for _, i := range inner {
		l.part(i, prev)
	}
}

func (l *Live) own(dst []byte, i int32) []byte {
	n := l.Tree.nodes[i]
	dst = n.appendHead(dst, false, RowProps[n.typ])
	dst = append(dst, `,"children":[`...)
	if n.typ != TypeTranscript {
		for j, c := range n.children {
			if j > 0 {
				dst = append(dst, ',')
			}
			dst = appendQuoted(dst, l.Tree.nodes[c].id)
		}
	}
	return append(dst, `]}`...)
}

func (l *Live) part(i int32, prev *Live) {
	n := &l.Tree.nodes[i]
	if !isList(n.typ) {
		l.parts[n.id] = markOf(l.shell(nil, i, prev))
		return
	}
	l.list(i, prev)
}

func (l *Live) shell(dst []byte, i int32, prev *Live) []byte {
	n := &l.Tree.nodes[i]
	if isList(n.typ) {
		l.list(i, prev)
		return appendQuoted(dst, n.id)
	}
	dst = n.appendHead(dst, false, "")
	dst = append(dst, `,"children":[`...)
	for j, c := range n.children {
		if j > 0 {
			dst = append(dst, ',')
		}
		dst = l.shell(dst, c, prev)
	}
	return append(dst, `]}`...)
}

func (l *Live) list(i int32, prev *Live) {
	n := &l.Tree.nodes[i]
	var old *liveList
	var was int32
	if prev != nil {
		old = prev.lists[n.id]
		was = prev.Tree.byID[n.id]
	}
	if old != nil && prev.Tree.nodes[was].sub == n.sub {
		l.parts[n.id], l.lists[n.id] = prev.parts[n.id], old
		return
	}
	l.parts[n.id] = markOf(l.own(nil, i))
	list := &liveList{above: l.Tree.above(i)}
	if n.typ == TypeTranscript {
		list.children(l.Tree, i, prev, old)
	} else if rows, ok := parseRows(n.props[RowProps[n.typ]]); ok || len(n.props[RowProps[n.typ]]) == 0 {
		list.rowSet = rows
		list.mark(old)
	} else {
		l.parts[n.id] = markOf(l.Tree.appendNode(nil, i, false))
		return
	}
	l.lists[n.id] = list
}

func (list *liveList) children(tree *Keyed, i int32, prev *Live, old *liveList) {
	var at map[string]int
	if old != nil {
		at = positions(old.ids)
	}
	for _, c := range tree.nodes[i].children {
		n := &tree.nodes[c]
		list.ids = append(list.ids, n.id)
		if j, ok := at[n.id]; ok && prev.Tree.nodes[prev.Tree.byID[n.id]].sub == n.sub {
			list.rows, list.marks = append(list.rows, old.rows[j]), append(list.marks, old.marks[j])
			continue
		}
		raw := tree.appendNode(nil, c, false)
		list.rows, list.marks = append(list.rows, raw), append(list.marks, markOf(raw))
	}
}

func (list *liveList) mark(old *liveList) {
	var at map[string]int
	if old != nil {
		at = positions(old.ids)
	}
	list.marks = make([]string, len(list.ids))
	for i, id := range list.ids {
		if j, ok := at[id]; ok && bytes.Equal(old.rows[j], list.rows[i]) {
			list.marks[i] = old.marks[j]
			continue
		}
		list.marks[i] = markOf(list.rows[i])
	}
}

func (l *Live) Marks() Marks {
	return l.marksSince(&Live{})
}

func (l *Live) marksSince(prev *Live) Marks {
	m := Marks{Parts: map[string]string{}, Rows: map[string]map[string]string{}}
	for id, mark := range l.parts {
		if prev.parts[id] != mark {
			m.Parts[id] = mark
		}
	}
	for id, list := range l.lists {
		old := prev.lists[id]
		if old == list {
			continue
		}
		known := map[string]string{}
		if old != nil {
			for i, row := range old.ids {
				known[row] = old.marks[i]
			}
		}
		rows := map[string]string{}
		for i, row := range list.ids {
			if known[row] != list.marks[i] {
				rows[row] = list.marks[i]
			}
		}
		if len(rows) > 0 {
			m.Rows[id] = rows
		}
	}
	return m
}

func (l *Live) JSON() json.RawMessage {
	tree := l.Tree.JSON()
	out := make([]byte, 0, len(tree)+len(l.state)+len(l.meta)+32)
	out = append(append(out, `{"tree":`...), tree...)
	if len(l.state) > 0 {
		out = append(append(out, `,"state":`...), l.state...)
	}
	if len(l.meta) > 0 {
		out = append(append(out, `,"meta":`...), l.meta...)
	}
	return append(out, '}')
}

func (l *Live) Since(prev *Live) ([]Op, Marks) {
	if l == prev {
		return nil, Marks{}
	}
	ops := Diff(prev.Tree, l.Tree)
	if !bytes.Equal(prev.state, l.state) {
		ops = append(ops, Op{Op: opScreenState, Node: orNull(l.state, len(l.state) > 0)})
	}
	if !bytes.Equal(prev.meta, l.meta) {
		ops = append(ops, Op{Op: opScreenMeta, Node: orNull(l.meta, len(l.meta) > 0)})
	}
	return ops, l.marksSince(prev)
}

func (l *Live) Size() int {
	return l.Tree.plainLen()
}

func (l *Live) Named(list string, changed, gone []string) []Op {
	shown, ok := l.lists[list]
	if !ok {
		return nil
	}
	held := positions(shown.ids)
	hidden := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { _, ok := held[id]; return ok })
	}
	var ops []Op
	if ids := hidden(changed); len(ids) > 0 && shown.above != "" {
		ops = append(ops, Op{Op: opChanged, ID: list, IDs: ids})
	}
	if ids := hidden(gone); len(ids) > 0 {
		ops = append(ops, Op{Op: opGone, ID: list, IDs: ids})
	}
	return ops
}

type Row struct {
	ID   string
	Mark string
	JSON json.RawMessage
}

type RowsFound struct {
	Rows       []Row
	Missing    []string
	Outside    bool
	Start, End bool
}

func (l *Live) Rows(list string, ask RowsAsk) (RowsFound, bool) {
	shown, ok := l.lists[list]
	if !ok {
		return RowsFound{}, false
	}
	at := positions(shown.ids)
	if len(ask.IDs) > 0 {
		var out RowsFound
		for _, id := range ask.IDs {
			if i, ok := at[id]; ok {
				out.Rows = append(out.Rows, shown.row(i))
			} else {
				out.Missing = append(out.Missing, id)
			}
		}
		out.Outside = shown.above != "" && len(out.Missing) > 0
		return out, true
	}
	lo, hi := 0, len(shown.ids)
	if ask.Before != "" {
		if hi, ok = at[ask.Before]; !ok || hi == 0 && shown.above != "" {
			return RowsFound{Outside: shown.above != "", Missing: []string{ask.Before}}, true
		}
	}
	if ask.After != "" {
		if lo, ok = at[ask.After]; !ok {
			return RowsFound{Outside: shown.above != "", Missing: []string{ask.After}}, true
		}
		lo++
	}
	// The live tail bypasses the plugin pager. Keep a tool group together
	// here too, even when the group alone exceeds the requested count.
	joined := func(i int) bool {
		if i <= 0 || i >= len(shown.ids) || l.Tree.nodes[l.Tree.byID[list]].typ != TypeTranscript {
			return false
		}
		group := func(j int) []byte {
			n := l.Tree.nodes[l.Tree.byID[shown.ids[j]]]
			if n.typ != "toolCard" {
				return nil
			}
			return n.props["group"]
		}
		g := group(i)
		return len(g) > 0 && bytes.Equal(g, group(i-1))
	}
	if ask.After != "" {
		end := hi
		hi = max(lo, min(hi, lo+ask.Count))
		for hi < end && joined(hi) {
			hi++
		}
	} else {
		lo = max(lo, hi-ask.Count)
		for joined(lo) {
			lo--
		}
	}
	out := RowsFound{Start: lo == 0 && shown.above == "", End: hi == len(shown.ids)}
	for i := lo; i < hi; i++ {
		out.Rows = append(out.Rows, shown.row(i))
	}
	return out, true
}

func (f RowsFound) With(older LiveScreen, v View, start, end bool) RowsFound {
	if older.Tree != nil {
		f.Rows = append(f.Rows, older.RowsFor(v)...)
	}
	f.Start, f.End = start, end
	return f
}

func (f RowsFound) Page(rev int64, p ViewRows) (RowsPage, error) {
	out := RowsPage{Rev: rev, Rows: []json.RawMessage{}, IDs: []string{}, Marks: map[string]string{}, Start: f.Start, End: f.End}
	rows, back := f.Rows, p.Before != "" || p.After == ""
	switch {
	case len(p.IDs) > 0:
		out.Start, out.End, back = false, false, false
		found := map[string]bool{}
		for _, row := range rows {
			found[row.ID] = true
		}
		for _, id := range p.IDs {
			if !found[id] {
				out.Gone = append(out.Gone, id)
			}
		}
	case len(rows) == 0 && !f.Start && !f.End:
		out.Gone = f.Missing
	}
	size, lo, hi := 0, 0, len(rows)
	for n := range rows {
		i := n
		if back {
			i = len(rows) - 1 - n
		}
		if size += len(rows[i].JSON); size > MaxFrame && n > 0 {
			if back {
				lo, out.Start = i+1, false
			} else {
				hi, out.End = i, false
			}
			break
		}
	}
	for _, row := range rows[lo:hi] {
		out.IDs = append(out.IDs, row.ID)
		out.Marks[row.ID] = row.Mark
		if p.Have[row.ID] != row.Mark {
			out.Rows = append(out.Rows, row.JSON)
		}
	}
	return out, nil
}

func (list *liveList) row(i int) Row {
	return Row{ID: list.ids[i], Mark: list.marks[i], JSON: list.rows[i]}
}

func (l *Live) Resume(have *ScreenHave) ([]Op, bool) {
	if have == nil || have.Parts[l.Tree.nodes[0].id] == "" {
		return nil, false
	}
	r := resume{Live: l, have: have}
	chain := l.Tree.outer()
	for _, i := range chain {
		if !r.outer(i) {
			return nil, false
		}
	}
	last := int32(0)
	inner := []int32{0}
	if len(chain) > 0 {
		last = chain[len(chain)-1]
		inner = l.Tree.nodes[last].children
	}
	for _, i := range inner {
		if have.Parts[l.Tree.nodes[i].id] != "" && !r.part(i) {
			return nil, false
		}
	}
	for _, id := range slices.Sorted(maps.Keys(have.Parts)) {
		if _, shown := l.Tree.byID[id]; !shown && id != PartState && id != PartMeta {
			r.ops = append(r.ops, Op{Op: opRemove, ID: id})
		}
	}
	if l.parts[PartState] != have.Parts[PartState] {
		r.ops = append(r.ops, Op{Op: opScreenState, Node: orNull(l.state, len(l.state) > 0)})
	}
	if l.parts[PartMeta] != have.Parts[PartMeta] {
		r.ops = append(r.ops, Op{Op: opScreenMeta, Node: orNull(l.meta, len(l.meta) > 0)})
	}
	return r.ops, true
}

type resume struct {
	*Live
	have *ScreenHave
	ops  []Op
}

func (r *resume) outer(i int32) bool {
	n := &r.Tree.nodes[i]
	mark := r.have.Parts[n.id]
	if mark == r.parts[n.id] {
		return true
	}
	if mark == "" {
		return false
	}
	r.ops = append(r.ops, Op{Op: opSet, ID: n.id, Node: r.bare(i)})
	for j := len(n.children) - 1; j >= 0; j-- {
		c := n.children[j]
		op := r.place(c)
		if id := r.Tree.nodes[c].id; r.have.Parts[id] != "" {
			op.Op, op.ID = opMove, id
		} else {
			r.drop(c)
			op.Op, op.Node = opInsert, r.Tree.appendNode(nil, c, false)
		}
		r.ops = append(r.ops, op)
	}
	return true
}

func (r *resume) bare(i int32) json.RawMessage {
	n := r.Tree.nodes[i]
	return append(n.appendHead(nil, false, RowProps[n.typ]), '}')
}

func (r *resume) place(i int32) Op {
	parent := &r.Tree.nodes[r.Tree.nodes[i].parent]
	j := slices.Index(parent.children, i)
	op := Op{Parent: parent.id}
	if j+1 < len(parent.children) {
		op.Before = r.Tree.nodes[parent.children[j+1]].id
	}
	if j > 0 {
		op.After = r.Tree.nodes[parent.children[j-1]].id
	}
	return op
}

func (r *resume) drop(i int32) {
	n := &r.Tree.nodes[i]
	if r.have.Parts[n.id] != "" {
		r.ops = append(r.ops, Op{Op: opRemove, ID: n.id})
	}
	if n.typ == TypeTranscript {
		return
	}
	for _, c := range n.children {
		r.drop(c)
	}
}

func (r *resume) part(i int32) bool {
	n := &r.Tree.nodes[i]
	if isList(n.typ) {
		return r.list(i)
	}
	if r.parts[n.id] == "" {
		return r.nested(i)
	}
	if r.have.Parts[n.id] == r.parts[n.id] {
		return r.nested(i)
	}
	if n.parent < 0 {
		return false
	}
	place := r.place(i)
	r.drop(i)
	place.Op, place.Node = opInsert, r.Tree.appendNode(nil, i, false)
	r.ops = append(r.ops, place)
	return true
}

func (r *resume) nested(i int32) bool {
	for _, c := range r.Tree.nodes[i].children {
		if !r.part(c) {
			return false
		}
	}
	return true
}

func (r *resume) list(i int32) bool {
	n := &r.Tree.nodes[i]
	list, held := r.lists[n.id], r.have.Lists[n.id]
	if list != nil && r.have.Parts[n.id] != "" {
		if rows, ok := list.resume(held, n.typ == TypeTranscript, r.have.Parts[n.id] != r.parts[n.id]); ok {
			if r.have.Parts[n.id] != r.parts[n.id] {
				r.ops = append(r.ops, Op{Op: opSet, ID: n.id, Node: r.bare(i)})
			}
			r.rows(n, rows)
			return true
		}
	} else if list == nil && r.have.Parts[n.id] == r.parts[n.id] {
		return true
	}
	if n.parent < 0 {
		return false
	}
	place := r.place(i)
	r.drop(i)
	place.Op, place.Node = opInsert, r.Tree.appendNode(nil, i, false)
	r.ops = append(r.ops, place)
	return true
}

func (r *resume) rows(n *keyedNode, rows []RowOp) {
	if n.typ != TypeTranscript {
		if len(rows) > 0 {
			r.ops = append(r.ops, Op{Op: opRows, ID: n.id, Prop: RowProps[n.typ], Rows: rows, Total: len(r.lists[n.id].ids)})
		}
		return
	}
	for _, row := range rows {
		op := Op{Op: row.Op, ID: row.ID, Before: row.Before, After: row.After, Node: row.Row}
		switch row.Op {
		case opInsert, opMove:
			op.Parent = n.id
		case opTrim:
			op = Op{Op: opTrim, ID: n.id, First: row.ID}
		}
		r.ops = append(r.ops, op)
	}
}

func (list *liveList) resume(have HaveList, nodes, moved bool) ([]RowOp, bool) {
	at := positions(list.ids)
	var held []string
	marks := make(map[string]string, len(have.Rows))
	hidden := 0
	for _, row := range have.Rows {
		if _, dup := marks[row.ID]; dup || row.ID == "" {
			return nil, false
		}
		marks[row.ID] = row.Mark
		if _, ok := at[row.ID]; !ok && list.above != "" && len(held) == 0 {
			hidden++
			continue
		}
		held = append(held, row.ID)
	}
	var ops []RowOp
	if nodes && len(list.ids) > 0 && (hidden > 0 || moved) {
		ops = append(ops, RowOp{Op: opTrim, ID: list.ids[0]})
	}
	seq := make([]int32, 0, len(held))
	for _, id := range held {
		if i, ok := at[id]; ok {
			seq = append(seq, int32(i))
		}
	}
	lo, hi := 0, len(list.ids)
	if len(seq) == 0 {
		switch {
		case hidden > 0 && !have.End:
			return ops, true
		case !have.Start || !have.End:
			return nil, false
		}
	} else {
		stay := stayMarks(seq, len(list.ids))
		if !have.Start && hidden == 0 {
			lo = slices.Index(stay, true)
		}
		if !have.End {
			for hi > 0 && !stay[hi-1] {
				hi--
			}
		}
	}
	return append(ops, list.changes(held, lo, hi, list.above, nodes, func(i int) bool { return marks[list.ids[i]] == list.marks[i] })...), true
}

func countRows(raw json.RawMessage) int {
	rows, _ := parseRows(raw)
	return len(rows.ids)
}
