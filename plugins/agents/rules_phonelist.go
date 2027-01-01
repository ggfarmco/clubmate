package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/sdui"
)

const (
	phoneNeeds     = "needsYou"
	phoneMine      = "mine"
	phoneRuns      = "runs"
	phoneClosed    = "closed"
	phoneScheduled = "scheduled"
	phoneCards     = "cards"
	phoneOther     = "otherRuns"
	phoneService   = "service"
	phoneOlder     = "older"
	phoneBack      = "background"
	phoneSourceKey = "src:"
)

// Rows point into the same tree as the Mac. A source is stable across
// renames and across changes to its newest run. A group or a source without
// its rows names the part that has them.
type phoneGroup struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// In is the group that this one stands in. An older app does not read it and shows the groups side by side.
	In      string        `json:"in,omitempty"`
	Count   int           `json:"count"`
	Words   string        `json:"words,omitempty"`
	Tone    string        `json:"tone,omitempty"`
	Part    string        `json:"part,omitempty"`
	Rows    []string      `json:"rows,omitempty"`
	Sources []phoneSource `json:"sources,omitempty"`
	// Cards has the words of each request of Needs you, by row id.
	Cards map[string]needCard `json:"cards,omitempty"`

	units  []*macUnit
	active []macEntry
}
type phoneSource struct {
	Key     string     `json:"key"`
	Label   string     `json:"label"`
	Count   int        `json:"count"`
	Words   string     `json:"words"`
	Tone    string     `json:"tone,omitempty"`
	Time    string     `json:"time"`
	Changed time.Time  `json:"changed"`
	Part    string     `json:"part,omitempty"`
	Runs    []phoneRun `json:"runs"`

	past  []macEntry
	broke time.Time
}
type phoneRun struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Failed bool   `json:"failed,omitempty"`
}

// phoneGroups divides the sessions as the phone shows them. The rows have no words yet.
func (x *listIndex) phoneGroups(lifted map[string]bool) []phoneGroup {
	groups := []phoneGroup{
		{Key: phoneNeeds, Label: inboxNeedsWord}, {Key: phoneMine, Label: macTitles[macMine]}, {Key: phoneRuns, Label: "Runs"},
		{Key: phoneClosed, Label: macTitles[macClosed]},
		// It counts nothing of its own, so an older app leaves it out.
		{Key: phoneBack, Label: macTitles[macBack]},
		{Key: phoneScheduled, Label: "Scheduled", In: phoneBack}, {Key: phoneCards, Label: macTitles[macCards], In: phoneBack},
		{Key: phoneOther, Label: macTitles[macRuns], In: phoneBack}, {Key: phoneService, Label: macTitles[macService], In: phoneBack},
		{Key: phoneOlder, Label: olderTitle, In: phoneClosed},
	}
	byKey := map[string]*phoneGroup{}
	for i := range groups {
		byKey[groups[i].Key] = &groups[i]
	}
	own := map[macGroup]*phoneGroup{macMine: byKey[phoneMine], macClosed: byKey[phoneClosed], macService: byKey[phoneService], macOlder: byKey[phoneOlder]}
	for key, g := range own {
		for _, u := range x.mac.lists[key] {
			to := g
			if u.Older && key == macService {
				to = byKey[phoneOlder]
			}
			if !lifted[u.Root.ID] {
				to.units = append(to.units, u)
			}
		}
	}
	slices.SortFunc(byKey[phoneOlder].units, newestFirst)
	for _, g := range own {
		g.Count = len(g.units)
	}
	var boards []macBoard
	for _, b := range x.mac.boards {
		boards = append(boards, b.shown(lifted))
	}
	var working int
	if byKey[phoneCards].Count, working = workingCards(boards); working > 0 {
		byKey[phoneCards].Words = fmt.Sprintf(workingCount, working)
	}
	failed := map[*phoneGroup]int{}
	active := byKey[phoneRuns]
	for _, src := range x.mac.sources {
		g := byKey[phoneOther]
		if src.Kind == jobCron {
			g = byKey[phoneScheduled]
		}
		row := phoneSource{Key: phoneSourceKey + src.Key, Label: cmp.Or(src.Name, graphRun), Part: partSource + src.Key}
		for _, e := range src.Entries {
			switch {
			case e.lifted(lifted):
			case e.active():
				active.active = append(active.active, e)
			default:
				row.past = append(row.past, e)
			}
		}
		if len(row.past) == 0 {
			continue
		}
		row.Count, row.Changed = len(row.past), row.past[0].At
		row.Words = counted(row.Count, "run")
		if row.broke = (macSource{Entries: row.past}).broken(); !row.broke.IsZero() {
			failed[g]++
		}
		g.Sources = append(g.Sources, row)
		g.Count++
	}
	failed[byKey[phoneBack]] = failed[byKey[phoneScheduled]] + failed[byKey[phoneOther]]
	for g, n := range failed {
		g.failedWords(n)
	}
	slices.SortFunc(active.active, macEntry.newer)
	active.Count = len(active.active)
	return groups
}

