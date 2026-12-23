package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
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
	actionSwitchOff  = "switchOff"
	actionExport     = "export"

	formChange = "change"

	boardNew     = "new"
	exportSuffix = ".factory.json"
	routeSuffix  = "/route"

	switchOnSuffix = "/on/"
	outDone        = "done"

	tagNew = "new"
)

const (
	newBoardKeyLine = "⌘↩ open the Board writer · Esc back"
	writerOpenLabel = "Open the Board writer"
	routeHint       = "Click a step to see its moves · hover for its rules"
	assumedHint     = "A dashed step is my assumption, not from your words"
	textWaitsOn     = "**This change waits until you switch it on**"
	checkLabel      = "Check the change"
	notSwitchedOn   = "Not switched on"
	lookAgainText   = "Nothing was switched on. This page shows the board as it is now: look at it and switch it on again."
	switchedOffText = "The board is off: no new step starts, and the steps that run now finish. The Board writer may change it; ⌘↩ switches it on again."
)

var (
	errOldPage = errors.New("this page is old: open Workflow again and switch the board on there")

	howtoKeys    = []string{"t", "c", "m", "b", "shift+e", "shift+b", "shift+t", "shift+w", "shift+j", "esc", "cmd+n"}
	changeIcons  = map[string]string{changeAdd: "plus", changeDrop: "minus", changeSet: "pencil"}
	slugReplacer = regexp.MustCompile(`[^a-z0-9]+`)
)

type ruleRow struct {
	item       sdui.Item
	assumption bool
}

func howtoPage(board string) string {
	return kindHowto + ":" + board
}

