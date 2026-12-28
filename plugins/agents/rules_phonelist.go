package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

// Rows point into the same tree as the Mac. A source is stable across
// renames and across changes to its newest run.
type phoneGroup struct {
	Key     string        `json:"key"`
	Label   string        `json:"label"`
	Count   int           `json:"count"`
	Words   string        `json:"words,omitempty"`
	Tone    string        `json:"tone,omitempty"`
	Rows    []string      `json:"rows,omitempty"`
	Sources []phoneSource `json:"sources,omitempty"`
}
type phoneSource struct {
	Key     string     `json:"key"`
	Label   string     `json:"label"`
	Count   int        `json:"count"`
	Words   string     `json:"words"`
	Tone    string     `json:"tone,omitempty"`
	Time    string     `json:"time"`
	Changed time.Time  `json:"changed"`
	Runs    []phoneRun `json:"runs"`
}
type phoneRun struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Failed bool   `json:"failed,omitempty"`
}

func phoneGroups(x macIndex, lifted map[string]bool, needs []sdui.TreeItem, now time.Time) []phoneGroup {
	groups := []phoneGroup{
		{Key: "needsYou", Label: inboxNeedsWord}, {Key: "mine", Label: macTitles[macMine]}, {Key: "runs", Label: "Runs"},
		{Key: "closed", Label: macTitles[macClosed]}, {Key: "scheduled", Label: "Scheduled"}, {Key: "cards", Label: macTitles[macCards]},
		{Key: "otherRuns", Label: macTitles[macRuns]}, {Key: "service", Label: macTitles[macService]}, {Key: "older", Label: olderTitle},
	}
	byKey := map[string]*phoneGroup{}
	for i := range groups {
		byKey[groups[i].Key] = &groups[i]
	}
	for _, n := range needs {
		byKey["needsYou"].add(n.ID)
	}
	own := map[macGroup]*phoneGroup{macMine: byKey["mine"], macClosed: byKey["closed"], macService: byKey["service"], macOlder: byKey["older"]}
	var cards []*macUnit
	var closed []*macUnit
	for _, u := range x.units {
		if lifted[u.Root.ID] {
			continue
		}
		switch u.Group {
		case macCards:
			cards = append(cards, u)
		case macRuns:
		case macMine:
			own[macMine].add(u.Root.ID)
		default:
			closed = append(closed, u)
		}
	}
	slices.SortFunc(closed, newestFirst)
	for _, u := range closed {
		key := u.Group
		if u.Older && key == macService {
			key = macOlder
		}
		own[key].add(u.Root.ID)
	}
	board := macFolds{}.cards(cards, false)
	byKey["cards"].Count = board.Count
	if board.Working > 0 {
		byKey["cards"].Words = fmt.Sprintf(workingCount, board.Working)
	}
	failed := map[*phoneGroup]int{}
	var active []macEntry
	for _, src := range x.sources {
		g := byKey["otherRuns"]
		if src.Kind == jobCron {
			g = byKey["scheduled"]
		}
		row := phoneSource{Key: "src:" + src.Key, Label: cmp.Or(src.Name, graphRun)}
		var past []macEntry
		for _, e := range src.Entries {
			if e.lifted(lifted) {
				continue
			}
			if e.busy() || e.Run == nil && slices.ContainsFunc(e.Units, func(u *macUnit) bool { return !u.Root.closed() }) {
				active = append(active, e)
				continue
			}
			past = append(past, e)
			bad, _ := e.result()
			row.Runs = append(row.Runs, phoneRun{ID: e.ID, Time: phoneTime(e.At, now), Failed: bad})
		}
		if len(past) == 0 {
			continue
		}
		row.Count = len(past)
		row.Time, row.Changed = row.Runs[0].Time, past[0].At
		row.Words = counted(row.Count, "run")
		if at := (macSource{Entries: past}).broken(); !at.IsZero() {
			row.Words, row.Tone = "Failed "+(macDraw{now: now}).day(at), toneDanger
			failed[g]++
		}
		g.Sources = append(g.Sources, row)
		g.Count++
	}
	for g, n := range failed {
		g.Words, g.Tone = fmt.Sprintf(failedCount, n), toneDanger
	}
	slices.SortFunc(active, macEntry.newer)
	for _, e := range active {
		byKey["runs"].add(e.ID)
	}
	return groups
}

func (g *phoneGroup) add(id string) {
	g.Rows = append(g.Rows, id)
	g.Count++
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

// Keep counts from the full index. Only the requested history is part of
// this subscription. The index and its entry slices can be shared by viewers.
func (d *macDraw) selectHistory(groups []phoneGroup) {
	hidden := map[string]bool{}
	for i := range groups {
		group := &groups[i]
		if group.Key == "older" && d.history != group.Key {
			for _, id := range group.Rows {
				hidden[id] = true
			}
			group.Rows = nil
		}
		for j := range group.Sources {
			source := &group.Sources[j]
			if source.Key == d.history {
				continue
			}
			for _, run := range source.Runs {
				hidden[run.ID] = true
			}
			source.Runs = []phoneRun{}
		}
	}
	d.index.units = slices.DeleteFunc(slices.Clone(d.index.units), func(u *macUnit) bool { return hidden[u.Root.ID] })
	var sources []macSource
	for _, source := range d.index.sources {
		source.Entries = slices.DeleteFunc(slices.Clone(source.Entries), func(e macEntry) bool { return hidden[e.ID] })
		if len(source.Entries) > 0 {
			sources = append(sources, source)
		}
	}
	d.index.sources = sources
	d.plus.runs = slices.DeleteFunc(slices.Clone(d.plus.runs), func(run agentsapi.RunRow) bool { return hidden[runPrefix+run.ID] })
}
