package main

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actTimesStop = "stopOpen"

	timesStopsNode = "stops"
	timesStopsList = "stopList"
	timesStopRow   = "stop/"
	timesStopsMore = timesGroupRow + "stops"
	timesMostStops = 500
	timesLateStop  = 5 * time.Minute

	colWhen    = "when"
	colLimit   = "limit"
	colWait    = "wait"
	colStopped = "stopped"
	colSum     = "sum"
	colOthers  = "others"

	stopColumns = 6
	stopSum     = 4

	stopNoEnd   = "End not recorded"
	stopNoReset = "Reset time not recorded"
	stopGone    = "Deleted session"
	stopDate    = "Jan 2 15:04"
	stopDay     = "Jan 2"
	stopClock   = "15:04"
)

var errStopGone = errors.New("This session or card is not in the list any more")

type stopWords struct {
	when   string
	limit  string
	wait   string
	who    string
	sum    string
	others string
	late   string
	split  string
	parts  string
	across string
	note   string
	facts  []sdui.TimeLine
}

type stopMember struct {
	id    string
	title string
	from  string
	span  string
	wait  string
	opens bool
	gone  bool
}

func (sc timesScreen) stops() []sdui.Node {
	r := sc.Report.Stops
	if !sc.workspace() || r == nil {
		return nil
	}
	if len(r.List) == 0 {
		title, text := sdui.StrongText(agentsapi.LimitWaited), sdui.MutedText(sc.noStops())
		if sc.Phone {
			return []sdui.Node{sdui.VStack(title, text)}
		}
		return []sdui.Node{sdui.HStack(title, text, sdui.Spacer())}
	}
	list := r.List[:min(len(r.List), timesMostStops)]
	limit := timesRowsMac
	if sc.Phone {
		limit = timesRowsPhone
	}
	open := sc.State.Open[timesStopsMore]
	var more *sdui.StopMore
	if rest := len(list) - limit; rest > 0 {
		more = &sdui.StopMore{ID: timesStopsMore, Label: countOf(rest, "more stop"), Expanded: open}
		if !open {
			list = list[:limit]
		}
	}
	p := sdui.TimeDaysProps{
		Label: agentsapi.LimitWaited, Lines: sc.stopLines(), Hints: sc.stopHints(), WorkLabel: sc.workLabel(),
		Live: slices.ContainsFunc(r.List, func(s turntimes.StopItem) bool { return s.Open }),
		More: more, Open: actTimesStop, Table: sc.stopTable(list, more, limit),
	}
	if r.Clock > 0 {
		p.Value = stopDur(r.Clock)
	}
	for i, d := range r.Days {
		p.Days = append(p.Days, sc.stopDay(i, d))
	}
	if len(r.Days) > 0 {
		p.Month = r.Days[0].Day.In(sc.Loc).Format("Jan")
	}
	for _, s := range list {
		p.Stops = append(p.Stops, sc.stopItem(s))
	}
	return []sdui.Node{sdui.TimeDays(sc.node(timesStopsNode), p)}
}

func (sc timesScreen) noStops() string {
	r, none := sc.Report.Stops, sc.none("stops", "of")
	switch {
	case r.KnownSince == nil:
		return "No stops found yet. Older sessions are not read yet."
	case r.KnownSince.After(sc.Report.From):
		return none + " since " + r.KnownSince.In(sc.Loc).Format(stopDay) + ", when the records start"
	}
	return none + sc.inPeriod()
}

func (sc timesScreen) workLabel() string {
	f := sc.State.Filter
	who := f.Model
	if f.Agent != "" {
		who = strings.TrimSpace(agentLabel(f.Agent) + " " + f.Model)
	}
	if who == "" {
		return "Work"
	}
	return who + " work"
}

func (sc timesScreen) stopLines() []string {
	r := sc.Report.Stops
	var lines []string
	sum, unknown := int64(0), 0
	for _, s := range r.List {
		sum += s.Clock
		if s.UnknownEnd {
			unknown++
		}
	}
	if r.Units > 1 {
		lines = append(lines, acrossWords(r.Sum, r.Counted))
	}
	if sum-r.Clock > time.Minute.Milliseconds() {
		lines = append(lines, "overlapping waits count once")
	}
	if unknown > 0 {
		lines = append(lines, countOf(unknown, "wait")+" "+plural(unknown, "has", "have")+" no recorded end and "+plural(unknown, "is", "are")+" not counted")
	}
	if f := sc.State.Filter; f.Agent != "" || f.Model != "" {
		lines = append(lines, "“Others worked” includes all agents and models in this workspace")
	}
	return lines
}

