package sdui

import (
	"encoding/json"
	"maps"
)

type Cut struct {
	From, To int
	Props    map[string]json.RawMessage
}

func (k *Keyed) Cut(cuts map[string]Cut) *Keyed {
	if len(cuts) == 0 {
		return k
	}
	out := &Keyed{byID: map[string]int32{}}
	out.graft(k, 0, -1, cuts)
	return out
}

func (k *Keyed) ChildIDs(id string) []string {
	i, ok := k.byID[id]
	if !ok {
		return nil
	}
	ids := make([]string, len(k.nodes[i].children))
	for j, c := range k.nodes[i].children {
		ids[j] = k.nodes[c].id
	}
	return ids
}

func SplitRows(raw json.RawMessage) ([]string, []json.RawMessage, bool) {
	rs, ok := parseRows(raw)
	return rs.ids, rs.rows, ok
}

func JoinRows(rows []json.RawMessage) json.RawMessage {
	rs := rowSet{rows: rows}
	return rs.json()
}

func (k *Keyed) graft(src *Keyed, i, parent int32, cuts map[string]Cut) bool {
	n := src.nodes[i]
	cut, changed := cuts[n.id]
	children := n.children
	if changed {
		children = children[cut.From:cut.To]
		n.props = overlay(n.props, cut.Props)
	}
	n.parent, n.children = parent, nil
	at := int32(len(k.nodes))
	k.byID[n.id] = at
	k.nodes = append(k.nodes, n)
	for _, c := range children {
		child := int32(len(k.nodes))
		changed = k.graft(src, c, at, cuts) || changed
		k.nodes[at].children = append(k.nodes[at].children, child)
	}
	if changed {
		k.nodes[at].sub = k.hashSubtree(at)
	}
	return changed
}

func overlay(props, changes map[string]json.RawMessage) map[string]json.RawMessage {
	out := maps.Clone(props)
	if out == nil {
		out = map[string]json.RawMessage{}
	}
	for k, v := range changes {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return nilIfEmpty(out)
}
