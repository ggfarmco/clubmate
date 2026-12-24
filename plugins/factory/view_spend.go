package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	spendSuffix = "/spend"

	atRates        = " at API rates"
	atLeast        = "at least "
	labelRetro     = "Retro"
	labelLanding   = "Landing"
	labelReview    = "Merge review"
	labelTalk      = "Discussion"
	textNoUsage    = "No usage reported yet"
	textNoRecord   = "Usage not recorded"
	textNoShare    = "Weekly share not recorded"
	textNotCounted = "current turn not counted yet"

	textSessionDeleted = "Session deleted"

	linkedSessions = 100

	leastPercent = 0.005
	leastBar     = 0.01
)

var groupLabels = map[string]string{groupPlanning: "Planning", groupCode: "Code", groupChecks: "Checks and merge", groupRetro: labelRetro}

func (a *app) spendOf(ws string, b Board, c Card, tm cardTime) spendView {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	return cardSpend(b, c, tm, a.markSeats(ws, c, a.spendSessions(ws, b, c)), landers(c, entries), a.store.weeks(ws), a.now())
}

func (a *app) markSeats(ws string, c Card, sessions []spendSession) []spendSession {
	seats := map[string]bool{}
	for _, p := range a.store.pastRuns(ws, c.ID) {
		seats[sessionOf(p.Run)] = p.Seat != ""
	}
	for _, k := range c.councils() {
		for _, s := range k.Seats {
			if s.Run != "" {
				seats[sessionOf(s.Run)] = true
			}
		}
	}
	out := slices.Clone(sessions)
	for i := range out {
		out[i].Seat = seats[out[i].Session]
	}
	return out
}

func (a amount) money() string {
	if a.Tenths == 0 && a.USD > 0 {
		return "<0.1"
	}
	return strconv.Itoa(a.Tenths/10) + "." + strconv.Itoa(a.Tenths%10)
}

func (a amount) dollars() string {
	return "$" + a.money()
}

func (a amount) share(whole float64) string {
	if a.Percent == 0 || a.USD < leastPercent*whole {
		return "<1%"
	}
	return strconv.Itoa(a.Percent) + "%"
}

func (v spendView) shareOf(a amount) string {
	if !v.Shares {
		return ""
	}
	return a.share(v.USD)
}

func (v spendView) cost() string {
	if v.partial() {
		return atLeast + v.dollars()
	}
	return v.dollars()
}

func capital(text string) string {
	if text == "" {
		return ""
	}
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}

func barOf(part, most float64) float64 {
	if most <= 0 {
		return leastBar
	}
	return max(share(part/most), leastBar)
}

func weekPart(part float64) string {
	if part < leastPercent {
		return "less than 1%"
	}
	return "≈" + strconv.Itoa(int(math.Round(part*100))) + "%"
}

func spendBar(id string, b Board, c Card, v spendView) sdui.Node {
	p := sdui.TimebarProps{Note: v.missing(b)}
	switch {
	case !v.Known && closed(c.State):
		p.Title = textNoRecord
	case !v.Known:
		p.Title = textNoUsage
	case !v.Weekly:
		p.Title, p.Span = capital(v.cost())+atRates, textNoShare
	default:
		p.Title, p.Span = capital(weekPart(v.Week)), v.cost()+atRates
		if v.turnMissing() && v.Week >= leastPercent {
			p.Title = capital(atLeast) + strings.TrimPrefix(weekPart(v.Week), "≈")
		}
		p.Title += " of Claude’s weekly limit"
	}
	p.Rows, p.Foot = groupRows(v.Groups, v.shareOf), repeatFoot(v)
	return sdui.TimebarOf(id+spendSuffix, p)
}

