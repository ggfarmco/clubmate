package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	closedOwn   = "closed"
	closedOlder = "older"
	closedBoard = "board"
	closedJobs  = "jobs"

	closedTitle     = "Closed"
	closedJoin      = "Closed · "
	closedJobsKey   = "closed:jobs"
	closedJobsTitle = closedJoin + "graphs & cron"
	closedOwnHelp   = "Sessions you started"
	closedOlderHelp = "Sessions you started, closed more than 3 days ago"
	closedBoardHelp = "Closed sessions of this board's cards"
	closedJobsHelp  = "Closed sessions of graphs, cron jobs, triggers and hooks"

	cardRowPrefix = "card:"
	jobRowPrefix  = "job:"
	jobGraph      = "graph"
	jobCron       = "cron"
	jobTrigger    = "trigger"
	jobMemory     = "memory"

	closedDay   = "Jan 2"
	closedStart = closedDay + " " + clockForm
	closedWhen  = "Started %s · closed %s"
)

var closedJobsGroup = closedGroup{Key: closedJobsKey, Kind: closedJobs, Label: closedJobsTitle, Help: closedJobsHelp}

type jobMark struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type closedFacts struct {
	Recs   []*record
	Cutoff time.Time
	Live   map[string]bool
	Now    time.Time
}

type closedIndex struct {
	Groups []closedGroup
	Older  map[string]string
	OldAll closedRow
	units  map[string]*closedUnit
	roots  map[string]string
	quiet  map[string]bool
}

type closedGroup struct {
	Key   string
	Kind  string
	Label string
	Help  string
	Count int
	Rows  []closedRow
	Runs  []agentsapi.RunRow
}

type closedRow struct {
	Key     string
	Label   string
	Graph   bool
	Rising  bool
	Count   int
	Changed time.Time
	Entries []closedEntry
}

type closedEntry struct {
	ID    string
	At    time.Time
	Time  string
	Units []*closedUnit
}

type closedUnit struct {
	Root   *record
	IDs    []string
	Newest time.Time
	Quiet  bool
	Group  string
	Row    string
	Label  string
	Time   string
	kind   string
	mark   *record
}

func closedGroupOf(rec *record, byID map[string]*record) (string, *record) {
	seen := map[string]bool{}
	for cur := rec; cur != nil && !seen[cur.ID]; cur = byID[cur.HandoffFrom] {
		seen[cur.ID] = true
		switch {
		case cur.Card != nil:
			return closedBoard, cur
		case cur.Run != nil || cur.CronJob != "" || cur.Trigger != "" || cur.Job != nil:
			return closedJobs, cur
		}
	}
	return closedOwn, rec
}

func indexClosed(f closedFacts) closedIndex {
	byID := recordsByID(f.Recs)
	x := closedIndex{units: map[string]*closedUnit{}, roots: unitRoots(f.Recs, byID)}
	if !f.Cutoff.IsZero() {
		x.Older = olderUnits(f.Recs, x.roots, f.Cutoff, f.Live)
	}
	x.quiet = quietRoots(f.Recs, x.roots)
	names := jobNames(f.Recs)
	var units []*closedUnit
	for _, rec := range f.Recs {
		if x.roots[rec.ID] != rec.ID || !rec.closed() || rec.GateFor != nil {
			continue
		}
		u := &closedUnit{Root: rec, Quiet: x.quiet[rec.ID], Label: cmp.Or(rec.Title, newSessionText)}
		u.kind, u.mark = closedGroupOf(rec, byID)
		if _, old := x.Older[rec.ID]; old && u.kind == closedOwn {
			u.kind = closedOlder
		}
		x.units[rec.ID] = u
		units = append(units, u)
	}
	for _, rec := range f.Recs {
		if u := x.units[x.roots[rec.ID]]; u != nil {
			u.IDs = append(u.IDs, rec.ID)
			if rec.UpdatedAt.After(u.Newest) {
				u.Newest = rec.UpdatedAt
			}
		}
	}
	x.OldAll = closedRow{Key: olderKey}
	for _, u := range units {
		if _, old := x.Older[u.Root.ID]; old {
			x.OldAll.add(u.Root.ID, u.Newest, u)
		}
	}
	x.OldAll.sort()
	x.Groups = append(x.Groups, ownGroups(units, f.Now)...)
	x.Groups = append(x.Groups, boardGroups(units, groupKeys(f.Recs, ""), f.Now)...)
	x.Groups = append(x.Groups, jobGroups(units, names, f.Now)...)
	return x
}

