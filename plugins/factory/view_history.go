package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionJournalPeriod = "journalPeriod"

	periodWeek  = "7d"
	periodMonth = "30d"
	periodAll   = "all"

	finishedShown = 8
	finishedRows  = 60
	otherRows     = 40
	agentRows     = 60
	silentLines   = 5

	totalLine = "total"
)

var errPeriod = errors.New("invalid_params: the period is 7d, 30d or all")

type historyPeriod struct {
	id    string
	label string
	empty string
	back  time.Duration
}

var historyPeriods = []historyPeriod{
	{id: periodWeek, label: "Last 7 days", empty: "No cards in the last 7 days", back: 7 * 24 * time.Hour},
	{id: periodMonth, label: "Last 30 days", empty: "No cards in the last 30 days", back: 30 * 24 * time.Hour},
	{id: periodAll, label: "All time", empty: "No cards yet"},
}

func periodOf(id string) historyPeriod {
	if i := slices.IndexFunc(historyPeriods, func(p historyPeriod) bool { return p.id == id }); i >= 0 {
		return historyPeriods[i]
	}
	return historyPeriods[1]
}

func (p historyPeriod) next() string {
	i := slices.IndexFunc(historyPeriods, func(o historyPeriod) bool { return o.id == p.id })
	return historyPeriods[(i+1)%len(historyPeriods)].id
}

func periodKey(ws string) string { return "historyperiod/" + ws }

func (s *store) period(ws string) historyPeriod {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if st := s.state[ws]; st != nil {
		return periodOf(st.period)
	}
	return periodOf("")
}

func (s *store) setPeriod(ctx context.Context, ws, id string) error {
	if !slices.ContainsFunc(historyPeriods, func(p historyPeriod) bool { return p.id == id }) {
		return errPeriod
	}
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	if err := s.h.StorageSet(ctx, periodKey(ws), id); err != nil {
		return fmt.Errorf("save the period: %w", err)
	}
	s.mu.Lock()
	s.state[ws].period = id
	s.mu.Unlock()
	for _, b := range s.boards(ws) {
		s.touched(ws, "", b.ID)
	}
	return nil
}

func (s *store) loadPeriod(ctx context.Context, ws string, st *workspaceState) error {
	if _, err := s.h.StorageGet(ctx, periodKey(ws), &st.period); err != nil {
		return fmt.Errorf("read the period: %w", err)
	}
	return nil
}

type pathDraft struct {
	card  Card
	tm    cardTime
	spend spendView
	tag   string
	end   time.Time
}

type cardHistory struct {
	finished []pathDraft
	others   []pathDraft
	any      bool
}

func (h cardHistory) cards() []pathDraft {
	return append(slices.Clone(h.finished), h.others...)
}

func (d pathDraft) unused() bool {
	return !closed(d.card.State) && len(d.spend.Steps) == 0
}

func (h cardHistory) tabled() []pathDraft {
	used := slices.DeleteFunc(slices.Clone(h.others), pathDraft.unused)
	if len(used)+len(h.finished) == 0 {
		return slices.Clone(h.others)
	}
	return used
}