func groupRows(groups map[string]amount, share func(amount) string) []sdui.TimeRow {
	most := 0.0
	for _, a := range groups {
		most = max(most, a.USD)
	}
	var rows []sdui.TimeRow
	for _, g := range spendGroups {
		if a, ok := groups[g]; ok {
			rows = append(rows, sdui.TimeRow{Shape: sdui.ShapeWork, Label: groupLabels[g], Value: share(a), Bar: barOf(a.USD, most), Amount: a.dollars()})
		}
	}
	return rows
}

func repeatFoot(v spendView) *sdui.TimeLine {
	if v.Repeat.USD <= 0 {
		return nil
	}
	return &sdui.TimeLine{Label: "Includes repeat visits", Value: joinRow(v.Repeat.dollars(), v.shareOf(v.Repeat))}
}

func joinRow(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), keySeparator)
}

func spendLabel(b Board, id string) string {
	if id == retroStep {
		return labelRetro
	}
	if aside(id) {
		return labelTalk
	}
	if s, ok := stepOf(b, id); ok {
		label, _ := stepAndRole(b, s)
		return label
	}
	return removedLabel
}

func shortLabel(b Board, id string) string {
	s, ok := stepOf(b, id)
	if !ok {
		return spendLabel(b, id)
	}
	alone := true
	for _, other := range b.Steps {
		alone = alone && (other.ID == id || other.Role != s.Role)
	}
	if alone {
		return roleTitle(b, s)
	}
	return spendLabel(b, id)
}

func runnerNames(agents []string) string {
	names := make([]string, 0, len(agents))
	for _, a := range agents {
		names = append(names, capital(a))
	}
	return texts.And(names)
}

func (v spendView) silent(b Board) string {
	var names []string
	for _, s := range v.Steps {
		if len(s.Silent) > 0 {
			names = append(names, shortLabel(b, s.ID)+" ("+runnerNames(s.Silent)+")")
		}
	}
	return texts.And(names)
}

func (v spendView) missing(b Board) string {
	var running, experts, out, lines []string
	for _, s := range v.Steps {
		if s.Seats.Running > 0 {
			experts = append(experts, spendLabel(b, s.ID))
		}
		if s.Running > s.Seats.Running {
			running = append(running, spendLabel(b, s.ID))
		}
	}
	switch silent := v.silent(b); {
	case silent == "":
	case v.Shares:
		lines = append(lines, "Shares cover Claude only · without "+silent+".")
	default:
		out = append(out, "the "+silent)
	}
	for _, s := range v.Steps {
		if s.Seats.Lost > 0 {
			out = append(out, lostTurns(s.Seats.Lost, "expert"))
		}
		if own := s.Lost - s.Seats.Lost; own > 0 {
			out = append(out, lostTurns(own, shortLabel(b, s.ID)))
		}
	}
	if len(experts) > 0 {
		lines = append(lines, "The experts of "+texts.And(experts)+" are still running.")
	}
	if len(running) > 0 {
		verb := " is still running."
		if len(running) > 1 {
			verb = " are still running."
		}
		lines = append(lines, texts.And(running)+verb)
	}
	if len(out) > 0 {
		lines = append(lines, "Usage excludes "+texts.And(out)+".")
	}
	return strings.Join(lines, " ")
}

func lostTurns(n int, step string) string {
	if n == 1 {
		return "one " + step + " turn"
	}
	return strconv.Itoa(n) + " " + step + " turns"
}

func (s spendStep) usage() string { return capital(s.usageWords()) }

func (s spendStep) usageWords() string {
	var words []string
	if len(s.Silent) > 0 {
		words = append(words, runnerNames(s.Silent)+keySeparator+"usage not reported, excluded from total")
	}
	if s.Children && s.Running+s.Lost > 0 {
		words = append(words, "child sessions only")
	}
	if s.Running > 0 {
		words = append(words, textNotCounted)
	}
	switch {
	case s.Lost == 1:
		words = append(words, "one turn ended without a report and isn’t counted")
	case s.Lost > 1:
		words = append(words, strconv.Itoa(s.Lost)+" turns ended without a report and aren’t counted")
	}
	return strings.Join(words, keySeparator)
}