func quietRoots(recs []*record, roots map[string]string) map[string]bool {
	quiet := map[string]bool{}
	for _, rec := range recs {
		root := roots[rec.ID]
		still, seen := quiet[root]
		quiet[root] = (still || !seen) && rec.closed() && rec.OpenCount == 0
	}
	return quiet
}

func ownGroups(units []*closedUnit, now time.Time) []closedGroup {
	var out []closedGroup
	for _, g := range []closedGroup{
		{Key: closedKey, Kind: closedOwn, Label: closedTitle, Help: closedOwnHelp},
		{Key: olderKey, Kind: closedOlder, Label: olderTitle, Help: closedOlderHelp},
	} {
		row := closedRow{Key: g.Key}
		var in []*closedUnit
		for _, u := range units {
			if u.kind == g.Kind {
				in = append(in, u)
				row.add(u.Root.ID, u.Newest, u)
			}
		}
		if len(in) > 0 {
			timeTwins(twinsOf(in), func(at time.Time) bool { return sameDay(at, now.Local()) })
			out = append(out, g.with([]closedRow{row}))
		}
	}
	return out
}

func boardGroups(units []*closedUnit, order map[string]string, now time.Time) []closedGroup {
	type cards struct {
		title string
		at    time.Time
		rows  map[string][]*closedUnit
	}
	boards := map[string]*cards{}
	for _, u := range units {
		if u.kind != closedBoard {
			continue
		}
		card := u.mark.Card
		b, ok := boards[card.Board]
		if !ok {
			b = &cards{rows: map[string][]*closedUnit{}}
			boards[card.Board] = b
		}
		if card.BoardTitle != "" && !u.Newest.Before(b.at) {
			b.title, b.at = card.BoardTitle, u.Newest
		}
		u.Label = cmp.Or(card.StepTitle, card.Step, u.Label)
		if card.Expert && card.Role != "" {
			u.Label += " · " + card.Role
		}
		key := cardRowPrefix + card.Board + "/" + card.ID
		b.rows[key] = append(b.rows[key], u)
	}
	var out []closedGroup
	for id, b := range boards {
		type numbered struct {
			card *agentsapi.Card
			row  closedRow
		}
		var rows []numbered
		for key, in := range b.rows {
			latest := in[0]
			row := closedRow{Key: key, Rising: true}
			for _, u := range in {
				if u.Newest.After(latest.Newest) {
					latest = u
				}
				row.add(u.Root.ID, u.Root.CreatedAt, u)
			}
			twins := twinsOf(in)
			oneDay := len(startDays(slices.Concat(twins...))) == 1
			timeTwins(twins, func(time.Time) bool { return oneDay })
			row.Label = cardRowLabel(latest.mark.Card)
			rows = append(rows, numbered{latest.mark.Card, row})
		}
		slices.SortFunc(rows, func(x, y numbered) int {
			return cmp.Or(cmp.Compare(y.card.Number, x.card.Number), cmp.Compare(y.card.Part, x.card.Part), strings.Compare(x.row.Key, y.row.Key))
		})
		g := closedGroup{Key: closedKey + boardGroupID + id, Kind: closedBoard, Label: closedJoin + cmp.Or(b.title, boardLabel), Help: closedBoardHelp}
		sorted := make([]closedRow, 0, len(rows))
		for _, r := range rows {
			sorted = append(sorted, r.row)
		}
		out = append(out, g.with(sorted))
	}
	slices.SortFunc(out, func(x, y closedGroup) int {
		return cmp.Or(strings.Compare(order[strings.TrimPrefix(x.Key, closedKey)], order[strings.TrimPrefix(y.Key, closedKey)]), strings.Compare(x.Key, y.Key))
	})
	return out
}

