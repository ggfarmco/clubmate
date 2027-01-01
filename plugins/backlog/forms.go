package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/backlogapi"
)

func onTap(n sdui.Node, a sdui.Action) sdui.Node { return sdui.WithOn(n, sdui.OnTap, a) }

func whenPointer(n sdui.Node) sdui.Node {
	n.When = &sdui.When{Input: "pointer"}
	return n
}

func whenTouch(n sdui.Node) sdui.Node {
	n.When = &sdui.When{Input: "touch"}
	return n
}

func showIf(n sdui.Node, expr string) sdui.Node {
	n.ShowIf = sdui.Expr(expr)
	return n
}

func taskEvent(action, title string, t *Task, more map[string]any, seen ...string) sdui.Action {
	a := sdui.Event(action)
	value := map[string]any{"task": t.ID}
	if len(seen) > 0 {
		value["seen"] = seenOf(t, seen...)
	}
	for name, v := range more {
		value[name] = v
	}
	a.Value, a.Title, a.Target, a.Offline = value, fmt.Sprintf("%s #%d", title, t.ID), taskActivityID(t.ID), offlineOf(action)
	return sdui.WithCant(a, cantWords(action))
}

var cantDo = map[string]string{
	actAdd: "add this task", actSave: "save this task", actNote: "save this note", actStatus: "change the status of this task", actPriority: "change the priority of this task",
	actStart: "start an agent on this task", actStartNow: "start an agent on this task", actDiscuss: "discuss this task", actWorkHere: "start the work on this task",
	actSend: "send this task to a board", actReturn: "return this task to the backlog", actKeep: "keep this task in the backlog", actTakeBack: "take this task back",
	actRelease: "release this task", actDone: "mark this task as done", actClose: "close this task", actDelete: "delete this task",
	actLink: "link this task", actUnlink: "remove this link", actAttach: "attach this", actDetach: "remove this attachment", actDrop: "attach this file",
	openPrefix + "discussion": "open this discussion", openPrefix + "card": "open this card", openPrefix + "session": "open this session",
	actOpenFile: "open this file", actOpenSession: "open this session", actOpenCard: "open this card",
}

// cantWords is what a refused press could not do. "status.todo" takes the words of "status".
func cantWords(action string) string {
	kind, _, _ := strings.Cut(action, ".")
	return cmp.Or(cantDo[action], cantDo[kind])
}

func offlineOf(action string) string {
	if action == actAdd || action == actNote {
		return sdui.OfflineQueue
	}
	return sdui.OfflineRefuse
}

func present(route string, t *Task) sdui.Action {
	cant := map[string]string{routeStart: actStart, routeDiscuss: actDiscuss, routeEdit: actSave}[route]
	return sdui.Action{Do: sdui.DoPresent, Route: route, Params: map[string]any{paramID: strconv.Itoa(t.ID)}, Cant: cantWords(cant)}
}

func presentOnline(route string, t *Task) sdui.Action {
	a := present(route, t)
	a.Offline = sdui.OfflineRefuse
	return a
}

func footer(id, button, variant string) sdui.Node {
	return sdui.HStack(
		onTap(sdui.WithVariant(sdui.Button(id+"-cancel", "Cancel", ""), sdui.VariantSecondary), sdui.Action{Do: sdui.DoDismiss}),
		sdui.WithVariant(sdui.Button(id+"-go", button, ""), variant),
	)
}

func wayButtons(t *Task, top topView) []sdui.Node {
	var buttons []sdui.Node
	for _, w := range top.Actions {
		variant := sdui.VariantSecondary
		switch {
		case w.Primary:
			variant = sdui.VariantPrimary
		case w.Key == releaseKey:
			variant = sdui.VariantGhost
		}
		buttons = append(buttons, wayButton(t, w, variant))
	}
	for _, w := range top.More {
		b := wayButton(t, w, sdui.VariantGhost)
		if w.ID == backlogapi.WayDelete {
			buttons = append(buttons, sdui.WithOverflow(b))
			continue
		}
		buttons = append(buttons, sdui.WithSideEnd(b))
	}
	return buttons
}

