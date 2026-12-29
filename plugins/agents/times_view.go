package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	timesPageID  = "times"
	timesPrefix  = "times:"
	timesTitle   = "Time and tokens"
	timesIcon    = "stopwatch"
	timesKey     = "opt+cmd+i"
	timesBackKey = "cmd+["

	timesSection = "agents.times"

	timesRowsMac   = 12
	timesRowsPhone = 8
	timesWide      = 900
	timesGap       = 16
	timesGapSmall  = 6
	timesBackRunes = 28
	timesLongTotal = 10 * time.Minute

	timesDaysNode  = "days"
	timesAgentNode = "agent"
	timesModelNode = "model"
	timesTurnNode  = "turn"
	timesToolsNode = "tools"
	timesHelpNode  = "help"

	timesToolRow   = "tool/"
	timesInnerRow  = "inner/"
	timesGroupRow  = "group/"
	timesMore      = timesGroupRow + "more"
	timesInner     = timesGroupRow + "inner"
	timesInnerMore = timesGroupRow + "innerMore"
	timesHelp      = "help"

	colTool    = "tool"
	colCalls   = "calls"
	colTotal   = "total"
	colMedian  = "median"
	colWas     = "was"
	colP95     = "p95"
	colLongest = "longest"
	colFailed  = "failed"
	colTokens  = "tokens"

	timesNone        = "—"
	timesNotMeasured = "Not measured"
	timesGuess       = "≈ "
	timesHintGap     = "  ·  "
	timesMuted       = "muted"

	timesNoteEstimated = "≈ Estimated: can include unrecorded waits. Parallel calls can look shorter."
	timesNoteCodex     = "Not measured: Codex sent the start and the result of some calls together."
	timesNoteExtra     = "Subagents and Advisor are not in the first three rows."
	timesNoteDeleted   = "The numbers stay for 90 days. With no log, the longest call is not a link."
	timesHintFull      = "Parallel calls count in full here and once in the time above"
	timesHintLongest   = "↩ opens the row’s longest call"
)

var timesParts = []timesPart{
	{key: turntimes.PartTools, label: "Tools", ms: func(p turntimes.Parts) int64 { return p.Tools }},
	{key: turntimes.PartModel, label: "Model", ms: func(p turntimes.Parts) int64 { return p.Model }},
	{key: turntimes.PartUser, label: "Waited for you", ms: func(p turntimes.Parts) int64 { return p.User }},
	{key: turntimes.PartChild, label: "Waited for child sessions", ms: func(p turntimes.Parts) int64 { return p.Child }},
	{key: turntimes.PartQueue, label: "Waited in line", ms: func(p turntimes.Parts) int64 { return p.Slot + p.Gate }},
	{key: turntimes.PartChecks, label: "Hooks and checks", ms: func(p turntimes.Parts) int64 { return p.Checks }},
	{key: turntimes.PartUnknown, label: timesNotMeasured, ms: func(p turntimes.Parts) int64 { return p.Unknown }},
}

var timesKinds = []timesKind{
	{label: "Written by model", count: func(t turntimes.Tokens) int64 { return t.Out }},
	{label: "Read, not cached", count: func(t turntimes.Tokens) int64 { return t.Fresh }},
	{label: "Read from cache", count: func(t turntimes.Tokens) int64 { return t.Reread }},
	{label: "Subagents, except cache", count: func(t turntimes.Tokens) int64 { return t.SubFresh }, extra: true},
	{label: "Subagents, from cache", count: func(t turntimes.Tokens) int64 { return t.SubReread }, extra: true},
	{label: "Advisor", count: func(t turntimes.Tokens) int64 { return t.Advisor }, extra: true},
}

var timesNames = map[string]string{"other": "other commands", "script": "shell script"}

var timesHelpFacts = [][2]string{
	{"Agent time", "The turns of the agent, added up. A turn goes from a message, or the moment the agent goes on by itself, to the end of its answer. If the log has no end, the turn ends at its last recorded event."},
	{"Tools", "The time that tools ran. Waiting for you, for a free slot or for a gate is a part of its own when it was recorded."},
	{"Model", "All the time that belongs to no other part: thinking and writing, tool arguments too, waiting for the model service, retries and shortening the context."},
	{"Waited in line", "A call waited for a free slot or for a gate."},
	{agentsapi.LimitWaited, "The time from the refusal by a usage limit to the moment the agent goes on. It is not agent time. Sessions and cards that stand together count once on the clock. Waits under 1 min are not shown."},
	{"Before and after the reset", "Before the reset the work could not go on. After the reset it could, so that part is the delay of the start."},
	{"Others worked", "How long other sessions of this workspace worked during the stop. Nobody: every session at work had stopped."},
	{stopNoEnd, "The log does not tell when the wait ended. It is in the list and not in the totals."},
	{"Waits inside", "git_test, git_land and graph steps include their own wait in line and the review."},
	{"Hooks and checks", "The rest of a call’s time, when no tool ran and no other wait was recorded."},
	{"Parallel calls", "Two calls run side by side for 10 s: each tool gets 10 s, the turn gets 10 s."},
	{"Subagent calls", "An Agent call lasts from the start of the subagent to its end. While the agent works beside it, the turn counts that work and not the subagent."},
	{"Estimated ≈", "No run time was recorded: older sessions, Codex and Qwen. The time is from the finished call to its result, less recorded waits. Time that several calls share goes to the first one, so the others can look shorter."},
	{"95% within", "95 of 100 timed calls took this long or less. Shown from 20 timed calls."},
	{"Read, not cached", "Text the model reads for the first time, or again after its cache has expired."},
	{"Read from cache", "The session so far, read again with every request."},
	{"Subagents", "Also Advisor: written and read, not cached, in one number. Cache reads of subagents have their own row."},
	{"Result tokens ≈", "How much of the context the answers of a tool take, estimated from the length of the text and the size of images."},
	{"Sessions", "Sessions work side by side and their times are added up, so a week can hold more hours than the clock. Waiting for a child session counts in the parent, the child’s own work in the child."},
}

