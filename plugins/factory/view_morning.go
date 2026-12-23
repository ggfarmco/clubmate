package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionMorningRow = "morningRow"
	actionGiveBack   = "giveBack"
	actionMarkRead   = "markRead"
	actionMoreRounds = "moreRounds"
	actionByHand     = "byHand"
	actionToAnalyst  = "toAnalyst"
	actionWontDo     = "wontDo"
	actionOpenRevert = "openRevert"
	actionOpenPart   = "openPart"
	actionAway       = "away"
	actionSeeDiff    = "seeDiff"
	actionOpenAway   = "openAway"

	formPick = "pick"

	groupWaits   = "waits"
	groupBroken  = "broken"
	groupSettled = "settled"
	groupLanded  = "landed"
	atParam      = "at"

	titleBroken = "Stuck"
)

const (
	rowActionPrefix = "act/"
	awayKeyHints    = "⇧A I'm away · ⌘N new card or idea · Esc back"
	awayKeyLine     = "⇧A I'm away · Esc back"

	labelAnswer       = "Answer"
	labelApprove      = "Open to approve"
	labelApproveShort = "Approve"
	labelOpen         = "Open"

	awayPageLine = "What broke, was decided without you or landed in main is on one page in Agents."
)

type rowAction struct {
	action  string
	label   string
	icon    string
	caption string
}

type morningRow struct {
	group string
	line  CardLine
}

func (a *app) morningView(ws, id string) sdui.Node {
	m := a.morning(ws)
	awayOn := a.store.awayOf(ws).On
	awayLabel := "I'm away"
	if awayOn {
		awayLabel = "I'm back"
	}
	header := sdui.Header("Morning", sdui.HeaderProps{Icon: "sun.horizon", Large: true},
		sdui.WithAction(sdui.Button(id+"/away", awayLabel, "moon"), actionAway))
	body := []sdui.Node{header, sdui.MutedText(awayLine(m, awayOn))}
	rows := morningRows(m)
	picked, _ := a.pickedRow(ws, id, rows)
	if len(rows) == 0 {
		body = append(body, sdui.Empty("Nothing here"))
	} else {
		list := sdui.WithAction(sdui.List(id+"/cards", a.morningItems(ws, m, picked), ""), actionMorningRow)
		if picked.line.Card != "" {
			list = list.WithFocus(rowID(picked))
		}
		body = append(body, sdui.WithPickLocal(list))
	}
	for _, l := range m.LimitStood {
		body = append(body, sdui.MutedText(limitLine(l)))
	}
	return sdui.VStack(sdui.Scroll(sdui.VStack(body...)))
}

func morningRows(m Morning) []morningRow {
	var rows []morningRow
	add := func(g string, lines []CardLine) {
		for _, l := range lines {
			rows = append(rows, morningRow{group: g, line: l})
		}
	}
	add(groupWaits, m.WaitsForYou)
	add(groupBroken, m.Broken)
	add(groupSettled, m.Settled)
	add(groupLanded, m.Landed)
	return rows
}

func (a *app) morningItems(ws string, m Morning, picked morningRow) []sdui.Item {
	var items []sdui.Item
	section := func(g, title string, lines []CardLine) {
		if len(lines) == 0 {
			return
		}
		items = append(items, sdui.Item{ID: "section/" + g, Label: title, Detail: strconv.Itoa(len(lines)), Section: true})
		for _, l := range lines {
			r := morningRow{group: g, line: l}
			items = append(items, a.morningItem(ws, r))
			if picked.line.Card != "" && rowID(r) == rowID(picked) {
				items = append(items, a.actionItems(ws, r)...)
			}
		}
	}
	section(groupWaits, "Waits for you", m.WaitsForYou)
	section(groupBroken, titleBroken, m.Broken)
	section(groupSettled, "Decided for you", m.Settled)
	section(groupLanded, "Landed while you were away", m.Landed)
	return items
}

