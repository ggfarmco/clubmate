package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/plugins/agents/graphs"
)

// The keys of agents.list {part}. A client gets them from the rows and never
// builds one, so new kinds can be added. An unknown key is "gone".
const (
	partList   = "list:"
	partBoard  = "board:"
	partCard   = "card:"
	partPast   = "past:"
	partUnder  = "under:"
	partAt     = "at:"
	partPhone  = "phone:"
	partSource = partPhone + phoneSourceKey

	partStep = 100
	partMost = 1000
	// partWeight leaves room below the limit of one screen for rows that work.
	partWeight = 4000
)

var partKinds = []string{partList, partBoard, partCard, partPast, partUnder, partAt, partSource, partPhone}

// listPart is one part of the list. The zero value is the base.
type listPart struct {
	Kind  string
	ID    string
	Count int
}

func (p listPart) key() string { return p.Kind + p.ID }

func (p listPart) base() bool { return p.Kind == "" }

func partOf(key, count string) (listPart, bool) {
	if key == "" {
		return listPart{}, true
	}
	for _, kind := range partKinds {
		if id, ok := strings.CutPrefix(key, kind); ok && id != "" {
			return listPart{Kind: kind, ID: id, Count: partCount(count)}, true
		}
	}
	return listPart{}, false
}

func partCount(asked string) int {
	n, err := strconv.Atoi(asked)
	if err != nil || n <= 0 {
		return partStep
	}
	return (min(n, partMost) + partStep - 1) / partStep * partStep
}

// listParents holds the sessions as the list nests them.
type listParents struct {
	recs    map[string]*record
	nests   map[string]reviewerNest
	up      map[string]string
	kids    map[string][]*record
	runs    map[string][]*record
	running map[string]bool
}

func parentsOf(recs []*record, runs []graphs.RunSnapshot) listParents {
	t := listParents{recs: recordsByID(recs), nests: nestsOf(recs), up: make(map[string]string, len(recs)), kids: map[string][]*record{}, runs: map[string][]*record{}, running: map[string]bool{}}
	rows := make([]sessionRow, len(recs))
	for i, rec := range recs {
		rows[i].Rec = rec
		if n, ok := t.nests[rec.ID]; ok {
			rows[i].Nest = &n
		}
	}
	open := openByID(rows)
	for i, rec := range recs {
		parent, shown := treeParent(&rows[i], open)
		if !shown {
			continue
		}
		t.up[rec.ID] = parent
		t.kids[parent] = append(t.kids[parent], rec)
		if run := runID(*rec); run != "" {
			t.runs[run] = append(t.runs[run], rec)
		}
	}
	for _, r := range runs {
		t.running[r.ID] = r.Status == graphRunning
	}
	return t
}

// lifted are the rows that stand in Needs you, so not in their own group.
func (t listParents) lifted(asks map[string]bool) map[string]bool {
	out := make(map[string]bool, len(asks))
	for id := range asks {
		out[id] = true
		if run, ok := strings.CutPrefix(id, runPrefix); ok {
			for _, rec := range t.runs[run] {
				out[rec.ID] = true
			}
		}
	}
	return out
}

// climb walks from a row to the top of the list. A row in Needs you is a top.
func (t listParents) climb(id string, lifted map[string]bool) []string {
	var path []string
	for id != "" && !slices.Contains(path, id) {
		path = append(path, id)
		if lifted[id] {
			break
		}
		id = t.up[id]
	}
	return path
}

// live are the rows that every reply about their place holds: open, at work,
// asked about or with open items, and the rows above them.
func (t listParents) live(lifted map[string]bool) map[string]bool {
	out := map[string]bool{}
	for id, rec := range t.recs {
		if _, shown := t.up[id]; !shown || !lifted[id] && rec.closed() && rec.OpenCount == 0 && !t.running[runID(*rec)] {
			continue
		}
		for id != "" && !out[id] {
			out[id] = true
			if lifted[id] {
				break
			}
			id = t.up[id]
		}
	}
	return out
}