type timesPart struct {
	key   string
	label string
	ms    func(turntimes.Parts) int64
}

type timesKind struct {
	label string
	count func(turntimes.Tokens) int64
	extra bool
}

type timesState struct {
	Filter turntimes.Filter
	Turn   int
	Sort   sdui.Sort
	Open   map[string]bool
}

type timesScreen struct {
	Page      string
	Phone     bool
	State     timesState
	Report    turntimes.Report
	Ready     bool
	Reading   timesReading
	Workspace string
	Session   *record
	Linked    func(session string) bool
	Named     func(session string) (title string, known bool)
	Loc       *time.Location
}

func newTimesState() timesState {
	return timesState{Filter: turntimes.Filter{Days: timesDays}, Sort: sdui.Sort{Column: colTotal, Desc: true}, Open: map[string]bool{}}
}

func timesPageOf(id string) bool {
	return id == timesPageID || strings.HasPrefix(id, timesPrefix) && len(id) > len(timesPrefix)
}

func timesPage(sc timesScreen) sdui.Node {
	selects := sc.selects()
	body, scrolls := sc.body()
	if sc.Phone {
		top := sdui.HStack(selects...)
		if !scrolls {
			return sdui.VStack(append([]sdui.Node{top}, body...)...)
		}
		return sdui.Scroll(sdui.VStack(append([]sdui.Node{top}, body...)...))
	}
	bar := make([]sdui.Node, 0, len(selects)+4)
	if sc.Session != nil {
		title := clipRunes(cmp.Or(texts.FirstLine(sc.Session.Title), newSessionLabel), timesBackRunes)
		bar = append(bar, sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(sc.node(backNode), title, "chevron.left"), actTimesBack), sdui.VariantGhost), timesBackKey))
	}
	bar = append(bar, sdui.StrongText(timesTitle), sdui.WithLines(sdui.MutedText(sc.subtitle()), 1), sdui.Spacer())
	top := chatBar(append(bar, selects...)...)
	if !scrolls {
		return sdui.VStack(append([]sdui.Node{top}, body...)...)
	}
	return sdui.VStack(top, sdui.Scroll(sdui.WithGap(sdui.WithInset(sdui.VStack(body...), sdui.InsetPage), timesGap)))
}

func timesSidebar(page, title string) sdui.Node {
	items := []sdui.Item{{ID: timesPageID, Label: timesTitle, Icon: timesIcon}}
	if page != timesPageID {
		items = append(items, sdui.Item{ID: page, Label: title, Icon: timesIcon})
	}
	return sdui.List("pages", items, page)
}

func (sc timesScreen) node(name string) string {
	return sc.Page + "/" + name
}

func (sc timesScreen) workspace() bool {
	return sc.Page == timesPageID
}

func (sc timesScreen) subtitle() string {
	if sc.workspace() {
		return sc.Workspace
	}
	agents := make([]string, 0, len(sc.Report.Agents))
	for _, a := range sc.Report.Agents {
		agents = append(agents, agentLabel(a))
	}
	if len(agents) == 0 && sc.Session != nil {
		agents = append(agents, agentLabel(sc.Session.Agent))
	}
	return strings.Join(nonEmpty(strings.Join(agents, ", "), strings.Join(sc.Report.Models, ", ")), " · ")
}

func (sc timesScreen) selects() []sdui.Node {
	pick := func(name, key string, options []sdui.Option, value string) sdui.Node {
		n := sdui.WithAction(sdui.Select(sc.node(name), options, value), actTimesPick)
		if sc.Phone {
			return n
		}
		return sdui.WithShortcut(n, key)
	}
	if sc.workspace() {
		f := sc.State.Filter
		return []sdui.Node{
			pick(timesDaysNode, "d", []sdui.Option{{Value: strconv.Itoa(timesDays), Label: lastDays(timesDays)}, {Value: strconv.Itoa(timesDaysLong), Label: lastDays(timesDaysLong)}}, strconv.Itoa(f.Days)),
			pick(timesAgentNode, "a", filterOptions("All agents", sc.Report.Agents, f.Agent, agentLabel), f.Agent),
			pick(timesModelNode, "m", filterOptions("All models", sc.Report.Models, f.Model, func(m string) string { return m }), f.Model),
		}
	}
	list := sc.Report.TurnList
	if len(list) == 0 {
		return nil
	}
	last := slices.MaxFunc(list, func(a, b turntimes.TurnRef) int { return cmp.Compare(a.Turn, b.Turn) }).Turn
	options := []sdui.Option{{Value: "0", Label: "All " + countOf(len(list), "turn")}}
	for _, t := range list {
		label := fmt.Sprintf("Turn %d of %d", t.Turn, last)
		if t.Live {
			label += " · now"
		}
		options = append(options, sdui.Option{Value: strconv.Itoa(t.Turn), Label: label})
	}
	if sc.State.Turn > 0 && !slices.ContainsFunc(list, func(t turntimes.TurnRef) bool { return t.Turn == sc.State.Turn }) {
		options = append(options, sdui.Option{Value: strconv.Itoa(sc.State.Turn), Label: fmt.Sprintf("Turn %d", sc.State.Turn)})
	}
	return []sdui.Node{pick(timesTurnNode, "t", options, strconv.Itoa(sc.State.Turn))}
}

