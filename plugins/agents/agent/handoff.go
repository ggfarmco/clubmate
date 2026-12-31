package agent

import "slices"

// Breadth is how much an agent may do in a mode before it asks.
type Breadth int

const (
	Reads   Breadth = iota + 1 // it changes nothing
	AsksAll                    // it asks before each change
	Edits                      // it changes files by itself and asks for the rest
	AsksNot                    // it asks nothing
)

type ModeBreadth struct {
	ID      string
	Breadth Breadth
}

// Breadths is an agent whose modes can be compared with those of another agent. The first mode of a breadth is the one to pick
// for it.
type Breadths interface {
	Breadths() []ModeBreadth
	// OwnMode is the mode of a session when the user picked none.
	OwnMode() string
}

// ContextEnd is an agent that says how full its context may get before Clubmate hands the session off: in tokens, or in percent of
// the window.
type ContextEnd interface {
	ContextEnd() (tokens, percent int)
}

// BreadthOf is the breadth of a mode, and zero when the agent does not tell it.
func BreadthOf(a Agent, mode string) Breadth {
	b, ok := a.(Breadths)
	if !ok {
		return 0
	}
	modes := b.Breadths()
	i := slices.IndexFunc(modes, func(m ModeBreadth) bool { return m.ID == mode })
	if i < 0 {
		return 0
	}
	return modes[i].Breadth
}

// ModeWithin is the mode in which an agent goes on with a session that had this breadth: its own mode, and a narrower one when
// its own is wider. An unknown breadth counts as one that asks before each change. An agent with no known modes keeps its own.
func ModeWithin(a Agent, own string, source Breadth) string {
	b, ok := a.(Breadths)
	if !ok {
		return own
	}
	if source == 0 {
		source = AsksAll
	}
	if own == "" {
		own = b.OwnMode()
	}
	if at := BreadthOf(a, own); at != 0 && at <= source {
		return own
	}
	// The narrowest mode stays the pick when even that one is wider than the source.
	modes := slices.SortedStableFunc(slices.Values(b.Breadths()), func(x, y ModeBreadth) int { return int(x.Breadth - y.Breadth) })
	pick := modes[0]
	for _, m := range modes {
		if m.Breadth <= source && m.Breadth > pick.Breadth {
			pick = m
		}
	}
	return pick.ID
}
