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

func (a *app) period(ws string) historyPeriod {
	stored := a.store.period(ws)
	if a.seat == "" || a.ui == nil {
		return stored
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	s := a.here(ws)
	s.period = cmp.Or(s.period, stored.id)
	return periodOf(s.period)
}

func (a *app) setPeriod(ctx context.Context, ws, id string) error {
	if a.seat == "" {
		return a.store.setPeriod(ctx, ws, id)
	}
	if !knownPeriod(id) {
		return errPeriod
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	a.here(ws).period = id
	return nil
}

func knownPeriod(id string) bool {
	return slices.ContainsFunc(historyPeriods, func(p historyPeriod) bool { return p.id == id })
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
	if !knownPeriod(id) {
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
}

func (h cardHistory) cards() []pathDraft {
	return append(slices.Clone(h.finished), h.others...)
}

func (h cardHistory) of(cards map[string]bool) cardHistory {
	if cards == nil {
		return h
	}
	other := func(d pathDraft) bool { return !cards[d.card.ID] }
	return cardHistory{finished: slices.DeleteFunc(slices.Clone(h.finished), other), others: slices.DeleteFunc(slices.Clone(h.others), other)}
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
	cut := a.periodCut(a.period(ws), f)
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

func (h cardHistory) tail() string {
	if slices.ContainsFunc(h.cards(), func(d pathDraft) bool { return hasRetro(d.spend) }) {
		return labelRetro
	}
	return ""
}

func (h cardHistory) sum(b Board) periodSpend {
	views := make([]spendView, 0, len(h.finished))
	for _, d := range h.finished {
		views = append(views, d.spend)
	}
	return sumSpend(b, views)
}

func (a *app) spendTable(ws, id string, b Board, f journalFilter, h cardHistory, sum periodSpend) sdui.Node {
	period, all := a.period(ws), h.cards()
	steps, row := pathRows(b, h.removed(b))
	p := sdui.CardPathsProps{Title: "Cards", Count: countNoun(len(all), "card"), Steps: steps, Open: actionOpen, Tail: h.tail()}
	if f.Card == "" {
		p.Period = &sdui.PathPeriod{Value: period.id, Action: actionJournalPeriod}
		for _, o := range historyPeriods {
			p.Period.Options = append(p.Period.Options, sdui.Option{Value: o.id, Label: o.label})
		}
	}
	if len(all) == 1 {
		p.Summary = a.oneCard(ws, b, all[0])
	} else {
		p.Table = a.historyTable(ws, b, h, sum)
	}
	if len(all) > 1 && sum.Shares {
		if sum.Repeat.USD > 0 || sum.Repeat.Tenths > 0 {
			p.Repeat = "Repeat visits · " + sum.Repeat.dollars() + keySeparator + sum.share(sum.Repeat) + " of recorded usage"
		}
		p.Agents = a.agentLines(ws, sum)
		if side := sum.side(h.finished, b, row, len(steps)); side != nil {
			if i := slices.IndexFunc(side.Rows, func(r sdui.PathSideRow) bool { return r.Main }); i >= 0 {
				r := side.Rows[i]
				label := p.Tail
				if r.Row < len(steps) {
					label = steps[r.Row].Label
				}
				p.Largest = joinRow("Largest step", label, r.Count, r.Value)
			}
		}
	}
	p.Notes = historyNotes(b, h, sum)
	if line := a.dayLine(ws, period); f.Card == "" && line != "" {
		p.Notes = append(p.Notes, line)
	}
	return sdui.CardPaths(id+pathsSuffix, p)
}

func (h cardHistory) removed(b Board) bool {
	return slices.ContainsFunc(h.cards(), func(d pathDraft) bool {
		_, spent := d.spend.removed(b)
		return spent || len(d.tm.removed(b)) > 0
	})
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

func historyNotes(b Board, h cardHistory, sum periodSpend) []string {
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

func (a *app) cardPaths(ws, page string, b Board, f journalFilter, rows []journalRow) (sdui.Node, int) {
	h := a.historyOf(ws, b, f).of(f.cardsOf(rows, a.periodCut(a.period(ws), f)))
	all := h.cards()
	picked := drawnCards(all, rows)
	if len(picked) == 0 {
		return sdui.Node{}, 0
	}
	var visits []timeVisit
	open := false
	for _, d := range picked {
		visits = append(visits, d.tm.Visits...)
		open = open || d.tm.Visits[len(d.tm.Visits)-1].Open
	}
	window := pathWindow
	if f.Card != "" {
		window = 0
	}
	steps, row := pathRows(b, h.removed(b))
	axis := newPathAxis(visits, window)
	props := sdui.CardPathsProps{Title: "Time on each step", Count: countNoun(len(picked), "card"), Steps: steps, Open: actionOpen, Cuts: pathCutsOf(axis, picked, steps, row), Ticks: pathTicks(axis)}
	if len(picked) < len(all) {
		props.Count = "the last " + props.Count + " of " + strconv.Itoa(len(all))
	}
	props.Caption = &sdui.TimeLine{Label: daySpan(axis.From, axis.To)}
	if open {
		props.Caption.Value = "as of " + axis.To.In(time.Local).Format(clockLayout)
	}
	lane, lanes := pathLanes(picked, row)
	for i, d := range picked {
		card := a.pathCard(ws, b, d, axis, steps, row)
		card.Lane, card.Lanes = lane[i], lanes[i]
		props.Cards = append(props.Cards, card)
	}
	props.Legend = a.pathLegend(props.Cards)
	if !a.watches() {
		props.Tail = h.tail()
		if props.Side = h.sum(b).side(h.finished, b, row, len(steps)); len(all) == 1 {
			props.Side = a.cardSide(all[0], row, len(steps))
		}
	}
	return sdui.CardPaths(page+pathsSuffix, props), len(all)
}

func (a *app) pathLegend(cards []sdui.PathCard) []sdui.PathKey {
	type look struct{ shape, kind string }
	shown := map[look]bool{}
	for _, card := range cards {
		for _, v := range card.Visits {
			back := look{shape: sdui.ShapeBack}
			shown[back] = shown[back] || v.Back
			for _, p := range v.Parts {
				shown[look{shape: p.Shape, kind: p.Kind}] = true
			}
		}
	}
	return slices.DeleteFunc([]sdui.PathKey{
		{Shape: sdui.ShapeWaited, Label: a.waiter().waited()},
		{Shape: sdui.ShapeWork, Label: "Work"},
		{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: agentsapi.LimitWaited},
		{Shape: sdui.ShapePause, Label: "Other pauses"},
		{Shape: sdui.ShapeUnknown, Label: "No breakdown"},
		{Shape: sdui.ShapeBack, Label: "Sent back"},
	}, func(k sdui.PathKey) bool { return !shown[look{shape: k.Shape, kind: k.Kind}] })
}

func pathRows(b Board, removed bool) ([]sdui.PathStep, func(string) int) {
	order := routeOrder(b)
	steps := make([]sdui.PathStep, 0, len(order)+1)
	for _, id := range order {
		s, _ := stepOf(b, id)
		label, _ := stepAndRole(b, s)
		steps = append(steps, sdui.PathStep{ID: id, Label: label})
	}
	if removed {
		steps = append(steps, sdui.PathStep{ID: removedSteps, Label: removedLabel})
	}
	return steps, func(step string) int {
		if i := slices.Index(order, step); i >= 0 {
			return i
		}
		return len(order)
	}
}

func pathLanes(picked []pathDraft, row func(string) int) (lane, lanes []int) {
	n := len(picked)
	meet := func(x, y pathDraft) bool {
		return slices.ContainsFunc(x.tm.Visits, func(v timeVisit) bool {
			return slices.ContainsFunc(y.tm.Visits, func(w timeVisit) bool {
				return row(v.Step) == row(w.Step) && v.From.Before(w.To) && w.From.Before(v.To)
			})
		})
	}
	lane, lanes = make([]int, n), make([]int, n)
	group := make([]int, n)
	for i := range n {
		group[i] = i
		taken := map[int]bool{}
		for j := range i {
			if !meet(picked[i], picked[j]) {
				continue
			}
			taken[lane[j]] = true
			old := group[j]
			for k := range i {
				if group[k] == old {
					group[k] = i
				}
			}
		}
		for taken[lane[i]] {
			lane[i]++
		}
	}
	for i := range n {
		for j := range n {
			if group[i] == group[j] {
				lanes[i] = max(lanes[i], lane[j]+1)
			}
		}
	}
	return lane, lanes
}

func pathTicks(x pathAxis) []sdui.PathTick {
	var out []sdui.PathTick
	add := func(at time.Time, main bool) {
		tick := sdui.PathTick{At: x.at(at), Label: at.In(time.Local).Format(clockLayout), Main: main}
		if !slices.ContainsFunc(out, func(t sdui.PathTick) bool { return t.At == tick.At }) {
			out = append(out, tick)
		}
	}
	add(x.From, true)
	add(x.To, true)
	for _, c := range x.Cuts {
		add(c.From, true)
		add(c.To, true)
	}
	for _, at := range x.hours() {
		add(at, false)
	}
	slices.SortFunc(out, func(a, b sdui.PathTick) int { return cmp.Compare(a.At, b.At) })
	return out
}

func pathCutsOf(x pathAxis, picked []pathDraft, steps []sdui.PathStep, row func(string) int) []sdui.PathCut {
	out := make([]sdui.PathCut, 0, len(x.Cuts))
	for _, c := range x.Cuts {
		at := map[int][]string{}
		for _, d := range picked {
			for _, v := range d.tm.Visits {
				if !v.From.After(c.From) && !v.To.Before(c.To) {
					at[row(v.Step)] = append(at[row(v.Step)], d.tag)
				}
			}
		}
		var notes []string
		for i, s := range steps {
			if tags := at[i]; len(tags) > 0 {
				notes = append(notes, texts.And(tags)+" at "+s.Label)
			}
		}
		out = append(out, sdui.PathCut{
			From: x.at(c.From), To: x.at(c.To), Value: awayDuration(minutesBetween(c.From, c.To)),
			Span: clockSpan(c.From, c.To, c.To.Sub(c.From) > maxDatelessDay), Note: strings.Join(notes, keySeparator),
		})
	}
	return out
}

func (a *app) pathCard(ws string, b Board, d pathDraft, x pathAxis, steps []sdui.PathStep, row func(string) int) sdui.PathCard {
	target, w := a.cardTarget(ws, d.card.ID), a.waiter()
	last := d.tm.Visits[len(d.tm.Visits)-1]
	var details []string
	if last.Open {
		details = append(details, "in "+steps[row(last.Step)].Label)
	}
	if waited := d.tm.sums()[partWaited]; waited > 0 {
		details = append(details, awayDuration(waited)+" waited for "+string(w))
	}
	out := sdui.PathCard{ID: target, Tag: d.tag, Title: d.card.Title, Total: totalWords(d.tm), Activity: pageActivity(target), Longest: longestWords(d.tm, steps, row), Limit: d.tm.limitWords(false), Note: d.note(b), Side: a.cardSide(d, row, len(steps))}
	seen, count, backs := map[int]int{}, map[int]int{}, map[int]int{}
	total := map[int]time.Duration{}
	for _, v := range d.tm.Visits {
		count[row(v.Step)]++
		total[row(v.Step)] += v.total()
		if v.Back {
			backs[row(v.Step)]++
		}
	}
	costs := map[string]spendStep{}
	for _, s := range d.spend.Steps {
		costs[s.ID] = s
	}
	nth := map[string]int{}
	from := max(0, len(d.tm.Visits)-pathVisits)
	for i, v := range d.tm.Visits {
		at := row(v.Step)
		seen[at]++
		nth[v.Step]++
		if i < from || v.To.Before(x.From) {
			continue
		}
		visit := sdui.PathVisit{Row: at, From: x.at(v.From), To: x.at(v.To), Back: v.Back, Open: v.Open, Span: clockSpan(v.From, v.To, d.tm.dated()), Value: awayDuration(v.total())}
		visit.Title, visit.Waited = d.tag+" "+steps[at].Label, waitedWords(v, d.tm.dated())
		if count[at] > 1 {
			visit.Title += keySeparator + "visit " + strconv.Itoa(seen[at]) + " of " + strconv.Itoa(count[at])
		}
		sums := withLandings([]timeVisit{v})
		visit.Split = cmp.Or(w.splitOf(sums), w.onlyKind(sums).split)
		if w.onlyKind(v.sums()).kind == partUnknown {
			visit.Split = "no breakdown"
		}
		if spent := costs[v.Step].Visits; nth[v.Step] <= len(spent) && spent[nth[v.Step]-1].USD > 0 {
			visit.Spend, visit.Share = spent[nth[v.Step]-1].money(), d.spend.shareOf(spent[nth[v.Step]-1])
		}
		for _, p := range v.Parts {
			if p.To.Before(x.From) {
				continue
			}
			visit.Parts = addSegment(visit.Parts, segmentOf(p.Kind, x.at(p.From), x.at(p.To)))
		}
		out.Visits = append(out.Visits, visit)
	}
	switch {
	case len(out.Visits) == 0:
		details = append(details, "before this picture")
	case from > 0:
		details = append(details, "last "+strconv.Itoa(pathVisits)+" visits drawn")
	}
	out.Detail = strings.Join(details, keySeparator)
	for i := range steps {
		if count[i] == 0 {
			continue
		}
		sum := sdui.PathSum{Row: i, Value: awayDuration(total[i]), Detail: countNoun(count[i], "visit")}
		if n := backs[i]; n > 0 {
			sum.Detail += keySeparator + "sent back " + countNoun(n, "time")
		}
		if spent, ok := costs[steps[i].ID]; ok && spent.USD > 0 {
			sum.Spend, sum.Share = spent.money(), d.spend.shareOf(spent.amount)
			sum.Detail += keySeparator + "API rates in $"
			sum.Tail = d.spend.mergeParts(d.spend.tail(spent, d.tm.of(steps[i].ID)), spent)
		}
		out.Sums = append(out.Sums, sum)
	}
	if s, ok := stepOf(b, d.card.Step); ok && d.card.State == stateDone && len(out.Visits) > 0 && columnKind(b, s.Column) == columnDone {
		out.End = &sdui.PathEnd{Row: row(s.ID), At: x.at(last.To)}
	}
	return out
}

func longestWords(tm cardTime, steps []sdui.PathStep, row func(string) int) string {
	v := slices.MaxFunc(tm.Visits, func(x, y timeVisit) int { return cmp.Compare(x.total(), y.total()) })
	words := []string{steps[row(v.Step)].Label}
	if waits := partsIn([]timeVisit{v}, partWaited); len(waits) == 1 {
		words = append(words, clockSpan(waits[0].From, waits[0].To, tm.dated()))
		if landing := withLandings([]timeVisit{v})[partLanding]; landing > 0 {
			words = append(words, awayDuration(landing)+" landing")
		}
		return strings.Join(words, keySeparator)
	}
	return strings.Join(append(words, clockSpan(v.From, v.To, tm.dated()), awayDuration(v.total())), keySeparator)
}

func daySpan(from, to time.Time) string {
	from, to = from.In(time.Local), to.In(time.Local)
	switch {
	case from.Format(dateLayout) == to.Format(dateLayout):
		return to.Format(dateLayout)
	case from.Month() == to.Month():
		return strconv.Itoa(from.Day()) + "–" + to.Format(dateLayout)
	}
	return from.Format(dateLayout) + " – " + to.Format(dateLayout)
}