func wayButton(t *Task, w backlogapi.Way, variant string) sdui.Node {
	b := sdui.WithVariant(sdui.Button(w.ID, shortLabel(w), w.Icon), variant)
	if w.Key != "" {
		b = sdui.WithShortcut(b, w.Key)
	}
	if w.Detail != "" {
		b = sdui.WithHelp(b, w.Detail)
	}
	switch {
	case w.ID == backlogapi.WayStart:
		return onTap(b, presentOnline(routeStart, t))
	case w.ID == backlogapi.WayDiscuss:
		return onTap(b, presentOnline(routeDiscuss, t))
	case hasForm(w):
		return sdui.WithPopover(b, wayForm(t, w))
	}
	return onTap(b, taskEvent(wayActions[w.ID], shortLabel(w), t, nil, stateFields...))
}

func hasForm(w backlogapi.Way) bool {
	return w.Send != nil || w.Confirm != nil
}

func wayForm(t *Task, w backlogapi.Way) sdui.Node {
	draw := func() sdui.Node { return confirmForm(t, w) }
	if w.Send != nil {
		draw = func() sdui.Node { return sendForm(t, *w.Send) }
	}
	submit := taskEvent(wayActions[w.ID], shortLabel(w), t, nil, stateFields...)
	if w.ID == backlogapi.WayEndDiscuss {
		submit.Cant = "end this discussion"
	}
	return sdui.WithOn(draw(), sdui.OnSubmit, submit)
}

func confirmForm(t *Task, w backlogapi.Way) sdui.Node {
	c, id := *w.Confirm, w.ID+"-form"
	rows := []sdui.Node{backlogapi.FormTitle(w.Icon, c.Title)}
	if c.Reason {
		rows = append(rows, sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(reasonField, "", reasonHint), "Reason"), formReasonLines))
	}
	if c.Message != "" {
		rows = append(rows, sdui.Text(c.Message))
	}
	if c.Detail != "" {
		rows = append(rows, sdui.MutedText(c.Detail))
	}
	variant := sdui.VariantPrimary
	if c.Danger {
		variant = sdui.VariantDanger
	}
	form := sdui.Form(id, append(rows, footer(id, c.Button, variant))...)
	if c.Reason {
		form = sdui.WithNeedsAny(form, []string{reasonField})
	}
	return form
}

func sendForm(t *Task, c backlogapi.SendChoices) sdui.Node {
	first := c.Boards[0]
	title, button := fmt.Sprintf("Send #%d to %s?", t.ID, first.Title), "Send"
	step := func(b backlogapi.Board) string { return "First step · " + b.FirstStep }
	options := make([]sdui.ChoiceOption, 0, len(c.Boards))
	for i, b := range c.Boards {
		options = append(options, sdui.ChoiceOption{Value: b.ID, Label: b.Title, Description: step(b), On: i == 0})
	}
	if len(c.Boards) > 1 {
		title = fmt.Sprintf("Send #%d to a board", t.ID)
	}
	text := sdui.MutedText(c.Text)
	if c.Cut {
		text = sdui.Text(c.Text)
	}
	return sdui.Form("send-form", backlogapi.FormTitle(backlogapi.BoardIcon, title),
		sdui.Choice(boardField, sdui.ChoiceProps{Style: "radio", Options: options}),
		sdui.HStack(sdui.MutedText("Includes"), sdui.Text(c.Includes)), text, footer("send", button, sdui.VariantPrimary))
}

func modeRows(cat agentpick.Catalog) []sdui.Node {
	row := func(id, agent string) sdui.Node {
		return showIf(sdui.HStack(sdui.MutedText("Mode"), sdui.Select(modeField+"."+id, modeOptions(cat, agent), "")), "field('agent') == '"+strings.ReplaceAll(id, "'", "")+"'")
	}
	rows := []sdui.Node{row("default", "")}
	for _, a := range cat.Agents {
		if a.Blocked == "" {
			rows = append(rows, row(a.Agent, a.Agent))
		}
	}
	return rows
}

