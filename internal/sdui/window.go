package sdui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"clubmate/pkg/sdui"
)

const (
	typeTranscript = "transcript"

	transcriptWindow = 60
	collectionWindow = 100

	propWindowed  = "windowed"
	propAnchor    = "anchor"
	propAnchorRev = "anchorRev"
	propMore      = "more"
	propTotal     = "total"
	propHasBefore = "hasBefore"
	propHasAfter  = "hasAfter"
)

var (
	ErrWindow = errors.New("invalid window request")

	rowProps = map[string]string{"list": "items", "tree": "items", "table": "rows"}
)

type Window struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Tail bool   `json:"tail,omitempty"`
}

type WindowRequest struct {
	Node   string `json:"node"`
	Before int    `json:"before,omitempty"`
	After  int    `json:"after,omitempty"`
	Tail   bool   `json:"tail,omitempty"`
	Trim   *Trim  `json:"trim,omitempty"`
}

type Trim struct {
	Before int `json:"before,omitempty"`
	After  int `json:"after,omitempty"`
}

type windowSet struct {
	gen   int64
	nodes map[string]windowState
}

type windowState struct {
	Window
	size     int
	typ      string
	more     bool
	shown    bool
	anchored string
	rows     []string
}

func openWindows(windows map[string]Window) windowSet {
	nodes := make(map[string]windowState, len(windows))
	for id, w := range windows {
		nodes[id] = windowState{Window: w}
	}
	return windowSet{nodes: nodes}
}

func (s windowSet) with(id string, st windowState) windowSet {
	nodes := maps.Clone(s.nodes)
	nodes[id] = st
	return windowSet{gen: s.gen + 1, nodes: nodes}
}

func sliceWindows(k *sdui.Keyed, prev map[string]windowState) (*sdui.Keyed, map[string]windowState) {
	next := make(map[string]windowState, len(prev))
	for id, st := range prev {
		st.shown = false
		next[id] = st
	}
	cuts := map[string]sdui.Cut{}
	k.Walk(func(n sdui.KeyedNode) bool {
		if string(n.Props[propWindowed]) != "true" {
			return true
		}
		var ids []string
		var rows []json.RawMessage
		prop, listed := rowProps[n.Type]
		switch {
		case n.Type == typeTranscript:
			ids = k.ChildIDs(n.ID)
		case !listed:
			return true
		case n.Props[prop] != nil:
			var ok bool
			if ids, rows, ok = sdui.SplitRows(n.Props[prop]); !ok {
				return true
			}
		}
		st, start, end := prev[n.ID].onto(n.Type, n.Props[propMore] != nil, ids, anchorOf(n))
		next[n.ID] = st
		cut := sdui.Cut{Props: map[string]json.RawMessage{
			propTotal:     json.RawMessage(strconv.Itoa(len(ids))),
			propHasBefore: json.RawMessage(strconv.FormatBool(start > 0)),
			propHasAfter:  json.RawMessage(strconv.FormatBool(end < len(ids))),
		}}
		if st.more && !st.atPluginEdge(start, end) {
			cut.Props[propMore] = nil
		}
		switch {
		case n.Type == typeTranscript:
			cut.From, cut.To = start, end
		case rows != nil:
			cut.Props[prop] = sdui.JoinRows(rows[start:end])
		}
		cuts[n.ID] = cut
		return true
	})
	return k.Cut(cuts), next
}

type anchor struct {
	id  string
	key string
}

func anchorOf(n sdui.KeyedNode) anchor {
	if n.Type != typeTranscript {
		return anchor{}
	}
	var id string
	_ = json.Unmarshal(n.Props[propAnchor], &id)
	return anchor{id: id, key: id + "@" + string(n.Props[propAnchorRev])}
}

func (st windowState) onto(typ string, more bool, rows []string, a anchor) (windowState, int, int) {
	old := st.rows
	st.typ, st.more, st.shown, st.rows = typ, more, true, slices.Clip(rows)
	if a.id == "" {
		st.anchored = ""
	}
	if st.rows == nil {
		st.rows = []string{}
	}
	if typ == typeTranscript && st.Window == (Window{}) {
		st.Tail = true
	}
	if len(rows) == 0 {
		return st, 0, 0
	}
	from := locate(st.From, old, rows, 1)
	to := locate(st.To, old, rows, -1)
	if st.lost(from, to) {
		st.Window, st.size = Window{Tail: typ == typeTranscript}, 0
		from, to = -1, -1
	}
	start, end := st.bounds(from, to)
	pinned := st.From != "" || (!st.Tail && st.To != "")
	if i := slices.Index(rows, a.id); i >= 0 && a.key != st.anchored {
		st.anchored = a.key
		if i < start || i >= end {
			start, end, pinned = min(start, i), max(end, i+1), true
		}
	}
	if pinned {
		st.pin(start, end)
	}
	return st, start, end
}