func (g *phoneGroup) failedWords(n int) {
	if n > 0 {
		g.Words, g.Tone = fmt.Sprintf(failedCount, n), toneDanger
	}
}

// phoneAt is the group of one row with only the top of the path to it. Needs you is whole in the base, and Cards has its rows in the tree.
func (x *listIndex) phoneAt(id string, lifted map[string]bool) *phoneGroup {
	path := x.tree.climb(id, lifted)
	u := x.mac.byRoot[path[len(path)-1]]
	if u == nil || lifted[u.Root.ID] {
		return nil
	}
	for _, g := range x.phoneGroups(lifted) {
		if slices.Contains(g.units, u) {
			g.units, g.Sources = []*macUnit{u}, nil
			return &g
		}
		for _, s := range g.Sources {
			if i := slices.IndexFunc(s.past, func(e macEntry) bool { return e.ID == u.entryID() }); i >= 0 {
				s.past = s.past[i : i+1 : i+1]
				g.Sources = []phoneSource{s}
				return &g
			}
		}
	}
	return nil
}

func (e macEntry) active() bool {
	return e.busy() || e.Run == nil && slices.ContainsFunc(e.Units, func(u *macUnit) bool { return !u.Root.closed() })
}

// phoneRows fills in what this reply shows: the base has the groups with work, a part has its own group.
func (d macDraw) phoneRows(needs []sdui.TreeItem, cards map[string]needCard) []phoneGroup {
	if d.pick.phone != nil {
		return []phoneGroup{d.phoneFilled(*d.pick.phone)}
	}
	if !d.pick.part.base() {
		return nil
	}
	groups := d.index.phoneGroups(d.pick.lifted)
	for i := range groups {
		switch g := &groups[i]; g.Key {
		case phoneNeeds:
			for _, n := range needs {
				g.Rows = append(g.Rows, n.ID)
			}
			g.Count, g.Cards = len(needs), cards
		case phoneMine, phoneRuns:
			shown := g.units
			if g.units, _ = firstOf(shown, partStep); len(g.units) < len(shown) {
				g.Part = partPhone + g.Key
			}
			*g = d.phoneFilled(*g)
		default:
			g.Sources, g.units = nil, nil
			if g.Count > 0 {
				g.Part = partPhone + g.Key
			}
		}
	}
	return groups
}

func (d macDraw) phoneFilled(g phoneGroup) phoneGroup {
	for _, u := range g.units {
		g.Rows = append(g.Rows, u.Root.ID)
	}
	for _, e := range g.active {
		g.Rows = append(g.Rows, e.ID)
	}
	g.Sources = slices.Clone(g.Sources)
	for i := range g.Sources {
		s := &g.Sources[i]
		s.Time, s.Runs = phoneTime(s.Changed, d.now), []phoneRun{}
		if !s.broke.IsZero() {
			s.Words, s.Tone = "Failed "+d.day(s.broke), toneDanger
		}
		if s.Part != d.pick.part.key() && d.pick.part.Kind != partAt {
			continue
		}
		for _, e := range s.past {
			bad, _ := e.result()
			s.Runs = append(s.Runs, phoneRun{ID: e.ID, Time: phoneTime(e.At, d.now), Failed: bad})
		}
	}
	return g
}

func phoneTime(at, now time.Time) string {
	day := at.Local().Format(closedDay)
	if sameDay(at.Local(), now.Local()) {
		day = "Today"
	} else if sameDay(at.Local(), now.Local().AddDate(0, 0, -1)) {
		day = "Yesterday"
	}
	return day + " " + at.Local().Format(clockForm)
}