func (a *app) morningItem(ws string, r morningRow) sdui.Item {
	l := r.line
	item := sdui.Item{ID: rowID(r), Label: "#" + strconv.Itoa(l.Number) + " " + l.Title, Detail: l.Board, Icon: "rectangle.portrait"}
	at := l.Since.In(time.Local).Format(clockLayout)
	switch r.group {
	case groupWaits:
		target := a.cardTarget(ws, l.Card)
		item.Activity = pageActivity(target)
		item.Icon, item.Tone = "exclamationmark.circle", "warning"
		item.Caption, item.Badge = l.Text, labelOpen
		if c, ok := a.store.card(ws, l.Card); ok && l.Part == "" {
			item.Caption = a.needCaption(ws, c, "", "")
			item.Badge, item.Icon = a.needAction(ws, c)
		}
	case groupBroken:
		item.Icon, item.Tone = "exclamationmark.triangle", "danger"
		item.Caption = l.Text
	case groupSettled:
		item.Icon = "checkmark.seal"
		item.Caption = at + " · " + l.Text
	case groupLanded:
		item.Icon = "arrow.triangle.merge"
		item.Caption = at + " · " + l.Text + " · final gate: none, checks passed"
	}
	return item
}

func (a *app) rowActions(ws string, r morningRow) []rowAction {
	switch r.group {
	case groupBroken:
		if r.line.Part != "" {
			return []rowAction{{actionOpenPart, "Open the part", "rectangle.portrait", "Its page says what you can do"}}
		}
		again := "More rounds"
		if c, ok := a.store.card(ws, r.line.Card); ok && stuckOnPR(c) {
			again = tryAgainLabel(1)
		}
		return []rowAction{
			{actionMoreRounds, again, "arrow.clockwise", ""},
			{actionByHand, "Take it by hand", "hand.raised", ""},
			{actionToAnalyst, "To the Analyst", "arrow.uturn.backward", ""},
			{actionWontDo, "Won't do", "xmark", "Archives the card"},
		}
	case groupSettled:
		first := rowAction{actionGiveBack, labelTakeBack, "arrow.uturn.backward", ""}
		if !a.takeable(ws, r) {
			first = rowAction{actionOpenRevert, "Open to revert", "arrow.uturn.backward.circle", ""}
		}
		return []rowAction{first, {actionMarkRead, "Mark read", "checkmark", ""}, {actionSeeDiff, "See the diff", "doc.text.magnifyingglass", ""}}
	case groupLanded:
		return []rowAction{
			{actionOpenRevert, "Open to revert", "arrow.uturn.backward.circle", ""},
			{actionMarkRead, "Mark read", "checkmark", ""},
		}
	}
	return nil
}

func (a *app) takeable(ws string, r morningRow) bool {
	c, ok := a.store.card(ws, r.line.Card)
	if !ok || r.group != groupSettled {
		return false
	}
	b, _ := a.store.board(ws, c.Board)
	last, ok := a.lastSettled(ws, nil)[c.ID]
	return ok && a.canTakeBack(ws, b, c, last)
}

func (a *app) actionItems(ws string, r morningRow) []sdui.Item {
	acts := a.rowActions(ws, r)
	items := make([]sdui.Item, 0, len(acts))
	for _, act := range acts {
		items = append(items, sdui.Item{ID: rowActionPrefix + act.action, Label: act.label, Icon: act.icon, Caption: act.caption, Faint: act.action == actionWontDo})
	}
	return items
}

func rowID(r morningRow) string {
	return r.group + "/" + r.line.Card
}

func (a *app) pickedRow(ws, id string, rows []morningRow) (morningRow, bool) {
	acts := slices.DeleteFunc(slices.Clone(rows), func(r morningRow) bool { return r.group == groupWaits })
	if len(acts) == 0 {
		if len(rows) > 0 {
			return rows[0], true
		}
		return morningRow{}, false
	}
	if f := a.form(ws, id); f.Kind == formPick {
		if i := slices.IndexFunc(acts, func(r morningRow) bool { return rowID(r) == f.Step }); i >= 0 {
			return acts[i], true
		}
	}
	return acts[0], true
}