func cardRowLabel(card *agentsapi.Card) string {
	number := ""
	switch {
	case card.Part > 0:
		number = fmt.Sprintf("#%d.%d", card.Number, card.Part)
	case card.Number > 0:
		number = "#" + strconv.Itoa(card.Number)
	}
	return cmp.Or(strings.Join(nonEmpty(number, card.Title), " "), card.ID)
}

func jobNames(recs []*record) map[string]string {
	names, at := map[string]string{}, map[string]time.Time{}
	for _, rec := range recs {
		id := cmp.Or(rec.CronJob, rec.Trigger)
		if id != "" && rec.Job != nil && rec.Job.Name != "" && !rec.CreatedAt.Before(at[id]) {
			names[id], at[id] = rec.Job.Name, rec.CreatedAt
		}
	}
	return names
}

func jobRowOf(mark *record, names map[string]string) (key, label string) {
	kind, id := jobCron, mark.CronJob
	switch {
	case mark.Run != nil:
		label = cmp.Or(mark.Run.Title, graphRun)
		return jobRowPrefix + jobGraph + ":" + label, label
	case mark.Trigger != "":
		kind, id = jobTrigger, mark.Trigger
	case mark.CronJob == "":
		return jobRowPrefix + mark.Job.Kind + ":" + mark.Job.Name, mark.Job.Name
	}
	name := names[id]
	if name == "" && mark.TitleSet {
		name = mark.Title
	}
	return jobRowPrefix + kind + ":" + cmp.Or(name, id), name
}

func jobGroups(units []*closedUnit, names map[string]string, now time.Time) []closedGroup {
	rows := map[string]*closedRow{}
	runs := map[string]int{}
	for _, u := range units {
		if u.kind != closedJobs {
			continue
		}
		key, label := jobRowOf(u.mark, names)
		row, ok := rows[key]
		if !ok {
			row = &closedRow{Key: key, Graph: u.mark.Run != nil}
			rows[key] = row
		}
		if label == "" && !u.Newest.Before(row.Changed) {
			label = u.Label
		}
		row.Label = cmp.Or(label, row.Label)
		if run := runID(*u.mark); run != "" {
			if i, ok := runs[key+run]; ok {
				row.join(i, u)
				continue
			}
			runs[key+run] = len(row.Entries)
			row.add(run, u.Newest, u)
			continue
		}
		row.add(u.Root.ID, u.Newest, u)
	}
	if len(rows) == 0 {
		return nil
	}
	out := make([]closedRow, 0, len(rows))
	for _, row := range rows {
		for i := range row.Entries {
			e := &row.Entries[i]
			slices.SortFunc(e.Units, func(x, y *closedUnit) int { return startedFirst(*x.Root, *y.Root) })
			started := startText(e.Units[0].Root.CreatedAt, now)
			if len(e.Units) == 1 {
				e.Units[0].Label = started
				continue
			}
			e.Time = started
			for _, u := range e.Units {
				u.Label, u.Time = nodeLabel(*u.Root), started
			}
		}
		out = append(out, *row)
	}
	slices.SortFunc(out, func(x, y closedRow) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Label), strings.ToLower(y.Label)), strings.Compare(x.Key, y.Key))
	})
	return []closedGroup{closedJobsGroup.with(out)}
}