func (a *app) historyOf(ws string, b Board, f journalFilter) cardHistory {
	var out cardHistory
	var cut time.Time
	if p := a.store.period(ws); p.back > 0 && f.Card == "" && !a.watches() {
		cut = a.now().Add(-p.back)
	}
	for _, c := range a.store.cards(ws, b.ID) {
		if c.Draft || f.Card != "" && c.ID != f.Card {
			continue
		}
		d := pathDraft{card: c, tag: "#" + strconv.Itoa(c.Number), end: c.Since, tm: a.timesOf(ws, b, c)}
		if n := len(d.tm.Visits); n > 0 {
			d.end = d.tm.Visits[n-1].To
		} else if len(a.spendSessions(ws, b, c)) == 0 {
			continue
		}
		out.any = true
		if closed(c.State) && d.end.Before(cut) {
			continue
		}
		d.spend = a.spendOf(ws, b, c, d.tm)
		if c.State == stateDone {
			out.finished = append(out.finished, d)
		} else {
			out.others = append(out.others, d)
		}
	}
	slices.SortFunc(out.finished, func(x, y pathDraft) int {
		return cmp.Or(x.end.Compare(y.end), cmp.Compare(x.card.Number, y.card.Number))
	})
	slices.SortFunc(out.others, func(x, y pathDraft) int {
		dropped := func(d pathDraft) int {
			if closed(d.card.State) {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(dropped(x), dropped(y)), cmp.Compare(x.card.Number, y.card.Number))
	})
	return out
}

func drawnCards(cards []pathDraft, rows []journalRow) []pathDraft {
	moved := map[string]time.Time{}
	for _, r := range rows {
		if r.e.Kind == entryMove {
			moved[r.card.ID] = later(moved[r.card.ID], r.e.At)
		}
	}
	out := slices.DeleteFunc(slices.Clone(cards), func(d pathDraft) bool { return len(d.tm.Visits) == 0 })
	slices.SortFunc(out, func(x, y pathDraft) int {
		return cmp.Or(later(y.card.Since, moved[y.card.ID]).Compare(later(x.card.Since, moved[x.card.ID])), cmp.Compare(y.card.Number, x.card.Number))
	})
	out = out[:min(len(out), pathCards)]
	slices.SortFunc(out, func(x, y pathDraft) int { return cmp.Compare(x.card.Number, y.card.Number) })
	return out
}

func (a *app) spendProps(ws string, b Board, f journalFilter, h cardHistory, drawn []pathDraft, row func(string) int, p *sdui.CardPathsProps) {
	all := h.cards()
	period := a.store.period(ws)
	if f.Card == "" {
		p.Period = &sdui.PathPeriod{Value: period.id, Action: actionJournalPeriod}
		for _, o := range historyPeriods {
			p.Period.Options = append(p.Period.Options, sdui.Option{Value: o.id, Label: o.label})
		}
	}
	if part, used, ok := a.boardWeek(ws, b); ok {
		p.Week = fmt.Sprintf("This week · %s of Claude’s limit on this board, %s in all.", weekPart(part), strings.TrimPrefix(weekPart(used), "≈"))
		p.StoreWeek = sdui.TimeLine{Label: "This board · " + weekPart(part) + " of Claude’s weekly limit", Value: "All sessions used " + strings.TrimPrefix(weekPart(used), "≈") + " this week"}
	}
	var views []spendView
	retro := false
	for _, d := range all {
		retro = retro || hasRetro(d.spend)
	}
	if retro {
		p.Tail = labelRetro
	}
	for _, d := range h.finished {
		views = append(views, d.spend)
	}
	sum := sumSpend(b, views)
	switch {
	case len(all) == 0:
		p.Summary = &sdui.PathSummary{Title: period.empty}
	case len(all) == 1:
		p.Summary = a.oneCard(ws, b, all[0])
		p.Side = a.cardSide(all[0], row, len(p.Steps))
	default:
		p.Table = a.historyTable(ws, b, h, sum)
		if len(h.finished) > 0 {
			p.Summary = sum.summary()
		}
		p.Side = sum.side(h.finished, b, row, len(p.Steps))
	}
	if len(all) > 1 && sum.Shares {
		if sum.Repeat.USD > 0 || sum.Repeat.Tenths > 0 {
			p.Repeat = "Repeat visits · " + sum.Repeat.dollars() + keySeparator + sum.share(sum.Repeat) + " of recorded usage"
		}
		p.Agents = a.agentLines(ws, sum)
		if p.Side != nil {
			if i := slices.IndexFunc(p.Side.Rows, func(r sdui.PathSideRow) bool { return r.Main }); i >= 0 {
				r := p.Side.Rows[i]
				label := p.Tail
				if r.Row < len(p.Steps) {
					label = p.Steps[r.Row].Label
				}
				p.Largest = joinRow("Largest step", label, r.Count, r.Value)
			}
		}
	}
	p.Notes = historyNotes(b, h, sum, len(drawn))
	if line := a.dayLine(ws, period); f.Card == "" && line != "" {
		p.Notes = append(p.Notes, line)
	}
}

func (a *app) dayLine(ws string, period historyPeriod) string {
	n, usd := 0, 0.0
	for _, d := range a.days.Days(ws) {
		if period.back > 0 && d.At.Before(a.now().Add(-period.back)) {
			continue
		}
		n++
		for _, stage := range a.dayPrice(ws, d) {
			usd += stage
		}
	}
	if n == 0 {
		return ""
	}
	line := "Daily retros are not in these totals: " + strconv.Itoa(n)
	if period.back > 0 {
		line += " in the " + lowerFirst(period.label)
	}
	if spent := roundAmount(usd); spent.Tenths > 0 {
		line += ", " + spent.dollars() + atRates
	}
	return line + "."
}

func hasRetro(v spendView) bool {
	s, ok := v.step(retroStep)
	return ok && s.USD > 0
}

func (a *app) boardWeek(ws string, b Board) (part, used float64, ok bool) {
	now := a.now().Unix()
	weeks := a.store.weeks(ws)
	i := slices.IndexFunc(weeks, func(w agentsapi.SpendWeek) bool { return w.Open && now >= w.From && now < w.ResetsAt })
	if i < 0 || weeks[i].Rate <= 0 {
		return 0, 0, false
	}
	for _, c := range a.store.cards(ws, b.ID) {
		for _, s := range a.spendSessions(ws, b, c) {
			for _, p := range s.Pieces {
				if at := p.At.Unix(); at >= weeks[i].From && at < weeks[i].ResetsAt {
					part += p.USD * weeks[i].Rate
				}
			}
		}
	}
	return part, max(weeks[i].Used, part), true
}

func (s periodSpend) share(a amount) string {
	if !s.Shares {
		return ""
	}
	return a.share(0)
}

func (s periodSpend) cost() string {
	if s.Partial {
		return atLeast + s.dollars()
	}
	return s.dollars()
}

func (s periodSpend) summary() *sdui.PathSummary {
	out := &sdui.PathSummary{Title: textNoRecord, Span: countNoun(s.Cards, "finished card")}
	if s.Tenths > 0 {
		out.Title = capital(s.cost()) + atRates
	}
	out.Rows = groupRows(s.Groups, s.share)
	if s.Repeat.Tenths > 0 {
		out.Foot = &sdui.TimeLine{Label: "Includes repeat visits", Value: joinRow(s.Repeat.dollars(), s.share(s.Repeat))}
	}
	return out
}

func sideRows(steps []spendStep, at func(spendStep) (int, string), value func(amount) string) []sdui.PathSideRow {
	most, top := 0.0, -1
	for i, s := range steps {
		if s.USD > most {
			most, top = s.USD, i
		}
	}
	var out []sdui.PathSideRow
	for i, s := range steps {
		if s.USD > 0 {
			row, count := at(s)
			out = append(out, sdui.PathSideRow{Row: row, Count: count, Bar: barOf(s.USD, most), Value: value(s.amount), Main: i == top})
		}
	}
	slices.SortStableFunc(out, func(x, y sdui.PathSideRow) int { return cmp.Compare(x.Row, y.Row) })
	return out
}

func (s periodSpend) side(cards []pathDraft, b Board, row func(string) int, tail int) *sdui.PathSide {
	if !s.Shares {
		return nil
	}
	rows := sideRows(mergeRemoved(withoutTalks(s.Steps)), func(step spendStep) (int, string) {
		if step.ID == retroStep {
			return tail, countNoun(step.Runs, "run")
		}
		visits := 0
		for _, d := range cards {
			switch {
			case !d.spend.Shares:
			case step.ID == removedSteps:
				visits += len(d.tm.removed(b))
			default:
				visits += len(d.tm.of(step.ID))
			}
		}
		return row(step.ID), visitCount(visits)
	}, s.share)
	return &sdui.PathSide{Title: "Share · finished cards", Rows: rows}
}

func visitCount(n int) string {
	if n == 0 {
		return ""
	}
	return countNoun(n, "visit")
}

func withoutTalks(steps []spendStep) []spendStep {
	out := slices.Clone(steps)
	for i := range out {
		out[i].ID = gateOfTalk(out[i].ID)
	}
	return out
}

func mergeRemoved(steps []spendStep) []spendStep {
	var out []spendStep
	for _, s := range steps {
		if i := slices.IndexFunc(out, func(o spendStep) bool { return o.ID == s.ID }); i >= 0 {
			out[i].amount = sumOf([]amount{out[i].amount, s.amount})
			continue
		}
		out = append(out, s)
	}
	return out
}

func (a *app) cardSide(d pathDraft, row func(string) int, tail int) *sdui.PathSide {
	if !d.spend.Known {
		return nil
	}
	steps := withoutTalks(d.spend.Steps)
	for i, s := range steps {
		if s.ID != retroStep && row(s.ID) == row(removedSteps) {
			steps[i].ID = removedSteps
		}
	}
	at := func(s spendStep) (int, string) {
		switch s.ID {
		case retroStep:
			return tail, countNoun(s.Runs, "run")
		case removedSteps:
			return row(removedSteps), ""
		}
		return row(s.ID), visitCount(len(d.tm.of(s.ID)))
	}
	if d.spend.Shares {
		return &sdui.PathSide{Title: "Share of " + d.tag, Rows: sideRows(mergeRemoved(steps), at, d.spend.shareOf)}
	}
	return &sdui.PathSide{Title: "API ($) of " + d.tag, Rows: sideRows(mergeRemoved(steps), at, amount.money), Money: true}
}

func (a *app) agentLines(ws string, s periodSpend) *sdui.PathAgents {
	if len(s.Agents) == 0 {
		return nil
	}
	most := 0.0
	for _, ag := range s.Agents {
		most = max(most, ag.USD)
	}
	out := &sdui.PathAgents{Title: "Agents", Head: "Agents · finished cards"}
	for i, ag := range s.Agents {
		if i == agentRows {
			out.Head += keySeparator + "the first " + strconv.Itoa(agentRows) + " of " + strconv.Itoa(len(s.Agents))
			break
		}
		line := sdui.PathAgent{Label: a.whoName(ws, ag.By), Count: visitCount(ag.Visits), Bar: barOf(ag.USD, most), Value: s.share(ag.amount)}
		switch ag.By {
		case ranReviewers:
			line.Label = "Merge reviewers"
		case ranRetros:
			line.Label, line.Count = "Retro runs", countNoun(ag.Visits, "run")
		case ranTalks:
			line.Label, line.Count = "Discussions with you", strconv.Itoa(ag.Visits)
		case "":
			line.Label = "Unknown agent"
		}
		out.Rows = append(out.Rows, line)
	}
	top := slices.MaxFunc(out.Rows, func(x, y sdui.PathAgent) int { return cmp.Compare(x.Bar, y.Bar) })
	out.Line = joinRow(top.Label, top.Count, top.Value)
	return out
}

func (a *app) historyTable(ws string, b Board, h cardHistory, sum periodSpend) *sdui.PathTable {
	out := &sdui.PathTable{Columns: []string{"Card", "Time", a.waiter().waited(), groupLabels[groupPlanning], groupLabels[groupCode], groupLabels[groupChecks], groupLabels[groupRetro], "At API rates"}}
	most := 0.0
	for _, d := range h.cards() {
		most = max(most, d.spend.USD)
	}
	folded := map[string]bool{}
	if early := len(h.finished) - finishedShown; early > 0 {
		for _, d := range h.finished[:early] {
			folded[d.card.ID] = true
		}
		out.Early = countNoun(early, "earlier card") + keySeparator + "included in the total"
	}
	mark, at, marked := a.comparable(ws, b, h.cards())
	side := func(d pathDraft) int {
		if marked && a.startedAfter(ws, d, at) {
			return 1
		}
		return 0
	}
	byStart := func(x, y pathDraft) int { return cmp.Compare(side(x), side(y)) }
	finished := slices.SortedStableFunc(slices.Values(h.finished[max(len(h.finished)-finishedRows, 0):]), byStart)
	others := slices.SortedStableFunc(slices.Values(h.tabled()), byStart)
	day := at.In(time.Local).Format(dateLayout)
	now, told := 0, false
	divide := func(next int) {
		if next == now {
			return
		}
		now = next
		line := sdui.PathLine{ID: fmt.Sprintf("mark/%d", len(out.Lines)), Kind: sdui.PathLineNote, Title: "From " + day}
		switch {
		case next == 0:
			line.Title = "Started before " + day
		case !told:
			line.Title += keySeparator + mark
			told = true
		}
		out.Lines = append(out.Lines, line)
	}
	add := func(d pathDraft) {
		divide(side(d))
		line := a.historyLine(ws, b, d, most)
		line.Early = folded[d.card.ID]
		out.Lines = append(out.Lines, line)
	}
	for _, d := range finished {
		add(d)
	}
	if n := len(h.finished); n > 1 {
		line := sdui.PathLine{ID: totalLine, Kind: sdui.PathLineTotal, Title: countNoun(n, "finished card")}
		if sum.Tenths > 0 {
			line.Amount = sum.cost()
		}
		if sum.Shares {
			line.Shares = groupShares(sum.Groups, sum.share)
		}
		out.Lines = append(out.Lines, line)
	}
	for _, d := range others[:min(len(others), otherRows)] {
		add(d)
	}
	if marked && !told {
		divide(1)
	}
	return out
}

func (a *app) comparable(ws string, b Board, cards []pathDraft) (string, time.Time, bool) {
	var all []cardSpending
	for _, c := range a.store.cards(ws, b.ID) {
		all = append(all, a.store.spending(ws, c.ID))
	}
	mark := spendMarks[len(spendMarks)-1]
	at, ok := markedAt(mark, all)
	if !ok || !slices.ContainsFunc(cards, func(d pathDraft) bool { return !a.startedAfter(ws, d, at) }) {
		return "", time.Time{}, false
	}
	return mark.Text, at, true
}

func (a *app) startedAfter(ws string, d pathDraft, at time.Time) bool {
	return !slices.ContainsFunc(a.store.spending(ws, d.card.ID).Sessions, func(s spendSession) bool { return s.CreatedAt.Before(at) })
}

func groupShares(groups map[string]amount, share func(amount) string) []string {
	out := make([]string, 0, len(spendGroups))
	for _, g := range spendGroups {
		text := ""
		if a, ok := groups[g]; ok {
			text = share(a)
		}
		out = append(out, text)
	}
	return out
}

func (a *app) historyLine(ws string, b Board, d pathDraft, most float64) sdui.PathLine {
	target := a.cardTarget(ws, d.card.ID)
	line := sdui.PathLine{ID: target, Kind: sdui.PathLineCard, Tag: d.tag, Title: cmp.Or(d.card.Title, "Untitled"), Activity: pageActivity(target), Limit: d.tm.limitWords(false)}
	var words []string
	if len(d.tm.Visits) > 0 {
		line.Time = awayDuration(d.tm.sums().total())
		words = append(words, totalWords(d.tm))
	}
	if d.card.State != stateDone {
		line.Kind = sdui.PathLineOpen
		line.Note = progressWords(d.card, spendLabel(b, d.card.Step))
		if step, ok := strings.CutPrefix(line.Note, wordInProgress+keySeparator); ok {
			words = append(words, "in "+step)
		} else {
			words = append(words, line.Note)
		}
	}
	if waited := d.tm.sums()[partWaited]; waited > 0 {
		line.Waited = awayDuration(waited)
		words = append(words, line.Waited+" waited for you")
	}
	line.Detail = strings.Join(words, keySeparator)
	if d.spend.Known {
		line.Amount, line.Bar = d.spend.cost(), barOf(d.spend.USD, most)
	}
	switch {
	case line.Kind == sdui.PathLineOpen:
	case d.spend.Shares:
		line.Shares = groupShares(d.spend.Groups, d.spend.shareOf)
		var split []string
		for i, g := range spendGroups {
			if line.Shares[i] != "" {
				split = append(split, groupLabels[g]+" "+line.Shares[i])
			}
		}
		line.Split = strings.Join(split, keySeparator)
	case !d.spend.Known:
		line.Note = textNoRecord
		line.Split = line.Note
	default:
		line.Note = d.spend.lostWords(b)
		line.Split = line.Note
	}
	return line
}

const wordInProgress = "In progress"

func progressWords(c Card, step string) string {
	switch {
	case closed(c.State):
		return "Won’t do"
	case c.State == stateAsksYou || c.State == stateWaitsForApproval:
		return "Needs you" + keySeparator + step
	case c.State == statePRClosed:
		return "Needs you" + keySeparator + "pull request closed"
	case c.State == statePullRequest:
		return labelTime + keySeparator + step
	case c.State == stateBlocked || c.State == stateCapReached:
		return wordStuck + keySeparator + step
	case c.State == stateWaitsForLimit:
		return "Waits for the limit" + keySeparator + step
	case c.State == stateWaitsForCard:
		return leadWaitsCard + anotherCard + keySeparator + step
	case c.Landing != nil && c.Landing.Go && (c.State == stateQueued || c.State == stateWorking):
		return "Landing" + keySeparator + step
	case c.State == stateQueued:
		return "In line" + keySeparator + step
	}
	return wordInProgress + keySeparator + step
}

func (v spendView) lostWords(b Board) string {
	var steps []string
	lost, running := 0, 0
	for _, s := range v.Steps {
		if s.Lost+s.Running > 0 {
			steps = append(steps, shortLabel(b, s.ID))
			lost += s.Lost
			running += s.Running
		}
	}
	turns := strconv.Itoa(lost) + " turns without a report"
	switch {
	case lost == 0 && running > 0:
		turns = "still running"
	case lost == 1:
		turns = "one turn without a report"
	}
	return texts.And(steps) + keySeparator + turns
}

func (a *app) oneCard(ws string, b Board, d pathDraft) *sdui.PathSummary {
	target := a.cardTarget(ws, d.card.ID)
	out := &sdui.PathSummary{Title: strings.TrimSpace(d.tag + " " + d.card.Title), Span: textNoUsage, Activity: pageActivity(target), Limit: d.tm.limitWords(false)}
	if len(d.tm.Visits) > 0 {
		out.Title += keySeparator + totalWords(d.tm)
	}
	switch {
	case d.spend.Known:
		out.Span = capital(d.spend.cost()) + atRates
	case closed(d.card.State):
		out.Span = textNoRecord
	}
	if d.spend.Shares {
		out.Rows = groupRows(d.spend.Groups, d.spend.shareOf)
		out.Foot = repeatFoot(d.spend)
	}
	var notes []string
	if !closed(d.card.State) {
		notes = append(notes, "This card is still open.")
	}
	if note := d.spend.missing(b); note != "" {
		notes = append(notes, note)
	}
	out.Note = strings.Join(notes, " ")
	return out
}

func (d pathDraft) note(b Board) string {
	var words []string
	for _, s := range d.spend.Steps {
		label := spendLabel(b, s.ID)
		switch {
		case s.Running > 0 && s.Children:
			words = append(words, label+" includes child sessions only. The current turn is not counted yet.")
		case s.Running > 0:
			words = append(words, label+": the current turn is not counted yet.")
		case s.usageWords() != "":
			words = append(words, label+": "+s.usageWords()+".")
		}
	}
	if len(words) == 0 {
		return ""
	}
	return d.tag + keySeparator + strings.Join(words, " ")
}

func historyNotes(b Board, h cardHistory, sum periodSpend, drawn int) []string {
	var out []string
	var silent []string
	tags := map[string][]string{}
	var part, unknown []string
	for _, d := range h.finished {
		if text := d.spend.silent(b); text != "" && d.spend.Shares {
			if tags[text] == nil {
				silent = append(silent, text)
			}
			tags[text] = append(tags[text], d.tag)
		}
		switch {
		case !d.spend.Known:
			unknown = append(unknown, d.tag)
		case !d.spend.Shares:
			part = append(part, d.tag)
		}
	}
	all := len(h.finished) + len(h.others)
	if all > 1 {
		for _, text := range silent[:min(len(silent), silentLines)] {
			out = append(out, someTags(tags[text])+keySeparator+"Claude only, without "+text)
		}
	}
	var last []string
	if all > 1 && sum.Shares && sum.Shared < sum.Cards {
		last = append(last, fmt.Sprintf("Shares from %d of %d cards.", sum.Shared, sum.Cards))
	}
	if all > 1 && len(part) > 0 {
		last = append(last, "The total includes the recorded part of "+someTags(part)+".")
	}
	if all > 1 && len(unknown) > 0 {
		last = append(last, "Nothing is recorded for "+someTags(unknown)+".")
	}
	if n := len(h.finished); n > finishedRows {
		last = append(last, fmt.Sprintf("The table has the last %d finished cards, the total has all %d.", finishedRows, n))
	}
	if used := h.tabled(); len(used) < len(h.others) {
		var idle []string
		for _, d := range h.others {
			if d.unused() {
				idle = append(idle, d.tag)
			}
		}
		last = append(last, "No usage yet for "+someTags(idle)+".")
	}
	if n := len(h.tabled()); n > otherRows {
		last = append(last, fmt.Sprintf("%d of %d open cards are in the table.", otherRows, n))
	}
	if drawn > 0 && drawn < all {
		last = append(last, "The chart shows the last "+countNoun(drawn, "card")+".")
	}
	if len(last) > 0 {
		out = append(out, strings.Join(last, " "))
	}
	return out
}

func someTags(tags []string) string {
	const most = 6
	if len(tags) > most {
		return strings.Join(tags[:most], ", ") + " and " + strconv.Itoa(len(tags)-most) + " more"
	}
	return texts.And(tags)
}
