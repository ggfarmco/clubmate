package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionJournalAgent = "journalAgent"
	actionJournalCard  = "journalCard"
	actionJournalKind  = "journalKind"

	journalLines   = 60
	maxPageIDBytes = 256
	maxCardOptions = 200
	filterAll      = "all"
	agentUser      = "user"

	showEvent     = "show:"
	eventMoves    = "moves"
	eventBack     = "back"
	eventDecision = "decisions"
	eventMerges   = "merges"
	eventPosts    = "posts"
	eventRetros   = "retros"

	viewHistory   = "history"
	formFilter    = "filter"
	filterSuffix  = "/filter"
	historySuffix = "/history"
	rowsSuffix    = "/rows"
	spendButton   = "/spend"
	clearSuffix   = "/clear"
	olderSuffix   = "/older"
)

var (
	journalEvents = []sdui.Option{
		{Value: eventMoves, Label: "Moves"},
		{Value: eventBack, Label: "Sent back"},
		{Value: eventDecision, Label: "Decisions and questions"},
		{Value: eventMerges, Label: "Merges"},
		{Value: eventPosts, Label: "Posts"},
		{Value: eventRetros, Label: "Retros"},
	}
	usualEvents = []string{eventMoves, eventBack, eventDecision, eventMerges}
	oldKinds    = map[string][]string{
		eventBack:     {eventBack},
		entryPost:     {eventPosts},
		entryMove:     {eventMoves, eventBack},
		entryVerdict:  {eventDecision},
		entryRetro:    {eventRetros},
		entryMark:     {eventDecision, eventMerges},
		entryQuestion: {eventDecision},
	}
)

type journalFilter struct {
	Agent  string
	Card   string
	Events []string
	Period string
	View   string
	Open   bool
	More   int
}

type journalRow struct {
	card Card
	e    Entry
}

// place is the page that shows this filter. What is as usual stays out of its params.
func (f journalFilter) place(board string) place {
	events := strings.Join(f.shown(), ",")
	if events == strings.Join(usualEvents, ",") {
		events = ""
	}
	at := place{screenJournal, sdui.Params{paramBoard: board, paramAgent: f.Agent, paramCard: f.Card, paramEvents: events}}
	if period := periodOf(f.Period); period.id != periodMonth {
		at.Params[paramPeriod] = period.id
	}
	switch f.View {
	case viewHistory:
		at.Route = screenHistory
	case viewSpend:
		at.Route, at.Params[paramView] = screenHistory, viewSpend
	default:
		if f.More > 0 {
			at.Params[paramMore] = strconv.Itoa(f.More)
		}
	}
	if f.Open {
		at.Params[formFilter] = "1"
	}
	return at.trim()
}

func journalPage(board string, f journalFilter) string {
	q := url.Values{}
	for key, value := range f.place(board).Params {
		if key != paramBoard {
			q.Set(key, value)
		}
	}
	id := kindJournal + ":" + board
	if enc := q.Encode(); enc != "" {
		id += "?" + enc
	}
	return id
}

// journalFilterOf reads the filter from the params of a page or from the query of an old address.
func journalFilterOf(get func(key string) string) journalFilter {
	f := journalFilter{Agent: get(paramAgent), Card: get(paramCard), Period: get(paramPeriod), View: get(paramView), Open: get(formFilter) == "1"}
	if f.View == formFilter {
		f.View, f.Open = "", true
	}
	if kind := get("kind"); kind != "" {
		f = f.with(actionJournalKind, kind)
	}
	if list := get(paramEvents); list != "" {
		f.Events = strings.Split(list, ",")
	}
	more, _ := strconv.Atoi(get(paramMore))
	f.More = max(more, 0)
	return f
}

func (s scene) filter() journalFilter {
	f := journalFilterOf(func(key string) string { return s.params[key] })
	if s.route == screenHistory && f.View != viewSpend {
		f.View = viewHistory
	}
	return f
}

