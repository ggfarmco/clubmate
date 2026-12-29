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

	actionChangeForm = "changeForm"

	formChange  = "change"
	formPicture = "picture"

	changeSuffix  = "/change"
	pictureSuffix = "/picture"
	stepsSuffix   = "/steps"

	boardNew     = "new"
	exportSuffix = ".factory.json"
	routeSuffix  = "/route"

	switchOnSuffix = "/on/"
	outDone        = "done"

	tagNew = "new"
)

const (
	writerOpenLabel = "Open the Board writer"
	textWriter      = "The Board writer is an agent. It asks about your work and writes the board as you answer. You can paste pictures and files there."
	routeHint       = "Click a step to see its moves · hover for its rules"
	assumedHint     = "A dashed step is my assumption, not from your words"
	textWaitsOn     = "**This change waits until you switch it on**"
	checkLabel      = "Check the change"
	notSwitchedOn   = "Not switched on"
	lookAgainText   = "Nothing was switched on. This page shows the board as it is now: look at it and switch it on again."
	switchedOffText = "The board is off: no new step starts, and the steps that run now finish. The Board writer may change it, and Workflow switches it on again."
)

var (
	errOldPage = errors.New("this page is old: open Workflow again and switch the board on there")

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

func (a *app) howtoView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	if base == boardNew {
		return a.newBoardView(ws, id, mac)
	}
	b, ok := a.store.board(ws, base)
	if !ok || len(id) > maxPageIDBytes {
		return sdui.Empty(textGone)
	}
	f := a.branchesFormOf(ref, a.mergeFormOf(ws, id, ref, b, mac), b, mac)
	open := merging(f) || f.Kind == formBranches
	if open && !mac {
		return pageKeys(id, workflowActions(workflowKeyFacts{Form: f.Kind, Alone: true}), a.settingsForm(ws, id, b, f, mac))
	}
	flow := a.flowOf(ws, id, b, mac)
	if step := q.Get(queryStep); !mac && hasStep(flow.rules, step) {
		return pageKeys(id, backActions(), a.stepPageView(ws, id, flow, step))
	}
	picture := mac && a.form(ws, id).Kind == formPicture
	_, merges := finalStep(b)
	switches := switchable(b) && f.Kind != formChange && !open
	keys := workflowActions(workflowKeyFacts{Board: b.ID, Mac: mac, Form: f.Kind, Picture: picture, Steps: mac && !open, Checks: checkable(b), Merges: merges, Suggested: suggested(b) != nil, Switches: switches})
	head := a.boardHeader(ws, id, b, sdui.HeaderProps{}, pictureEntry(id, mac && (picture || flowFree(f.Kind)), picture)...)
	if picture {
		return pageKeys(id, keys, a.pictureView(ws, id, b, flow.rules, head))
	}
	var actions []sdui.Node
	if switchable(b) {
		label := "Switch it on"
		if b.Live {
			label = switchOnChange
		}
		on := sdui.WithVariant(sdui.WithAction(sdui.Button(id+switchOnSuffix+strconv.Itoa(b.Edit), label, "power"), actionSwitchOn), sdui.VariantPrimary)
		if switches {
			on = sdui.WithShortcut(on, "cmd+return")
		}
		actions = append(actions, on)
	}
	change := sdui.WithVariant(sdui.WithAction(sdui.Button(id+changeSuffix, "Change", "sparkles"), actionChangeForm), sdui.VariantSecondary)
	actions = append(actions, dialogButton(change, mac, f.Kind == formChange, func() sdui.Node { return a.changeForm(id) }))
	body := []sdui.Node{pageHeading(nameHowto, a.flowCounts(b, flow), mac, actions...)}
	if f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	if !mac {
		if f.Kind == formChange {
			body = append(body, a.changeForm(id))
		}
		body = append(append(body, flow.waits...), flow.list(id))
		return pageKeys(id, keys, sdui.VStack(append(head, sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetPage)))...))
	}
	var side sdui.Node
	switch {
	case open:
		side = a.settingsForm(ws, id, b, f, mac)
	case flow.at == rowChange:
		side = asideBody(flow.waits...)
	default:
		side = asideBody(a.stepPanel(ws, id, flow, flow.step(), true)...)
	}
	steps := sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(append(body, flow.list(id))...), sectionGap), sdui.InsetPage))
	return pageKeys(id, keys, sdui.VStack(append(head, sdui.WithAside(sdui.Split("horizontal", steps, side)))...))
}

func pageHeading(title, counts string, mac bool, actions ...sdui.Node) sdui.Node {
	words := sdui.MutedText(counts)
	if !mac {
		return sdui.WithGap(sdui.VStack(words, spaced(actions...)), buttonGap)
	}
	return spaced(append([]sdui.Node{sdui.WithGap(sdui.VStack(sdui.TitleText(title), words), headingGap), sdui.Spacer()}, actions...)...)
}

func asideBody(nodes ...sdui.Node) sdui.Node {
	return sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(nodes...), sectionGap), sdui.InsetPage))
}

func (a *app) flowCounts(b Board, flow flowView) string {
	steps := countNoun(len(flow.w.Main), "step")
	if n := len(flow.w.Side); n > 0 {
		steps += fmt.Sprintf(", %d more beside them", n)
	}
	back := 0
	for _, m := range flow.rules.Moves {
		if m.Back {
			back++
		}
	}
	parts := []string{steps}
	if back > 0 {
		parts = append(parts, countNoun(back, "way")+" back")
	}
	version := fmt.Sprintf("version %d", b.Version)
	switch {
	case b.Version == 0:
		parts = append(parts, "a draft, not switched on")
	case !b.Live:
		parts = append(parts, version, "off, no new step starts")
	default:
		parts = append(parts, version)
	}
	if b.Version > 0 && b.Pending != nil {
		parts = append(parts, a.voice("a change waits for you", "a change waits for %s"))
	}
	return joinRow(parts...)
}

