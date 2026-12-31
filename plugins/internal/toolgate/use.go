package toolgate

import (
	"cmp"
	"encoding/json"
	"slices"
)

// Use is one thing that a call does, in the names that the rules use. A call of another agent can do some of them at once.
type Use struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
	// Unread is an input that nobody could read. It counts as a match of each rule for its tool.
	Unread bool `json:"unread,omitempty"`
}

// HitsOf gives the hit of each rule once, however many of the uses match it.
func HitsOf(rules []Rule, uses []Use) []Hit {
	var hits []Hit
	for _, u := range uses {
		for _, r := range rules {
			if slices.ContainsFunc(hits, func(h Hit) bool { return h.ID == r.ID && h.Tool == r.Tool && h.Text == r.Text }) {
				continue
			}
			if h, ok := r.on(u); ok {
				hits = append(hits, h)
			}
		}
	}
	slices.SortStableFunc(hits, func(x, y Hit) int { return cmp.Compare(x.At, y.At) })
	return hits
}

func (r Rule) on(u Use) (Hit, bool) {
	if !u.Unread {
		return r.match(u.Tool, Input(u.Tool, u.Input))
	}
	_, ok := Rule{Tool: r.Tool}.match(u.Tool, "")
	return Hit{Rule: r, Via: ViaUnread}, ok
}
