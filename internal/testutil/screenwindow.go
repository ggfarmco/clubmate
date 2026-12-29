package testutil

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"clubmate/pkg/sdui"
)

type ScreenWindow struct {
	State, Meta json.RawMessage
	Fetch       map[string][]string

	root  *windowNode
	nodes map[string]*windowNode
	marks sdui.Marks
}

type windowNode struct {
	id, typ    string
	fields     map[string]json.RawMessage
	props      map[string]json.RawMessage
	children   []*windowNode
	parent     *windowNode
	start, end bool
	missing    bool
}

func NewScreenWindow(reset json.RawMessage, marks *sdui.Marks) (*ScreenWindow, error) {
	var screen struct {
		Tree  json.RawMessage `json:"tree"`
		State json.RawMessage `json:"state"`
		Meta  json.RawMessage `json:"meta"`
	}
	if err := json.Unmarshal(reset, &screen); err != nil {
		return nil, err
	}
	w := &ScreenWindow{State: screen.State, Meta: screen.Meta, nodes: map[string]*windowNode{}}
	root, err := readWindowNode(screen.Tree)
	if err != nil {
		return nil, err
	}
	w.root = root
	w.keep(root, nil)
	w.learn(marks)
	return w, nil
}

func readWindowNode(raw json.RawMessage) (*windowNode, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	n := &windowNode{fields: fields, props: map[string]json.RawMessage{}, end: true}
	var children []json.RawMessage
	for name, into := range map[string]any{"id": &n.id, "type": &n.typ, "props": &n.props, "children": &children} {
		if v, ok := fields[name]; ok {
			if err := json.Unmarshal(v, into); err != nil {
				return nil, err
			}
			delete(fields, name)
		}
	}
	if n.id == "" || n.typ == "" {
		return nil, fmt.Errorf("a node without id or type: %s", raw)
	}
	n.start = len(n.props[sdui.PropAbove]) == 0
	for _, c := range children {
		child, err := readWindowNode(c)
		if err != nil {
			return nil, err
		}
		n.children = append(n.children, child)
	}
	return n, nil
}

func (w *ScreenWindow) keep(n, parent *windowNode) {
	n.parent = parent
	w.nodes[n.id] = n
	for _, c := range n.children {
		w.keep(c, n)
	}
}

func (w *ScreenWindow) drop(n *windowNode) {
	if n.parent != nil {
		n.parent.children = slices.DeleteFunc(n.parent.children, func(c *windowNode) bool { return c == n })
	}
	w.forget(n)
}

func (w *ScreenWindow) forget(n *windowNode) {
	if w.nodes[n.id] == n {
		delete(w.nodes, n.id)
	}
	for _, c := range n.children {
		w.forget(c)
	}
}

func (w *ScreenWindow) learn(marks *sdui.Marks) {
	if w.marks.Parts == nil {
		w.marks = sdui.Marks{Parts: map[string]string{}, Rows: map[string]map[string]string{}}
	}
	if marks == nil {
		return
	}
	maps.Copy(w.marks.Parts, marks.Parts)
	for list, rows := range marks.Rows {
		if w.marks.Rows[list] == nil {
			w.marks.Rows[list] = map[string]string{}
		}
		maps.Copy(w.marks.Rows[list], rows)
	}
}

func (w *ScreenWindow) Apply(ops []sdui.Op, marks *sdui.Marks) error {
	tails := map[*windowNode]string{}
	for i := 0; i < len(ops); {
		n := 1
		var err error
		if list := w.nodes[ops[i].Parent]; ops[i].Parent != "" && list != nil && list.typ == sdui.TypeTranscript {
			for i+n < len(ops) && ops[i+n].Parent == ops[i].Parent {
				n++
			}
			err = w.place(list, ops[i:i+n])
		} else {
			err = w.apply(ops[i])
		}
		if ops[i].Op == "trim" && w.nodes[ops[i].ID] != nil {
			tails[w.nodes[ops[i].ID]] = ops[i].First
		}
		if err != nil {
			return fmt.Errorf("op %d (%s): %w", i, ops[i].Op, err)
		}
		i += n
	}
	for list, first := range tails {
		w.closeGap(list, first)
	}
	w.learn(marks)
	return nil
}