func filterOptions(all string, values []string, picked string, label func(string) string) []sdui.Option {
	if picked != "" && !slices.Contains(values, picked) {
		values = slices.Sorted(slices.Values(append(slices.Clone(values), picked)))
	}
	options := []sdui.Option{{Value: "", Label: all}}
	for _, v := range values {
		options = append(options, sdui.Option{Value: v, Label: label(v)})
	}
	return options
}

func (sc timesScreen) body() (nodes []sdui.Node, scrolls bool) {
	if state, ok := sc.empty(); ok {
		return []sdui.Node{state}, false
	}
	if sc.Report.Turns == 0 {
		nodes = append(nodes, sdui.MutedText(sc.noTurns()+sc.inPeriod()+"."))
		nodes = append(nodes, sc.stops()...)
	} else {
		parts := []sdui.Node{sc.timeBar(), sc.tokenBar()}
		if sc.Phone {
			nodes = append(nodes, parts...)
		} else {
			nodes = append(nodes, sdui.WithGap(sdui.StackWideFrom(timesWide, parts...), timesGap))
		}
		nodes = append(nodes, sc.stops()...)
		nodes = append(nodes, sdui.VStack(sc.tools()...))
	}
	icon := "chevron.right"
	help := []sdui.Node{sdui.Divider(), sdui.WithVariant(sdui.WithAction(sdui.Button(sc.node(timesHelpNode), "How this is counted", icon), actTimesHelp), sdui.VariantGhost)}
	facts := sc.help()
	facts.ShowIf = timesHelp
	help = append(help, facts)
	return append(nodes, sdui.WithGap(sdui.VStack(help...), timesGapSmall)), true
}

func (sc timesScreen) help() sdui.Node {
	if !sc.Phone {
		return automation.Facts(timesHelpFacts)
	}
	rows := make([]sdui.Node, 0, len(timesHelpFacts))
	for _, f := range timesHelpFacts {
		rows = append(rows, sdui.VStack(sdui.StrongText(f[0]), sdui.MutedText(f[1])))
	}
	return sdui.VStack(rows...)
}

func (sc timesScreen) empty() (sdui.Node, bool) {
	say := func(title, text string, p sdui.EmptyProps) (sdui.Node, bool) {
		p.Title, p.Center = title, true
		if !p.Loading {
			p.Icon = timesIcon
		}
		return sdui.EmptyState(text, p), true
	}
	r := sc.Report
	switch {
	case sc.Ready && (r.Turns > 0 || sc.workspace() && r.Stops != nil && len(r.Stops.List) > 0):
		return sdui.Node{}, false
	case !sc.workspace() && !sc.Ready:
		return say("Reading the session log…", "A long session takes a few seconds.", sdui.EmptyProps{Loading: true})
	case !sc.workspace() && len(r.TurnList) > 0:
		return say("No times for this turn", "Pick another turn.", sdui.EmptyProps{})
	case !sc.workspace() && sc.Session == nil:
		return say("No times for this session", "Its log was deleted before the times were read.", sdui.EmptyProps{})
	case !sc.workspace():
		return say("No finished turns yet", "Times appear after the first turn.", sdui.EmptyProps{})
	case sc.Reading.Of > 0:
		return say("Reading older sessions…", fmt.Sprintf("%s of %s read. You can leave this page.", spaced(sc.Reading.Read), spaced(sc.Reading.Of)), sdui.EmptyProps{Loading: true})
	case !sc.Ready:
		return say("Reading the times…", "It takes a few seconds.", sdui.EmptyProps{Loading: true})
	}
	f := sc.State.Filter
	if f.Agent == "" && f.Model == "" {
		return say("No turns"+sc.inPeriod(), "Times appear after the first turn.", sdui.EmptyProps{})
	}
	label := "Show all agents"
	if f.Agent == "" {
		label = "Show all models"
	}
	button := sdui.WithVariant(sdui.WithAction(sdui.Button(sc.node("all"), label, ""), actTimesAll), "secondary")
	return say(sc.noTurns()+sc.inPeriod(), "", sdui.EmptyProps{Action: &button})
}

func (sc timesScreen) noTurns() string {
	return sc.none("turns", "by")
}

func (sc timesScreen) none(what, by string) string {
	f, words := sc.State.Filter, "No "+what
	if f.Agent != "" {
		words += " " + by + " " + agentLabel(f.Agent)
	}
	if f.Model != "" {
		words += " with " + f.Model
	}
	return words
}

func (sc timesScreen) inPeriod() string {
	return " in the " + strings.ToLower(lastDays(sc.State.Filter.Days))
}

func (sc timesScreen) prev() *turntimes.Previous {
	if p := sc.Report.Prev; p != nil && p.Ready && p.Turns > 0 && sc.Reading.Of == 0 {
		return p
	}
	return nil
}