func (v spendView) columns() []string {
	switch {
	case !v.Known:
		return nil
	case v.Shares:
		return []string{"Time", "API ($)", "Share"}
	}
	return []string{"Time", "API ($)"}
}

func (v spendView) line(label string, d time.Duration, a amount) sdui.TimeLine {
	line := sdui.TimeLine{Label: label}
	if d > 0 {
		line.Value = awayDuration(d)
	}
	if a.USD > 0 {
		line.Spend, line.Share = a.money(), v.shareOf(a)
	}
	return line
}

func (v spendView) onStep(step *sdui.RouteStep, s spendStep, visits []timeVisit) {
	step.Usage = s.usage()
	if s.USD <= 0 {
		return
	}
	if step.State == sdui.StepUnvisited {
		step.State = sdui.StepDone
	}
	step.Spend, step.Share = s.money(), v.shareOf(s.amount)
	if len(step.Visits) > 0 {
		early := max(len(visits)-stepVisits, 0)
		spent := s.Visits
		if early > 0 {
			spent = append([]amount{sumOf(s.Visits[:early])}, s.Visits[early:]...)
		}
		for i, a := range spent {
			if a.USD > 0 {
				step.Visits[i].Spend, step.Visits[i].Share = a.money(), v.shareOf(a)
			}
		}
	}
	step.Tail = v.tail(s, visits)
	step.Parts = v.mergeParts(step.Parts, s)
}

func (s spendStep) linkTimes(step *sdui.RouteStep, visits int) {
	if visits == 1 {
		step.Times = s.timesOf(0)
		return
	}
	early := max(visits-stepVisits, 0)
	for i := early; i < visits; i++ {
		step.Visits[i-early+min(early, 1)].Times = s.timesOf(i)
	}
}

type sessionLinks struct {
	shown string
	dated bool
	name  func(Address) string
}

func (l sessionLinks) link(s spendSession) sdui.StepLink {
	if s.Gone {
		return sdui.StepLink{Help: textSessionDeleted}
	}
	return sdui.StepLink{Open: s.Session, Selected: s.Session == l.shown}
}

func (l sessionLinks) of(visits ...[]spendSession) sdui.StepSessions {
	var held []spendSession
	for _, s := range slices.Concat(visits...) {
		if !slices.ContainsFunc(held, func(h spendSession) bool { return h.Session == s.Session }) {
			held = append(held, s)
		}
	}
	if len(held) == 1 {
		return sdui.StepSessions{StepLink: l.link(held[0])}
	}
	var out sdui.StepSessions
	for _, s := range held[max(len(held)-linkedSessions, 0):] {
		started := s.CreatedAt.In(time.Local).Format(clockLayout)
		if l.dated {
			started = s.CreatedAt.In(time.Local).Format(entryLayout)
		}
		name, gone := "", ""
		if s.By != "" {
			name = l.name(s.By)
		}
		if s.Gone {
			gone = textSessionDeleted
		}
		out.Sessions = append(out.Sessions, sdui.StepSession{Label: joinRow(name, started, gone), StepLink: l.link(s)})
	}
	return out
}

func (l sessionLinks) linkSessions(step *sdui.RouteStep, held [][]spendSession) {
	if len(held) == 1 {
		step.StepSessions = l.of(held[0])
		return
	}
	early := max(len(held)-stepVisits, 0)
	if early > 0 {
		step.Visits[0].StepSessions = l.of(held[:early]...)
	}
	for i, visit := range held[early:] {
		step.Visits[i+min(early, 1)].StepSessions = l.of(visit)
	}
}

func (v spendView) heldIn(visits []timeVisit) [][]spendSession {
	out := make([][]spendSession, len(visits))
	seen := map[string]int{}
	for i, visit := range visits {
		at := seen[visit.Step]
		seen[visit.Step]++
		if s, ok := v.step(visit.Step); ok && at < len(s.Held) {
			out[i] = s.Held[at]
		}
	}
	return out
}