// listPick names what one reply draws.
type listPick struct {
	part   listPart
	rows   map[string]bool
	top    map[string]bool
	left   map[string]int
	needs  string
	lifted map[string]bool
	phone  *phoneGroup
}

func (p *listPick) take(ids ...string) {
	for _, id := range ids {
		p.rows[id] = true
	}
}

// moreOf marks a row whose children are not all here. The row that a part is about always names it.
func (p listPick) moreOf(key string, missing int) listMore {
	if missing <= 0 && key != p.part.key() {
		return listMore{}
	}
	return listMore{Part: key, Left: p.left[key]}
}

func (p *listPick) more(key string, left int) {
	if left > 0 {
		p.left[key] = left
	}
}

func (x *listIndex) pick(part listPart, lifted map[string]bool) (listPick, bool) {
	p := listPick{part: part, rows: map[string]bool{}, top: map[string]bool{}, left: map[string]int{}, lifted: lifted}
	live := x.tree.live(lifted)
	if part.base() {
		x.pickBase(&p, live)
	} else if !x.pickPart(&p) {
		return p, false
	} else {
		x.addLive(&p, live)
	}
	x.addSources(&p)
	x.addWhole(&p)
	return p, true
}

func (x *listIndex) pickBase(p *listPick, live map[string]bool) {
	p.rows = live
	mine := 0
	for _, u := range x.mac.units {
		if !live[u.Root.ID] || p.lifted[u.Root.ID] {
			continue
		}
		if u.Group == macMine {
			if mine++; mine > partStep {
				continue
			}
		}
		p.addTop(u)
	}
	p.more(listPartKey(macMine), mine-partStep)
	p.more(partPhone+phoneMine, mine-partStep)
	for _, s := range x.mac.sources {
		for _, e := range s.Entries {
			if e.busy() && !e.lifted(p.lifted) {
				p.top[e.ID] = true
			}
		}
	}
	for _, id := range slices.Collect(maps.Keys(live)) {
		if rec := x.tree.recs[id]; !rec.closed() && len(rec.repoEntries()) > 0 {
			ids, left := x.below(x.tree.kids[id], p.lifted, partStep)
			p.take(ids...)
			p.more(partUnder+id, left)
		}
	}
}

func (p *listPick) addTop(u *macUnit) {
	p.top[u.Root.ID] = true
	p.rows[u.Root.ID] = true
	switch u.Group {
	case macCards:
		p.top[u.cardKey()], p.top[u.boardKey()] = true, true
	case macRuns:
		p.top[u.entryID()] = true
	}
}

// addEntry takes one session of a run: it names the row. The others load under it.
func (p *listPick) addEntry(e macEntry) {
	p.top[e.ID] = true
	for _, u := range e.Units {
		if !p.lifted[u.Root.ID] {
			p.addTop(u)
			return
		}
	}
}

func (x *listIndex) pickPart(p *listPick) bool {
	part := p.part
	switch part.Kind {
	case partList:
		return x.pickList(p, macGroup(macKey+part.ID))
	case partPhone:
		return x.pickPhone(p)
	case partSource:
		for _, g := range x.phoneGroups(p.lifted) {
			for _, s := range g.Sources {
				if s.Key != phoneSourceKey+part.ID {
					continue
				}
				past, left := firstOf(s.past, part.Count)
				for _, e := range past {
					p.addEntry(e)
				}
				p.more(part.key(), left)
				s.past, s.Part = past, part.key()
				g.Sources = []phoneSource{s}
				p.phone = &g
				return true
			}
		}
	case partBoard:
		return x.pickBoards(p, macBoardKey+part.ID)
	case partCard:
		for _, b := range x.mac.boards {
			for _, c := range b.Cards {
				if c.Key != part.key() {
					continue
				}
				units, left := firstOf(p.free(c.Units), part.Count)
				for _, u := range units {
					p.addTop(u)
				}
				p.more(part.key(), left)
				return len(units) > 0
			}
		}
	case partPast:
		for _, s := range x.mac.sources {
			if s.Key != part.ID {
				continue
			}
			s = s.shown(p.lifted)
			if len(s.Entries) < 2 {
				return false
			}
			past, left := firstOf(s.Entries[1:], part.Count)
			for _, e := range past {
				p.addEntry(e)
			}
			p.more(part.key(), left)
			return true
		}
	case partUnder, partAt:
		return x.pickRow(p)
	}
	return false
}