func (f journalFilter) shown() []string {
	if f.Events == nil {
		return usualEvents
	}
	var out []string
	for _, o := range journalEvents {
		if slices.Contains(f.Events, o.Value) {
			out = append(out, o.Value)
		}
	}
	return out
}

func (f journalFilter) narrowed() bool {
	return f.Agent != "" || f.Card != "" || !slices.Equal(f.shown(), usualEvents)
}

func eventOf(e Entry) string {
	switch {
	case e.Kind == entryRetro:
		return eventRetros
	case e.Kind == entryPost || quietEntry(e):
		return eventPosts
	case e.Kind == entryMove && e.Back:
		return eventBack
	case e.Kind == entryMove:
		return eventMoves
	case e.Kind == entryMark && landingMark(e.Text):
		return eventMerges
	}
	return eventDecision
}

func (f journalFilter) matches(r journalRow) bool {
	if f.Card != "" && r.card.ID != f.Card || !slices.Contains(f.shown(), eventOf(r.e)) {
		return false
	}
	return f.by(r)
}

func (f journalFilter) by(r journalRow) bool {
	switch f.Agent {
	case "":
		return true
	case agentUser:
		return isHuman(r.e.By)
	}
	return r.e.By == agentAddress(f.Agent)
}

func (f journalFilter) cardsOf(rows []journalRow, cut time.Time) map[string]bool {
	if f.Agent == "" {
		return nil
	}
	cards := map[string]bool{}
	for _, r := range rows {
		if !r.e.At.Before(cut) && f.by(r) {
			cards[r.card.ID] = true
		}
	}
	return cards
}

func (f journalFilter) scope() journalFilter {
	if f.View == viewHistory {
		f.Events = nil
	}
	return f
}

func (f journalFilter) cleared() journalFilter {
	out := journalFilter{View: f.View, Period: f.Period, Open: f.Open}
	if f.View == viewHistory {
		out.Events = f.Events
	}
	return out
}

func (f journalFilter) turnPosts() journalFilter {
	switch {
	case f.onlyPosts():
		return f
	case f.showsPosts():
		f.Events = f.besidePosts()
	default:
		f.Events = append(f.besidePosts(), eventPosts, eventRetros)
	}
	f.More = 0
	return f
}

func (f journalFilter) besidePosts() []string {
	return slices.DeleteFunc(slices.Clone(f.shown()), func(e string) bool { return e == eventPosts || e == eventRetros })
}

func (f journalFilter) onlyPosts() bool {
	return f.showsPosts() && len(f.besidePosts()) == 0
}

func (f journalFilter) showsPosts() bool {
	return slices.Contains(f.shown(), eventPosts) && slices.Contains(f.shown(), eventRetros)
}

func (f journalFilter) with(field, value string) journalFilter {
	switch field {
	case actionJournalAgent:
		f.Agent = value
	case actionJournalCard:
		f.Card = value
	case actionJournalPeriod:
		f.Period = value
	case actionJournalKind:
		event, toggle := strings.CutPrefix(value, showEvent)
		switch {
		case toggle && slices.Contains(f.shown(), event):
			f.Events = slices.DeleteFunc(slices.Clone(f.shown()), func(e string) bool { return e == event })
			if len(f.Events) == 0 {
				f.Events = []string{event}
			}
		case toggle:
			f.Events = append(slices.Clone(f.shown()), event)
		case value == filterAll:
			f.Events = append(slices.Clone(usualEvents), eventPosts, eventRetros)
		default:
			f.Events = oldKinds[value]
		}
	}
	if f.Agent == filterAll {
		f.Agent = ""
	}
	if f.Card == filterAll {
		f.Card = ""
	}
	f.More = 0
	return f
}

func (f journalFilter) seen(view string) journalFilter {
	f.View, f.Open, f.More = view, false, 0
	return f
}

