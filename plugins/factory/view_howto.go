package main

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTrial      = "trial"
	actionChange     = "change"
	actionChangeSend = "changeSend"
	actionSwitchOn   = "switchOn"
	actionExport     = "export"
	actionRule       = "rule"

	formChange = "change"

	maxRuleRows  = 50
	listRoles    = "roles"
	listSteps    = "steps"
	listGates    = "gates"
	listMoves    = "moves"
	listBack     = "back"
	boardNew     = "new"
	exportSuffix = ".factory.json"
)

const (
	howtoKeyLine    = "T trial card · C change · ⌘↩ switch it on · Esc back"
	newBoardKeyLine = "⌘↩ open the Board writer · Esc back"
	writerOpenLabel = "Open the Board writer"
)

var (
	howtoKeys    = []string{"t", "c", "shift+e", "esc", "cmd+n"}
	slugReplacer = regexp.MustCompile(`[^a-z0-9]+`)
)

type ruleRow struct {
	item       sdui.Item
	assumption bool
	group      string
	groupTitle string
}

func howtoPage(board string, all []string) string {
	id := kindHowto + ":" + board
	if len(all) > 0 {
		id += "?" + url.Values{"all": {strings.Join(all, ",")}}.Encode()
	}
	return id
}

func sourceLine(b Board, key string) (string, bool) {
	src, ok := b.Source[key]
	if !ok {
		src, ok = b.Source["step:"+key]
	}
	switch {
	case ok && src.Kind == sourceWords && src.Words != "":
		return "from your words: " + src.Words, false
	case !ok && b.Template != "":
		return "", false
	}
	return "my assumption", true
}

func joinParts(parts ...string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(parts), func(s string) bool { return s == "" }), " · ")
}

func orderRules(rows []ruleRow) []ruleRow {
	slices.SortStableFunc(rows, func(x, y ruleRow) int {
		switch {
		case x.assumption == y.assumption:
			return 0
		case x.assumption:
			return -1
		}
		return 1
	})
	return rows
}

func (a *app) howtoView(ws, id, ref string) sdui.Node {
	base, q := pageQuery(ref)
	if base == boardNew {
		return a.newBoardView(ws, id)
	}
	b, ok := a.store.board(ws, base)
	if !ok || len(id) > maxPageIDBytes {
		return sdui.Empty(textGone)
	}
	rules := b
	if b.Pending != nil {
		rules = *b.Pending
	}
	var all []string
	for part := range strings.SplitSeq(q.Get("all"), ",") {
		if part != "" {
			all = append(all, part)
		}
	}
	f := a.form(ws, id)
	meta := "draft · not switched on"
	switch {
	case b.Live && b.Pending != nil:
		meta = fmt.Sprintf("live · version %d · a change waits for you", b.Version)
	case b.Live:
		meta = fmt.Sprintf("live · version %d", b.Version)
	}
	trial := sdui.WithAction(sdui.Button(id+"/trial", "Trial card", "play"), actionTrial)
	change := sdui.WithAction(sdui.Button(id+"/change", "Change…", "bubble.left"), actionChange)
	export := sdui.WithAction(sdui.Button(id+"/export", "Export", "square.and.arrow.up"), actionExport)
	actions := []sdui.Node{trial, change, export}
	if !b.Live || b.Pending != nil {
		label := "Switch it on"
		if b.Live {
			label = "Switch the change on"
		}
		on := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/on", label, "power"), actionSwitchOn), sdui.VariantPrimary)
		if f.Kind != formChange {
			on = sdui.WithShortcut(on, "cmd+return")
		}
		actions = append(actions, on)
	}
	body := []sdui.Node{sdui.Header("How this board works · "+b.Title, sdui.HeaderProps{Icon: "questionmark.circle", Meta: meta}, actions...)}
	switch f.Kind {
	case formChange:
		body = append(body, a.changeForm(id))
	case formResult:
		body = append(body, resultNode(id, f))
	}
	body = append(body, sdui.MutedText(a.automationLine(ws, rules)), sdui.MutedText(wakeCapLine(rules)))
	if b.Pending != nil {
		body = append(body, a.liveChangeNode(ws, b))
	}
	body = append(body,
		a.ruleBlock(id, listRoles, "Who fills each role", a.fillerRows(ws, rules), all, b.ID),
		a.ruleBlock(id, listSteps, "Steps", stepRows(rules), all, b.ID),
		a.ruleBlock(id, listGates, "Gates", a.gateRows(ws, rules), all, b.ID),
		a.ruleBlock(id, listMoves, "Moves", moveRows(rules, false), all, b.ID),
		a.ruleBlock(id, listBack, "Back moves", moveRows(rules, true), all, b.ID),
	)
	return pageKeys(id, howtoKeys, howtoKeyLine+" · ⇧E export", sdui.VStack(sdui.Scroll(sdui.VStack(body...))))
}