func (sc timesScreen) stopHints() []string {
	all := stopUnits(sc.Report.Stops.List...)
	many, one := []string{}, []string{}
	if all.Sessions > 0 {
		many, one = append(many, "sessions"), append(one, "session")
	}
	if all.Cards > 0 {
		many, one = append(many, "cards"), append(one, "card")
	}
	hints := []string{"→ opens the row’s " + strings.Join(many, " and ")}
	if !slices.ContainsFunc(sc.Report.Stops.List, func(s turntimes.StopItem) bool { return slices.ContainsFunc(s.Members, sc.stopOpens) }) {
		return hints
	}
	return append(hints, "↩ opens the "+strings.Join(one, " or "))
}

func stopUnits(stops ...turntimes.StopItem) (all turntimes.StopUnits) {
	seen := map[string]bool{}
	for _, s := range stops {
		for _, m := range s.Members {
			unit := cmp.Or(m.Card, m.Session)
			switch {
			case seen[unit]:
			case m.Card != "":
				all.Cards++
			default:
				all.Sessions++
			}
			seen[unit] = true
		}
	}
	return all
}

func unitWords(u turntimes.StopUnits) []string {
	var out []string
	if u.Sessions > 0 {
		out = append(out, countOf(u.Sessions, "session"))
	}
	if u.Cards > 0 {
		out = append(out, countOf(u.Cards, "card"))
	}
	return out
}

func acrossWords(sum int64, u turntimes.StopUnits) string {
	return stopDur(sum) + " across " + strings.Join(unitWords(u), " and ")
}

func (sc timesScreen) stopDay(i int, d turntimes.StopDay) sdui.TimeDay {
	day := d.Day.In(sc.Loc)
	out := sdui.TimeDay{
		Label: strconv.Itoa(day.Day()), Long: day.Format("Mon 2"), Title: day.Format("Mon, Jan 2"),
		Work: dayWords(d.Work), Stopped: dayWords(d.Stopped), WorkSpans: timeSpans(d.WorkSpans), StopSpans: timeSpans(d.StopSpans),
	}
	if i > 0 && day.Day() == 1 {
		out.Label, out.Main = day.Format("Jan"), true
	}
	return out
}

func dayWords(ms int64) string {
	if ms < time.Minute.Milliseconds() {
		return "0 min"
	}
	return stopDur(ms)
}

func timeSpans(shares []turntimes.Share) []sdui.TimeSpan {
	var out []sdui.TimeSpan
	for _, s := range shares {
		out = append(out, sdui.TimeSpan(s))
	}
	return out
}

func (sc timesScreen) stopWords(s turntimes.StopItem) stopWords {
	w := stopWords{
		when: sc.stopWhen(s), limit: agentsapi.Limit{Runtime: s.Agent, Name: s.Name}.Label(),
		wait: stopDur(s.Clock), who: strings.Join(unitWords(stopUnits(s)), ", "), sum: stopDur(s.Sum), others: timesNone,
	}
	if s.UnknownEnd {
		w.wait, w.sum, w.split, w.note = stopNoEnd, timesNone, stopNoEnd, stopNoEnd+"."
		return w
	}
	switch {
	case s.All:
		w.others = "Nobody"
	case s.Others != nil:
		w.others = stopDur(*s.Others)
	}
	soFar := ""
	if s.Open {
		soFar = " so far"
	}
	left := !slices.ContainsFunc(s.Members, func(m turntimes.StopMember) bool { return !m.Left })
	switch {
	case s.Before == nil:
		w.split, w.note, w.parts = stopNoReset, stopNoReset+".", lowerFirst(stopNoReset)
	case s.Open && s.Reset != nil && s.Reset.After(s.To):
		at := sc.stopAt(*s.Reset, s.To)
		w.split, w.parts, w.facts = "Resets at "+at, "resets at "+at, []sdui.TimeLine{{Label: "Resets at", Value: at}}
	default:
		before, after := msOf(*s.Before), msOf(*s.After)
		first, rest := agentsapi.SplitSeconds(before, after)
		w.parts = agentsapi.SplitWords(before, after) + soFar
		w.facts = []sdui.TimeLine{{Label: "Before the reset", Value: first}, {Label: "After the reset", Value: rest}}
		switch {
		case s.Open:
			w.split = w.parts
		case left:
			w.parts += " · not continued"
			w.split = w.parts
			w.note = plural(len(s.Members), "The session did", "The sessions did") + " not go on after the reset."
		default:
			all := texts.Clock(int64((before + after).Round(time.Second) / time.Second))
			w.split = w.parts + " · " + all + " in all"
			w.facts = append(w.facts, sdui.TimeLine{Label: "In all", Value: all})
		}
		if after >= timesLateStop {
			w.late = stopDur(*s.After) + " after the reset"
		}
	}
	if s.Counted.Sessions+s.Counted.Cards > 1 {
		w.across = acrossWords(s.Sum, s.Counted) + soFar
		w.facts = append(w.facts, sdui.TimeLine{Label: "Session total", Value: w.sum + soFar})
	}
	return w
}