func (s scene) loadJournal(ctx context.Context) {
	if s.watches() {
		return
	}
	cards := s.store.cards(s.ws, s.b.ID)
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	logUI("load the journal of "+s.b.ID, s.tl.loadJournal(ctx, s.ws, s.b.ID, ids))
}

func (s scene) journalView(ctx context.Context) sdui.Node {
	s.loadJournal(ctx)
	b, f := s.b, s.filter()
	all := s.journalRows(s.ws, b)
	period := periodOf(f.Period)
	lines, cards := f.lines(all, s.periodCut(period, f))
	drawn := sdui.Node{}
	if f.View == viewHistory {
		drawn, cards = s.cardPaths(s.ws, s.id, b, f, all)
	}
	counts := []string{countNoun(cards, "card")}
	if f.Card == "" && !s.watches() {
		counts = append(counts, lowerFirst(period.label))
	}
	counts = append(counts, s.filterWords(s.ws, f.scope())...)

	body := bothInputs(s.id, func(id string, touch bool) sdui.Node { return s.journalHead(id, joinRow(counts...), f, all, touch) })
	empty := func(text string) []sdui.Node {
		return bothInputs(s.id+"/empty", func(_ string, touch bool) sdui.Node { return emptyPage(text, "clock", touch) })
	}
	switch {
	case f.View == viewHistory && cards > 0:
		body = append(body, drawn)
	case f.View == viewHistory && !f.scope().narrowed():
		body = append(body, empty(period.empty)...)
	case (f.View == viewHistory || len(lines) == 0) && (f.scope().narrowed() || len(all) > 0):
		body = append(body, empty("Nothing here with this filter and period")...)
	case len(lines) == 0:
		body = append(body, empty("No card has moved yet")...)
	default:
		body = append(body, bothInputs(s.id+"/lines", func(id string, touch bool) sdui.Node {
			return sdui.WithAction(sdui.List(id, s.journalItems(s.ws, b, f, lines, !touch), ""), actionEntry).WithFocus("none")
		})...)
	}
	keys := journalActions(journalKeyFacts{Board: b.ID, Posts: f.showsPosts(), OnlyPosts: f.onlyPosts(), History: f.View == viewHistory, Spend: s.showsSpend(f)})
	return pageKeys(s.id, keys, sdui.VStack(append(s.pageHeader(sdui.HeaderProps{}), asideBody(body...))...))
}

func (s scene) showsSpend(f journalFilter) bool { return f.View == viewHistory && !s.watches() }

// journalHead is the title of the page with its buttons. The filter is a popover with a pointer and a part of the page with touch.
func (s scene) journalHead(id, counts string, f journalFilter, rows []journalRow, touch bool) sdui.Node {
	opens := func(node, label, icon, do string, to journalFilter) sdui.Node {
		return onTap(sdui.Button(id+node, label, icon), to.place(s.b.ID).act(do))
	}
	var buttons []sdui.Node
	if s.showsSpend(f) {
		buttons = append(buttons, opens(spendButton, nameSpend, "dollarsign.circle", sdui.DoPush, f.seen(viewSpend)))
	}
	if f.View == viewHistory {
		buttons = append(buttons, opens(rowsSuffix, "Show the cards", "list.bullet", sdui.DoReplace, f.seen("")))
	} else {
		buttons = append(buttons, opens(historySuffix, "History", "clock", sdui.DoReplace, f.seen(viewHistory)))
	}
	turned := f
	turned.Open = !f.Open
	filter := sdui.WithVariant(opens(filterSuffix, "Filter", "line.3.horizontal.decrease", sdui.DoReplace, turned), sdui.VariantSecondary)
	if !touch {
		filter.On = nil
		filter = sdui.WithPopover(filter, sdui.Form(id+"/form/filter", s.filterNode(id, f, rows)))
	}
	head := pageHeading(nameJournal, counts, !touch, append(buttons, filter)...)
	if touch && f.Open {
		return sdui.WithGap(sdui.VStack(head, s.filterNode(id, f, rows)), sectionGap)
	}
	return sdui.VStack(head)
}