func (p *listPick) free(units []*macUnit) []*macUnit {
	return slices.DeleteFunc(slices.Clone(units), func(u *macUnit) bool { return p.lifted[u.Root.ID] })
}

func (x *listIndex) pickList(p *listPick, key macGroup) bool {
	switch key {
	case macCards:
		return x.pickBoards(p, "")
	case macRuns:
		var sources []macSource
		for _, s := range x.mac.sources {
			if s = s.shown(p.lifted); len(s.Entries) > 0 {
				sources = append(sources, s)
			}
		}
		sources, left := firstOf(sources, p.part.Count)
		for _, s := range sources {
			p.addEntry(s.Entries[0])
		}
		p.more(p.part.key(), left)
		return len(sources) > 0
	}
	units := p.free(x.mac.lists[key])
	return x.pickUnits(p, units, len(units))
}

func (x *listIndex) pickUnits(p *listPick, units []*macUnit, all int) bool {
	units, _ = firstOf(units, p.part.Count)
	for _, u := range units {
		p.addTop(u)
	}
	p.more(p.part.key(), all-len(units))
	return len(units) > 0
}

// pickBoards takes the boards with their first cards, or the cards of one board.
func (x *listIndex) pickBoards(p *listPick, only string) bool {
	found := false
	for _, b := range x.mac.boards {
		if only != "" && b.Key != only {
			continue
		}
		count := partStep
		if only != "" {
			count = p.part.Count
		}
		cards, left := firstOf(b.shown(p.lifted).Cards, count)
		for _, c := range cards {
			p.top[b.Key], p.top[c.Key], found = true, true, true
		}
		p.more(boardPart(b.Key), left)
	}
	return found
}

func (x *listIndex) pickPhone(p *listPick) bool {
	for _, g := range x.phoneGroups(p.lifted) {
		if g.Key != p.part.ID || g.Count == 0 || g.Key == phoneNeeds || g.Key == phoneRuns {
			continue
		}
		g.Part, p.phone = p.part.key(), &g
		switch {
		case g.Key == phoneCards:
			return x.pickBoards(p, "")
		case len(g.Sources) > 0:
			var left int
			g.Sources, left = firstOf(g.Sources, p.part.Count)
			p.more(p.part.key(), left)
			return true
		}
		g.units, _ = firstOf(g.units, p.part.Count)
		return x.pickUnits(p, g.units, g.Count)
	}
	return false
}

// pickRow takes the rows from the top down to one row, and for "under" its children.
func (x *listIndex) pickRow(p *listPick) bool {
	id, under := p.part.ID, p.part.Kind == partUnder
	if run, ok := strings.CutPrefix(id, runPrefix); ok {
		return x.pickRun(p, run, under)
	}
	if _, shown := x.tree.up[id]; !shown {
		return false
	}
	x.addPath(p, id)
	if !under {
		p.phone = x.phoneAt(id, p.lifted)
	}
	if under {
		ids, left := x.below(x.tree.kids[id], p.lifted, p.part.Count)
		p.take(ids...)
		p.more(p.part.key(), left)
	}
	return true
}