func (sc timesScreen) timeBar() sdui.Node {
	r := sc.Report
	var ms []int64
	var shown []timesPart
	for _, p := range timesParts {
		if v := p.ms(r.Parts); v > 0 {
			ms, shown = append(ms, v), append(shown, p)
		}
	}
	unit, words := int64(1000), texts.Clock
	if sc.workspace() && r.Total >= timesLongTotal.Milliseconds() {
		unit, words = time.Minute.Milliseconds(), minuteWords
	}
	whole := int64(math.Round(float64(r.Total) / float64(unit)))
	times, shares := splitWhole(ms, whole), splitWhole(ms, 100)
	was := sc.wasShares()
	rows := make([]sdui.TimeRow, 0, len(shown))
	for i, p := range shown {
		row := sdui.TimeRow{Shape: sdui.ShapeWork, Label: p.label, Value: words(times[i]), Bar: float64(ms[i]) / float64(max(r.Total, 1)), Amount: shareText(shares[i], ms[i]), Was: was[p.key]}
		if p.key == turntimes.PartUnknown {
			row.Shape = sdui.ShapeUnknown
		}
		if p.key == turntimes.PartTools && r.Estimated {
			row.Value = guessed(row.Value)
		}
		rows = append(rows, row)
	}
	title := "Agent time · " + words(whole)
	if r.Live() {
		title += " so far"
	}
	notes, span := sc.timeNotes(), sc.span()
	if sc.Phone && !sc.workspace() {
		notes, span = append([]string{span}, notes...), ""
	}
	props := sdui.TimebarProps{Title: title, Span: span, Note: strings.Join(notes, "\n"), Segments: sc.strip(), Rows: rows, Style: sdui.TimebarParts}
	if row, ok := sc.limitRow(); ok {
		props.Rows = append(props.Rows, row)
	}
	if foot := sc.timeFoot(); foot != "" {
		props.Foot = &sdui.TimeLine{Label: foot}
	}
	return sdui.TimebarOf(sc.node("time"), props)
}

func (sc timesScreen) wasShares() map[string]string {
	p := sc.prev()
	if p == nil || p.Parts == nil {
		return nil
	}
	ms := make([]int64, 0, len(timesParts))
	for _, part := range timesParts {
		ms = append(ms, part.ms(*p.Parts))
	}
	out := map[string]string{}
	for i, share := range splitWhole(ms, 100) {
		if key := timesParts[i].key; !slices.Contains(p.Differs, key) {
			out[key] = "was " + shareText(share, ms[i])
		}
	}
	return out
}

func (sc timesScreen) span() string {
	r := sc.Report
	from, to := r.From.In(sc.Loc), r.To.In(sc.Loc)
	const day, clock = "Jan 2 15:04", "15:04"
	switch {
	case sc.workspace():
		return from.Format(day) + " – now"
	case sc.State.Turn == 0 && r.Stops != nil && len(r.Stops.List) > 0 && r.Stops.List[0].Open:
		return from.Format(day) + " – now " + r.Stops.List[0].To.In(sc.Loc).Format(clock)
	case r.Live():
		return from.Format(day) + " – now " + to.Format(clock)
	case from.Format(time.DateOnly) == to.Format(time.DateOnly):
		return from.Format(day) + " – " + to.Format(clock)
	}
	return from.Format(day) + " – " + to.Format(day)
}

func (sc timesScreen) timeNotes() []string {
	if sc.workspace() {
		return sc.periodNotes()
	}
	r := sc.Report
	if sc.State.Turn > 0 {
		if r.Cut > 0 {
			return []string{"Counted to its last event"}
		}
		return nil
	}
	line := countOf(r.Turns, "turn")
	switch {
	case r.Turns < 2:
	case r.Stops != nil && len(r.Stops.List) > 0:
		line += " · other pauses between turns not counted"
	default:
		line += " · pauses between turns not counted"
	}
	if len(r.CutTurns) > 0 {
		turns := make([]string, 0, len(r.CutTurns))
		for _, t := range r.CutTurns {
			turns = append(turns, strconv.Itoa(t))
		}
		line += " · turn " + strings.Join(turns, ", ") + " counted to " + its(len(turns)) + " last event"
	}
	return []string{line}
}

func (sc timesScreen) periodNotes() []string {
	r := sc.Report
	var notes []string
	if sc.Reading.Of > 0 {
		notes = append(notes, fmt.Sprintf("Reading older sessions: %s of %s. The numbers grow until it ends. The %s are not compared until then.", spaced(sc.Reading.Read), spaced(sc.Reading.Of), strings.ToLower(previousDays(sc.State.Filter.Days))))
	}
	line := "Sum of " + countOf(r.Turns, "turn") + " in " + countOf(r.Sessions, "session")
	if r.Cut > 0 {
		line += " · " + spaced(r.Cut) + " counted to " + its(r.Cut) + " last event"
	}
	notes = append(notes, line)
	const day = "Jan 2"
	switch p := r.Prev; {
	case p == nil, sc.Reading.Of > 0:
	case !p.Ready && r.First != nil:
		notes = append(notes, fmt.Sprintf("Records start on %s. Comparison starts on %s, after two full periods.", r.First.In(sc.Loc).Format(day), p.From.In(sc.Loc).Format(day)))
	case p.Ready && p.Turns == 0:
		notes = append(notes, sc.noTurns()+" in the "+strings.ToLower(previousDays(sc.State.Filter.Days))+".")
	case p.Ready:
		notes = append(notes, previousDays(sc.State.Filter.Days)+" · "+totalWords(p.Total))
	}
	return notes
}

