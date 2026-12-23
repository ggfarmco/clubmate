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

	journalLines   = 100
	maxPageIDBytes = 256
	maxCardOptions = 200
	filterAll      = "all"
	filterMain     = "main"
	agentUser      = "user"
)

var journalKinds = []sdui.Option{
	{Value: filterAll, Label: "All kinds"},
	{Value: entryPost, Label: "Posts"},
	{Value: entryMove, Label: "Moves"},
	{Value: "back", Label: "Back moves"},
	{Value: entryVerdict, Label: "Verdicts"},
	{Value: entryRetro, Label: "Retros"},
	{Value: entryMark, Label: "Marks"},
	{Value: entryQuestion, Label: "Questions"},
}

type journalFilter struct {
	Agent  string
	Card   string
	Kind   string
	Before int
}

type journalRow struct {
	pos  int
	card Card
	e    Entry
}

func journalPage(board string, f journalFilter) string {
	q := url.Values{}
	for key, value := range map[string]string{"agent": f.Agent, "card": f.Card, "kind": f.Kind} {
		if value != "" {
			q.Set(key, value)
		}
	}
	if f.Before > 0 {
		q.Set("before", strconv.Itoa(f.Before))
	}
	id := kindJournal + ":" + board
	if enc := q.Encode(); enc != "" {
		id += "?" + enc
	}
	return id
}

func journalFilterOf(q url.Values) journalFilter {
	f := journalFilter{Agent: q.Get("agent"), Card: q.Get("card")}
	if kind := q.Get("kind"); slices.ContainsFunc(journalKinds, func(o sdui.Option) bool { return o.Value == kind }) {
		f.Kind = kind
	}
	f.Before, _ = strconv.Atoi(q.Get("before"))
	return f
}

func (f journalFilter) matches(r journalRow) bool {
	if f.Card != "" && r.card.ID != f.Card {
		return false
	}
	switch f.Kind {
	case "":
		if r.e.Kind == entryPost || r.e.Kind == entryRetro || quietEntry(r.e) {
			return false
		}
	case filterAll:
	case "back":
		if r.e.Kind != entryMove || !r.e.Back {
			return false
		}
	default:
		if r.e.Kind != f.Kind {
			return false
		}
	}
	switch f.Agent {
	case "":
		return true
	case agentUser:
		return isHuman(r.e.By)
	}
	return r.e.By == agentAddress(f.Agent)
}

func (f journalFilter) with(field, value string) journalFilter {
	if value == filterAll && field != actionJournalKind || value == filterMain {
		value = ""
	}
	switch field {
	case actionJournalAgent:
		f.Agent = value
	case actionJournalCard:
		f.Card = value
	case actionJournalKind:
		f.Kind = value
	}
	f.Before = 0
	return f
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
	f := journalFilterOf(q)
	rows := a.journalRows(ws, b)
	since := a.journalSince(ws, f, rows)
	var lines []journalRow
	total, posts, retros := 0, 0, 0
	more := false
	for _, r := range slices.Backward(rows) {
		if !f.matches(r) {
			if f.Kind == "" && f.with(actionJournalKind, filterAll).matches(r) {
				if r.e.Kind == entryRetro {
					retros++
				} else if r.e.Kind != entryVerdict {
					posts++
				}
			}
			continue
		}
		total++
		switch {
		case f.Before > 0 && r.pos >= f.Before:
		case len(lines) > 0 && r.pos == lines[len(lines)-1].pos, len(lines) < journalLines && !r.e.At.Before(since):
			lines = append(lines, r)
		default:
			more = true
		}
	}
	page := kindJournal + ":" + b.ID
	items := make([]sdui.Item, 0, 2*len(lines)+1)
	day, card := "", ""
	for _, r := range lines {
		if s := a.daySection(r.e); s.Label != day {
			day, card = s.Label, ""
			items = append(items, s)
		}
		if r.card.ID != card {
			card = r.card.ID
			items = append(items, cardHeading(r.e, r.card))
		}
		items = append(items, a.eventRow(ws, b, r.e))
	}
	if more && len(lines) > 0 {
		earlier := journalPage(b.ID, journalFilter{Agent: f.Agent, Card: f.Card, Kind: f.Kind, Before: lines[len(lines)-1].pos})
		items = append(items, sdui.Item{ID: earlier, Label: "Show earlier", Icon: "arrow.down", Activity: pageActivity(earlier)})
	}
	meta := entriesText(total)
	if all := total + posts + retros; len(lines) < all {
		meta = fmt.Sprintf("%d of %s", len(lines), entriesText(all))
	}
	if !since.IsZero() {
		meta += " · since you left " + since.In(time.Local).Format(entryLayout)
	}
	body := sdui.WithAction(sdui.List(page+"/lines", items, ""), actionEntry)
	if len(lines) == 0 {
		body = sdui.Empty("Nothing in the journal yet")
		if posts+retros > 0 || f != (journalFilter{}) {
			body = sdui.Empty("Nothing matches these filters")
		}
	}
	controls := []sdui.Node{a.journalControls(ws, b.ID, page, f, rows)}
	if note := hiddenNote(f, posts, retros, mac); note != "" {
		if mac {
			controls = []sdui.Node{sdui.HStack(controls[0], sdui.Spacer(), sdui.MutedText(note))}
		} else {
			controls = append(controls, sdui.MutedText(note))
		}
	}
	paths, drawn := a.cardPaths(ws, page, b, f, rows)
	line := journalKeyLine(f)
	if drawn {
		body = sdui.VStack(paths, body)
		line = historyKeyLine(line)
	}
	return pageKeys(page, journalKeys, line, sdui.VStack(boardHeader(b, meta), boardViews(b, page), sdui.WithInset(sdui.WithGap(sdui.VStack(controls...), 6), sdui.InsetPage), sdui.Scroll(body)))
}

