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
	agentUser      = "user"
)

var journalKinds = []sdui.Option{
	{Value: entryPost, Label: "Posts"},
	{Value: entryMove, Label: "Moves"},
	{Value: "back", Label: "Back moves"},
	{Value: entryVerdict, Label: "Verdicts"},
	{Value: entryRetro, Label: "Retros"},
	{Value: entryMark, Label: "Marks"},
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
		kind, _, err := ParseAddress(string(r.e.By))
		return err == nil && kind == addrUser
	}
	return r.e.By == agentAddress(f.Agent)
}

func (f journalFilter) with(field, value string) journalFilter {
	if value == filterAll {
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

func (a *app) journalView(ws, id, ref string) sdui.Node {
	base, q := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok || len(id) > maxPageIDBytes {
		return sdui.Empty(textGone)
	}
	f := journalFilterOf(q)
	rows := a.journalRows(ws, b)
	var lines []journalRow
	total := 0
	more := false
	for _, r := range slices.Backward(rows) {
		if !f.matches(r) {
			continue
		}
		total++
		switch {
		case f.Before > 0 && r.pos >= f.Before:
		case len(lines) < journalLines:
			lines = append(lines, r)
		default:
			more = true
		}
	}
	page := kindJournal + ":" + b.ID
	items := make([]sdui.Item, 0, len(lines)+1)
	if more {
		earlier := journalPage(b.ID, journalFilter{Agent: f.Agent, Card: f.Card, Kind: f.Kind, Before: lines[len(lines)-1].pos})
		items = append(items, sdui.Item{ID: earlier, Label: "Show earlier", Icon: "arrow.up", Activity: pageActivity(earlier)})
	}
	for _, r := range lines {
		item := sdui.Item{ID: r.e.ID, Label: a.journalLine(ws, b, r), Caption: r.e.At.In(time.Local).Format(entryLayout), Icon: entryIcon(r.e)}
		if r.e.Run != "" && r.e.Kind == entryRetro {
			item.Detail = "transcript"
		}
		items = append(items, item)
	}
	header := sdui.Header("Journal · "+b.Title, sdui.HeaderProps{Icon: "book", Meta: entriesText(total)})
	body := sdui.WithAction(sdui.List(page+"/lines", items, ""), actionEntry)
	if len(lines) == 0 {
		body = sdui.Empty("Nothing in the journal yet")
		if f != (journalFilter{}) {
			body = sdui.Empty("Nothing matches these filters")
		}
	}
	return pageKeys(page, journalKeys, journalKeyLine, sdui.VStack(header, boardViews(b, page), a.journalControls(ws, b.ID, page, f, rows), body))
}

const journalKeyLine = "↩ open the card · ⇧B board · Esc board · ⌘N new card or idea"

var journalKeys = []string{"shift+b", "shift+t", "shift+h", "shift+j", "cmd+n", "esc"}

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
	return rows
}

func (a *app) journalLine(ws string, b Board, r journalRow) string {
	who := a.whoName(ws, r.e.By)
	if kind, _, _ := ParseAddress(string(r.e.By)); kind == addrSession && r.e.From != "" {
		who = "from " + r.e.From
	}
	return fmt.Sprintf("#%d %s · %s · %s", r.card.Number, r.card.Title, who, journalWhat(b, r.e))
}

func journalWhat(b Board, e Entry) string {
	step := func(id string) string {
		s, ok := stepOf(b, id)
		if !ok {
			return id
		}
		return roleTitle(b, s)
	}
	var what string
	switch e.Kind {
	case entryMove:
		what = "moved it to " + step(e.To)
		if e.Back {
			what = "↺ sent it back to " + step(e.To)
		}
	case entryVerdict:
		what = e.Text + " at " + step(e.Step)
		if e.To != "" {
			what += " → " + step(e.To)
		}
	case entryMark:
		what = step(e.Step) + " · " + e.Text
	case entryRetro:
		what = "retro · " + e.Text
	default:
		what = e.Text
	}
	if e.Why != "" {
		what += " · " + e.Why
	}
	return what
}

func (a *app) journalControls(ws, board, page string, f journalFilter, rows []journalRow) sdui.Node {
	agents := []sdui.Option{{Value: filterAll, Label: "All agents"}, {Value: agentUser, Label: "You"}}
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

	kinds := append([]sdui.Option{{Value: filterAll, Label: "All kinds"}}, journalKinds...)
	pick := func(id string, options []sdui.Option, value, action string) sdui.Node {
		return sdui.WithAction(sdui.Select(page+"/"+id, options, cmp.Or(value, filterAll)), action)
	}
	return sdui.HStack(
		pick("agent", agents, f.Agent, actionJournalAgent),
		pick("card", cards, f.Card, actionJournalCard),
		pick("kind", kinds, f.Kind, actionJournalKind),
	)
}

func (a *app) journalAct(ctx context.Context, ev pluginsdk.UIEvent, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	switch ev.Action {
	case actionKey:
		combo, _ := stringValue(ev.Value)
		switch combo {
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc":
			if mac {
				return a.show(ctx, ws, boardPage(base), mac)
			}
		}
		return nil, nil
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