func (sc timesScreen) timeFoot() string {
	r := sc.Report
	var foot []string
	if r.Estimated {
		foot = append(foot, timesNoteEstimated)
	}
	agent := sc.State.Filter.Agent
	if !sc.workspace() && len(r.Agents) == 1 {
		agent = r.Agents[0]
	}
	if agent == codex.ID && r.Parts.Unknown > 0 {
		foot = append(foot, timesNoteCodex)
	}
	if p := sc.prev(); p != nil {
		var names []string
		for _, d := range []struct{ key, name string }{{turntimes.PartTools, "Tools"}, {turntimes.PartQueue, "line"}, {turntimes.PartChecks, "checks"}} {
			if slices.Contains(p.Differs, d.key) {
				names = append(names, d.name)
			}
		}
		switch n := len(names); {
		case n == 1:
			foot = append(foot, "No “was” for "+names[0]+": it was measured in another way before.")
		case n > 1:
			foot = append(foot, "No “was” for "+strings.Join(names[:n-1], ", ")+" and "+names[n-1]+": they were measured in another way before.")
		}
	}
	return strings.Join(foot, "\n")
}

func (sc timesScreen) tokenBar() sdui.Node {
	r, id := sc.Report, sc.node("tokens")
	if r.Tokens == nil {
		note := timesNotMeasured + "."
		agent := sc.State.Filter.Agent
		if agent == "" && len(r.Agents) == 1 {
			agent = r.Agents[0]
		}
		if agent != "" && agent != agentClaude {
			note = timesNotMeasured + " for " + agentLabel(agent) + "."
		}
		return sdui.TimebarOf(id, sdui.TimebarProps{Title: "Tokens", Note: note, Style: sdui.TimebarValues})
	}
	prev := sc.prev()
	was := func(value func(turntimes.Tokens) int64) string {
		switch {
		case prev == nil:
			return ""
		case prev.Tokens == nil:
			return timesNone
		}
		return tokenCount(value(*prev.Tokens))
	}
	props := sdui.TimebarProps{Title: "Tokens", Style: sdui.TimebarValues}
	extra := false
	for _, k := range timesKinds {
		n := k.count(*r.Tokens)
		if k.extra && n == 0 {
			continue
		}
		extra = extra || k.extra
		props.Rows = append(props.Rows, sdui.TimeRow{Shape: sdui.ShapeWork, Label: k.label, Value: tokenCount(n), Was: was(k.count)})
	}
	if extra {
		props.Foot = &sdui.TimeLine{Label: timesNoteExtra}
	}
	if !sc.workspace() {
		props.Note = countOf(int(r.Tokens.Requests), "request") + " to the model"
		if !sc.Phone {
			props.Span = props.Note
		}
		return sdui.TimebarOf(id, props)
	}
	known := spaced(r.Known) + " of " + spaced(r.Turns)
	row := sdui.TimeRow{Shape: sdui.ShapeUnknown, Label: "Turns with token data", Value: known}
	if prev != nil {
		props.Heads = sc.heads()
		row.Was = spaced(r.KnownWas) + " of " + spaced(prev.Turns)
	}
	props.Rows = append(props.Rows, row)
	props.Note = "Known for " + known + " turns"
	return sdui.TimebarOf(id, props)
}

func (sc timesScreen) heads() []string {
	return []string{lastDays(sc.State.Filter.Days), previousDays(sc.State.Filter.Days)}
}

func (sc timesScreen) tools() []sdui.Node {
	r := sc.Report
	title := sdui.StrongText("Tools")
	if len(r.Tools)+len(r.Inner) == 0 {
		return []sdui.Node{title, sdui.MutedText("No tool calls.")}
	}
	columns := sc.columns()
	rows := sc.rows(columns)
	var hints []string
	if r.Exact > 0 && !r.Estimated {
		hints = append(hints, timesHintFull)
	}
	table := sdui.WithColumnLayout(sdui.Table(sc.node(timesToolsNode), columns, rows, "", sc.sort(columns)))
	if sc.prev() != nil {
		table = sdui.WithColumnLayout(table, sc.heads()...)
	}
	deleted := slices.ContainsFunc(slices.Concat(r.Tools, r.Inner), func(t turntimes.ToolStat) bool { return t.Longest != nil && !sc.Linked(t.Longest.Session) })
	var out []sdui.Node
	if sc.Phone {
		out = append(out, title)
		if len(hints) > 0 {
			out = append(out, sdui.MutedText(hints[0]))
		}
	} else {
		if slices.ContainsFunc(rows, func(row sdui.TableRow) bool { return len(row.Was) > 0 }) {
			hints = append(hints, "→ opens the row’s "+strings.ToLower(previousDays(sc.State.Filter.Days)))
		}
		if slices.ContainsFunc(rows, func(row sdui.TableRow) bool {
			return slices.ContainsFunc(row.Cells, func(c sdui.Cell) bool { return c.Link })
		}) {
			hints = append(hints, timesHintLongest)
		}
		out = append(out, sdui.HStack(title, sdui.Spacer(), sdui.WithLines(sdui.MutedText(strings.Join(hints, timesHintGap)), 1)))
	}
	out = append(out, table)
	if deleted {
		out = append(out, sdui.MutedText(timesNoteDeleted))
	}
	return out
}

