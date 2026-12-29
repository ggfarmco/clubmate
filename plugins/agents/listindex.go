package main

import (
	"reflect"
	"slices"
	"sync"
	"time"

	"clubmate/plugins/agents/graphs"
)

// listIndexAge: "older than 3 days" and the times of the rows follow the clock, not only the sessions.
const listIndexAge = time.Minute

// listIndex holds the facts of all sessions of a workspace. They are the same
// for each person: what a person may see is decided after it.
type listIndex struct {
	at     time.Time
	home   string
	recs   []*record
	runs   []graphs.RunSnapshot
	closed closedIndex
	mac    macIndex
	order  map[string]string
	tree   listParents
	shared map[string]bool
}

type listIndexes struct {
	mu     sync.Mutex
	spaces map[string]*listSpace
}

type listSpace struct {
	mu   sync.Mutex
	last *listIndex
}

// of builds the index once for each change of the workspace. The base of the
// list and all its open parts read it, and a second reader waits for the first.
func (l *listIndexes) of(workspace, home string, recs []*record, runs []graphs.RunSnapshot, closed func(string, []*record, []graphs.RunSnapshot) closedIndex) *listIndex {
	l.mu.Lock()
	if l.spaces == nil {
		l.spaces = map[string]*listSpace{}
	}
	space := l.spaces[workspace]
	if space == nil {
		space = &listSpace{}
		l.spaces[workspace] = space
	}
	l.mu.Unlock()
	space.mu.Lock()
	defer space.mu.Unlock()
	if x := space.last; x != nil && time.Since(x.at) < listIndexAge && x.home == home && x.holds(recs, runs) {
		return x
	}
	x := &listIndex{at: time.Now(), home: home, recs: recs, runs: runs, closed: closed(workspace, recs, runs), order: groupKeys(recs, home)}
	x.tree = parentsOf(recs, runs)
	x.mac = macIndexOf(recs, x.closed, runs).withStrays(x.tree.kids[""])
	x.mac.arrange()
	x.shared = x.sharedNames()
	space.last = x
	return x
}

func (x *listIndex) holds(recs []*record, runs []graphs.RunSnapshot) bool {
	return slices.EqualFunc(x.recs, recs, func(a, b *record) bool { return a == b || reflect.DeepEqual(a, b) }) && reflect.DeepEqual(x.runs, runs)
}
