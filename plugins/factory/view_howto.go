package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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

	maxRouteNodes = 16
	maxRouteEdges = 32
	tagNew        = "new"
)

const (
	newBoardKeyLine = "⌘↩ open the Board writer · Esc back"
	writerOpenLabel = "Open the Board writer"
	routeHint       = "Click a step to fill its role"
	assumedHint     = "A dashed step is my assumption, not from your words"
	routeTooBigText = "This route is too big to draw: each step with who takes it and where it goes."
	textWaitsOn     = "**This change waits until you switch it on**"
	checkLabel      = "Check the change"
	notSwitchedOn   = "Not switched on"
	lookAgainText   = "Nothing was switched on. This page shows the board as it is now: look at it and switch it on again."
	switchedOffText = "The board is off: no new step starts, and the steps that run now finish. The Board writer may change it; ⌘↩ switches it on again."
)

var (
	errOldPage = errors.New("this page is old: open Workflow again and switch the board on there")

	howtoKeys    = []string{"t", "c", "m", "shift+e", "shift+b", "shift+t", "shift+w", "shift+j", "esc", "cmd+n"}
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
		return "from your words: " + src.Words, false
	case !ok && b.Template != "":
		return "", false
	}
	return "my assumption", true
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
	}
	var parts []string
	if checkable(b) {
		parts = append(parts, "T check the change")
	}
	parts = append(parts, "C change")
	if _, ok := finalStep(b); ok {
		parts = append(parts, "M merge settings")
	}
	parts = append(parts, "⇧E export")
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
	f := a.mergeFormOf(ws, id, ref, b, mac)
	open := merging(f)
	if open && !mac {
		return pageKeys(id, []string{"esc"}, howtoKeyLine(b, f.Kind), a.mergeForm(ws, id, b, f, mac))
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
	if b.Pending != nil {
		above = append(above, a.liveChangeNode(ws, b, change...))
	}
	if n, ok := a.suggestNode(ws, id, b); ok && !open {
		above = append(above, n)
	}
	route, assumed := a.routeGraph(ws, id, b, rules, mac)
	hint := routeHint
	if m, ok := a.mergeAtOf(b); ok {
		hint += ", or " + m.Name + " to change who decides"
	}
	hint += " · hover for its rules"
	if assumed {
		hint += " · " + assumedHint
	}
	if a.watches() {
		hint = "Hover a step for its rules"
	}
	notes := []sdui.Node{sdui.MutedText(a.automationLine(ws, rules) + " · " + wakeCapLine(rules))}
	if a.watches() {
		notes = nil
	}
	if mac {
		notes = append([]sdui.Node{sdui.MutedText(hint)}, notes...)
	}
	foot := sdui.VStack()
	if len(notes) > 0 {
		foot = sdui.VStack(sdui.Divider(), sdui.WithInset(sdui.WithGap(sdui.VStack(notes...), 4), sdui.InsetPage))
	}
	head := []sdui.Node{boardHeader(b, meta, actions...), boardViews(b, id)}
	if block, ok := a.mergeBlock(ws, id, b, open, mac); ok {
		if mac {
			head = append(head, block)
		} else {
			above = append([]sdui.Node{block}, above...)
		}
	}
	hints := howtoKeyLine(b, f.Kind)
	if !mac {
		body := sdui.WithGap(sdui.VStack(append(above, route, foot)...), 12)
		return pageKeys(id, howtoKeys, hints, sdui.VStack(append(head, sdui.Scroll(body))...))
	}
	if route.Type != "graph" {
		route = sdui.Scroll(route)
	}
	switch {
	case open:
		route = sdui.WithAside(sdui.Split("horizontal", route, a.mergeForm(ws, id, b, f, mac)))
	case len(above) > 0:
		route = sdui.WithAside(sdui.Split("horizontal", route, sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(above...), 12), sdui.InsetPage))))
	}
	return pageKeys(id, howtoKeys, hints, sdui.VStack(append(head, route, foot)...))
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
		return "nobody yet"
	}
	return strings.Join(who, ", ")
}