func (sc timesScreen) columns() []sdui.Column {
	r := sc.Report
	drop := map[string]int{colTokens: 4, colP95: 3, colFailed: 2, colWas: 1}
	if sc.Phone {
		drop[colP95], drop[colFailed] = 2, 3
	}
	calls := 60.0
	if slices.ContainsFunc(slices.Concat(r.Tools, r.Inner), partlyTimed) {
		calls = 140
	}
	column := func(id, title string, width float64, under string) sdui.Column {
		return sdui.Column{ID: id, Title: title, Align: "right", Width: width, Under: under, Priority: drop[id]}
	}
	out := []sdui.Column{{ID: colTool, Title: "Tool"}, column(colCalls, "Calls", calls, colTool), column(colTotal, "Total", 108, ""), column(colMedian, "Median", 80, colTotal)}
	if p := sc.prev(); p != nil && !slices.Contains(p.Differs, turntimes.PartTools) {
		out = append(out, column(colWas, "Prev. median", 104, ""))
	}
	if sc.workspace() {
		out = append(out, column(colP95, "95% within", 92, ""))
	}
	out = append(out, column(colLongest, "Longest", 84, ""), column(colFailed, "Failed", 76, ""))
	if r.Tokens != nil {
		title := "Result tokens ≈"
		if sc.Phone {
			title = "Result tokens"
		}
		out = append(out, column(colTokens, title, 126, ""))
	}
	return out
}

func (sc timesScreen) sort(columns []sdui.Column) sdui.Sort {
	if slices.ContainsFunc(columns, func(c sdui.Column) bool { return c.ID == sc.State.Sort.Column }) {
		return sc.State.Sort
	}
	return newTimesState().Sort
}

func (sc timesScreen) rows(columns []sdui.Column) []sdui.TableRow {
	r, open, by := sc.Report, sc.State.Open, sc.sort(columns)
	limit := timesRowsMac
	if sc.Phone {
		limit = timesRowsPhone
	}
	group := func(id, text string, depth int) sdui.TableRow {
		cells := make([]sdui.Cell, len(columns))
		cells[0].Text = text
		return sdui.TableRow{ID: id, Depth: depth, Group: true, HasChildren: true, Expanded: open[id], Cells: cells}
	}
	var rows []sdui.TableRow
	add := func(prefix string, tools []turntimes.ToolStat, more string, depth int) {
		for i, t := range tools {
			if i == limit {
				rows = append(rows, group(more, moreTools(tools[limit:]), depth))

				depth++
			}
			rows = append(rows, sc.row(prefix, t, columns, depth))
		}
	}
	add(timesToolRow, sortTools(r.Tools, by), timesMore, 0)
	if len(r.Inner) == 0 {
		return rows
	}
	rows = append(rows, group(timesInner, "Subagents · "+countOf(r.InnerCalls, "call")+", not in the totals above", 0))
	add(timesInnerRow, sortTools(r.Inner, by), timesInnerMore, 1)
	return rows
}

func moreTools(rest []turntimes.ToolStat) string {
	var sum int64
	guess, timed := false, false
	for _, t := range rest {
		if t.Total != nil {
			sum, timed, guess = sum+*t.Total, true, guess || t.Guess()
		}
	}
	text := countOf(len(rest), "more tool")
	switch {
	case !timed:
		return text
	case guess:
		return text + " · " + guessed(timesDur(sum))
	}
	return text + " · " + timesDur(sum)
}

func (sc timesScreen) row(prefix string, t turntimes.ToolStat, columns []sdui.Column, depth int) sdui.TableRow {
	row := sdui.TableRow{ID: prefix + t.Name, Depth: depth}
	for _, c := range columns {
		cell := sc.cell(c.ID, t)
		if c.ID == colWas || cell.Text == timesNone || cell.Text == timesNotMeasured {
			cell.Tone = timesMuted
		}
		row.Cells = append(row.Cells, cell)
	}
	if t.Was == nil || sc.prev() == nil {
		return row
	}
	for _, c := range columns {
		cell := sdui.Cell{}
		switch c.ID {
		case colTool:
			cell.Text = previousDays(sc.State.Filter.Days)
		case colWas:
		default:
			untold := t.Why != "" && slices.Contains([]string{colTotal, colMedian, colP95, colLongest}, c.ID)
			switch {
			case !untold:
				cell.Text = sc.cell(c.ID, *t.Was).Text
			case sc.Phone:
				cell.Text = timesNone
			}
		}
		row.Was = append(row.Was, cell)
	}
	return row
}