func (a *app) journalSince(ws string, f journalFilter, rows []journalRow) time.Time {
	since := a.store.awayOf(ws).Since
	if f.Agent != "" || f.Card != "" || f.Before > 0 || f.Kind != "" && f.Kind != filterAll {
		return time.Time{}
	}
	if !slices.ContainsFunc(rows, func(r journalRow) bool { return f.matches(r) && !r.e.At.Before(since) }) {
		return time.Time{}
	}
	return since
}

func hiddenNote(f journalFilter, posts, retros int, mac bool) string {
	hint := func(text string) string {
		if mac {
			return " · " + text
		}
		return ""
	}
	switch {
	case f.Kind == filterAll:
		return "posts shown" + hint("F hides them")
	case f.Kind != "" || posts+retros == 0:
		return ""
	}
	var parts []string
	if posts > 0 {
		parts = append(parts, countNoun(posts, "post"))
	}
	if retros > 0 {
		parts = append(parts, countNoun(retros, "retro"))
	}
	return strings.Join(parts, " and ") + " hidden" + hint("F shows them")
}

func journalKeyLine(f journalFilter) string {
	toggle := "F show posts"
	if f.Kind != "" {
		toggle = "F hide posts"
	}
	return toggle + " · ↩ open the card · ⌘N new card or idea · Esc board"
}

func historyKeyLine(line string) string {
	return strings.Replace(line, " posts", " posts · H history · P period", 1)
}

var journalKeys = []string{"f", "p", "shift+b", "shift+t", "shift+w", "shift+j", "cmd+n", "esc"}

func entriesText(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return strconv.Itoa(n) + " entries"
}

func (a *app) journalRows(ws string, b Board) []journalRow {
	cards := map[string]Card{}
	for _, c := range a.store.cards(ws, b.ID) {
		cards[c.ID] = c
	}
	byID := map[string]map[string]Entry{}
	refs := a.tl.journal(ws, b.ID)
	rows := make([]journalRow, 0, len(refs))
	for pos, ref := range refs {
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
			rows = append(rows, journalRow{pos: pos, card: c, e: e})
		}
	}
	for _, r := range a.journalQuestions(ws, cards) {
		at := len(rows)
		for at > 0 && rows[at-1].e.At.After(r.e.At) {
			at--
		}
		if at > 0 {
			r.pos = rows[at-1].pos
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

func (a *app) journalControls(ws, board, page string, f journalFilter, rows []journalRow) sdui.Node {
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

	kinds := append([]sdui.Option{{Value: filterMain, Label: "Moves, decisions, landings, questions"}}, journalKinds...)
	pick := func(id string, options []sdui.Option, value, action string) sdui.Node {
		return sdui.WithAction(sdui.Select(page+"/"+id, options, value), action)
	}
	return sdui.HStack(
		pick("agent", agents, cmp.Or(f.Agent, filterAll), actionJournalAgent),
		pick("card", cards, cmp.Or(f.Card, filterAll), actionJournalCard),
		pick("kind", kinds, cmp.Or(f.Kind, filterMain), actionJournalKind),
	)
}

func (a *app) journalAct(ctx context.Context, ev pluginsdk.UIEvent, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	switch ev.Action {
	case actionKey:
		combo, _ := stringValue(ev.Value)
		switch combo {
		case "f":
			f := journalFilterOf(q)
			f.Before = 0
			if f.Kind == "" {
				f.Kind = filterAll
			} else {
				f.Kind = ""
			}
			return a.show(ctx, ws, journalPage(base, f), mac)
		case "p":
			return nil, a.store.setPeriod(ctx, ws, a.store.period(ws).next())
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc":
			if mac {
				return a.show(ctx, ws, boardPage(base), mac)
			}
		}
		return nil, nil
	case actionJournalPeriod:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return nil, a.store.setPeriod(ctx, ws, value)
	case actionJournalAgent, actionJournalCard, actionJournalKind:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		target := journalPage(base, journalFilterOf(q).with(ev.Action, value))
		if len(target) > maxPageIDBytes {
			return nil, fmt.Errorf("invalid_params: the filter is longer than %d bytes", maxPageIDBytes)
		}
		return a.show(ctx, ws, target, mac)
	case actionEntry:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(value, kindJournal+":") {
			return a.show(ctx, ws, value, mac)
		}
		return a.openJournalLine(ctx, ev, base, value, mac)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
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