func wakeCapLine(b Board) string {
	if b.OutsideWakeCap == 0 {
		return "an outside session cannot wake a card's agent"
	}
	return fmt.Sprintf("an outside session wakes the agent of one card up to %d times", b.OutsideWakeCap)
}

func (a *app) fillerRows(ws string, b Board) []ruleRow {
	rows := make([]ruleRow, 0, len(b.Roles))
	for _, r := range b.Roles {
		who, byAgent := a.fillerNames(ws, b, r)
		item := sdui.Item{ID: "role:" + r.ID, Label: r.Title, Detail: strings.Join(who, ", "), Icon: "person"}
		if byAgent {
			item.Icon = "person.crop.circle"
		}
		if len(who) == 0 {
			item.Detail, item.Tone = "nobody yet", "warning"
		}
		rows = append(rows, ruleRow{item: item})
	}
	return rows
}

func stepRows(b Board) []ruleRow {
	rows := make([]ruleRow, 0, len(b.Steps))
	for _, s := range b.Steps {
		text, assumed := sourceLine(b, s.ID)
		column := ""
		if i := slices.IndexFunc(b.Columns, func(c Column) bool { return c.ID == s.Column }); i >= 0 {
			column = b.Columns[i].Title
		}
		rows = append(rows, ruleRow{item: sdui.Item{ID: "step:" + s.ID, Label: roleTitle(b, s), Detail: column, Caption: text, Icon: "square.stack"}, assumption: assumed})
	}
	return orderRules(rows)
}

func (a *app) gateRows(ws string, b Board) []ruleRow {
	var rows []ruleRow
	for _, s := range b.Steps {
		if s.Gate == nil {
			continue
		}
		text, assumed := sourceLine(b, "gate:"+s.ID)
		rule := a.ruleLine(ws, b, s)
		if s.Gate.Final {
			rule += " · final gate"
		}
		rows = append(rows, ruleRow{item: sdui.Item{ID: "gate:" + s.ID, Label: roleTitle(b, s) + " gate", Caption: joinParts(rule, text), Icon: "checkmark.seal"}, assumption: assumed})
	}
	return orderRules(rows)
}

func moveRows(b Board, back bool) []ruleRow {
	var rows []ruleRow
	for _, m := range b.Moves {
		if m.Back != back {
			continue
		}
		from, to := m.From, m.To
		if s, ok := stepOf(b, m.From); ok {
			from = roleTitle(b, s)
		}
		group := m.To
		if s, ok := stepOf(b, m.To); ok {
			to = roleTitle(b, s)
		}
		text, assumed := sourceLine(b, m.From+">"+m.To)
		if m.Cap > 0 {
			text = joinParts(fmt.Sprintf("up to %d rounds", m.Cap), text)
		}
		row := ruleRow{item: sdui.Item{ID: "move:" + m.From + ">" + m.To, Label: from + " → " + to, Caption: text, Icon: "arrow.right"}, assumption: assumed}
		if back {
			row.item.Icon = "arrow.uturn.backward"
			row.group, row.groupTitle = group, to
		}
		rows = append(rows, row)
	}
	if back {
		order := routeOrder(b)
		slices.SortStableFunc(rows, func(x, y ruleRow) int {
			return cmp.Compare(slices.Index(order, x.group), slices.Index(order, y.group))
		})
	}
	if !back {
		return orderRules(rows)
	}
	for start := 0; start < len(rows); {
		end := start
		for end < len(rows) && rows[end].group == rows[start].group {
			end++
		}
		orderRules(rows[start:end])
		start = end
	}
	return rows
}

func (a *app) ruleBlock(id, key, title string, rows []ruleRow, all []string, board string) sdui.Node {
	if len(rows) == 0 {
		return sdui.VStack(sdui.MutedText(title), sdui.MutedText("none"))
	}
	listID := id + "/" + key
	shown, more := rows, 0
	if !slices.Contains(all, key) && len(rows) > maxRuleRows {
		shown, more = rows[:maxRuleRows], len(rows)-maxRuleRows
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.group]++
	}
	var items []sdui.Item
	last := ""
	for _, r := range shown {
		if r.group != "" && r.group != last {
			last = r.group
			items = append(items, sdui.Item{ID: "group:" + r.group, Label: "Back into " + r.groupTitle, Detail: strconv.Itoa(counts[r.group]), Section: true})
		}
		items = append(items, r.item)
	}
	if more > 0 {
		earlier := howtoPage(board, append(slices.Clone(all), key))
		items = append(items, sdui.Item{ID: earlier, Label: "Show earlier", Detail: strconv.Itoa(more) + " more", Icon: "arrow.up", Activity: pageActivity(earlier)})
	}
	return sdui.VStack(sdui.MutedText(title), sdui.WithPickLocal(sdui.WithAction(sdui.List(listID, items, ""), actionRule)))
}