const awayHint = "Press I'm away when you leave: a gate with a fallback decider does not wait for you, and this page lists what was decided while you were away."

func awayLine(m Morning, on bool) string {
	span := m.Away
	if span == nil {
		return awayHint
	}
	if on {
		return "You are away since " + span.Since.In(time.Local).Format(clockLayout)
	}
	stood := 0
	for _, l := range m.LimitStood {
		stood += l.Count
	}
	line := "You were away " + awayDuration(span.Until.Sub(span.Since))
	var done []string
	if n := len(m.Settled); n > 0 {
		done = append(done, strconv.Itoa(n)+" decided for you")
	}
	if n := len(m.Landed); n > 0 {
		done = append(done, countWord(n, "change")+" landed")
	}
	var open []string
	if n := len(m.WaitsForYou); n > 0 {
		open = append(open, strconv.Itoa(n)+" "+oneOrMany(n, "waits", "wait")+" for you")
	}
	if n := len(m.Broken); n > 0 {
		open = append(open, strconv.Itoa(n)+" stuck")
	}
	var parts []string
	if len(done) > 0 {
		parts = append(parts, strings.Join(done, " and "))
	}
	if len(open) > 0 {
		parts = append(parts, strings.Join(open, ", "))
	}
	if stood > 0 {
		parts = append(parts, strconv.Itoa(stood)+" stood because of the limit")
	}
	if len(parts) == 0 {
		return line + "; nothing changed."
	}
	return line + "; " + strings.Join(parts, "; ") + "."
}