func (a *app) periodCut(p historyPeriod, f journalFilter) time.Time {
	if p.back == 0 || f.Card != "" || a.watches() {
		return time.Time{}
	}
	return a.now().Add(-p.back)
}

func (f journalFilter) lines(all []journalRow, cut time.Time) (lines []journalRow, cards int) {
	seen := map[string]bool{}
	for _, r := range slices.Backward(all) {
		if r.e.At.Before(cut) || !f.matches(r) || seen[r.card.ID] && f.Card == "" {
			continue
		}
		seen[r.card.ID] = true
		lines = append(lines, r)
	}
	return lines, len(seen)
}

func (a *app) filterWords(ws string, f journalFilter) []string {
	var out []string
	switch f.Agent {
	case "":
	case agentUser:
		out = append(out, "only "+a.whom())
	default:
		out = append(out, "only "+a.whoName(ws, agentAddress(f.Agent)))
	}
	if c, ok := a.store.card(ws, f.Card); ok {
		out = append(out, "only #"+cardNo(c))
	}
	if shown := f.shown(); !slices.Equal(shown, usualEvents) {
		out = append(out, eventsCount(shown))
	}
	return out
}

func eventsCount(shown []string) string {
	return fmt.Sprintf("%d of %d kinds of events", len(shown), len(journalEvents))
}

func (a *app) journalItems(ws string, b Board, f journalFilter, lines []journalRow, mac bool) []sdui.Item {
	most := journalLines * (f.More + 1)
	items := make([]sdui.Item, 0, min(len(lines), most)+1)
	day := ""
	for _, r := range lines[:min(len(lines), most)] {
		if s := a.daySection(r.e); s.Label != day {
			day = s.Label
			items = append(items, s)
		}
		if f.Card != "" {
			items = append(items, a.eventRow(ws, b, r.e))
			continue
		}
		items = append(items, a.journalItem(ws, b, r, f, mac))
	}
	if more := len(lines) - most; more > 0 {
		items = append(items, sdui.Item{ID: olderSuffix, Label: "Show " + countNoun(min(more, journalLines), "earlier card"), Icon: "arrow.down"})
	}
	return items
}

func (a *app) journalItem(ws string, b Board, r journalRow, f journalFilter, mac bool) sdui.Item {
	drawn := a.eventRow(ws, b, r.e)
	row := sdui.Item{ID: r.e.ID, Lead: "#" + cardNo(r.card), Label: cmp.Or(r.card.Title, "Untitled"), Strong: true}
	row.Excerpt, row.ExcerptTone = joinRow(drawn.Label, cmp.Or(drawn.Detail, drawn.Excerpt)), "neutral"
	if w := a.cardWord(ws, b, r.card); !f.narrowed() {
		switch {
		case w.asks:
			row.Excerpt, row.ExcerptTone = joinRow(a.voice(nameNeeds, "Waits for %s"), w.Text), w.Tone
		case w.Tone == toneDanger:
			row.Excerpt, row.ExcerptTone = joinRow(wordStuck, w.Text), w.Tone
		}
	}
	facts := []string{drawn.Lead}
	tm := a.timesOf(ws, b, r.card)
	if len(tm.Visits) > 0 {
		facts = append(facts, awayDuration(tm.sums().total()))
	}
	if !a.watches() {
		if spent := a.spendOf(ws, b, r.card, tm); spent.Known {
			facts = append(facts, spent.cost())
		}
	}
	if waited := tm.sums()[partWaited]; waited > 0 {
		facts = append(facts, awayDuration(waited)+" waited for "+a.whom())
	}
	if mac {
		row.Badge, row.Tone = joinRow(facts...), "neutral"
	} else {
		row.Detail = joinRow(facts...)
	}
	return row
}