func (w *ScreenWindow) closeGap(list *windowNode, first string) {
	var above string
	_ = json.Unmarshal(list.props[sdui.PropAbove], &above)
	switch at := list.index(first); {
	case at > 0 && list.children[at-1].id != above:
		w.Cut(list.id, at, len(list.children))
	}
	if len(list.children) > 0 && list.children[0].id == first {
		list.start = above == ""
	}
}

func (w *ScreenWindow) apply(op sdui.Op) error {
	n := w.nodes[op.ID]
	switch op.Op {
	case "state":
		w.State = presentOr(op.Node)
		if w.State == nil {
			delete(w.marks.Parts, sdui.PartState)
		}
		return nil
	case "meta":
		w.Meta = presentOr(op.Node)
		return nil
	case "insert", "move":
		return w.placeOne(op, n)
	}
	if n == nil {
		return nil
	}
	switch op.Op {
	case "set":
		return n.set(op)
	case "append":
		var text string
		if err := json.Unmarshal(n.props[op.Prop], &text); err != nil {
			return err
		}
		n.props[op.Prop], _ = json.Marshal(text + op.Tail)
	case "remove":
		w.drop(n)
	case "rows":
		return n.rows(op)
	case "trim":
	case "changed":
		w.refetch(n, op.IDs)
	case "gone":
		for _, id := range op.IDs {
			if c := w.nodes[id]; c != nil && c.parent == n {
				w.drop(c)
			}
		}
	default:
		return fmt.Errorf("unknown op")
	}
	return nil
}

func presentOr(raw json.RawMessage) json.RawMessage {
	if string(raw) == "null" {
		return nil
	}
	return raw
}

func (w *ScreenWindow) refetch(list *windowNode, ids []string) {
	for _, id := range ids {
		if c := w.nodes[id]; c != nil && c.parent == list {
			w.want(list.id, id)
		}
	}
}

func (w *ScreenWindow) want(list, id string) {
	if w.Fetch == nil {
		w.Fetch = map[string][]string{}
	}
	if !slices.Contains(w.Fetch[list], id) {
		w.Fetch[list] = append(w.Fetch[list], id)
	}
}

func (n *windowNode) set(op sdui.Op) error {
	if len(op.Node) > 0 {
		next, err := readWindowNode(op.Node)
		if err != nil {
			return err
		}
		if next.typ != n.typ {
			return fmt.Errorf("%q changed its type", n.id)
		}
		if rows, ok := n.props[sdui.RowProps[n.typ]]; ok {
			next.props[sdui.RowProps[n.typ]] = rows
		}
		n.fields, n.props = next.fields, next.props
		return nil
	}
	for name, v := range op.Props {
		setOrDrop(n.props, name, v)
	}
	for name, v := range op.Fields {
		setOrDrop(n.fields, name, v)
	}
	return nil
}

func setOrDrop(m map[string]json.RawMessage, name string, v json.RawMessage) {
	if string(v) == "null" {
		delete(m, name)
		return
	}
	m[name] = v
}

func (w *ScreenWindow) placeOne(op sdui.Op, held *windowNode) error {
	parent := w.nodes[op.Parent]
	if op.Parent == "" {
		root, err := readWindowNode(op.Node)
		if err != nil {
			return err
		}
		w.root = root
		w.keep(root, nil)
		return nil
	}
	if parent == nil {
		return nil
	}
	n := held
	if op.Op == "insert" {
		var err error
		if n, err = readWindowNode(op.Node); err != nil {
			return err
		}
		held = w.nodes[n.id]
	}
	if n == nil {
		return fmt.Errorf("unknown node %q", op.ID)
	}
	if held != nil {
		w.drop(held)
	}
	at := len(parent.children)
	if op.Before != "" {
		if at = parent.index(op.Before); at < 0 {
			return fmt.Errorf("%q is not in %q", op.Before, op.Parent)
		}
	}
	parent.children = slices.Insert(parent.children, at, n)
	w.keep(n, parent)
	return nil
}

func (n *windowNode) index(id string) int {
	return slices.IndexFunc(n.children, func(c *windowNode) bool { return c.id == id })
}

