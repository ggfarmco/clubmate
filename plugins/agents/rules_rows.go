package main

import "maps"

type listRows struct {
	infos    []sessionInfo
	recs     []*record
	nests    map[string]reviewerNest
	kids     map[string][]*record
	children map[string]string
	needs    map[string]runNeed
}

type rowSkip struct {
	roots map[string]string
	out   map[string]bool
	// guest leaves out what waits for the owner: the rows of cards, graph runs and new gates.
	guest bool
	// owner adds what the owner alone sees. An agent and a plugin read as neither.
	owner bool
}

func skipQuiet(recs []*record, roots map[string]string) rowSkip {
	return rowSkip{roots: roots, out: quietRoots(recs, roots)}
}

func (x closedIndex) skipQuiet() rowSkip {
	return rowSkip{roots: x.roots, out: maps.Clone(x.quiet)}
}

func (x closedIndex) skipOlder() rowSkip {
	s := rowSkip{roots: x.roots, out: map[string]bool{}}
	for _, root := range x.Older {
		s.out[root] = true
	}
	return s
}

func (s rowSkip) skips(id string) bool {
	return s.out[s.roots[id]]
}

func (s rowSkip) keep(ids ...string) {
	for _, id := range ids {
		delete(s.out, s.roots[id])
	}
}

func (s rowSkip) keepAsking(recs []*record, asking map[string]runNeed) {
	if len(s.out) == 0 {
		return
	}
	var reviewers []*record
	for _, rec := range recs {
		if _, ok := asking[runID(*rec)]; ok {
			s.keep(rec.ID)
		}
		if rec.GateFor != nil {
			reviewers = append(reviewers, rec)
		}
	}
	for moved := true; moved; {
		moved = false
		for _, rec := range reviewers {
			if s.skips(rec.GateFor.Lander) && !s.skips(rec.ID) {
				s.keep(rec.GateFor.Lander)
				moved = true
			}
		}
	}
}

func openByID(rows []sessionRow) map[string]bool {
	open := make(map[string]bool, len(rows))
	for i := range rows {
		open[rows[i].Rec.ID] = !rows[i].Rec.closed()
	}
	return open
}

func treeParent(row *sessionRow, open map[string]bool) (parent string, shown bool) {
	parent = row.Rec.ParentSession
	if n := row.Nest; n != nil {
		if !n.Shown {
			return "", false
		}
		parent = ""
		if open[n.Lander] {
			parent = n.Lander
		}
	}
	if _, known := open[parent]; !known {
		parent = ""
	}
	return parent, true
}