func (st windowState) lost(from, to int) bool {
	if st.Tail {
		return st.From != "" && from < 0
	}
	return (st.From != "" || st.To != "") && from < 0 && to < 0
}

func (st windowState) bounds(from, to int) (int, int) {
	n := len(st.rows)
	def := collectionWindow
	if st.typ == typeTranscript {
		def = transcriptWindow
	}
	size := cmp.Or(st.size, def)
	switch {
	case st.Tail && from >= 0:
		return from, n
	case st.Tail:
		return max(0, n-def), n
	case from >= 0 && to >= from:
		return from, to + 1
	case from >= 0:
		return from, from + min(size, n-from)
	case to >= 0 && st.From == "" && st.typ != typeTranscript:
		return 0, to + 1
	case to >= 0:
		return max(0, to+1-size), to + 1
	}
	return 0, min(size, n)
}

func (st *windowState) pin(start, end int) {
	switch {
	case st.Tail:
		st.Window, st.size = Window{From: st.rows[start], Tail: true}, 0
	case start == 0 && st.typ != typeTranscript:
		st.Window, st.size = Window{}, end
	default:
		st.Window, st.size = Window{From: st.rows[start], To: st.rows[end-1]}, end-start
	}
}

func (st windowState) apply(r WindowRequest) (next windowState, changed, more bool) {
	n := len(st.rows)
	start, end := 0, 0
	if n > 0 {
		start, end = st.bounds(slices.Index(st.rows, st.From), slices.Index(st.rows, st.To))
	}
	from, to, tail := start, end, st.Tail
	switch {
	case r.Before > 0:
		from -= min(r.Before, start)
		more = from == 0 && st.typ == typeTranscript
	case r.After > 0:
		to += min(r.After, n-end)
		more = to == n && st.typ != typeTranscript
	case r.Tail && !tail && end < n:
		st.Window, st.size = Window{Tail: true}, 0
		return st, true, false
	case r.Tail:
		tail = true
	case r.Trim.Before > 0:
		from = min(start+min(r.Trim.Before, n), max(start, end-1))
	default:
		to = max(end-min(r.Trim.After, n), min(end, start+1))
		tail = tail && to == end
	}
	more = more && st.more
	if n == 0 || (from == start && to == end && tail == st.Tail) {
		return st, false, more
	}
	st.Tail = tail
	st.pin(from, to)
	return st, true, more
}

func (st windowState) atPluginEdge(start, end int) bool {
	if st.typ == typeTranscript {
		return start == 0
	}
	return end == len(st.rows)
}

func (r WindowRequest) check() error {
	var trim Trim
	if r.Trim != nil {
		trim = *r.Trim
	}
	asked := 0
	for _, set := range []bool{r.Before != 0, r.After != 0, r.Tail, r.Trim != nil} {
		if set {
			asked++
		}
	}
	switch {
	case asked != 1:
		return fmt.Errorf("%w: it takes exactly one of before, after, tail or trim", ErrWindow)
	case min(r.Before, r.After, trim.Before, trim.After) < 0:
		return fmt.Errorf("%w: a count is not negative", ErrWindow)
	case r.Trim != nil && (trim.Before > 0) == (trim.After > 0):
		return fmt.Errorf("%w: trim takes exactly one of before or after", ErrWindow)
	}
	return nil
}

func locate(id string, old, rows []string, step int) int {
	if id == "" {
		return -1
	}
	if i := slices.Index(rows, id); i >= 0 {
		return i
	}
	i := slices.Index(old, id)
	if i < 0 {
		return -1
	}
	at := make(map[string]int, len(rows))
	for j, row := range rows {
		at[row] = j
	}
	for i += step; i >= 0 && i < len(old); i += step {
		if j, ok := at[old[i]]; ok {
			return j
		}
	}
	return -1
}