func (w *ScreenWindow) place(list *windowNode, ops []sdui.Op) error {
	rows := make([]*windowNode, len(ops))
	for i, op := range ops {
		id := op.ID
		if op.Op == "insert" {
			n, err := readWindowNode(op.Node)
			if err != nil {
				return err
			}
			rows[i], id = n, n.id
		}
		held := w.nodes[id]
		if held != nil {
			w.drop(held)
		}
		if op.Op == "move" {
			if held == nil {
				held = &windowNode{id: id, typ: "text", missing: true}
			}
			rows[i] = held
		}
	}
	put := func(i, at int) {
		list.children = slices.Insert(list.children, at, rows[i])
		w.keep(rows[i], list)
		if rows[i].missing {
			w.want(list.id, rows[i].id)
		}
		rows[i] = nil
	}
	for i, op := range ops {
		if op.Before == "" {
			if list.end {
				put(i, len(list.children))
			}
		} else if at := list.index(op.Before); at >= 0 {
			put(i, at)
		}
	}
	for i, op := range slices.Backward(ops) {
		if rows[i] == nil {
			continue
		}
		if op.After == "" {
			if list.start {
				put(i, 0)
			}
		} else if at := list.index(op.After); at >= 0 {
			put(i, at+1)
		}
	}
	return nil
}

func (n *windowNode) rows(op sdui.Op) error {
	tree, err := sdui.IndexKeyed(n.head())
	if err != nil {
		return err
	}
	next, err := sdui.Apply(tree, []sdui.Op{op})
	if err != nil {
		return err
	}
	head, err := readWindowNode(next.JSON())
	if err != nil {
		return err
	}
	n.props = head.props
	return nil
}

func (n *windowNode) head() []byte {
	return (&windowNode{id: n.id, typ: n.typ, fields: n.fields, props: n.props}).json()
}

func (n *windowNode) json() []byte {
	out := map[string]any{"id": n.id, "type": n.typ}
	for name, v := range n.fields {
		out[name] = v
	}
	if len(n.props) > 0 {
		out["props"] = n.props
	}
	if len(n.children) > 0 {
		children := make([]json.RawMessage, len(n.children))
		for i, c := range n.children {
			children[i] = c.json()
		}
		out["children"] = children
	}
	raw, _ := json.Marshal(out)
	return raw
}

func (w *ScreenWindow) Tree() json.RawMessage {
	return w.root.json()
}

func (w *ScreenWindow) Node(id string) (sdui.Node, bool) {
	n := w.nodes[id]
	if n == nil {
		return sdui.Node{}, false
	}
	var out sdui.Node
	return out, json.Unmarshal(n.json(), &out) == nil
}

func (w *ScreenWindow) Lists() []string {
	var out []string
	for id, n := range w.nodes {
		if n.typ == sdui.TypeTranscript {
			out = append(out, id)
		}
	}
	return out
}

func (w *ScreenWindow) RowIDs(list string) []string {
	n := w.nodes[list]
	if n == nil {
		return nil
	}
	ids := make([]string, len(n.children))
	for i, c := range n.children {
		ids[i] = c.id
	}
	return ids
}

func (w *ScreenWindow) RowMarks(list string) map[string]string {
	return maps.Clone(w.marks.Rows[list])
}

func (w *ScreenWindow) Cut(list string, lo, hi int) {
	n := w.nodes[list]
	for _, c := range n.children[:lo] {
		w.forget(c)
	}
	for _, c := range n.children[hi:] {
		w.forget(c)
	}
	n.start, n.end = n.start && lo == 0, n.end && hi == len(n.children)
	n.children = slices.Clone(n.children[lo:hi])
}

func (w *ScreenWindow) AddPage(list string, page sdui.RowsPage, before bool) error {
	n := w.nodes[list]
	var rows []*windowNode
	for _, raw := range page.Rows {
		row, err := readWindowNode(raw)
		if err != nil {
			return err
		}
		if held := w.nodes[row.id]; held != nil {
			w.drop(held)
		}
		w.keep(row, n)
		rows = append(rows, row)
	}
	if before {
		n.children, n.start = append(rows, n.children...), page.Start
	} else {
		n.children, n.end = append(n.children, rows...), page.End
	}
	w.learn(&sdui.Marks{Rows: map[string]map[string]string{list: page.Marks}})
	return nil
}