func whereRow(t *Task) sdui.Node {
	return sdui.HStack(sdui.MutedText("Where"), sdui.Select(whereField, whereOptions(t), ""))
}

func newForm() sdui.Node {
	form := sdui.Form("new",
		sdui.TextField(fieldTitle, "", "Title"),
		sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(descriptionField, "", "Description (Markdown)"), "Description"), formLines),
		sdui.HStack(sdui.MutedText("Priority"), sdui.Select(fieldPriority, options(priorities, nil), priorityNormal)),
		sdui.HStack(sdui.MutedText("Status"), sdui.Select(fieldStatus, options(moveTargets, statusLabels), statusTodo)),
		sdui.MutedText("Agents pick up Todo tasks; Idea and Not now wait for you."),
		footer("new", "Add", sdui.VariantPrimary))
	return sdui.WithOn(sdui.WithNeedsAny(form, []string{fieldTitle}), sdui.OnSubmit, addEvent())
}

func addEvent() sdui.Action {
	a := sdui.Event(actAdd)
	a.Offline, a.Title, a.Target = offlineOf(actAdd), sdui.X("'Add “' + field('title') + '”'"), sdui.X("field('title')")
	return sdui.WithCant(a, cantWords(actAdd))
}

func editForm(t *Task) sdui.Node {
	rows := []sdui.Node{
		backlogapi.FormTitle("pencil", fmt.Sprintf("Edit #%d", t.ID)),
		sdui.TextField(fieldTitle, t.Title, "Title"),
		sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(descriptionField, t.Description, "Description (Markdown)"), "Description"), formLines),
		sdui.HStack(sdui.MutedText("Priority"), sdui.Select(fieldPriority, options(priorities, nil), t.Priority)),
		sdui.HStack(sdui.MutedText("Status"), statusControl(t)),
		footer("edit", "Save", sdui.VariantPrimary),
	}
	return sdui.WithOn(sdui.Form("edit", rows...), sdui.OnSubmit, taskEvent(actSave, "Edit", t, nil, formFields...))
}

func statusControl(t *Task) sdui.Node {
	if t.Status == statusInProgress {
		return sdui.Text(statusLabels[t.Status])
	}
	statuses := editStatuses
	if t.Status == statusWontDo {
		statuses = append(slices.Clone(editStatuses), statusWontDo)
	}
	return sdui.Select(fieldStatus, options(statuses, statusLabels), t.Status)
}

var swipes = map[string]*sdui.Swipe{
	actStartNow: {Edge: sdui.SwipeLeading, Icon: "play.fill", Tone: "accent"},
	actRelease:  {Edge: sdui.SwipeLeading, Icon: "arrow.uturn.backward"}, actTakeBack: {Edge: sdui.SwipeLeading, Icon: "arrow.uturn.backward"},
	actDone: {Edge: sdui.SwipeTrailing, Icon: "checkmark", Tone: "success"}, askPrefix + backlogapi.WayDone: {Edge: sdui.SwipeTrailing, Icon: "checkmark", Tone: "success"},
	askPrefix + backlogapi.WayWontDo: {Edge: sdui.SwipeTrailing, Icon: statusIcons[statusWontDo]},
}

func shortLabel(w backlogapi.Way) string {
	if w.ID == backlogapi.WayDiscuss {
		return "Discuss"
	}
	return w.Label
}