func sourceLine(b Board, key string) (string, bool) {
	src, ok := b.Source[key]
	if !ok {
		src, ok = b.Source["step:"+key]
	}
	switch {
	case ok && src.Kind == sourceWords && src.Words != "":
		return wordsPrefix + src.Words, false
	case !ok && b.Template != "":
		return "", false
	}
	return wordsAssumed, true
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

func checkable(b Board) bool {
	return b.Version == 0 || b.Pending != nil
}

func switchable(b Board) bool {
	return !b.Live || b.Pending != nil
}

func howtoKeyLine(b Board, form string) string {
	switch form {
	case formChange:
		return "⌘↩ open the Board writer · Esc cancel"
	case formResult:
		return "Esc close"
	case formMerge:
		return mergeKeyLine
	case formRule:
		return ruleKeyLine
	case formBranches:
		return branchesKeyLine
	}
	parts := []string{stepKeys}
	if checkable(b) {
		parts = append(parts, "T check the change")
	}
	parts = append(parts, "C change")
	if _, ok := finalStep(b); ok {
		parts = append(parts, "M merge settings")
	}
	parts = append(parts, "B branches", "⇧E export")
	if switchable(b) {
		parts = append(parts, "⌘↩ switch it on")
	}
	return strings.Join(append(parts, "⇧Z full screen", "Esc board"), keySeparator)
}

func (a *app) howtoView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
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
	f := a.branchesFormOf(ref, a.mergeFormOf(ws, id, ref, b, mac), b, mac)
	open := merging(f) || f.Kind == formBranches
	if open && !mac {
		return pageKeys(id, []string{"esc"}, howtoKeyLine(b, f.Kind), a.settingsForm(ws, id, b, f, mac))
	}
	meta := "draft · not switched on"
	switch {
	case b.Live && b.Pending != nil:
		meta = fmt.Sprintf("live · version %d · %s", b.Version, a.voice("a change waits for you", "a change waits for %s"))
	case b.Live:
		meta = fmt.Sprintf("live · version %d", b.Version)
	case b.Version > 0 && b.Pending != nil:
		meta = fmt.Sprintf("off · version %d · %s", b.Version, a.voice("a change waits for you", "a change waits for %s"))
	case b.Version > 0:
		meta = fmt.Sprintf("off · version %d · no new step starts", b.Version)
	}
	var actions []sdui.Node
	if checkable(b) {
		actions = append(actions, sdui.WithAction(sdui.Button(id+"/trial", checkLabel, "checkmark.circle"), actionTrial))
	}
	actions = append(actions,
		sdui.WithAction(sdui.Button(id+"/change", "Change…", "bubble.left"), actionChange),
		sdui.WithAction(sdui.Button(id+"/export", "Export", "square.and.arrow.up"), actionExport),
	)
	if b.Live {
		actions = append(actions, sdui.WithAction(sdui.Button(id+"/off", "Switch it off", "pause.circle"), actionSwitchOff))
	}
	var change []sdui.Node
	if switchable(b) {
		label := "Switch it on"
		if b.Live {
			label = switchOnChange
		}
		on := sdui.WithVariant(sdui.WithAction(sdui.Button(id+switchOnSuffix+strconv.Itoa(b.Edit), label, "power"), actionSwitchOn), sdui.VariantPrimary)
		if f.Kind != formChange && !open {
			on = sdui.WithShortcut(on, "cmd+return")
		}
		if b.Pending != nil && !mac {
			change = append(change, sdui.HStack(on))
		} else {
			actions = append(actions, on)
		}
	}
	var above []sdui.Node
	switch f.Kind {
	case formChange:
		above = append(above, a.changeForm(id))
	case formResult:
		above = append(above, resultNode(id, f))
	}
	picks := f.Kind == ""
	route := a.routeOf(ws, id, b, rules, mac, picks)
	var waits []sdui.Node
	if b.Pending != nil {
		waits = append(waits, a.liveChangeNode(ws, b, change...))
	}
	if n, ok := a.suggestNode(ws, id, b); ok && !open {
		waits = append(waits, n)
	}
	if mac && picks && route.big {
		route.node.Children = waits
	} else {
		above = append(above, waits...)
	}
	hint := routeHint
	if route.assumed {
		hint += " · " + assumedHint
	}
	notes := []string{a.automationLine(ws, rules) + " · " + wakeCapLine(rules)}
	if a.watches() {
		notes = nil
	}
	if mac {
		notes = append([]string{hint}, notes...)
	}
	beside := open || len(above) > 0
	foot := sdui.VStack()
	switch {
	case mac && !beside:
		route.node.Props["foot"] = notes
	case len(notes) > 0:
		lines := make([]sdui.Node, 0, len(notes))
		for _, line := range notes {
			lines = append(lines, sdui.MutedText(line))
		}
		foot = sdui.VStack(sdui.Divider(), sdui.WithInset(sdui.WithGap(sdui.VStack(lines...), 4), sdui.InsetPage))
	}
	header := boardHeader(b, meta, actions...)
	if mac && picks {
		header.Props["pick"] = pickLine(id, !a.watches())
	}
	head := []sdui.Node{header, boardViews(b, id)}
	if block, ok := a.settingsBlock(ws, id, b, f, mac); ok {
		if mac {
			head = append(head, block)
		} else {
			above = append([]sdui.Node{block}, above...)
		}
	}
	hints := howtoKeyLine(b, f.Kind)
	if !mac {
		body := sdui.WithGap(sdui.VStack(append(above, route.node, foot)...), 12)
		return pageKeys(id, howtoKeys, hints, sdui.VStack(append(head, sdui.Scroll(body))...))
	}
	shown := route.node
	switch {
	case open:
		shown = sdui.WithAside(sdui.Split("horizontal", shown, a.settingsForm(ws, id, b, f, mac)))
	case beside:
		shown = sdui.WithAside(sdui.Split("horizontal", shown, sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(above...), 12), sdui.InsetPage))))
	}
	return pageKeys(id, howtoKeys, hints, sdui.VStack(append(head, shown, foot)...))
}

func (a *app) settingsForm(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	if f.Kind == formBranches {
		return a.branchesForm(ws, id, b, f, mac)
	}
	return a.mergeForm(ws, id, b, f, mac)
}