func (sc timesScreen) cell(column string, t turntimes.ToolStat) sdui.Cell {
	duration := func(ms *int64) sdui.Cell {
		if ms == nil {
			return sdui.Cell{Text: timesNone}
		}
		return sdui.Cell{Text: timesDur(*ms)}
	}
	switch column {
	case colTool:
		return sdui.Cell{Text: cmp.Or(timesNames[t.Name], t.Name)}
	case colCalls:
		if partlyTimed(t) {
			return sdui.Cell{Text: spaced(t.Calls) + " · " + spaced(t.Timed()) + " timed"}
		}
		return sdui.Cell{Text: spaced(t.Calls)}
	case colTotal:
		switch {
		case t.Total == nil && t.NotMeasured > 0:
			return sdui.Cell{Text: timesNotMeasured}
		case t.Total != nil && t.Guess():
			return sdui.Cell{Text: guessed(timesDur(*t.Total))}
		}
		return duration(t.Total)
	case colMedian:
		return duration(t.Median)
	case colWas:
		if t.Was == nil {
			return sdui.Cell{Text: "No calls"}
		}
		return duration(t.Was.Median)
	case colP95:
		return duration(t.P95)
	case colLongest:
		if t.Longest == nil {
			return sdui.Cell{Text: timesNone}
		}
		cell := sdui.Cell{Text: timesDur(t.Longest.Ms)}
		if sc.Linked(t.Longest.Session) && t.Longest.Call != "" {
			cell.Action, cell.Label, cell.Link = actTimesLongest, "Open the longest call", true
		}
		return cell
	case colFailed:
		if t.Failed == 0 || !sc.workspace() {
			return sdui.Cell{Text: spaced(t.Failed)}
		}
		return sdui.Cell{Text: spaced(t.Failed) + " (" + shareText(int64(math.Round(float64(t.Failed)*100/float64(t.Calls))), int64(t.Failed)) + ")"}
	case colTokens:
		if t.Tokens == 0 {
			return sdui.Cell{Text: timesNone}
		}
		if sc.Phone {
			return sdui.Cell{Text: guessed(tokenCount(t.Tokens))}
		}
		return sdui.Cell{Text: tokenCount(t.Tokens)}
	}
	return sdui.Cell{}
}

func partlyTimed(t turntimes.ToolStat) bool {
	return t.Total != nil && (t.NotMeasured+t.NeverRan)*10 > t.Calls
}

func sortTools(tools []turntimes.ToolStat, by sdui.Sort) []turntimes.ToolStat {
	number := func(n int64) *int64 { return &n }
	value := func(t turntimes.ToolStat) *int64 {
		switch by.Column {
		case colCalls:
			return number(int64(t.Calls))
		case colMedian:
			return t.Median
		case colWas:
			if t.Was != nil {
				return t.Was.Median
			}
			return nil
		case colP95:
			return t.P95
		case colLongest:
			if t.Longest != nil {
				return number(t.Longest.Ms)
			}
			return nil
		case colFailed:
			return number(int64(t.Failed))
		case colTokens:
			return number(t.Tokens)
		}
		return t.Total
	}
	turn := 1
	if by.Desc {
		turn = -1
	}
	tools = slices.Clone(tools)
	slices.SortStableFunc(tools, func(x, y turntimes.ToolStat) int {
		if by.Column == colTool {
			return turn * cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		}
		a, b := value(x), value(y)
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return 1
		case b == nil:
			return -1
		}
		return turn * cmp.Compare(*a, *b)
	})
	return tools
}

func splitWhole(parts []int64, whole int64) []int64 {
	var sum int64
	for _, p := range parts {
		sum += p
	}
	out := make([]int64, len(parts))
	if sum == 0 {
		return out
	}
	rest := make([]float64, len(parts))
	order := make([]int, len(parts))
	left := whole
	for i, p := range parts {
		exact := float64(p) * float64(whole) / float64(sum)
		out[i] = int64(exact)
		rest[i], order[i] = exact-float64(out[i]), i
		left -= out[i]
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(rest[b], rest[a]) })
	for _, i := range order[:min(int(max(left, 0)), len(order))] {
		out[i]++
	}
	return out
}

func shareText(share, of int64) string {
	if share == 0 && of > 0 {
		return "<1%"
	}
	return strconv.FormatInt(share, 10) + "%"
}

func totalWords(ms int64) string {
	if ms >= timesLongTotal.Milliseconds() {
		return minuteWords(int64(math.Round(float64(ms) / 60_000)))
	}
	return texts.Clock(int64(math.Round(float64(ms) / 1000)))
}

func minuteWords(m int64) string {
	if m == 0 {
		return "<1 min"
	}
	return texts.Clock(m * 60)
}

func timesDur(ms int64) string {
	switch s := float64(ms) / 1000; {
	case s < 0.05:
		return "<0.1 s"
	case s < 9.95:
		return strconv.FormatFloat(s, 'f', 1, 64) + " s"
	case math.Round(s) < 600:
		return texts.Clock(int64(math.Round(s)))
	default:
		return minuteWords(int64(math.Round(s / 60)))
	}
}

func tokenCount(n int64) string {
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 999_500:
		return strconv.FormatInt((n+500)/1000, 10) + "k"
	case n < 99_950_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	}
	return spaced(int((n+500_000)/1_000_000)) + "M"
}

func spaced(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "\u00a0" + text[i:]
	}
	return text
}

func guessed(text string) string {
	if strings.HasPrefix(text, "<") {
		return text
	}
	return timesGuess + text
}

func countOf(n int, word string) string {
	return spaced(n) + " " + plural(n, word, word+"s")
}

func its(n int) string {
	if n == 1 {
		return "its"
	}
	return "their"
}

func lastDays(days int) string {
	return fmt.Sprintf("Last %d days", days)
}

func previousDays(days int) string {
	return fmt.Sprintf("Previous %d days", days)
}