func (w *ScreenWindow) Replace(list string, page sdui.RowsPage) error {
	n := w.nodes[list]
	for _, raw := range page.Rows {
		row, err := readWindowNode(raw)
		if err != nil {
			return err
		}
		if at := n.index(row.id); at >= 0 {
			w.forget(n.children[at])
			n.children[at] = row
			w.keep(row, n)
		}
	}
	for _, id := range page.Gone {
		if c := w.nodes[id]; c != nil {
			w.drop(c)
		}
	}
	left := slices.DeleteFunc(slices.Clone(w.Fetch[list]), func(id string) bool {
		return slices.Contains(page.IDs, id) || slices.Contains(page.Gone, id)
	})
	delete(w.Fetch, list)
	if len(left) > 0 {
		w.Fetch[list] = left
	}
	w.learn(&sdui.Marks{Rows: map[string]map[string]string{list: page.Marks}})
	return nil
}

func (w *ScreenWindow) Outgrown(list string, page sdui.RowsPage, newer []sdui.Op) bool {
	near := func(id string, end bool) bool { return id == "" && end || slices.Contains(page.IDs, id) }
	return slices.ContainsFunc(newer, func(op sdui.Op) bool {
		if op.Op != "insert" && op.Op != "move" || op.Parent != list {
			return false
		}
		id := op.ID
		if op.Op == "insert" {
			id = rowID(op.Node)
		}
		return slices.Contains(page.IDs, id) || w.nodes[id] == nil && (near(op.Before, page.End) || near(op.After, page.Start))
	})
}

func rowID(raw json.RawMessage) string {
	var row struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &row)
	return row.ID
}

func (w *ScreenWindow) Replay(list string, page sdui.RowsPage, newer []sdui.Op) error {
	n, came := w.nodes[list], map[string]bool{}
	for _, raw := range page.Rows {
		came[rowID(raw)] = true
	}
	for _, op := range newer {
		at := op.ID
		switch op.Op {
		case "insert", "move":
			at = op.Parent
		case "changed", "gone":
			if op.ID == list {
				for _, id := range op.IDs {
					if slices.Contains(page.IDs, id) && n.index(id) >= 0 {
						w.want(list, id)
					}
				}
			}
			continue
		}
		row := w.nodes[at]
		for row != nil && row.parent != n {
			row = row.parent
		}
		if row == nil || !came[row.id] {
			continue
		}
		if err := w.apply(op); err != nil {
			return err
		}
	}
	return nil
}

func (w *ScreenWindow) Have() *sdui.ScreenHave {
	have := &sdui.ScreenHave{Parts: map[string]string{}, Lists: map[string]sdui.HaveList{}}
	for id, mark := range w.marks.Parts {
		if w.nodes[id] != nil || id == sdui.PartState && w.State != nil || id == sdui.PartMeta {
			have.Parts[id] = mark
		}
	}
	for id, n := range w.nodes {
		rows, ok := n.rowIDs()
		if !ok || have.Parts[id] == "" {
			continue
		}
		list := sdui.HaveList{Rows: []sdui.HaveRow{}, Start: n.typ != sdui.TypeTranscript || n.start, End: n.typ != sdui.TypeTranscript || n.end}
		for _, row := range rows {
			mark := w.marks.Rows[id][row]
			if slices.Contains(w.Fetch[id], row) {
				mark = ""
			}
			list.Rows = append(list.Rows, sdui.HaveRow{ID: row, Mark: mark})
		}
		have.Lists[id] = list
	}
	return have
}

func (n *windowNode) rowIDs() (ids []string, ok bool) {
	if n.typ == sdui.TypeTranscript {
		for _, c := range n.children {
			ids = append(ids, c.id)
		}
		return ids, true
	}
	prop := sdui.RowProps[n.typ]
	if prop == "" {
		return nil, false
	}
	var rows []struct {
		ID string `json:"id"`
	}
	if raw := n.props[prop]; len(raw) > 0 && json.Unmarshal(raw, &rows) != nil {
		return nil, false
	}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids, true
}