func (a *app) settingsBlock(ws, id string, b Board, f pageForm, mac bool) (sdui.Node, bool) {
	var rows []stripRow
	if row, ok := a.mergeRow(ws, b, merging(f)); ok {
		rows = append(rows, row)
	}
	if !a.watches() {
		rows = append(rows, a.branchesRow(b, f.Kind == formBranches))
	}
	if len(rows) == 0 {
		return sdui.Node{}, false
	}
	return settingsStrip(id, rows, mac), true
}

func wakeCapLine(b Board) string {
	if b.OutsideWakeCap == 0 {
		return "an outside session cannot wake a card's agent"
	}
	return fmt.Sprintf("an outside session wakes a card's agent up to %d times", b.OutsideWakeCap)
}

func endStep(b Board, s Step) bool {
	if slices.ContainsFunc(b.Moves, func(m Move) bool { return m.From == s.ID }) {
		return false
	}
	i := slices.IndexFunc(b.Columns, func(c Column) bool { return c.ID == s.Column })
	return i >= 0 && b.Columns[i].Kind == columnDone
}

func stepNames(b Board, order []string) map[string]string {
	titles := map[string]int{}
	for _, id := range order {
		if s, ok := stepOf(b, id); ok {
			titles[cmp.Or(s.Title, roleTitle(b, s))]++
		}
	}
	seen := map[string]int{}
	names := make(map[string]string, len(order))
	for _, id := range order {
		s, ok := stepOf(b, id)
		if !ok {
			continue
		}
		title := cmp.Or(s.Title, roleTitle(b, s))
		names[id] = title
		if titles[title] > 1 {
			seen[title]++
			names[id] = fmt.Sprintf("%s %d", title, seen[title])
		}
	}
	return names
}

func (a *app) stepFiller(ws string, b Board, s Step) string {
	r, ok := roleOf(b, s.Role)
	if !ok {
		return "no role"
	}
	who, _ := a.fillerNames(ws, b, r)
	if len(who) == 0 {
		return textNobody
	}
	return strings.Join(who, ", ")
}

func newStepOf(old, next Board, m Move) string {
	for _, id := range []string{m.To, m.From} {
		if hasStep(old, id) {
			continue
		}
		text, _ := sourceLine(next, m.From+">"+m.To)
		if step, _ := sourceLine(next, id); text == "" || text == step {
			return id
		}
	}
	return ""
}

func goneStepOf(next Board, m Move) string {
	for _, id := range []string{m.To, m.From} {
		if !hasStep(next, id) {
			return id
		}
	}
	return ""
}

func foldStepMoves(old, next Board, changes []boardChange) []boardChange {
	folded, moves := map[string]bool{}, map[string]int{}
	fold := func(kind, step string, m Move) {
		if step != "" {
			folded[kind+moveKey(m)] = true
			moves[kind+step]++
		}
	}
	for _, m := range next.Moves {
		fold(changeAdd, newStepOf(old, next, m), m)
	}
	for _, m := range old.Moves {
		fold(changeDrop, goneStepOf(next, m), m)
	}
	route := workflowOf(next)
	out := make([]boardChange, 0, len(changes))
	for _, c := range changes {
		if folded[c.Kind+c.Key] {
			continue
		}
		isStep := c.Kind == changeAdd && hasStep(next, c.Key) || c.Kind == changeDrop && hasStep(old, c.Key)
		if name, rest, _ := strings.Cut(c.Detail, keySeparator); isStep {
			if n := route.number(c.Key); route.Big && n > 0 {
				name = strconv.Itoa(n) + " " + name
			}
			if n := moves[c.Kind+c.Key]; n > 0 {
				name += ", with " + countNoun(n, "move")
			}
			c.Detail = name + keySeparator + rest
		}
		out = append(out, c)
	}
	return out
}

