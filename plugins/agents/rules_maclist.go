package main

import (
	"cmp"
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
	macKey              = "mac:"
	macMine    macGroup = "mac:mine"
	macClosed  macGroup = "mac:closed"
	macCards   macGroup = "mac:cards"
	macRuns    macGroup = "mac:runs"
	macLanding macGroup = "mac:landing"
	macService macGroup = "mac:service"
	macOlder   macGroup = "mac:older"
	// macBack holds the lists of what you did not start yourself. It has no rows of its own.
	macBack macGroup = "mac:background"

	macBoardKey  = "mac:board:"
	macPastKey   = "mac:past:"
	macSourceKey = "mac:source:"

	jobNamed = "-name:"
	jobAlone = "job:"
)

var (
	macLists = []macGroup{macCards, macRuns, macLanding, macService, macOlder}
	// macInside names the group that a list stands in, always folded at first.
	macInside = map[macGroup]macGroup{macCards: macBack, macRuns: macBack, macService: macBack, macOlder: macClosed}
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
	lists   map[macGroup][]*macUnit
	boards  []macBoard
}

type macSource struct {
	Key     string
	Name    string
	Kind    string
	Broke   time.Time
	Entries []macEntry
	Past    []macEntry
	listMore
}

type macEntry struct {
	ID    string
	At    time.Time
	Units []*macUnit
	Run   *graphs.RunSnapshot
}

// listMore names the part with the rest of a row's children, and how many of them no reply has yet.
type listMore struct {
	Part string
	Left int
}

type macList struct {
	Key     macGroup
	Count   int
	Units   []*macUnit
	Boards  []macBoard
	Sources []macSource
	Working int
	Failed  int
	listMore
}

type macBoard struct {
	Key   string
	Title string
	Count int
	Cards []macCard
	listMore
}

