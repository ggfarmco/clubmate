package main

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
)

type macGroup string

const (
	macNeeds   macGroup = inboxNeedsKey
	macMine    macGroup = "mac:mine"
	macClosed  macGroup = "mac:closed"
	macCards   macGroup = "mac:cards"
	macRuns    macGroup = "mac:runs"
	macLanding macGroup = "mac:landing"
	macService macGroup = "mac:service"
	macOlder   macGroup = "mac:older"

	macBoardKey  = "mac:board:"
	macPastKey   = "mac:past:"
	macSourceKey = "mac:source:"

	jobNamed = "-name:"
	jobAlone = "job:"
)

var (
	macOwn   = []macGroup{macMine, macClosed}
	macLists = []macGroup{macCards, macRuns, macLanding, macService, macOlder}
)

type macUnit struct {
	Root  *record
	Mark  *record
	Group macGroup
	At    time.Time
	Label string
	Time  string
	Older bool
	Quiet bool
	Busy  bool
}

type macIndex struct {
	units   []*macUnit
	byRoot  map[string]*macUnit
	roots   map[string]string
	sources []macSource
}

type macSource struct {
	Key     string
	Name    string
	Kind    string
	Broke   time.Time
	Entries []macEntry
	Past    []macEntry
	Left    int
}

type macEntry struct {
	ID    string
	At    time.Time
	Units []*macUnit
	Run   *graphs.RunSnapshot
}

type macFolds struct {
	all       bool
	collapsed map[string]bool
	more      map[string]int
	picked    *macUnit
	lifted    map[string]bool
}

type macList struct {
	Key     macGroup
	Open    bool
	Count   int
	Left    int
	Units   []*macUnit
	Boards  []macBoard
	Sources []macSource
	Working int
	Failed  int
}

type macBoard struct {
	Key   string
	Title string
	Open  bool
	Count int
	Left  int
	Cards []macCard
}

type macCard struct {
	Key   string
	Card  *agentsapi.Card
	Open  bool
	Count int
	Busy  bool
	Units []*macUnit
}

func macGroupKey(rec *record, source string, older bool) macGroup {
	switch {
	case source == closedBoard:
		return macCards
	case source == closedJobs:
		return macRuns
	case rec.restricted():
		return macService
	case older:
		return macOlder
	case rec.closed():
		return macClosed
	}
	return macMine
}

func macIndexOf(recs []*record, closed closedIndex, runs []graphs.RunSnapshot) macIndex {
	byID := recordsByID(recs)
	x := macIndex{units: make([]*macUnit, 0, len(recs)), byRoot: make(map[string]*macUnit, len(recs)), roots: closed.roots}
	for _, rec := range recs {
		if closed.roots[rec.ID] != rec.ID || rec.GateFor != nil {
			continue
		}
		x.add(macUnitOf(rec, closed.units[rec.ID], byID, closed))
	}
	for _, rec := range recs {
		if u := x.unit(rec.ID); u != nil && rec.Status == statusRunning {
			u.Busy = true
		}
	}
	x.sources = runSources(x.units, runs, closed.roots, jobNames(recs))
	return x
}

func macUnitOf(rec *record, done *closedUnit, byID map[string]*record, closed closedIndex) *macUnit {
	_, older := closed.Older[rec.ID]
	u := &macUnit{Root: rec, At: rec.CreatedAt, Label: cmp.Or(rec.Title, newSessionText), Older: older}
	var source string
	if done != nil {
		source, u.Mark = done.kind, done.mark
		u.Label, u.Time, u.Quiet = done.Label, done.Time, done.Quiet
	} else {
		source, u.Mark = closedGroupOf(rec, byID)
		if source == closedBoard {
			u.Label = cardStepLabel(u.Mark, u.Label)
		}
	}
	u.Group = macGroupKey(rec, source, older)
	if done != nil && (u.Group == macClosed || u.Group == macOlder || u.Group == macService) {
		u.At = done.Newest
	}
	return u
}

func (x *macIndex) add(u *macUnit) {
	x.units = append(x.units, u)
	x.byRoot[u.Root.ID] = u
}