func (sc timesScreen) stopWhen(s turntimes.StopItem) string {
	from := s.From.In(sc.Loc).Format(stopDate)
	switch {
	case s.UnknownEnd:
		return from
	case s.Open:
		return from + " – now"
	}
	return from + " – " + sc.stopAt(s.To, s.From)
}

func (sc timesScreen) stopAt(at, near time.Time) string {
	at, near = at.In(sc.Loc), near.In(sc.Loc)
	if at.Format(time.DateOnly) == near.Format(time.DateOnly) {
		return at.Format(stopClock)
	}
	return at.Format(stopDate)
}

func (sc timesScreen) stopMembers(s turntimes.StopItem) []stopMember {
	out := make([]stopMember, 0, len(s.Members))
	for _, m := range s.Members[:min(len(s.Members), timesMostStops)] {
		w := stopMember{id: stopRowID(s) + "/" + m.ID, from: m.From.In(sc.Loc).Format(stopDate), wait: stopDur(m.To.Sub(m.From).Milliseconds())}
		w.title, w.opens, w.gone = sc.stopTitle(m)
		switch sameDay := m.From.In(sc.Loc).Format(stopDay) == m.To.In(sc.Loc).Format(stopDay); {
		case m.UnknownEnd:
			w.wait, w.span = stopNoEnd, "from "+w.from
		case m.Open:
			w.span = sc.stopAt(m.From, m.To) + " – now"
		case sameDay:
			w.span = m.From.In(sc.Loc).Format(stopClock) + " – " + m.To.In(sc.Loc).Format(stopClock)
		default:
			w.span = "from " + w.from
		}
		out = append(out, w)
	}
	return out
}

func (sc timesScreen) stopTitle(m turntimes.StopMember) (title string, opens, gone bool) {
	if m.Card != "" {
		return cardRowLabel(&agentsapi.Card{ID: m.Card, Number: m.Number, Part: m.Part, Title: m.Title}), true, false
	}
	name, ok := sc.Named(m.Session)
	if !ok {
		return stopGone, false, true
	}
	return name, sc.Linked(m.Session), false
}

func (sc timesScreen) stopOpens(m turntimes.StopMember) bool {
	_, opens, _ := sc.stopTitle(m)
	return opens
}

func stopRowID(s turntimes.StopItem) string {
	return timesStopRow + s.ID
}

func (sc timesScreen) stopItem(s turntimes.StopItem) sdui.StopItem {
	w, id := sc.stopWords(s), stopRowID(s)
	who := w.who
	switch {
	case s.All:
		who += " · Nobody else worked"
	case w.others != timesNone:
		who += " · Others worked " + w.others
	}
	out := sdui.StopItem{ID: id, Title: w.limit, Value: w.wait, Lines: nonEmpty(w.when, who, w.late), Expanded: sc.State.Open[id]}
	if !out.Expanded {
		return out
	}
	out.Note, out.Facts = w.note, w.facts
	for _, m := range sc.stopMembers(s) {
		out.Members = append(out.Members, sdui.StopMember{ID: m.id, Title: m.title, Detail: m.span + " · " + m.wait, Gone: !m.opens})
	}
	return out
}

func (sc timesScreen) stopTable(list []turntimes.StopItem, more *sdui.StopMore, limit int) *sdui.Node {
	number := func(id, title string, width float64, drop int) sdui.Column {
		return sdui.Column{ID: id, Title: title, Align: "right", Width: width, Priority: drop}
	}
	columns := []sdui.Column{
		{ID: colWhen, Title: "When"}, {ID: colLimit, Title: "Limit", Width: 104}, number(colWait, "Wait", 116, 0),
		number(colStopped, "Stopped", 100, 1), number(colSum, "Session total", 100, 2), number(colOthers, "Others worked", 100, 0),
	}
	all := stopUnits(sc.Report.Stops.List...)
	if all.Sessions > 0 && all.Cards > 0 {
		columns[stopSum-1].Width = 150
	}
	var rows []sdui.TableRow
	for i, s := range list {
		if more != nil && i == limit {
			break
		}
		rows = append(rows, sc.stopRows(s)...)
	}
	if more != nil {
		r := stopLine(more.ID, 0, more.Label)
		r.HasChildren, r.Expanded = true, more.Expanded
		rows = append(rows, r)
		for _, s := range list[min(limit, len(list)):] {
			rows = append(rows, sc.stopRows(s)...)
		}
	}
	if all.Cards > 0 {
		columns = slices.Delete(columns, stopSum, stopSum+1)
		for i := range rows {
			rows[i].Cells = slices.Delete(rows[i].Cells, stopSum, stopSum+1)
		}
	}
	table := sdui.WithColumnLayout(sdui.Table(sc.node(timesStopsList), columns, rows, "", sdui.Sort{}))
	return &table
}