func (a *app) routeGraph(ws, id string, live, b Board, mac bool) (sdui.Node, bool) {
	order := routeOrder(b)
	names := stepNames(b, order)
	ends := map[string]bool{}
	for _, s := range b.Steps {
		if endStep(b, s) {
			ends[s.ID] = true
		}
	}
	var nodes []sdui.GraphNode
	var edges []sdui.GraphEdge
	anyAssumed := false
	notOn := live.Pending != nil && mergeChanged(live, b)
	for i, sid := range order {
		s, _ := stepOf(b, sid)
		if ends[sid] {
			continue
		}
		text, assumed := sourceLine(b, s.ID)
		anyAssumed = anyAssumed || assumed
		who := a.stepFiller(ws, b, s)
		tips := []string{names[sid] + " · " + who}
		node := sdui.GraphNode{ID: s.ID, Label: names[sid], Detail: who, Start: i == 0, Pending: assumed}
		if isGate(s) {
			node.Kind, node.KindLabel = sdui.KindCheck, "gate"+keySeparator+a.gateWords(ws, b, s)
			gateText, gateAssumed := sourceLine(b, "gate:"+s.ID)
			tips = append(tips, "gate · "+a.ruleLine(ws, b, s))
			if gateText != "" && gateText != text {
				tips = append(tips, "gate "+gateText)
			}
			anyAssumed = anyAssumed || gateAssumed
			node.Pending = node.Pending || gateAssumed
		}
		if text != "" {
			tips = append(tips, text)
		}
		if live.Pending != nil && !hasStep(live, s.ID) {
			node.Tag = tagNew
		}
		if notOn && isFinal(s) && node.Tag == "" {
			node.Tag = tagNotOn
		}
		for _, m := range b.Moves {
			if m.From != s.ID {
				continue
			}
			out := sdui.GraphOut{ID: m.To, Label: "→ " + names[m.To], State: sdui.EdgePlain}
			if ends[m.To] {
				out = sdui.GraphOut{ID: outDone, Label: strings.ToLower(names[m.To]), State: sdui.EdgePlain, End: true}
				node.Outs = append(node.Outs, out)
				continue
			}
			edge := sdui.GraphEdge{From: s.ID, Out: m.To, To: m.To, State: sdui.EdgePlain}
			moveText, _ := sourceLine(b, m.From+">"+m.To)
			tip := names[m.From] + " → " + names[m.To]
			if m.Back {
				out.Label = "↩ " + names[m.To]
				out.State, edge.State = sdui.EdgeNever, sdui.EdgeNever
				tip = names[m.From] + " sends back to " + names[m.To]
				if m.Cap > 0 {
					out.Label += fmt.Sprintf(" · cap %d", m.Cap)
					edge.Label = fmt.Sprintf("back · cap %d", m.Cap)
					tip += fmt.Sprintf(" · up to %d rounds", m.Cap)
				}
			}
			if moveText != "" {
				tip += " · " + moveText
			}
			edge.Tooltip = tip
			node.Outs = append(node.Outs, out)
			edges = append(edges, edge)
		}
		node.Tooltip = strings.Join(tips, "\n")
		nodes = append(nodes, node)
	}
	if !mac {
		return a.routeWithBacks(ws, id, b, nodes), anyAssumed
	}
	if len(nodes) > maxRouteNodes || len(edges) > maxRouteEdges {
		return routeList(id, nodes), anyAssumed
	}
	return sdui.Graph(id+routeSuffix, sdui.GraphProps{Nodes: nodes, Edges: edges, Static: a.watches(), Fill: true, Full: true, FullBack: nameHowto}), anyAssumed
}

func (a *app) routeWithBacks(ws, id string, b Board, nodes []sdui.GraphNode) sdui.Node {
	steps := make([]sdui.RouteStep, 0, len(nodes))
	for _, n := range nodes {
		s, _ := stepOf(b, n.ID)
		step := sdui.RouteStep{ID: n.ID, Label: n.Label, Note: n.Detail, State: sdui.StepAhead}
		if isGate(s) {
			step.Gate = a.gateBrief(ws, b, s)
			if n.Tag == tagNotOn {
				step.Gate += keySeparator + tagNotOn
			}
		}
		var backs []string
		for _, m := range b.Moves {
			if m.From != n.ID || !m.Back {
				continue
			}
			back := "↩ back to " + stepName(b, m.To)
			if m.Cap > 0 {
				back += fmt.Sprintf(", cap %d", m.Cap)
			}
			backs = append(backs, back)
		}
		step.Back = strings.Join(backs, keySeparator)
		steps = append(steps, step)
	}
	return sdui.Route(id+routeSuffix, steps)
}

func (a *app) gateBrief(ws string, b Board, s Step) string {
	parts := []string{"gate"}
	if len(s.Gate.When) > 0 {
		parts = append(parts, "only on "+strings.Join(s.Gate.When, " or ")+" changes")
	}
	return strings.Join(append(parts, a.gateWords(ws, b, s)), keySeparator)
}

func routeList(id string, nodes []sdui.GraphNode) sdui.Node {
	items := make([]sdui.Item, 0, len(nodes))
	for _, n := range nodes {
		outs := make([]string, 0, len(n.Outs))
		for _, o := range n.Outs {
			outs = append(outs, o.Label)
		}
		label := n.Label
		if n.KindLabel != "" {
			label += " · " + n.KindLabel
		}
		items = append(items, sdui.Item{ID: n.ID, Label: label, Caption: strings.Join(append([]string{n.Detail}, outs...), " · "), Icon: "arrow.right.circle"})
	}
	return sdui.VStack(sdui.MutedText(routeTooBigText), sdui.WithAction(sdui.List(id+routeSuffix, items, ""), actionOpen))
}

func (a *app) liveChangeNode(ws string, b Board, last ...sdui.Node) sdui.Node {
	next := *b.Pending
	merge, shown := a.mergeChange(ws, b)
	var changes []ruleRow
	onlyMerge := true
	for i, c := range boardChanges(b, next, a.namesOf(ws)) {
		if shown[c.merge] {
			continue
		}
		onlyMerge = false
		changes = append(changes, changeRow(next, c, i))
	}
	items := make([]sdui.Item, 0, len(changes))
	for _, r := range orderRules(changes) {
		r.item.Disabled, r.item.Strong = true, true
		items = append(items, r.item)
	}
	nodes := []sdui.Node{sdui.Markdown(a.voice(textWaitsOn, "**This change waits until %s switches it on**"))}
	nodes = append(nodes, merge...)
	if onlyMerge {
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
	if b, ok := a.store.board(ws, base); ok {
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
		if out := a.openRole(ws, team, b, s.Role, mac); !mac {
			return out, nil
		}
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