func (p agentPages) report(ctx context.Context, ws string, params sdui.Params) (timesScreen, error) {
	a := p.a
	sc := timesScreen{Page: timesPageID, State: newTimesState(), Linked: a.timesLinked(ws), Named: a.timesNamed(ws), Loc: time.Local}
	w, err := a.host.GetWorkspace(ctx, ws)
	if err != nil {
		return sc, err
	}
	sc.Workspace = w.Name
	if sid := params["session"]; sid != "" {
		s, err := a.lookup(ws, sid)
		if err != nil {
			return sc, pluginsdk.ErrGone
		}
		rec := s.snapshot()
		sc.Session = &rec
		sc.Page = timesPrefix + sid
	}
	for _, key := range []string{"day", "agent", "model", "turn"} {
		if v := params[key]; v != "" {
			name := key
			if key == "day" {
				name = timesDaysNode
			}
			apply, err := timesPick(sc.Page, name, v)
			if err != nil {
				return sc, err
			}
			apply(&sc.State)
		}
	}
	if raw := params["sort"]; raw != "" {
		if json.Unmarshal([]byte(raw), &sc.State.Sort) != nil || !slices.Contains(timesColumns, sc.State.Sort.Column) {
			return sc, errTimesColumn
		}
	}
	for _, key := range strings.Split(params["open"], ",") {
		if key != "" {
			sc.State.Open[key] = true
		}
	}
	sc.Report, sc.Ready = a.times.report(timesKeyOf(ws, sc.Page, sc.State))
	sc.Reading.Read, sc.Reading.Of = a.times.progress()
	return sc, nil
}

func (p agentPages) times(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	sc, err := p.report(ctx, r.WorkspaceID, r.Params)
	if err != nil {
		return sdui.Screen{}, err
	}
	mac := timesPage(sc)
	mac.When = &sdui.When{Input: "pointer"}
	sc.Phone = true
	touch := timesPage(sc)
	prefixTouchIDs(&touch)
	touch.When = &sdui.When{Input: "touch"}
	tree := sdui.VStack(mac, touch)
	pageNodes(&tree, func(n *sdui.Node, name string) {
		switch name {
		case actTimesBack:
			delete(n.Props, "action")
			n.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoPop}}
		case actTimesHelp:
			delete(n.Props, "action")
			n.On = map[string]sdui.Action{sdui.OnTap: {Do: sdui.DoToggle, State: timesHelp}}
		case actTimesAll:
			n.On = map[string]sdui.Action{sdui.OnTap: pageEventAction(name, nil)}
		}
	})
	return sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{Title: timesTitle}, State: map[string]sdui.StateDef{timesHelp: {Type: "bool", Default: false}}}, nil
}

func (p agentPages) timesPress(ctx context.Context, e pluginsdk.UIEvent) (sdui.Result, error) {
	var res sdui.Result
	if !e.IsPerson() {
		return res, errUserAction
	}
	sc, err := p.report(ctx, e.WorkspaceID, e.Params)
	if err != nil {
		return res, err
	}
	params := maps.Clone(e.Params)
	if params == nil {
		params = sdui.Params{}
	}
	_, name, _ := splitTimesNode(strings.TrimPrefix(e.NodeID, "touch/"))
	row, _ := itemID(e)
	switch e.Action {
	case actTimesPick:
		if _, err := timesPick(sc.Page, name, row); err != nil {
			return res, err
		}
		if name == timesDaysNode {
			name = "day"
		}
		params[name] = row
	case actTimesAll:
		delete(params, "agent")
		delete(params, "model")
	case actTimesStop:
		if sc.Report.Stops != nil {
			for _, stop := range sc.Report.Stops.List {
				for _, m := range stop.Members {
					if stopRowID(stop)+"/"+m.ID != row {
						continue
					}
					if m.Card != "" {
						return pushPage(cmdid.FactoryCard, sdui.Params{"card": m.Card}), nil
					}
					if sc.Linked(m.Session) {
						return pushPage(routeSession, sdui.Params{"session": m.Session}), nil
					}
				}
			}
		}
		return res, errStopGone
	case actTimesLongest:
		tools, key := sc.Report.Tools, strings.TrimPrefix(row, timesToolRow)
		if inner, ok := strings.CutPrefix(row, timesInnerRow); ok {
			tools, key = sc.Report.Inner, inner
		}
		for _, t := range tools {
			if t.Name == key && t.Longest != nil && sc.Linked(t.Longest.Session) {
				s, err := p.a.lookup(e.WorkspaceID, t.Longest.Session)
				if err != nil {
					return res, errCallGone
				}
				entry, err := s.shownCall(t.Longest.Call)
				if err != nil {
					return res, err
				}
				place := contract.Place{Workspace: e.WorkspaceID, Route: routeSession, Params: sdui.Params{paramSession: t.Longest.Session}, Node: entryNodeID(t.Longest.Session, entry)}
				opened, err := p.a.host.OpenPlace(ctx, contract.ClientOpenParams{Place: place})
				if err != nil {
					return res, err
				}
				if !opened.Delivered && !opened.Offered {
					return res, pluginsdk.ErrNoApp
				}
				return res, nil
			}
		}
		return res, errCallGone
	default:
		return res, pluginsdk.ErrGone
	}
	res.Nav = &sdui.Nav{Replace: &sdui.NavTarget{Route: routeTimesPage, Params: params}}
	return res, nil
}
