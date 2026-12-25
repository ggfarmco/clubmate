package main

import (
	"cmp"
	"context"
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
	formFiltered  = "filtered"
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
	View   string
	Open   bool
	More   int
}

type journalRow struct {
	card Card
	e    Entry
}

func journalPage(board string, f journalFilter) string {
	q := url.Values{}
	events := strings.Join(f.shown(), ",")
	if events == strings.Join(usualEvents, ",") {
		events = ""
	}
	for key, value := range map[string]string{"agent": f.Agent, "card": f.Card, "events": events, "view": f.View} {
		if value != "" {
			q.Set(key, value)
		}
	}
	if f.Open {
		q.Set("filter", "1")
	}
	if f.More > 0 {
		q.Set("more", strconv.Itoa(f.More))
	}
	id := kindJournal + ":" + board
	if enc := q.Encode(); enc != "" {
		id += "?" + enc
	}
	return id
}

func journalFilterOf(q url.Values) journalFilter {
	f := journalFilter{Agent: q.Get("agent"), Card: q.Get("card"), View: q.Get("view"), Open: q.Get("filter") == "1"}
	if f.View == formFilter {
		f.View, f.Open = "", true
	}
	if kind := q.Get("kind"); kind != "" {
		f = f.with(actionJournalKind, kind)
	}
	if list := q.Get("events"); list != "" {
		f.Events = strings.Split(list, ",")
	}
	more, _ := strconv.Atoi(q.Get("more"))
	f.More = max(more, 0)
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
	out := journalFilter{View: f.View}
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

func (a *app) journalAt(ws, id string, q url.Values, mac bool) (journalFilter, bool) {
	f := journalFilterOf(q)
	if !mac {
		return f, f.Open
	}
	kept := a.form(ws, id)
	if kept.Kind == formFilter || kept.Kind == formFiltered {
		_, ref := pageOf(kept.Note)
		_, q = pageQuery(ref)
		f = journalFilterOf(q)
	}
	return f, kept.Kind == formFilter
}

func (a *app) turnJournal(ws, id, board string, f journalFilter, open, mac bool) (any, error) {
	f.Open = open && !mac
	target := journalPage(board, f)
	if len(target) > maxPageIDBytes {
		return nil, fmt.Errorf("invalid_params: the filter is longer than %d bytes", maxPageIDBytes)
	}
	if !mac {
		return replacePage(target), nil
	}
	kind := formFiltered
	if open {
		kind = formFilter
	}
	a.setForm(ws, id, pageForm{Kind: kind, Note: target})
	return nil, nil
}

func (a *app) turnHistory(ws, id, board string, f journalFilter, on, mac bool) (any, error) {
	f.View = ""
	if on {
		f.View = viewHistory
	}
	return a.turnJournal(ws, id, board, f, false, mac)
}

func (a *app) prepareJournal(ctx context.Context, ws, board string) {
	if _, ok := a.store.board(ws, board); !ok {
		return
	}
	cards := a.store.cards(ws, board)
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	logUI("load the journal of "+board, a.tl.loadJournal(ctx, ws, board, ids))
}

func (a *app) journalView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok || len(id) > maxPageIDBytes {
		return sdui.Empty(textGone)
	}
	f, open := a.journalAt(ws, id, q, mac)
	all := a.journalRows(ws, b)
	period := a.store.period(ws)
	lines, cards := f.lines(all, a.periodCut(period, f))
	drawn := sdui.Node{}
	if f.View == viewHistory {
		drawn, cards = a.cardPaths(ws, id, b, f, all)
	}
	counts := []string{countNoun(cards, "card")}
	if f.Card == "" && !a.watches() {
		counts = append(counts, lowerFirst(period.label))
	}
	counts = append(counts, a.filterWords(ws, f.scope())...)

	filter := func() sdui.Node { return a.filterNode(ws, b.ID, id, f, all) }
	narrow := sdui.WithVariant(sdui.WithAction(sdui.Button(id+filterSuffix, "Filter", "line.3.horizontal.decrease"), actionEntry), sdui.VariantSecondary)
	narrow = dialogButton(narrow, mac, open, func() sdui.Node { return sdui.Form(id+"/form/filter", filter()) })
	history := sdui.WithAction(sdui.Button(id+historySuffix, "History", "clock"), actionEntry)
	if f.View == viewHistory {
		history = sdui.WithAction(sdui.Button(id+rowsSuffix, "Show the cards", "list.bullet"), actionEntry)
	}
	buttons := []sdui.Node{history, narrow}
	spends := f.View == viewHistory && !a.watches()
	if spends {
		buttons = append([]sdui.Node{sdui.WithAction(sdui.Button(id+spendButton, nameSpend, "dollarsign.circle"), actionEntry)}, buttons...)
	}
	body := []sdui.Node{pageHeading(nameJournal, joinRow(counts...), mac, buttons...)}
	if open && !mac {
		body = append(body, filter())
	}
	pressed := mac && f.View != viewHistory
	switch {
	case f.View == viewHistory && cards > 0:
		body = append(body, drawn)
	case f.View == viewHistory && !f.scope().narrowed():
		body = append(body, sdui.Empty(period.empty))
	case (f.View == viewHistory || len(lines) == 0) && (f.scope().narrowed() || len(all) > 0):
		body = append(body, sdui.Empty("Nothing here with this filter and period"))
	case len(lines) == 0:
		body = append(body, sdui.Empty("No card has moved yet"))
	default:
		list := sdui.WithAction(sdui.List(id+"/lines", a.journalItems(ws, b, f, lines, mac), ""), actionEntry)
		if pressed {
			list = list.WithFocus(a.cursor(ws, id)).WithKeyCursor()
		}
		body = append(body, list)
	}
	keys := journalActions(journalKeyFacts{Board: b.ID, Mac: mac, Rows: pressed && len(lines) > 0, Posts: f.showsPosts(), OnlyPosts: f.onlyPosts(), History: f.View == viewHistory, Spend: spends})
	return pageKeys(id, keys, sdui.VStack(append(a.boardHeader(ws, id, b, sdui.HeaderProps{}), asideBody(body...))...))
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

func (a *app) filterNode(ws, board, id string, f journalFilter, rows []journalRow) sdui.Node {
	agents := []sdui.Option{{Value: filterAll, Label: "All agents"}, {Value: agentUser, Label: titleCase(a.waiter().name())}}
	seen := map[string]bool{}
	var named []sdui.Option
	for _, r := range rows {
		if kind, ref, err := ParseAddress(string(r.e.By)); err == nil && kind == addrAgent && !seen[ref] {
			seen[ref] = true
			named = append(named, sdui.Option{Value: ref, Label: a.whoName(ws, r.e.By)})
		}
	}
	if f.Agent != "" && f.Agent != agentUser && !seen[f.Agent] {
		named = append(named, sdui.Option{Value: f.Agent, Label: a.whoName(ws, agentAddress(f.Agent))})
	}
	slices.SortFunc(named, func(x, y sdui.Option) int {
		return cmp.Or(strings.Compare(x.Label, y.Label), strings.Compare(x.Value, y.Value))
	})
	agents = append(agents, named...)

	cards := []sdui.Option{{Value: filterAll, Label: "All cards"}}
	list := a.store.cards(ws, board)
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
	if !a.watches() && f.Card == "" {
		nodes = append(nodes, a.periodPick(ws, id))
	}
	if f.scope().narrowed() {
		nodes = append(nodes, sdui.WithAction(sdui.Button(id+clearSuffix, "Clear the filter", ""), actionEntry))
	}
	return sdui.WithGap(sdui.VStack(nodes...), formGap)
}

func (a *app) periodPick(ws, id string) sdui.Node {
	options := make([]sdui.Option, 0, len(historyPeriods))
	for _, p := range historyPeriods {
		options = append(options, sdui.Option{Value: p.id, Label: p.label})
	}
	return section(sdui.StrongText("Period"), sdui.WithAction(sdui.Select(id+"/period", options, a.store.period(ws).id), actionJournalPeriod))
}

func (a *app) journalAct(ctx context.Context, ev pluginsdk.UIEvent, ref string, mac bool) (any, error) {
	ws, id := ev.WorkspaceID, kindJournal+":"+ref
	base, q := pageQuery(ref)
	f, open := a.journalAt(ws, id, q, mac)
	turn := func(next journalFilter, open bool) (any, error) { return a.turnJournal(ws, id, base, next, open, mac) }
	value, err := stringValue(ev.Value)
	switch ev.Action {
	case actionKey:
		return a.journalKey(ctx, ev, id, base, value, f, open, mac)
	case actionJournalPeriod:
		if err != nil {
			return nil, err
		}
		return nil, a.store.setPeriod(ctx, ws, value)
	case actionJournalAgent, actionJournalCard, actionJournalKind:
		if err != nil {
			return nil, err
		}
		return turn(f.with(ev.Action, value), open)
	case actionEntry:
		switch ev.NodeID {
		case id + filterSuffix:
			if shutsDialog(ev) {
				out, err := turn(f, false)
				if err != nil || !mac {
					return out, err
				}
				return nil, a.focusKeys(ctx, ws, id)
			}
			return turn(f, mac || !open)
		case id + clearSuffix:
			return turn(f.cleared(), open)
		case id + historySuffix, id + rowsSuffix:
			return a.turnHistory(ws, id, base, f, ev.NodeID == id+historySuffix, mac)
		case id + spendButton:
			return a.show(ctx, ws, spendPage(base, f.Card), mac)
		}
		if err != nil {
			return nil, err
		}
		return a.openJournalRow(ctx, ev, id, base, value, f, open, mac)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) openJournalRow(ctx context.Context, ev pluginsdk.UIEvent, id, board, row string, f journalFilter, open, mac bool) (any, error) {
	if row == olderSuffix {
		f.More++
		return a.turnJournal(ev.WorkspaceID, id, board, f, open, mac)
	}
	if mac {
		a.moveCursor(ev.WorkspaceID, id, func(string) string { return row })
	}
	return a.openJournalLine(ctx, ev, board, row, mac)
}

func (a *app) journalKey(ctx context.Context, ev pluginsdk.UIEvent, id, board, combo string, f journalFilter, open, mac bool) (any, error) {
	ws := ev.WorkspaceID
	stops := func() []string {
		b, ok := a.store.board(ws, board)
		if !ok || f.View == viewHistory {
			return nil
		}
		lines, _ := f.lines(a.journalRows(ws, b), a.periodCut(a.store.period(ws), f))
		most := journalLines * (f.More + 1)
		var out []string
		for _, r := range lines[:min(len(lines), most)] {
			out = append(out, r.e.ID)
		}
		if len(lines) > most {
			out = append(out, olderSuffix)
		}
		return out
	}
	if down, ok := stepsDown(combo); ok {
		rows := stops()
		a.moveCursor(ws, id, func(at string) string { return nextStop(rows, at, down) })
		return nil, nil
	}
	switch combo {
	case keyReturn:
		if at := a.cursor(ws, id); slices.Contains(stops(), at) {
			return a.openJournalRow(ctx, ev, id, board, at, f, open, mac)
		}
	case "f":
		if f.View == viewHistory || f.onlyPosts() {
			return nil, nil
		}
		return a.turnJournal(ws, id, board, f.turnPosts(), open, mac)
	case "h":
		return a.turnHistory(ws, id, board, f, f.View != viewHistory, mac)
	case "p":
		return nil, a.store.setPeriod(ctx, ws, a.store.period(ws).next())
	case "t":
		if f.View == viewHistory && !a.watches() {
			return a.show(ctx, ws, spendPage(board, f.Card), mac)
		}
	case "cmd+n":
		return a.show(ctx, ws, pageIdea, mac)
	case "esc":
		if f.View == viewHistory {
			return a.turnHistory(ws, id, board, f, false, mac)
		}
		if mac {
			return a.show(ctx, ws, boardPage(board), mac)
		}
	}
	return nil, nil
}

func (a *app) openJournalLine(ctx context.Context, ev pluginsdk.UIEvent, board, entry string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, ok := a.store.board(ws, board)
	if !ok {
		return nil, errBoardNotFound
	}
	rows := a.journalRows(ws, b)
	i := slices.IndexFunc(rows, func(r journalRow) bool { return r.e.ID == entry })
	if i < 0 {
		return nil, nil
	}
	r := rows[i]
	if r.e.Kind == entryRetro && r.e.Run != "" {
		return a.openEntry(ctx, ev, r.card, entry, mac)
	}
	return a.show(ctx, ws, cardPage(r.card.ID), mac)
}