func (x macIndex) unit(sid string) *macUnit {
	return x.byRoot[x.roots[sid]]
}

func (u *macUnit) cardKey() string {
	card := u.Mark.aboutCard()
	return cardRowPrefix + card.Board + "/" + card.ID
}

func (u *macUnit) boardKey() string {
	return macBoardKey + u.Mark.aboutCard().Board
}

func newestFirst(x, y *macUnit) int {
	return cmp.Or(y.At.Compare(x.At), strings.Compare(y.Root.ID, x.Root.ID))
}

func sourceOf(mark *record, cron, entry string, names map[string]string) macSource {
	_, name := jobRowOf(mark, names)
	switch {
	case cron != "":
		return macSource{Key: jobCron + ":" + cron, Kind: jobCron, Name: cmp.Or(names[cron], name)}
	case mark.Run != nil && mark.Run.Title != "":
		return macSource{Key: jobGraph + ":" + mark.Run.Title, Kind: jobGraph, Name: name}
	case mark.Run != nil:
		return macSource{Key: jobAlone + entry, Kind: jobGraph, Name: name}
	case mark.Trigger != "":
		return macSource{Key: jobTrigger + ":" + mark.Trigger, Kind: jobTrigger, Name: name}
	case mark.CronJob != "":
		return macSource{Key: jobCron + ":" + mark.CronJob, Kind: jobCron, Name: name}
	case name != "":
		return macSource{Key: mark.Job.Kind + jobNamed + name, Kind: mark.Job.Kind, Name: name}
	}
	return macSource{Key: jobAlone + entry, Kind: mark.Job.Kind}
}

func runSources(units []*macUnit, runs []graphs.RunSnapshot, known, names map[string]string) []macSource {
	byRun := make(map[string]*graphs.RunSnapshot, len(runs))
	for i := range runs {
		byRun[runs[i].ID] = &runs[i]
	}
	crons := runCrons(units, runs)
	at, entryAt := map[string]int{}, map[string][2]int{}
	var out []macSource
	add := func(s macSource, e macEntry) {
		i, ok := at[s.Key]
		if !ok {
			i = len(out)
			at[s.Key] = i
			out = append(out, s)
		}
		out[i].Name = cmp.Or(s.Name, out[i].Name)
		entryAt[e.ID] = [2]int{i, len(out[i].Entries)}
		out[i].Entries = append(out[i].Entries, e)
	}
	for _, u := range units {
		if u.Group != macRuns {
			continue
		}
		e := macEntry{ID: u.Root.ID, At: u.At, Units: []*macUnit{u}}
		var cron string
		if run := runID(*u.Mark); run != "" {
			if place, ok := entryAt[runPrefix+run]; ok {
				same := &out[place[0]].Entries[place[1]]
				same.Units = append(same.Units, u)
				if u.At.Before(same.At) {
					same.At = u.At
				}
				continue
			}
			e.ID, e.Run = runPrefix+run, byRun[run]
			if e.Run != nil {
				cron = e.Run.CronJob
			}
			cron = cmp.Or(u.Mark.Run.CronJob, cron, crons[u.Mark.Run.Title])
		}
		add(sourceOf(u.Mark, cron, e.ID, names), e)
	}
	for i := range runs {
		r := &runs[i]
		id := runPrefix + r.ID
		if _, ok := entryAt[id]; ok || slices.ContainsFunc(r.Nodes, func(n graphs.SnapshotNode) bool { return known[n.Session] != "" }) {
			continue
		}
		add(sourceOf(&record{originSection: originSection{Run: &agentsapi.Run{ID: r.ID, Title: r.Title}}}, cmp.Or(r.CronJob, crons[r.Title]), id, names), macEntry{ID: id, At: r.StoppedAt, Run: r})
	}
	for i := range out {
		slices.SortFunc(out[i].Entries, macEntry.newer)
		if newest := out[i].Entries[0]; out[i].Name == "" && len(newest.Units) > 0 {
			out[i].Name = cmp.Or(newest.Units[0].Root.Title, newSessionText)
		}
		out[i].Broke = out[i].broken()
	}
	slices.SortStableFunc(out, func(x, y macSource) int {
		return x.Entries[0].newer(y.Entries[0])
	})
	return out
}