func sumOf(parts []amount) amount {
	var out amount
	for _, a := range parts {
		out.USD += a.USD
		out.Tenths += a.Tenths
		out.Percent += a.Percent
	}
	return out
}

func (v spendView) tail(s spendStep, visits []timeVisit) []sdui.TimeLine {
	var out []sdui.TimeLine
	if n := len(visits) - 1; n > 1 && s.Repeat.USD > 0 {
		out = append(out, v.line(countNoun(n, "repeat visit"), totalOf(visits[1:]), s.Repeat))
	}
	if s.Again.USD > 0 && len(visits) > 0 {
		label := "Asked again" + keySeparator + countNoun(len(s.Asks), "time")
		if len(s.Asks) == 1 {
			label = "Asked again at " + clockOrDate(s.Asks[0], visits[len(visits)-1].To)
		}
		out = append(out, v.line(label, 0, s.Again))
	}
	return out
}

func (v spendView) mergeParts(parts []sdui.TimeLine, s spendStep) []sdui.TimeLine {
	for _, more := range []struct {
		label string
		amount
	}{{labelLanding, s.Landing}, {labelReview, s.Review}} {
		if more.USD <= 0 {
			continue
		}
		line := v.line(more.label, 0, more.amount)
		if i := slices.IndexFunc(parts, func(l sdui.TimeLine) bool { return l.Label == more.label }); i >= 0 {
			line.Value = parts[i].Value
			parts[i] = line
			continue
		}
		parts = append(parts, line)
	}
	return parts
}

func (v spendView) removed(b Board) (spendStep, bool) {
	out := spendStep{ID: removedSteps}
	found := false
	for _, s := range v.Steps {
		if _, ok := stepOf(b, gateOfTalk(s.ID)); ok || s.ID == retroStep {
			continue
		}
		found = true
		out.amount = sumOf([]amount{out.amount, s.amount})
		out.Running += s.Running
		out.Lost += s.Lost
		for _, agent := range s.Silent {
			if !slices.Contains(out.Silent, agent) {
				out.Silent = append(out.Silent, agent)
			}
		}
	}
	return out, found
}

func (v spendView) retroRow(tm cardTime, done bool, links sessionLinks) (sdui.RouteStep, bool) {
	s, ok := v.step(retroStep)
	if !ok || s.USD <= 0 && s.usage() == "" {
		return sdui.RouteStep{}, false
	}
	row := sdui.RouteStep{ID: retroStep, Label: labelRetro, State: sdui.StepDone, Plain: true, Count: countNoun(s.Runs, "run"), Split: "Excluded from time", Usage: s.usage()}
	if s.USD > 0 {
		row.Spend, row.Share = s.money(), v.shareOf(s.amount)
	}
	if n := len(tm.Visits); done && n > 0 && !slices.ContainsFunc(s.Spans, func(p timePart) bool { return !p.From.IsZero() && p.From.Before(tm.Visits[n-1].To) }) {
		row.Split = "After Done · excluded from time"
	}
	if s.Runs < 2 {
		row.StepSessions = links.of(s.Held...)
		return row, true
	}
	runs, spans, held := s.Visits, s.Spans, s.Held
	if early := len(runs) - stepVisits; early > 0 {
		sum := sumOf(runs[:early])
		row.Visits = append(row.Visits, sdui.TimeVisit{Span: countNoun(early, "earlier run"), Spend: sum.money(), Share: v.shareOf(sum), StepSessions: links.of(held[:early]...)})
		runs, spans, held = runs[early:], spans[early:], held[early:]
	}
	for i, a := range runs {
		if a.USD > 0 {
			row.Visits = append(row.Visits, sdui.TimeVisit{Span: clockSpan(spans[i].From, spans[i].To, tm.dated()), Spend: a.money(), Share: v.shareOf(a), StepSessions: links.of(held[i])})
		}
	}
	return row, true
}