func withEmptied(groups []closedGroup, runs []agentsapi.RunRow) []closedGroup {
	emptied := slices.DeleteFunc(slices.Clone(runs), func(r agentsapi.RunRow) bool { return len(r.Sessions) > 0 })
	if len(emptied) == 0 {
		return groups
	}
	if n := len(groups); n == 0 || groups[n-1].Kind != closedJobs {
		groups = append(groups, closedJobsGroup)
	}
	jobs := &groups[len(groups)-1]
	jobs.Runs = emptied
	jobs.Count += len(emptied)
	return groups
}

func (g closedGroup) with(rows []closedRow) closedGroup {
	for i := range rows {
		rows[i].sort()
		g.Count += rows[i].Count
		for _, e := range rows[i].Entries {
			for _, u := range e.Units {
				u.Group, u.Row = g.Key, rows[i].Key
			}
		}
	}
	g.Rows = rows
	return g
}

func (r *closedRow) add(id string, at time.Time, u *closedUnit) {
	r.Entries = append(r.Entries, closedEntry{ID: id, At: at, Units: []*closedUnit{u}})
	r.counted(u)
}

func (r *closedRow) join(i int, u *closedUnit) {
	e := &r.Entries[i]
	e.Units = append(e.Units, u)
	if u.Newest.After(e.At) {
		e.At = u.Newest
	}
	r.counted(u)
}

func (r *closedRow) counted(u *closedUnit) {
	r.Count++
	if u.Newest.After(r.Changed) {
		r.Changed = u.Newest
	}
}

func (r *closedRow) sort() {
	slices.SortFunc(r.Entries, r.compare)
}

func (r *closedRow) compare(x, y closedEntry) int {
	if r.Rising {
		return cmp.Or(x.At.Compare(y.At), strings.Compare(x.ID, y.ID))
	}
	return cmp.Or(y.At.Compare(x.At), strings.Compare(y.ID, x.ID))
}

func (x closedIndex) row(key string) closedRow {
	for _, g := range x.Groups {
		for _, r := range g.Rows {
			if r.Key == key {
				return r
			}
		}
	}
	return closedRow{Key: key}
}

func (x closedIndex) unitOf(sid string) *closedUnit {
	return x.units[x.roots[sid]]
}

func (x closedIndex) opens(sid string) []string {
	u := x.unitOf(sid)
	switch {
	case u == nil:
		return nil
	case u.Row == u.Group:
		return []string{u.Group}
	case u.kind == closedJobs && runID(*u.mark) != "":
		return []string{u.Group, u.Row, expandPrefix + runPrefix + u.mark.Run.ID}
	}
	return []string{u.Group, u.Row}
}

func timeTwins(twins [][]*closedUnit, clockOnly func(at time.Time) bool) {
	for _, in := range twins {
		days := startDays(in)
		for _, u := range in {
			at := u.Root.CreatedAt.Local()
			switch {
			case clockOnly(at):
				u.Time = at.Format(clockForm)
			case days[at.Format(time.DateOnly)] > 1:
				u.Time = at.Format(closedStart)
			default:
				u.Time = at.Format(closedDay)
			}
		}
	}
}

func twinsOf(units []*closedUnit) [][]*closedUnit {
	byName := map[string][]*closedUnit{}
	for _, u := range units {
		byName[u.Label] = append(byName[u.Label], u)
	}
	var out [][]*closedUnit
	for _, in := range byName {
		if len(in) > 1 {
			out = append(out, in)
		}
	}
	return out
}

func startDays(units []*closedUnit) map[string]int {
	days := map[string]int{}
	for _, u := range units {
		days[u.Root.CreatedAt.Local().Format(time.DateOnly)]++
	}
	return days
}

func startText(at, now time.Time) string {
	at = at.Local()
	if sameDay(at, now.Local()) {
		return at.Format(clockForm)
	}
	return at.Format(closedStart)
}

func closedHelp(started, closed, now time.Time) string {
	end := closed.Local().Format(closedStart)
	if sameDay(started.Local(), closed.Local()) {
		end = closed.Local().Format(clockForm)
	}
	return fmt.Sprintf(closedWhen, startText(started, now), end)
}