func runCrons(units []*macUnit, runs []graphs.RunSnapshot) map[string]string {
	out := map[string]string{}
	add := func(title, cron string) {
		if title != "" && cron != "" && (out[title] == "" || cron < out[title]) {
			out[title] = cron
		}
	}
	for _, u := range units {
		if run := u.Mark.Run; u.Group == macRuns && run != nil {
			add(run.Title, run.CronJob)
		}
	}
	for _, r := range runs {
		add(r.Title, r.CronJob)
	}
	return out
}

func (e macEntry) newer(than macEntry) int {
	return cmp.Or(boolInt(than.At.IsZero())-boolInt(e.At.IsZero()), than.At.Compare(e.At), strings.Compare(than.ID, e.ID))
}

func failedSources(sources []macSource) int {
	n := 0
	for _, s := range sources {
		n += boolInt(!s.Broke.IsZero())
	}
	return n
}

func (s macSource) broken() time.Time {
	for _, e := range s.Entries {
		if e.older() {
			break
		}
		if failed, known := e.result(); known {
			if failed {
				return e.ended()
			}
			break
		}
	}
	return time.Time{}
}

func (e macEntry) ended() time.Time {
	if e.Run != nil {
		return cmp.Or(e.Run.StoppedAt, e.At)
	}
	return cmp.Or(e.Units[0].Root.LastEnd.At, e.At)
}

func (e macEntry) older() bool {
	return len(e.Units) > 0 && !slices.ContainsFunc(e.Units, func(u *macUnit) bool { return !u.Older })
}

func (e macEntry) result() (failed, known bool) {
	if e.Run != nil {
		if e.Run.Status == graphRunning {
			return false, false
		}
		kind, _ := endKind(e.Run.End, e.Run.Reason)
		return kind == runFailed, kind == runFailed || kind == runEnded || e.Run.End == graphs.EndDone
	}
	if len(e.Units) != 1 || runID(*e.Units[0].Mark) != "" {
		return false, false
	}
	rec := e.Units[0].Root
	end := rec.LastEnd
	if end == nil || rec.HandoffTo != "" || busy(rec.Status) || rec.LimitWait.pausing() {
		return false, false
	}
	failed = news.Failed(end.Status, end.Stopped, end.Continues)
	return failed, failed || end.Status == statusDone && !end.Stopped && !end.Continues
}

func (e macEntry) lifted(up map[string]bool) bool {
	return up[e.ID] || len(e.Units) > 0 && !slices.ContainsFunc(e.Units, func(u *macUnit) bool { return !up[u.Root.ID] })
}

func (s macSource) foldKey() string { return macSourceKey + s.Key }

func (s macSource) shown(up map[string]bool) macSource {
	if len(up) > 0 {
		s.Entries = slices.DeleteFunc(slices.Clone(s.Entries), func(e macEntry) bool { return e.lifted(up) })
	}
	return s
}

func (f macFolds) unfolded(key string) bool {
	folded, ok := f.collapsed[key]
	return ok && !folded
}

func (x macIndex) sourceFolds(f macFolds) map[string]bool {
	out := maps.Clone(f.collapsed)
	for id, key := range x.sourceRows(f.lifted) {
		row := expandPrefix + id
		delete(out, row)
		if folded, ok := f.collapsed[key]; ok {
			out[row] = folded
		}
	}
	return out
}

func (x macIndex) sourceRows(lifted map[string]bool) map[string]string {
	out := map[string]string{}
	for _, s := range x.sources {
		if shown := s.shown(lifted).Entries; len(shown) > 1 {
			out[shown[0].ID] = s.foldKey()
		}
	}
	return out
}

func openList(collapsed map[string]bool) macGroup {
	for _, key := range macLists {
		if folded, ok := collapsed[string(key)]; ok && !folded {
			return key
		}
	}
	return ""
}