func awayDuration(d time.Duration) string {
	minutes := int(d.Minutes())
	h, m := minutes/60, minutes%60
	switch {
	case h == 0 && m == 0:
		return "less than 1 min"
	case h == 0:
		return strconv.Itoa(m) + " min"
	case m == 0:
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(m) + " min"
}

func countWord(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func oneOrMany(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func limitLine(l LimitStood) string {
	what := "the limit"
	if l.Runtime != "" && l.Runtime != defaultRuntime {
		what = "the " + strings.ToUpper(l.Runtime[:1]) + l.Runtime[1:] + " limit"
	}
	cards, waits, goes := "1 card", "waits", "goes on by itself"
	went := "went on by itself"
	if l.Count != 1 {
		cards, waits, goes, went = strconv.Itoa(l.Count)+" cards", "wait", "go on by themselves", "went on by themselves"
	}
	from := l.From.In(time.Local).Format(clockLayout)
	if l.To.IsZero() {
		return fmt.Sprintf("%s %s for %s since %s and %s.", cards, waits, what, from, goes)
	}
	return fmt.Sprintf("%s waited for %s, %s – %s, and %s.", cards, what, from, l.To.In(time.Local).Format(clockLayout), went)
}

func (a *app) morningAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	action := ev.Action
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "shift+a":
			action = actionAway
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc", "cmd+[":
			if !mac {
				return nil, nil
			}
			return a.show(ctx, ws, pageNeeds, mac)
		default:
			return nil, nil
		}
	}
	switch action {
	case actionAway:
		return nil, a.toggleAway(ctx, ev)
	case actionOpenAway:
		if ev.Agent || ev.Caller != "" {
			return nil, errUserOnlyReveal
		}
		return nil, a.openAway(ctx, ws)
	case actionMorningRow:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if act, ok := strings.CutPrefix(value, rowActionPrefix); ok {
			action = act
			break
		}
		g, card, _ := strings.Cut(value, "/")
		if g == groupWaits {
			return a.show(ctx, ws, a.cardTarget(ws, card), mac)
		}
		a.setForm(ws, id, pageForm{Kind: formPick, Step: value})
		return nil, nil
	}
	r, ok := a.pickedRow(ws, id, morningRows(a.morning(ws)))
	if !ok {
		return nil, nil
	}
	card := r.line.Card
	broken := func(act string) (any, error) {
		if r.group != groupBroken || r.line.Part != "" {
			return nil, nil
		}
		return a.run(ctx, ev, cmdid.FactoryBroken, brokenArgs{Card: card, Act: act})
	}
	switch action {
	case actionMoreRounds:
		return broken(actMoreRounds)
	case actionByHand:
		return broken(actByHand)
	case actionToAnalyst:
		return broken(actToAnalyst)
	case actionWontDo:
		return broken(actWontDo)
	case actionGiveBack:
		if !a.takeable(ws, r) {
			return nil, nil
		}
		out, err := a.run(ctx, ev, cmdid.FactoryGiveBack, cardArgs{Card: card})
		return nil, discard(out, err)
	case actionMarkRead:
		if r.group != groupSettled && r.group != groupLanded {
			return nil, nil
		}
		out, err := a.run(ctx, ev, cmdid.FactoryMarkRead, cardArgs{Card: card})
		return nil, discard(out, err)
	case actionOpenPart:
		return a.show(ctx, ws, cardPage(r.line.Part), mac)
	case actionSeeDiff, actionOpenRevert:
		return a.show(ctx, ws, cardPage(card), mac)
	}
	return nil, fmt.Errorf("unknown action %q", action)
}

func (a *app) toggleAway(ctx context.Context, ev pluginsdk.UIEvent) error {
	return discard(a.run(ctx, ev, cmdid.FactoryAway, awayArgs{}))
}

func (a *app) blockedRows(ws string) []sdui.Item {
	count := map[string]int{}
	for _, b := range a.runningBoards(ws) {
		for _, c := range a.store.cards(ws, b.ID) {
			if a.stuckCard(ws, b, c) {
				count[b.ID]++
			}
		}
	}
	var rows []sdui.Item
	for _, b := range a.runningBoards(ws) {
		if n := count[b.ID]; n > 0 {
			rows = append(rows, sdui.Item{ID: blockedPage(b.ID), Label: titleBroken, Detail: countText(n), Icon: "exclamationmark.triangle", Tone: "danger", Activity: pageActivity(blockedPage(b.ID))})
		}
	}
	if len(rows) > 1 {
		for i, b := range slices.DeleteFunc(a.runningBoards(ws), func(b Board) bool { return count[b.ID] == 0 }) {
			rows[i].Caption = b.Title
		}
	}
	return rows
}

func (a *app) awayPage(ws, id string) sdui.Node {
	away := a.store.awayOf(ws)
	label, line := "I'm away", awayPageLine
	if away.On {
		label, line = "I'm back", "You are away since "+away.Since.In(time.Local).Format(clockLayout)+". "+awayPageLine
	}
	header := sdui.Header("I'm away", sdui.HeaderProps{Icon: "moon", Large: true},
		sdui.WithAction(sdui.Button(id+"/away", label, "moon"), actionAway))
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/open", "Open While you were away", "sun.horizon"), actionOpenAway), sdui.VariantSecondary)
	return pageKeys(id, []string{"shift+a", "cmd+n", "cmd+[", "esc"}, awayKeyHints, sdui.VStack(header, sdui.MutedText(line), sdui.HStack(open, sdui.Spacer())))
}

func (a *app) awayRow(ws string) sdui.Item {
	away := a.store.awayOf(ws)
	item := sdui.Item{ID: pageMorning, Label: "I'm away…", Icon: "moon", Activity: pageActivity(pageMorning)}
	if away.On {
		item.Label, item.Detail, item.Tone = "Away", "since "+away.Since.In(time.Local).Format(clockLayout), "accent"
	}
	return item
}

func dangerTone(n int) string {
	if n == 0 {
		return ""
	}
	return "danger"
}