func (a *app) liveChangeNode(ws string, b Board) sdui.Node {
	next := *b.Pending
	var changes []ruleRow
	for _, s := range next.Steps {
		if !hasStep(b, s.ID) {
			text, assumed := sourceLine(next, s.ID)
			changes = append(changes, ruleRow{item: sdui.Item{ID: "add:" + s.ID, Label: "Step added: " + roleTitle(next, s), Caption: text, Icon: "plus"}, assumption: assumed})
		}
	}
	for _, s := range b.Steps {
		if !hasStep(next, s.ID) {
			changes = append(changes, ruleRow{item: sdui.Item{ID: "drop:" + s.ID, Label: "Step removed: " + roleTitle(b, s), Icon: "minus"}, assumption: true})
		}
	}
	for _, m := range next.Moves {
		if !slices.Contains(b.Moves, m) {
			text, assumed := sourceLine(next, m.From+">"+m.To)
			changes = append(changes, ruleRow{item: sdui.Item{ID: "addmove:" + m.From + ">" + m.To, Label: "Move added: " + m.From + " → " + m.To, Caption: text, Icon: "plus"}, assumption: assumed})
		}
	}
	for _, m := range b.Moves {
		if !slices.Contains(next.Moves, m) {
			changes = append(changes, ruleRow{item: sdui.Item{ID: "dropmove:" + m.From + ">" + m.To, Label: "Move removed: " + m.From + " → " + m.To, Icon: "minus"}, assumption: true})
		}
	}
	items := make([]sdui.Item, 0, len(changes))
	for _, r := range orderRules(changes) {
		items = append(items, r.item)
	}
	nodes := []sdui.Node{sdui.StrongText("This change waits until you switch it on")}
	if len(items) > 0 {
		nodes = append(nodes, sdui.List(b.ID+"/changes", items, ""))
	}
	nodes = append(nodes, sdui.MutedText("Each card ends its current step under the old rules; its next move uses the new ones."))
	var cards []sdui.Item
	for _, i := range impact(b, next, a.store.cards(ws, b.ID)) {
		c, ok := a.store.card(ws, i.Card)
		if !ok {
			continue
		}
		cards = append(cards, sdui.Item{ID: "impact:" + i.Card, Label: fmt.Sprintf("#%d %s", i.Number, c.Title), Caption: impactText(b, i), Icon: "rectangle.portrait"})
	}
	if len(cards) > 0 {
		nodes = append(nodes, sdui.MutedText("Cards on the board now"), sdui.List(b.ID+"/impact", cards, ""))
	}
	return sdui.Card("warning", "exclamationmark.triangle", nodes...)
}

func impactText(b Board, i Impact) string {
	name := i.Now
	if s, ok := stepOf(b, i.Now); ok {
		name = roleTitle(b, s)
	}
	switch i.Kind {
	case impactStepRemoved:
		return name + " · its step is gone: it asks you where to go"
	case impactNextMoveChanges:
		return name + " · its next move changes"
	}
	return name + " · keeps its step and its moves"
}

func (a *app) changeForm(id string) sdui.Node {
	field := sdui.WithLines(sdui.TextField(id+"/form/text", "", "What should change? (optional)"), 4)
	send := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/send", writerOpenLabel, "bubble.left"), actionChangeSend), sdui.VariantPrimary), "cmd+return"))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	return sdui.Form(id+"/form", sdui.StrongText("Change the board"), sdui.MutedText("The Board writer changes the board with you in its session, where you can paste screenshots and pictures. On a live board its change waits for you to switch it on."), field, sdui.HStack(send, cancel))
}

func (a *app) newBoardView(ws, id string) sdui.Node {
	field := sdui.WithLines(sdui.TextField(id+"/form/text", "", "How does your work go? (optional)"), 5)
	send := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/send", writerOpenLabel, "bubble.left"), actionChangeSend), sdui.VariantPrimary), "cmd+return"))
	body := []sdui.Node{sdui.Header("New board · talk it through", sdui.HeaderProps{Icon: "plus.bubble"})}
	if f := a.form(ws, id); f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	body = append(body, sdui.Form(id+"/form", sdui.MutedText("The Board writer is an agent session. Talk with it there: paste screenshots, pictures or files. It asks how your work goes and writes the board as you answer. Text here is optional: it goes in as your first message."), field, send))
	return pageKeys(id, []string{"esc"}, newBoardKeyLine, sdui.VStack(body...))
}