func (x macIndex) macGroups(f macFolds) []macList {
	in := map[macGroup][]*macUnit{}
	for _, u := range x.units {
		in[u.Group] = append(in[u.Group], u)
	}
	list := openList(f.collapsed)
	return []macList{
		f.own(macMine, in[macMine], !f.collapsed[string(macMine)], len(in[macMine])),
		f.own(macClosed, in[macClosed], f.unfolded(string(macClosed)), ownShown),
		f.cards(in[macCards], f.all || list == macCards),
		f.runs(x.sources, f.all || list == macRuns),
		f.own(macService, in[macService], f.all || list == macService, closedBatch),
		f.own(macOlder, in[macOlder], f.all || list == macOlder, closedBatch),
	}
}

func (f macFolds) up(u *macUnit) bool { return f.lifted[u.Root.ID] }

func (f macFolds) own(key macGroup, units []*macUnit, open bool, first int) macList {
	l := macList{Key: key, Open: open, Count: len(units)}
	for _, u := range units {
		l.Count -= boolInt(f.up(u))
	}
	if !open {
		return l
	}
	if key != macMine {
		units = slices.Clone(units)
		slices.SortFunc(units, newestFirst)
	}
	l.Units, l.Left = pageOf(units, first+f.more[string(key)], func(u *macUnit) bool { return u == f.picked })
	l.Units = slices.DeleteFunc(slices.Clone(l.Units), f.up)
	return l
}

func (f macFolds) cards(units []*macUnit, open bool) macList {
	l := macList{Key: macCards, Open: open}
	cards := map[[2]string]*macCard{}
	boards := map[string][]*macCard{}
	var order []string
	for _, u := range units {
		card := u.Mark.aboutCard()
		key, board := [2]string{card.Board, card.ID}, card.Board
		c, ok := cards[key]
		if !ok {
			c = &macCard{Key: u.cardKey(), Card: card}
			c.Open = f.unfolded(c.Key)
			cards[key] = c
			if boards[board] == nil {
				order = append(order, board)
			}
			boards[board] = append(boards[board], c)
		}
		c.Units, c.Count, c.Busy = append(c.Units, u), c.Count+boolInt(!f.up(u)), c.Busy || u.Busy && !f.up(u)
	}
	for _, c := range cards {
		l.Count, l.Working = l.Count+boolInt(c.Count > 0), l.Working+boolInt(c.Busy)
	}
	if !open {
		return l
	}
	for _, board := range order {
		key, all := macBoardKey+board, boards[board]
		slices.SortFunc(all, func(x, y *macCard) int {
			return cmp.Or(cmp.Compare(y.Card.Number, x.Card.Number), cmp.Compare(y.Card.Part, x.Card.Part), strings.Compare(x.Key, y.Key))
		})
		b := macBoard{Key: key, Open: !f.collapsed[key]}
		for _, c := range all {
			slices.SortFunc(c.Units, newestFirst)
			c.Card = c.Units[0].Mark.aboutCard()
			b.Title, b.Count = cmp.Or(b.Title, c.Card.BoardTitle), b.Count+boolInt(c.Count > 0)
		}
		if b.Count == 0 {
			continue
		}
		if b.Open {
			var shown []*macCard
			shown, b.Left = pageOf(all, cardsShown+f.more[key], func(c *macCard) bool { return slices.Contains(c.Units, f.picked) })
			for _, c := range shown {
				if c.Units = slices.DeleteFunc(c.Units, f.up); len(c.Units) > 0 {
					b.Cards = append(b.Cards, *c)
				}
			}
		}
		l.Boards = append(l.Boards, b)
	}
	return l
}

func (f macFolds) runs(sources []macSource, open bool) macList {
	l := macList{Key: macRuns, Open: open, Failed: failedSources(sources)}
	for _, s := range sources {
		l.Count += boolInt(len(s.shown(f.lifted).Entries) > 0)
	}
	if !open {
		return l
	}
	paged, left := pageOf(sources, closedBatch+f.more[string(macRuns)], func(s macSource) bool { return slices.ContainsFunc(s.Entries, f.pickedEntry) })
	l.Left = left
	for _, s := range paged {
		past, left := f.past(s)
		if s = s.shown(f.lifted); len(s.Entries) > 0 {
			s.Left, s.Past = left, slices.DeleteFunc(slices.Clone(past), func(e macEntry) bool { return e.ID == s.Entries[0].ID || e.lifted(f.lifted) })
			l.Sources = append(l.Sources, s)
		}
	}
	return l
}