func allEntries() []sdui.MenuEntry {
	open := func(way, label string) sdui.MenuEntry {
		return sdui.MenuEntry{Action: wayActions[way], Label: label, Key: "cmd+return"}
	}
	ask := func(way, label, key string) sdui.MenuEntry {
		return sdui.MenuEntry{Action: askPrefix + way, Label: label, Key: key}
	}
	var moves, order []sdui.MenuEntry
	for _, s := range moveTargets {
		moves = append(moves, sdui.MenuEntry{Action: actionFor(actStatus, s), Label: statusLabels[s]})
	}
	for _, p := range priorities {
		order = append(order, sdui.MenuEntry{Action: actionFor(actPriority, p), Label: priorityNames[p]})
	}
	all := []sdui.MenuEntry{
		{Action: actStart, Label: "Start agent", Key: "cmd+return", When: &sdui.When{Input: "pointer"}},
		{Action: actStartNow, Label: "Start agent", When: &sdui.When{Input: "touch"}},
		open(backlogapi.WayOpenDiscuss, "Open discussion"), open(backlogapi.WayOpenCard, "Open card"), open(backlogapi.WayOpenSession, "Open session"),
		{Action: actDiscuss, Label: "Discuss", Key: "t"},
		{Action: actWorkHere, Label: "Start work here", Key: "n"},
		ask(backlogapi.WaySend, "Send to board", "f"),
		{Action: actKeep, Label: "Keep in backlog", Key: "x"},
		ask(backlogapi.WayEndDiscuss, "End discussion", "x"), ask(backlogapi.WayReturn, "Return to backlog", "x"),
		{Action: actTakeBack, Label: "Take back", Key: "x"},
		{Action: actRelease, Label: "Release", Key: "x"},
		{Action: actStatus, Label: "Status", Divider: true, Children: moves},
		{Action: actPriority, Label: "Priority", Children: order},
		{Action: actDone, Label: "Done", Divider: true},
		ask(backlogapi.WayDone, "Done", ""), ask(backlogapi.WayWontDo, "Won't do", ""),
		{Action: askPrefix + backlogapi.WayDelete, Label: "Delete", Key: "cmd+delete", Divider: true, Destructive: true},
	}
	for i := range all {
		all[i].Swipe = swipes[all[i].Action]
		all[i].Offline = offlineOf(all[i].Action)
		for j := range all[i].Children {
			all[i].Children[j].Offline = sdui.OfflineRefuse
		}
	}
	return all
}

func priorityWords(priority string) (string, string) {
	if priority == priorityNormal || priority == "" {
		return "", ""
	}
	return priorityNames[priority], strings.Fields(priorityText[priority])[0]
}

func menuActions(t *Task, cur owner, at places) []string {
	var out []string
	for _, w := range slices.Concat(ways(t, cur, at), moreWays(t, at)) {
		action := wayActions[w.ID]
		if hasForm(w) || w.ID == backlogapi.WaySend {
			action = askPrefix + w.ID
		}
		out = append(out, action)
		if action == actStart {
			out = append(out, actStartNow)
		}
	}
	if at.reads {
		return out
	}
	if t.Board == nil {
		out = append(out, actStatus)
	}
	return append(out, actPriority)
}

func menuOff(t *Task, cur owner, at places) []string {
	has := menuActions(t, cur, at)
	off := []string{actionFor(actPriority, t.Priority)}
	if t.Board == nil && slices.Contains(moveTargets, t.Status) {
		off = append(off, actionFor(actStatus, t.Status))
	}
	for _, e := range entries {
		if !slices.Contains(has, e.Action) {
			off = append(off, e.Action)
		}
	}
	return off
}

func pageMenu(t *Task, cur owner, at places) []sdui.MenuEntry {
	off, item := menuOff(t, cur, at), strconv.Itoa(t.ID)
	var menu []sdui.MenuEntry
	for _, e := range entries {
		if e.Action == actStartNow || slices.Contains(off, e.Action) {
			continue
		}
		if e.Action == wayActions[backlogapi.WayOpenSession] && cur.run != "" {
			e.Label = "Open run"
		}
		e.When, e.Item, e.Children = nil, item, slices.Clone(e.Children)
		for i := range e.Children {
			e.Children[i].Item, e.Children[i].Disabled = item, slices.Contains(off, e.Children[i].Action)
		}
		menu = append(menu, e)
	}
	return menu
}

// rowEntries are the entries that the menu of a row can have for this reader.
func rowEntries(at places) []sdui.MenuEntry {
	if !at.reads {
		return entries
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e sdui.MenuEntry) bool { return !strings.HasPrefix(e.Action, openPrefix) })
}

var entries = allEntries()