func (x *listIndex) pickRun(p *listPick, run string, under bool) bool {
	id := runPrefix + run
	all := x.tree.runs[run]
	if p.lifted[id] {
		p.needs = id
	} else {
		all = slices.DeleteFunc(slices.Clone(all), func(rec *record) bool { return p.lifted[rec.ID] })
	}
	if len(all) == 0 {
		if !slices.ContainsFunc(x.mac.sources, func(s macSource) bool {
			return slices.ContainsFunc(s.Entries, func(e macEntry) bool { return e.ID == id })
		}) {
			return false
		}
		p.top[id] = true
		return true
	}
	count := 1
	if under {
		count = p.part.Count
	}
	shown, left := firstOf(all, count)
	for _, rec := range shown {
		p.take(rec.ID)
		if p.needs == "" {
			x.addPath(p, rec.ID)
		}
	}
	if under {
		p.more(p.part.key(), left)
	}
	return true
}

func (x *listIndex) addPath(p *listPick, id string) {
	path := x.tree.climb(id, p.lifted)
	p.take(path...)
	switch top := path[len(path)-1]; {
	case p.lifted[top]:
		p.needs = top
		if run := runPrefix + runID(*x.tree.recs[top]); p.lifted[run] {
			p.needs = run
		}
	default:
		if u := x.mac.byRoot[top]; u != nil {
			p.addTop(u)
		}
	}
}

// below gives the first children of a row. The steps of one run are one child, and talks beside the row always come.
func (x *listIndex) below(kids []*record, lifted map[string]bool, count int) (ids []string, left int) {
	in, out := map[string]bool{}, map[string]bool{}
	for _, kid := range kids {
		if lifted[kid.ID] {
			continue
		}
		if kid.isAside() {
			ids = append(ids, kid.ID)
			continue
		}
		key := kid.ID
		if run := runID(*kid); run != "" {
			key = runPrefix + run
		}
		if !in[key] && len(in) >= count {
			out[key] = true
			continue
		}
		in[key] = true
		ids = append(ids, kid.ID)
	}
	return ids, len(out)
}

// addLive adds the live rows below the rows of a part.
func (x *listIndex) addLive(p *listPick, live map[string]bool) {
	add := map[string]bool{}
	for id := range live {
		if path := x.tree.climb(id, p.lifted); slices.ContainsFunc(path[1:], func(up string) bool { return p.rows[up] }) {
			at := slices.IndexFunc(path[1:], func(up string) bool { return p.rows[up] })
			for _, up := range path[:at+1] {
				add[up] = true
			}
		}
	}
	for id := range add {
		p.rows[id] = true
	}
}

// addSources: the row of a source is its newest run, also when only an earlier run is drawn.
func (x *listIndex) addSources(p *listPick) {
	for _, s := range x.mac.sources {
		s = s.shown(p.lifted)
		if slices.ContainsFunc(s.Entries, func(e macEntry) bool { return p.top[e.ID] }) {
			p.addEntry(s.Entries[0])
		}
	}
}

// addWhole: the repos of a task and the talks beside a session are drawn together or not at all, so the base and a part draw the same rows for them.
func (x *listIndex) addWhole(p *listPick) {
	for _, id := range slices.Sorted(maps.Keys(p.rows)) {
		rec := x.tree.recs[id]
		kids := x.tree.kids[id]
		if len(kids) == 0 || p.lifted[id] && p.needs == "" && !p.part.base() {
			continue
		}
		talks := slices.ContainsFunc(kids, func(kid *record) bool { return kid.isAside() && p.rows[kid.ID] })
		repos := len(rec.repoEntries()) > 0 && slices.ContainsFunc(kids, func(kid *record) bool { return p.rows[kid.ID] })
		if !talks && !repos {
			continue
		}
		steps := map[string]bool{}
		if repos {
			for _, e := range rec.repoEntries() {
				steps[e.repo.Session] = true
			}
		}
		for _, kid := range kids {
			if !p.lifted[kid.ID] && (talks && kid.isAside() || steps[kid.ID]) {
				p.rows[kid.ID] = true
			}
		}
	}
}

func firstOf[T any](all []T, n int) ([]T, int) {
	if n >= len(all) {
		return all, 0
	}
	return all[:n:n], len(all) - n
}

func boardPart(key string) string { return partBoard + strings.TrimPrefix(key, macBoardKey) }