func (a *app) journalRows(ws string, b Board) []journalRow {
	cards := map[string]Card{}
	for _, c := range a.store.cards(ws, b.ID) {
		cards[c.ID] = c
	}
	byID := map[string]map[string]Entry{}
	refs := a.tl.journal(ws, b.ID)
	rows := make([]journalRow, 0, len(refs))
	for _, ref := range refs {
		c, ok := cards[ref.Card]
		if !ok {
			continue
		}
		entries, ok := byID[ref.Card]
		if !ok {
			entries = map[string]Entry{}
			for _, e := range a.tl.list(ws, ref.Card, 0, a.tl.count(ws, ref.Card)) {
				entries[e.ID] = e
			}
			byID[ref.Card] = entries
		}
		if e, ok := entries[ref.Entry]; ok {
			rows = append(rows, journalRow{card: c, e: e})
		}
	}
	for _, r := range a.journalQuestions(ws, cards) {
		at := len(rows)
		for at > 0 && rows[at-1].e.At.After(r.e.At) {
			at--
		}
		rows = slices.Insert(rows, at, r)
	}
	return rows
}

func (a *app) journalQuestions(ws string, cards map[string]Card) []journalRow {
	var rows []journalRow
	for id, c := range cards {
		for _, r := range a.store.requestsOf(ws, id) {
			if r.Kind == requestQuestion && r.Ask != "" {
				rows = append(rows, journalRow{card: c, e: Entry{ID: r.ID, At: r.Created, By: r.From, Kind: entryQuestion, Step: r.Step, Text: r.Ask}})
			}
		}
	}
	slices.SortFunc(rows, func(x, y journalRow) int {
		return cmp.Or(x.e.At.Compare(y.e.At), strings.Compare(x.e.ID, y.e.ID))
	})
	return rows
}

func (s scene) filterNode(id string, f journalFilter, rows []journalRow) sdui.Node {
	agents := []sdui.Option{{Value: filterAll, Label: "All agents"}, {Value: agentUser, Label: titleCase(s.waiter().name())}}
	seen := map[string]bool{}
	var named []sdui.Option
	for _, r := range rows {
		if kind, ref, err := ParseAddress(string(r.e.By)); err == nil && kind == addrAgent && !seen[ref] {
			seen[ref] = true
			named = append(named, sdui.Option{Value: ref, Label: s.whoName(s.ws, r.e.By)})
		}
	}
	if f.Agent != "" && f.Agent != agentUser && !seen[f.Agent] {
		named = append(named, sdui.Option{Value: f.Agent, Label: s.whoName(s.ws, agentAddress(f.Agent))})
	}
	slices.SortFunc(named, func(x, y sdui.Option) int {
		return cmp.Or(strings.Compare(x.Label, y.Label), strings.Compare(x.Value, y.Value))
	})
	agents = append(agents, named...)

	cards := []sdui.Option{{Value: filterAll, Label: "All cards"}}
	list := s.store.cards(s.ws, s.b.ID)
	slices.SortFunc(list, func(x, y Card) int { return cmp.Compare(y.Number, x.Number) })
	for i, c := range list {
		if i < maxCardOptions || c.ID == f.Card {
			cards = append(cards, sdui.Option{Value: c.ID, Label: "#" + strconv.Itoa(c.Number) + " " + c.Title})
		}
	}

	shown := f.shown()
	events := make([]sdui.Item, 0, len(journalEvents))
	for _, o := range journalEvents {
		row := sdui.Item{ID: showEvent + o.Value, Label: o.Label, Icon: "square"}
		if slices.Contains(shown, o.Value) {
			row.Icon, row.Tone = "checkmark.square.fill", toneAccent
		}
		events = append(events, row)
	}
	pick := func(title, node string, options []sdui.Option, value, action string) sdui.Node {
		return section(sdui.StrongText(title), sdui.WithAction(sdui.Select(id+"/"+node, options, value), action))
	}
	var nodes []sdui.Node
	if f.View != viewHistory {
		nodes = append(nodes, section(sdui.StrongText("Events"), sdui.WithAction(sdui.List(id+"/events", events, ""), actionJournalKind)))
	}
	nodes = append(nodes,
		pick("Agent", "agent", agents, cmp.Or(f.Agent, filterAll), actionJournalAgent),
		pick("Card", "card", cards, cmp.Or(f.Card, filterAll), actionJournalCard),
	)
	if !s.watches() && f.Card == "" {
		nodes = append(nodes, periodPick(id, f))
	}
	if f.scope().narrowed() {
		nodes = append(nodes, onTap(sdui.Button(id+clearSuffix, "Clear the filter", ""), f.cleared().place(s.b.ID).act(sdui.DoReplace)))
	}
	return sdui.WithGap(sdui.VStack(nodes...), formGap)
}