type macCard struct {
	Key   string
	Card  *agentsapi.Card
	Count int
	Busy  bool
	Units []*macUnit
	listMore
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

// entryID is the row of a run: all its sessions stand under it.
func (u *macUnit) entryID() string {
	if run := runID(*u.Mark); run != "" {
		return runPrefix + run
	}
	return u.Root.ID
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

func (x macIndex) sourceRows(lifted map[string]bool) map[string]string {
	out := map[string]string{}
	for _, s := range x.sources {
		if shown := s.shown(lifted).Entries; len(shown) > 1 {
			out[shown[0].ID] = s.foldKey()
		}
	}
	return out
}

// arrange sorts the lists once, so that each reply only takes its rows from them.
func (x *macIndex) arrange() {
	x.lists = map[macGroup][]*macUnit{}
	for _, u := range x.units {
		x.lists[u.Group] = append(x.lists[u.Group], u)
	}
	for key, units := range x.lists {
		if key != macMine {
			slices.SortFunc(units, newestFirst)
		}
	}
	x.boards = boardsOf(x.lists[macCards], x.units)
}

// boardsOf keeps the boards in the order of the sessions and takes units newest first.
func boardsOf(units, all []*macUnit) []macBoard {
	at, cards := map[string]int{}, map[string]int{}
	var out []macBoard
	for _, u := range all {
		if u.Group != macCards {
			continue
		}
		if _, ok := at[u.boardKey()]; !ok {
			at[u.boardKey()] = len(out)
			out = append(out, macBoard{Key: u.boardKey()})
		}
	}
	for _, u := range units {
		b := &out[at[u.boardKey()]]
		i, ok := cards[u.cardKey()]
		if !ok {
			i = len(b.Cards)
			cards[u.cardKey()] = i
			b.Cards = append(b.Cards, macCard{Key: u.cardKey(), Card: u.Mark.aboutCard()})
		}
		b.Cards[i].Units = append(b.Cards[i].Units, u)
	}
	for i := range out {
		slices.SortFunc(out[i].Cards, func(x, y macCard) int {
			return cmp.Or(cmp.Compare(y.Card.Number, x.Card.Number), cmp.Compare(y.Card.Part, x.Card.Part), strings.Compare(x.Key, y.Key))
		})
		for _, c := range out[i].Cards {
			out[i].Title = cmp.Or(out[i].Title, c.Card.BoardTitle)
		}
	}
	return out
}

// shown leaves out what stands in Needs you, and counts the rest.
func (b macBoard) shown(up map[string]bool) macBoard {
	cards := make([]macCard, 0, len(b.Cards))
	for _, c := range b.Cards {
		if len(up) > 0 {
			c.Units = slices.DeleteFunc(slices.Clone(c.Units), func(u *macUnit) bool { return up[u.Root.ID] })
		}
		if len(c.Units) == 0 {
			continue
		}
		c.Count, c.Busy = len(c.Units), slices.ContainsFunc(c.Units, func(u *macUnit) bool { return u.Busy })
		cards = append(cards, c)
	}
	b.Cards, b.Count = cards, len(cards)
	return b
}

func workingCards(boards []macBoard) (count, working int) {
	for _, b := range boards {
		count += b.Count
		for _, c := range b.Cards {
			working += boolInt(c.Busy)
		}
	}
	return count, working
}

// listsOf gives each list with its full counts and the rows of this reply.
func (x macIndex) listsOf(p listPick) []macList {
	return []macList{x.unitList(macMine, p), x.unitList(macClosed, p), x.cardList(p), x.runList(p), x.unitList(macService, p), x.unitList(macOlder, p)}
}

func (x macIndex) unitList(key macGroup, p listPick) macList {
	units := p.free(x.lists[key])
	l := macList{Key: key, Count: len(units), Units: slices.DeleteFunc(units, func(u *macUnit) bool { return !p.top[u.Root.ID] })}
	l.listMore = p.moreOf(listPartKey(key), l.Count-len(l.Units))
	return l
}

func (x macIndex) cardList(p listPick) macList {
	l := macList{Key: macCards}
	drawn := 0
	for _, b := range x.boards {
		b = b.shown(p.lifted)
		count, working := workingCards([]macBoard{b})
		l.Count, l.Working = l.Count+count, l.Working+working
		cards := slices.DeleteFunc(b.Cards, func(c macCard) bool { return !p.top[c.Key] })
		for i, c := range cards {
			units := slices.DeleteFunc(slices.Clone(c.Units), func(u *macUnit) bool { return !p.top[u.Root.ID] })
			cards[i].listMore, cards[i].Units = p.moreOf(c.Key, c.Count-len(units)), units
		}
		b.Cards = cards
		drawn += len(cards)
		b.listMore = p.moreOf(boardPart(b.Key), b.Count-len(cards))
		if len(cards) > 0 {
			l.Boards = append(l.Boards, b)
		}
	}
	l.listMore = p.moreOf(listPartKey(macCards), l.Count-drawn)
	return l
}

func (x macIndex) runList(p listPick) macList {
	l := macList{Key: macRuns, Failed: failedSources(x.sources)}
	for _, s := range x.sources {
		if s = s.shown(p.lifted); len(s.Entries) == 0 {
			continue
		}
		l.Count++
		if !p.top[s.Entries[0].ID] {
			continue
		}
		for _, e := range s.Entries[1:] {
			if p.top[e.ID] {
				s.Past = append(s.Past, e)
			}
		}
		s.listMore = p.moreOf(partPast+s.Key, len(s.Entries)-1-len(s.Past))
		l.Sources = append(l.Sources, s)
	}
	l.listMore = p.moreOf(listPartKey(macRuns), l.Count-len(l.Sources))
	return l
}

func listPartKey(key macGroup) string { return partList + strings.TrimPrefix(string(key), macKey) }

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

// withStrays adds the rows that the closed index does not know.
func (x macIndex) withStrays(roots []*record) macIndex {
	for _, rec := range roots {
		if x.byRoot[rec.ID] == nil {
			x.add(macUnitOf(rec, nil, nil, closedIndex{}))
		}
	}
	return x
}