func pictureEntry(id string, mac, shown bool) []sdui.Node {
	switch {
	case !mac:
		return nil
	case shown:
		return []sdui.Node{sdui.WithAction(sdui.Button(id+stepsSuffix, "Show the steps", "list.number"), actionEntry)}
	}
	return []sdui.Node{sdui.WithMenu(sdui.WithAction(sdui.Button(id+pictureSuffix, "Full screen picture", "arrow.up.left.and.arrow.down.right"), actionEntry), sdui.MenuWords{Label: "Full screen picture", Group: formPicture})}
}

func (a *app) pictureView(ws, id string, b, rules Board, head []sdui.Node) sdui.Node {
	graph, assumed := a.routePicture(ws, id, b, rules)
	hint := routeHint
	if assumed {
		hint += " · " + assumedHint
	}
	foot := []string{hint}
	if !a.watches() {
		foot = append(foot, a.automationLine(ws, rules)+" · "+wakeCapLine(rules))
	}
	graph.Props["foot"] = foot
	head[0].Props["pick"] = pickLine(id, !a.watches())
	return sdui.VStack(append(head, graph)...)
}

func (a *app) settingsForm(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	if f.Kind == formBranches {
		return a.branchesForm(ws, id, b, f, mac)
	}
	return a.mergeForm(ws, id, b, f, mac)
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

func (a *app) liveChangeNode(ws string, b Board) sdui.Node {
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
		return sdui.Card("warning", "", nodes...)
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
	return sdui.Card("warning", "exclamationmark.triangle", nodes...)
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
	field := sdui.WithLines(sdui.TextField(id+"/form/text", "", "What should change? You can leave this empty."), 4)
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	return sdui.WithAction(sdui.Form(id+"/form", sdui.StrongText("Change the board"), sdui.MutedText("The Board writer changes the board with you. On a live board its change waits until you switch it on."), field, spaced(writerButton(id), cancel)), actionChangeSend)
}

func (a *app) newBoardView(ws, id string, mac bool) sdui.Node {
	var body []sdui.Node
	if f := a.form(ws, id); f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	field := sdui.WithLines(sdui.TextField(id+"/form/text", "", "Tell it in your own words. You can leave this empty."), 5)
	body = append(body, sdui.WithAction(sdui.Form(id+"/form", sdui.WithGap(sdui.VStack(sdui.TitleText("How does your work go?"), sdui.Text(textWriter), field, sdui.HStack(writerButton(id))), 2*formGap)), actionChangeSend))
	header := sdui.Header("New board", sdui.HeaderProps{Meta: "Talk it through", Large: true})
	inset := sdui.InsetReading
	if !mac {
		inset = sdui.InsetPage
	}
	return pageKeys(id, newBoardActions(), sdui.VStack(header, sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), inset))))
}

func writerButton(id string) sdui.Node {
	return sdui.WithForm(primary(sdui.WithAction(sdui.Button(id+"/form/send", writerOpenLabel, "bubble.left"), actionChangeSend)))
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
		if asked := menuCombos[combo]; asked != "" {
			b, ok := a.store.board(ws, base)
			f := a.form(ws, id)
			if !ok || asked == actionTrial && !checkable(b) || asked == actionMergeOpen && merging(f) || asked == actionBranchesOpen && f.Kind == formBranches {
				return nil, nil
			}
			out, _, err := a.boardMenuAct(ctx, ev, id, asked, b, mac)
			return out, err
		}
		if b, ok := a.store.board(ws, base); ok && mac {
			if out, handled, err := a.flowKey(ctx, ws, id, b, combo); handled {
				return out, err
			}
		}
		switch combo {
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case "esc":
			if a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, a.focusKeys(ctx, ws, id)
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
	case actionEntry:
		switch ev.NodeID {
		case id + pictureSuffix:
			return nil, a.showPicture(ctx, ws, id)
		case id + stepsSuffix:
			a.setForm(ws, id, pageForm{})
			return nil, a.focusKeys(ctx, ws, id)
		}
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.openFlowRow(ctx, ws, id, b, row, mac)
	case actionChangeForm:
		if shutsDialog(ev) {
			return nil, a.endDialog(ctx, ws, id, formChange, mac)
		}
		a.setForm(ws, id, pageForm{Kind: formChange})
	case actionOpen:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		s, ok := stepOf(b, step)
		switch {
		case !ok:
			return nil, nil
		case isFinal(s):
			return a.openMerge(ctx, ws, id, b, mac)
		}
		return a.showRole(ctx, ws, b, s.Role, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionChangeSend:
		out, err := a.run(ctx, ev, cmdid.FactoryBoardTalk, boardTalkArgs{Board: b.ID, Text: fields[id+"/form/text"]})
		if err != nil {
			return nil, err
		}
		return a.openWriter(ctx, ws, id, out, mac)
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
	if a.visit != nil {
		a.visit.nav = navTo(place{screenSession, sdui.Params{"session": r.Run}})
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

func primary(n sdui.Node) sdui.Node {
	return sdui.WithShortcut(sdui.WithVariant(n, sdui.VariantPrimary), "cmd+return")
}