func periodPick(id string, f journalFilter) sdui.Node {
	options := make([]sdui.Option, 0, len(historyPeriods))
	for _, p := range historyPeriods {
		options = append(options, sdui.Option{Value: p.id, Label: p.label})
	}
	return section(sdui.StrongText("Period"), sdui.WithAction(sdui.Select(id+"/period", options, periodOf(f.Period).id), actionJournalPeriod))
}

var journalActs = map[string]sceneAct{
	actionJournalAgent: scene.pickFilter, actionJournalCard: scene.pickFilter, actionJournalKind: scene.pickFilter, actionJournalPeriod: scene.pickFilter,
	actionEntry: scene.openLine,
	actionKey:   scene.journalKey,
}

func (s scene) turnTo(f journalFilter) *sdui.Nav { return navInstead(f.place(s.b.ID)) }

func (s scene) pickFilter(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	value, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	if ev.Action == actionJournalPeriod && !knownPeriod(value) {
		return nil, errPeriod
	}
	return s.turnTo(s.filter().with(ev.Action, value)), nil
}

func (s scene) journalKey(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	combo, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	f := s.filter()
	history := f.View == viewHistory
	switch {
	case combo == "f" && !history && !f.onlyPosts():
		return s.turnTo(f.turnPosts()), nil
	case combo == "h" && !history:
		return s.turnTo(f.seen(viewHistory)), nil
	case combo == "p" && !s.watches():
		return s.turnTo(f.with(actionJournalPeriod, periodOf(f.Period).next())), nil
	case combo == "t" && s.showsSpend(f):
		return navTo(f.seen(viewSpend).place(s.b.ID)), nil
	case combo == sdui.KeyEsc && !history:
		return s.viewNav(boardPage(s.b.ID))
	case history && (combo == "h" || combo == sdui.KeyEsc):
		return s.turnTo(f.seen("")), nil
	}
	return s.viewKey(combo)
}

// openLine opens the card of a row, or the session of a retro. The last row shows older cards.
func (s scene) openLine(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	entry, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	if entry == olderSuffix {
		f := s.filter()
		f.More++
		return s.turnTo(f), nil
	}
	s.loadJournal(ctx)
	rows := s.journalRows(s.ws, s.b)
	i := slices.IndexFunc(rows, func(r journalRow) bool { return r.e.ID == entry })
	if i < 0 {
		return nil, pluginsdk.ErrGone
	}
	r := rows[i]
	if r.e.Kind != entryRetro || r.e.Run == "" || s.watches() {
		return s.goTo(s.cardTarget(s.ws, r.card.ID))
	}
	return s.sessionOf(r.e.Run)
}

func (a *app) sessionOf(run string) (*sdui.Nav, error) {
	link, ok := a.exec.TranscriptLink(run)
	if !ok || link.Session == "" {
		return nil, errors.New(transcriptGone)
	}
	return navTo(place{screenSession, sdui.Params{"session": link.Session}}), nil
}