func stopRow(id string, depth int, cells ...sdui.Cell) sdui.TableRow {
	return sdui.TableRow{ID: id, Depth: depth, Cells: append(cells, make([]sdui.Cell, stopColumns-len(cells))...)}
}

func stopLine(id string, depth int, text string) sdui.TableRow {
	r := stopRow(id, depth, sdui.Cell{Text: text})
	r.Group = true
	return r
}

func stopNumber(text string) sdui.Cell {
	if text == timesNone || text == stopNoEnd {
		return sdui.Cell{Text: text, Tone: timesMuted}
	}
	return sdui.Cell{Text: text}
}

func (sc timesScreen) stopRows(s turntimes.StopItem) []sdui.TableRow {
	w, id := sc.stopWords(s), stopRowID(s)
	first := stopRow(id, 0, sdui.Cell{Text: w.when, Detail: w.late}, sdui.Cell{Text: w.limit}, stopNumber(w.wait), sdui.Cell{Text: w.who}, stopNumber(w.sum), stopNumber(w.others))
	first.HasChildren, first.Expanded = true, sc.State.Open[id]
	rows := []sdui.TableRow{first}
	if !first.Expanded {
		return rows
	}
	rows = append(rows, stopLine(id+"/split", 1, w.split))
	if w.across != "" {
		rows = append(rows, stopLine(id+"/across", 1, w.across))
	}
	for _, m := range sc.stopMembers(s) {
		name := sdui.Cell{Text: m.title}
		switch {
		case m.opens:
			name.Action, name.Label, name.Link = actTimesStop, "Open", true
		case m.gone:
			name.Tone = timesMuted
		}
		rows = append(rows, stopRow(m.id, 1, name, sdui.Cell{Text: m.from, Tone: timesMuted}, sdui.Cell{Text: m.wait, Tone: timesMuted}))
	}
	return rows
}

func (sc timesScreen) strip() []sdui.TimeSegment {
	var out []sdui.TimeSegment
	for _, p := range sc.Report.Strip {
		s := sdui.TimeSegment{From: p.From, To: p.To, Shape: sdui.ShapeWork}
		if p.Limit {
			s.Shape, s.Kind = sdui.ShapePause, sdui.KindLimit
		}
		out = append(out, s)
	}
	return out
}

func (sc timesScreen) limitRow() (sdui.TimeRow, bool) {
	r := sc.Report.Stops
	if sc.workspace() || r == nil || len(r.List) == 0 {
		return sdui.TimeRow{}, false
	}
	row := sdui.TimeRow{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: agentsapi.LimitWaited, Value: stopNoEnd}
	if r.Clock > 0 {
		row.Value = stopDur(r.Clock)
	}
	var names []string
	parts, unknown := "", 0
	for _, s := range r.List {
		w := sc.stopWords(s)
		if !slices.Contains(names, w.limit) {
			names = append(names, w.limit)
		}
		if s.UnknownEnd {
			unknown++
		}
		if s.Open {
			row.Value += " so far"
		}
		parts = w.parts
	}
	words := []string{texts.And(names)}
	if n := len(r.List); n > 1 {
		parts = ""
		words = append(words, countOf(n, "wait"))
		if r.Before != nil {
			parts = agentsapi.SplitWords(msOf(*r.Before), msOf(*r.After))
		}
		if unknown > 0 && unknown < n {
			words = append(words, countOf(unknown, "wait")+" with no recorded end")
		}
	}
	row.Detail = strings.Join(nonEmpty(append(words, parts, "not in agent time")...), " · ")
	return row, true
}

func (a *app) openStop(ctx context.Context, workspace string, place timesPlace, id string) (any, error) {
	report, _ := a.times.report(timesKeyOf(workspace, place.page, a.timesOf(workspace, place)))
	if report.Stops == nil {
		return nil, errStopGone
	}
	for _, s := range report.Stops.List {
		for _, m := range s.Members {
			if stopRowID(s)+"/"+m.ID != id {
				continue
			}
			switch {
			case m.Card != "" && place.phone:
				return phoneOpens(phoneTarget{Section: factorySection, Page: "card:" + m.Card}), nil
			case m.Card != "":
				return nil, a.revealCard(ctx, workspace, m.Card)
			case !a.timesLinked(workspace)(m.Session):
				return nil, errStopGone
			case place.phone:
				return phoneOpens(phoneTarget{Session: m.Session}), nil
			}
			return nil, a.reveal(ctx, workspace, m.Session, a.openSession)
		}
	}
	return nil, errStopGone
}

func stopDur(ms int64) string {
	if ms < time.Minute.Milliseconds() {
		return timesDur(ms)
	}
	return minuteWords(int64(math.Round(float64(ms) / 60_000)))
}

func msOf(ms int64) time.Duration {
	return time.Duration(ms) * time.Millisecond
}