func (f macFolds) pickedEntry(e macEntry) bool {
	return f.picked != nil && slices.Contains(e.Units, f.picked)
}

func (f macFolds) past(s macSource) (shown []macEntry, left int) {
	key := macPastKey + s.Key
	if !f.unfolded(key) {
		return nil, 0
	}
	return pageOf(s.Entries[1:], runsShown+f.more[key], f.pickedEntry)
}

func (s macSource) fresh() []macEntry {
	at := slices.IndexFunc(s.Entries, func(e macEntry) bool { return !slices.ContainsFunc(e.Units, func(u *macUnit) bool { return !u.Quiet }) })
	if at < 0 {
		return s.Entries
	}
	return s.Entries[:at+1]
}

func macSide(x macIndex, f macFolds) map[string]bool {
	show := map[*macUnit]bool{}
	mark := func(units []*macUnit) {
		for _, u := range units {
			show[u] = true
		}
	}
	for _, l := range x.macGroups(f) {
		mark(l.Units)
		for _, b := range l.Boards {
			for _, c := range b.Cards {
				if c.Open {
					mark(c.Units)
				}
			}
		}
		for _, s := range l.Sources {
			for _, e := range slices.Concat(s.fresh(), s.Past) {
				mark(e.Units)
			}
		}
	}
	hide := make(map[string]bool, len(x.roots))
	for id, root := range x.roots {
		if u := x.byRoot[root]; u != nil && u.Root.closed() {
			hide[id] = u.Quiet && !show[u]
		}
	}
	return hide
}

func (x macIndex) stepsTo(u *macUnit, lifted map[string]bool) []foldStep {
	list := foldStep{Row: groupPrefix + string(u.Group), Key: string(u.Group), Open: u.Group == macMine}
	switch u.Group {
	case macCards:
		return []foldStep{list, {Row: groupPrefix + u.boardKey(), Key: u.boardKey(), Open: true}, {Row: groupPrefix + u.cardKey(), Key: u.cardKey()}}
	case macRuns:
		return append([]foldStep{list}, x.stepsIn(lifted, func(e macEntry) bool { return slices.Contains(e.Units, u) })...)
	}
	return []foldStep{list}
}

func (x macIndex) stepsToRun(entry string, lifted map[string]bool) []foldStep {
	holds := func(e macEntry) bool { return e.ID == entry }
	if !slices.ContainsFunc(x.sources, func(s macSource) bool { return slices.ContainsFunc(s.Entries, holds) }) {
		return nil
	}
	return append([]foldStep{{Row: groupPrefix + string(macRuns), Key: string(macRuns)}}, x.stepsIn(lifted, holds)...)
}

func (x macIndex) stepsIn(lifted map[string]bool, holds func(macEntry) bool) []foldStep {
	for _, s := range x.sources {
		s = s.shown(lifted)
		if at := slices.IndexFunc(s.Entries, holds); at > 0 {
			key := macPastKey + s.Key
			return []foldStep{{Row: s.Entries[0].ID, Key: s.foldKey()}, {Row: groupPrefix + key, Key: key}}
		}
	}
	return nil
}

func withStrays(x macIndex, rows []sessionRow) macIndex {
	if !slices.ContainsFunc(rows, func(row sessionRow) bool { return x.byRoot[row.Rec.ID] == nil }) {
		return x
	}
	x.units, x.byRoot = slices.Clone(x.units), maps.Clone(x.byRoot)
	if x.byRoot == nil {
		x.byRoot = map[string]*macUnit{}
	}
	for _, row := range rows {
		if x.byRoot[row.Rec.ID] == nil {
			x.add(macUnitOf(row.Rec, nil, nil, closedIndex{}))
		}
	}
	return x
}