func (a *app) liveChangeNode(ws string, b Board, last ...sdui.Node) sdui.Node {
	next := *b.Pending
	merge, inMerge := a.mergeChange(ws, b)
	shown := maps.Clone(inMerge)
	if shown == nil {
		shown = map[mergePart]bool{}
	}
	council, seats := a.councilChange(ws, b)
	merge = append(council, merge...)
	var changes []ruleRow
	branches, seen := a.branchesChange(ws, b)
	maps.Copy(shown, seen)
	all := boardChanges(b, next, a.namesOf(ws))
	texts := a.textChanges(next, all)
	for i, c := range foldStepMoves(b, next, all) {
		if shown[c.merge] || seats && c.council || c.Text != nil && c.Kind == changeSet {
			continue
		}
		changes = append(changes, changeRow(next, c, i))
	}
	items := make([]sdui.Item, 0, len(changes))
	for _, r := range orderRules(changes) {
		r.item.Disabled, r.item.Strong = true, true
		items = append(items, r.item)
	}
	nodes := []sdui.Node{sdui.Markdown(a.voice(textWaitsOn, "**This change waits until %s switches it on**"))}
	if line := a.proposedLine(ws, b.PendingBy); line != "" {
		nodes = append(nodes, sdui.MutedText(line))
	}
	nodes = slices.Concat(nodes, merge, branches, texts)
	if line := a.oldTextLine(ws, b, touchedBy(all)); line != "" {
		nodes = append(nodes, sdui.Text(line))
	}
	if len(changes) == 0 {
		return sdui.Card("warning", "", append(nodes, last...)...)
	}
	nodes = append(nodes, sdui.List(b.ID+"/changes", items, ""))
	nodes = append(nodes, sdui.MutedText("Each card ends its current step under the old rules; its next move uses the new ones."))
	var cards []sdui.Item
	for _, i := range append(impact(b, next, a.store.cards(ws, b.ID)), a.partImpact(ws, b, next, a.store.cards(ws, b.ID))...) {
		c, ok := a.store.card(ws, i.Card)
		if !ok {
			continue
		}
		cards = append(cards, sdui.Item{ID: i.Card, Label: cardTitle(c), Detail: impactText(b, i), Strong: true, Icon: "rectangle.portrait"})
	}
	if len(cards) > 0 {
		nodes = append(nodes, sdui.MutedText("Cards on the board now"), sdui.WithAction(sdui.List(b.ID+"/impact", cards, ""), actionOpenCard))
	}
	return sdui.Card("warning", "exclamationmark.triangle", append(nodes, last...)...)
}

func changeRow(next Board, c boardChange, i int) ruleRow {
	row := ruleRow{item: sdui.Item{ID: c.Kind + ":" + c.Key + ":" + strconv.Itoa(i), Label: c.Label, Detail: c.Detail, Icon: changeIcons[c.Kind]}, assumption: true}
	if c.Source != "" {
		row.item.Caption, row.assumption = sourceLine(next, c.Source)
		if row.assumption {
			row.item.Detail, row.item.Caption = c.Detail+keySeparator+row.item.Caption, ""
		}
	}
	return row
}