func exportName(title string) string {
	slug := strings.Trim(slugReplacer.ReplaceAllString(strings.ToLower(title), "-"), "-")
	return cmp.Or(slug, "board") + exportSuffix
}

func (a *app) howtoAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, _ := pageQuery(ref)
	fields := fieldsValue(ev.Value)
	action := ev.Action
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "t":
			action = actionTrial
		case "c":
			action = actionChange
		case "shift+e":
			action = actionExport
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc":
			if a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, nil
			}
			if base == boardNew {
				return a.show(ctx, ws, pageNeeds, mac)
			}
			return a.show(ctx, ws, boardPage(base), mac)
		default:
			return nil, nil
		}
	}
	if base == boardNew {
		return a.newBoardAct(ctx, ev, id, action, fields, mac)
	}
	b, ok := a.store.board(ws, base)
	if !ok {
		return nil, errBoardNotFound
	}
	switch action {
	case actionRule:
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if kind, _ := pageOf(target); kind != kindHowto {
			return nil, nil
		}
		return a.show(ctx, ws, target, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionChange:
		a.setForm(ws, id, pageForm{Kind: formChange})
	case actionChangeSend:
		out, err := a.run(ctx, ev, cmdid.FactoryBoardTalk, boardTalkArgs{Board: b.ID, Text: fields[id+"/form/text"]})
		if err != nil {
			return nil, err
		}
		return a.openWriter(ctx, ws, id, out, mac)
	case actionTrial:
		out, err := a.run(ctx, ev, cmdid.FactoryTrial, boardArgs{Board: b.ID})
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formResult, Step: "Trial card", Lines: trialLines(b, out)})
	case actionExport:
		out, err := a.run(ctx, ev, cmdid.FactoryExport, exportArgs{Board: b.ID, Path: exportName(b.Title)})
		if err != nil {
			return nil, err
		}
		line := "Exported."
		if w, ok := out.(exportWritten); ok {
			line = fmt.Sprintf("Exported to %s (%d bytes).", w.Path, w.Bytes)
		}
		a.setForm(ws, id, pageForm{Kind: formResult, Step: "Export", Lines: []string{line}})
	case actionSwitchOn:
		out, err := a.run(ctx, ev, cmdid.FactoryBoardOn, boardArgs{Board: b.ID})
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formResult, Step: "Switched on", Lines: switchOnLines(b, out)})
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return nil, nil
}

func (a *app) newBoardAct(ctx context.Context, ev pluginsdk.UIEvent, id, action string, fields map[string]string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch action {
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionChangeSend:
		out, err := a.run(ctx, ev, cmdid.FactoryBoardTalk, boardTalkArgs{Text: fields[id+"/form/text"]})
		if err != nil {
			return nil, err
		}
		return a.openWriter(ctx, ws, id, out, mac)
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return nil, nil
}

func (a *app) openWriter(ctx context.Context, ws, id string, out any, mac bool) (any, error) {
	a.setForm(ws, id, talkResult(out))
	r, ok := out.(boardTalkReply)
	if !ok {
		return nil, nil
	}
	reply, err := a.exec.OpenSession(ctx, r.Run, !mac)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: open the Board writer %s: %v\n", r.Run, err)
		return nil, nil
	}
	return reply, nil
}

func talkResult(out any) pageForm {
	line := "The Board writer's session is open in Agents: talk with it there."
	if r, ok := out.(boardTalkReply); ok && r.Started {
		line = "The Board writer started. Its session is open in Agents: talk with it there."
	}
	return pageForm{Kind: formResult, Step: "Board writer", Lines: []string{line}}
}

func trialLines(b Board, out any) []string {
	reply, _ := out.(trialReply)
	if reply.OK {
		return []string{"All clear: a card can go the whole route."}
	}
	lines := make([]string, 0, len(reply.Items))
	for _, item := range reply.Items {
		name := item.Step
		if s, ok := stepOf(b, item.Step); ok {
			name = roleTitle(b, s)
		}
		lines = append(lines, name+": "+item.Problem)
	}
	return lines
}

func switchOnLines(b Board, out any) []string {
	reply, _ := out.(boardOnReply)
	lines := []string{fmt.Sprintf("The board is live, version %d.", reply.Board.Version)}
	for _, i := range reply.Impact {
		lines = append(lines, fmt.Sprintf("#%d: %s", i.Number, impactText(b, i)))
	}
	return lines
}