func impactText(b Board, i Impact) string {
	name := i.Now
	if s, ok := stepOf(b, i.Now); ok {
		name = plainName(roleTitle(b, s))
	}
	switch i.Kind {
	case impactStepRemoved:
		if i.After != "" {
			return name + " · its step is gone: the part goes back to its first step"
		}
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
	return sdui.WithAction(sdui.Form(id+"/form", sdui.StrongText("Change the board"), sdui.MutedText("The Board writer changes the board with you in its session, where you can paste screenshots and pictures. On a live board its change waits for you to switch it on."), field, sdui.HStack(send, cancel)), actionChangeSend)
}

func (a *app) newBoardView(ws, id string) sdui.Node {
	field := sdui.WithLines(sdui.TextField(id+"/form/text", "", "How does your work go? (optional)"), 5)
	send := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/send", writerOpenLabel, "bubble.left"), actionChangeSend), sdui.VariantPrimary), "cmd+return"))
	body := []sdui.Node{sdui.Header("New board · talk it through", sdui.HeaderProps{Icon: "plus.bubble"})}
	if f := a.form(ws, id); f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	body = append(body, sdui.WithAction(sdui.Form(id+"/form", sdui.MutedText("The Board writer is an agent session. Talk with it there: paste screenshots, pictures or files. It asks how your work goes and writes the board as you answer. Text here is optional: it goes in as your first message."), field, send), actionChangeSend))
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
	if b, ok := a.store.board(ws, base); ok {
		if out, handled, err := a.branchesAct(ctx, ev, id, ref, b, mac); handled {
			return out, err
		}
		if out, handled, err := a.mergeAct(ctx, ev, id, ref, b, mac); handled {
			return out, err
		}
	}
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "t":
			if b, ok := a.store.board(ws, base); !ok || !checkable(b) {
				return nil, nil
			}
			action = actionTrial
		case "c":
			action = actionChange
		case "m":
			if b, ok := a.store.board(ws, base); ok && !merging(a.form(ws, id)) {
				return a.openMerge(ctx, ws, id, b, mac)
			}
			return nil, nil
		case "b":
			if b, ok := a.store.board(ws, base); ok && a.form(ws, id).Kind != formBranches {
				return a.openBranches(ctx, ws, id, b, mac)
			}
			return nil, nil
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
	case sdui.OnSelect:
		return nil, nil
	case actionOpen:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		s, ok := stepOf(b, step)
		if !ok {
			return nil, nil
		}
		if isFinal(s) {
			return a.openMerge(ctx, ws, id, b, mac)
		}
		if _, ok := roleOf(b, s.Role); !ok {
			return nil, nil
		}
		team := teamPage(b.ID)
		out := a.openRole(ws, team, b, s.Role, mac)
		if !mac {
			a.editForm(ws, rolePage(b.ID, s.Role), func(f *pageForm) { f.At = s.ID })
			return out, nil
		}
		a.editForm(ws, team, func(f *pageForm) { f.At = s.ID })
		return a.show(ctx, ws, team, mac)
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
		a.setForm(ws, id, pageForm{Kind: formResult, Step: checkLabel, Lines: trialLines(b, out)})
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
		if ev.Agent || ev.Caller != "" {
			return nil, errUserOnlyBoardOn
		}
		edit, err := strconv.Atoi(strings.TrimPrefix(ev.NodeID, id+switchOnSuffix))
		if err != nil {
			return nil, errOldPage
		}
		out, err := a.run(ctx, ev, cmdid.FactoryBoardOn, boardEditArgs{Board: b.ID, Edit: &edit})
		if stale, ok := errors.AsType[staleEdit](err); ok {
			a.setForm(ws, id, pageForm{Kind: formResult, Step: notSwitchedOn, Lines: []string{upperFirst(stale.Error()) + ". " + lookAgainText}})
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		reply, ok := out.(boardOnReply)
		if !ok {
			return nil, fmt.Errorf("switch on the board: unexpected reply %T", out)
		}
		a.setForm(ws, id, pageForm{Kind: formResult, Step: "Switched on", Lines: switchOnLines(b, reply)})
	case actionSwitchOff:
		if _, err := a.run(ctx, ev, cmdid.FactoryBoardOff, boardArgs{Board: b.ID}); err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formResult, Step: "Switched off", Lines: []string{switchedOffText}})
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

func switchOnLines(b Board, reply boardOnReply) []string {
	lines := []string{fmt.Sprintf("The board is live, version %d.", reply.Board.Version)}
	for _, i := range reply.Impact {
		lines = append(lines, fmt.Sprintf("#%s: %s", i.no(), impactText(b, i)))
	}
	return lines
}
