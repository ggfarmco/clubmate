package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/factoryapi"
)

type detail struct {
	owners map[string]owner
	linked map[int]Task
	boards []backlogapi.Board
	cards  *factoryapi.Refs
	pages  []wikiPage
	root   string
}

func pageView(t *Task, d detail) sdui.Node {
	top := topOf(t, d.owners, d.boards, d.linked)
	state := top.State.header()
	if state == nil {
		state = &sdui.HeaderState{Place: statusLabels[t.Status], Text: "saved", Idle: true}
	}
	state.Field, state.Places = fieldStatus, statusLabels
	header := sdui.Header(t.Title, sdui.HeaderProps{Number: fmt.Sprintf("#%d", t.ID), Field: fieldTitle, State: state, Fields: valuesOf(t), Menu: pageMenu(t, d.owners[t.ClaimedBy], len(d.boards) > 0)}, wayButtons(t, top)...)
	header.ID = "heading"
	menu := taskEvent(actionFor(actStatus, statusTodo), "", t, nil, rowFields...)
	menu.Title = editWords(t)
	header = withOn(header, sdui.OnMenu, menu)
	fields := append([]sdui.Node{whenPointer(properties(t)), sdui.Divider()}, description(t, d)...)
	form := []sdui.Node{header, touchFacts(t), sdui.WithGap(sdui.VStack(fields...), sectionGap)}
	save := taskEvent(actSave, "Edit", t, nil, formFields...)
	if t.Description == "" {
		save = sdui.Seq(sdui.Action{Do: sdui.DoSet, State: stateEditing, Value: sdui.X("!empty(field('" + descriptionField + "'))")}, save)
	}
	edit := withOn(sdui.WithAutosave(sdui.Form("edit", form...)), sdui.OnSubmit, save)
	children := append([]sdui.Node{edit}, linksView(t, d)...)
	children = append(children, cardsView(t, d.cards.OnTask(t.ID))...)
	children = append(children, attachmentsView(t)...)
	if n := len(ownerHistory(*t)); n >= minLaneMoves {
		children = append(children, whenPointer(withOn(ownerLanes(t, d.owners), sdui.OnSelect, sdui.Event(actOpenMove))), ownerRows(t, d.owners))
	} else if n > 0 {
		children = append(children, ownerRows(t, d.owners))
	}
	added := fmt.Sprintf("Added%s by %s · updated%s", when(t.CreatedAt), labelOf(d.owners, t.CreatedBy), when(t.UpdatedAt))
	children = append(children, whenTouch(sdui.MutedText(strings.ReplaceAll(added, "d · ", "d "))))
	return sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(children...), sectionGap), sdui.InsetColumn))
}

func touchFacts(t *Task) sdui.Node {
	rows := []sdui.Node{sdui.HStack(append(statusFacts(t), sdui.Spacer(), onTap(sdui.WithVariant(sdui.Button("open-edit", "Edit", "pencil"), sdui.VariantGhost), present(routeEdit, t)))...)}
	label := map[string]string{statusNotNow: "Move to Todo", statusDone: "Reopen", statusWontDo: "Reopen"}[t.Status]
	if label != "" {
		reopen := taskEvent(actionFor(actStatus, statusTodo), "Edit", t, nil, stateFields...)
		reopen.Change = changeOf(fieldStatus, statusTodo)
		rows = append(rows, showIf(sdui.HStack(onTap(sdui.WithVariant(sdui.Button("reopen", label, "arrow.uturn.backward"), sdui.VariantSecondary), reopen)), isStatus(t.Status)))
	}
	if len(t.Tags) > 0 {
		rows = append(rows, sdui.HStack(sdui.MutedText("Tags"), sdui.Text(strings.Join(t.Tags, ", "))))
	}
	if t.Note != "" {
		rows = append(rows, sdui.Card("", "", sdui.Text(t.Note)))
	}
	return whenTouch(sdui.VStack(rows...))
}

// statusFacts has a row for each status that a waiting change can give, and the client shows the one that holds.
func statusFacts(t *Task) []sdui.Node {
	var out []sdui.Node
	for _, status := range slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(editStatuses), t.Status)))) {
		words := sdui.Text(statusLabels[status])
		if status == t.Status {
			if _, mark := priorityWords(t.Priority); mark != "" {
				words = sdui.Text(statusLabels[status] + " · " + priorityText[t.Priority])
			}
		}
		field := "field('" + fieldPriority + "') == '"
		words.Bind = map[string]sdui.Expr{"text": sdui.Expr(fmt.Sprintf(`%s + (%s%s' ? ' · %s' : %s%s' ? ' · %s' : '')`, quoted(statusLabels[status]), field, priorityHigh, priorityText[priorityHigh], field, priorityLow, priorityText[priorityLow]))}
		out = append(out, showIf(sdui.Icon(statusIcons[status]), isStatus(status)), showIf(words, isStatus(status)))
	}
	return out
}

func isStatus(status string) string {
	return "field('" + fieldStatus + "') == '" + status + "'"
}

func statusWaiting(t *Task) sdui.Expr {
	var src strings.Builder
	for _, status := range moveTargets {
		fmt.Fprintf(&src, "%s ? %s : ", isStatus(status), quoted(statusLabels[status]))
	}
	return sdui.Expr(src.String() + quoted(statusLabels[t.Status]))
}

func quoted(text string) string { return "'" + strings.ReplaceAll(text, "'", `\'`) + "'" }

func editWords(t *Task) string { return fmt.Sprintf("Edit #%d", t.ID) }

func ownerRows(t *Task, owners map[string]owner) sdui.Node {
	history := ownerHistory(*t)
	items := make([]sdui.Item, 0, len(history))
	for i, m := range history {
		item := sdui.Item{ID: fmt.Sprintf("%s%s%d", m.Owner, ownerMark, i), Label: cmp.Or(m.RunTitle, labelOf(owners, m.Owner)), Caption: moveWords(m) + when(m.At), Icon: "person", Disabled: true}
		if strings.HasPrefix(m.Owner, sessionPfx) {
			item.Icon, item.Disabled = "sparkles", false
		}
		if m.failed() {
			item.Icon, item.Tone = failedIcon, toneDanger
		}
		items = append(items, item)
	}
	list := withOn(sdui.List("owner-rows", items, ""), sdui.OnSelect, taskEvent(actOpenSession, "Open session", t, map[string]any{"session": sdui.X("item.id")}))
	return whenTouch(sdui.VStack(sdui.MutedText(counted("Owners", len(items))), list))
}

func properties(t *Task) sdui.Node {
	status := statusControl(t)
	if status.Type == "select" {
		status = sdui.WithPlain(sdui.WithShortcut(status, "s"))
	} else {
		status.Bind = map[string]sdui.Expr{"text": statusWaiting(t)}
	}
	note := sdui.WithPlain(sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(noteField, t.Note, "Note — progress or result, from you or an agent"), "Note"), noteLines))
	notes := []sdui.Node{sdui.MutedText("Note"), note}
	if t.Note == "" {
		start := sdui.Seq(sdui.Action{Do: sdui.DoSet, State: stateNoting, Value: true}, sdui.Action{Do: sdui.DoFocus, Target: noteField})
		add := onTap(sdui.WithVariant(sdui.Button("noteOpen", "Add a note", "plus"), sdui.VariantGhost), start)
		notes = []sdui.Node{sdui.MutedText("Note"), showIf(add, "!"+stateNoting), showIf(note, stateNoting)}
	}
	return sdui.WithGap(sdui.VStack(
		sdui.HStack(sdui.MutedText("Status"), status),
		sdui.HStack(sdui.MutedText("Priority"), sdui.WithPlain(sdui.WithShortcut(sdui.Select(fieldPriority, options(priorities, priorityText), t.Priority), "p"))),
		sdui.HStack(sdui.MutedText("Tags"), sdui.WithPlain(sdui.WithFieldLabel(sdui.TextField(tagsField, strings.Join(t.Tags, ", "), "Tags — comma-separated words"), "Tags"))),
		sdui.HStack(notes...),
	), rowGap)
}

func description(t *Task, d detail) []sdui.Node {
	field := whenPointer(sdui.HStack(sdui.MutedText("Description"), sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(descriptionField, t.Description, "Description — markdown"), "Description"), formLines)))
	if t.Description == "" {
		return []sdui.Node{field}
	}
	toggle := func(id, label, shown string) sdui.Node {
		steps := []sdui.Action{{Do: sdui.DoToggle, State: stateEditing}}
		if id == "describe" {
			steps = append(steps, sdui.Action{Do: sdui.DoFocus, Target: descriptionField})
		}
		return whenPointer(showIf(onTap(sdui.WithShortcut(sdui.WithVariant(sdui.Button(id, label, "pencil"), sdui.VariantGhost), "e"), sdui.Seq(steps...)), shown))
	}
	html := describe(t.Description, d.linked, d.cards)
	doc := withOn(sdui.Document("doc", sdui.DocumentProps{HTML: html, Rev: descriptionRev(html), Size: sdui.SizeFit}), sdui.OnSelect, sdui.Event(actOpenDoc))
	return []sdui.Node{
		sdui.HStack(sdui.MutedText("Description"), sdui.Spacer(), toggle("describe", "Edit", "!"+stateEditing), toggle("described", "Done editing", stateEditing)),
		showIf(doc, "!"+stateEditing), showIf(field, stateEditing),
	}
}

func counted(title string, n int) string {
	if n == 0 {
		return title
	}
	return fmt.Sprintf("%s · %d", title, n)
}

func linksView(t *Task, d detail) []sdui.Node {
	items := make([]sdui.Item, 0, len(t.Links))
	for _, l := range t.Links {
		o, ok := d.linked[l.Task]
		if !ok {
			continue
		}
		items = append(items, sdui.Item{
			ID: strconv.Itoa(l.Task), Label: titleOf(&o), Detail: linkWords[l.Kind] + " · " + strings.ToLower(statusLabels[o.Status]), Icon: statusIcons[o.Status],
			Menu: []sdui.MenuEntry{{Action: actUnlink, Label: "Remove link"}}, Activity: taskActivityID(l.Task),
		})
	}
	pages, sessions := pageItems(t, d.pages), sessionItems(t, d.owners)
	open := sdui.Seq(sdui.Action{Do: sdui.DoToggle, State: stateLinking}, sdui.Action{Do: sdui.DoFocus, Target: linkField})
	add := whenPointer(onTap(sdui.WithVariant(sdui.Button("linkOpen", "Link", "plus"), sdui.VariantGhost), open))
	out := []sdui.Node{sdui.HStack(sdui.MutedText(counted("Links", len(items)+len(pages)+len(sessions))), sdui.Spacer(), add)}
	if len(items) > 0 {
		list := withOn(sdui.List("links", items, ""), sdui.OnSelect, sdui.Push(routeTask, map[string]any{paramID: sdui.X("item.id")}, sdui.X("item.label")))
		out = append(out, withOn(list, sdui.OnMenu, taskEvent(actUnlink, "Remove link", t, map[string]any{"link": sdui.X("item.id")})))
	}
	if len(pages) > 0 {
		out = append(out, withOn(sdui.List("pages", pages, ""), sdui.OnSelect, sdui.Push("wiki.page", map[string]any{"page": sdui.X("item.id")}, sdui.X("item.label"))))
	}
	if len(sessions) > 0 {
		out = append(out, withOn(sdui.List("sessions", sessions, ""), sdui.OnSelect, taskEvent(actOpenSession, "Open session", t, map[string]any{"session": sdui.X("item.id")})))
	}
	form := sdui.Form("link-form", sdui.WithFieldLabel(sdui.TextField(linkField, "", "Link a task — blocks #3, blocked by #5, relates #7"), "Link"))
	submit := sdui.Seq(taskEvent(actLink, "Link", t, nil), sdui.Action{Do: sdui.DoSet, State: stateLinking, Value: false})
	view := sdui.VStack(append(out, whenPointer(showIf(withOn(form, sdui.OnSubmit, submit), stateLinking)))...)
	if len(items)+len(pages)+len(sessions) == 0 {
		view = whenPointer(view)
	}
	return []sdui.Node{view}
}

func cardsView(t *Task, cards []factoryapi.CardRef) []sdui.Node {
	if len(cards) == 0 {
		return nil
	}
	items, at := make([]sdui.Item, 0, len(cards)), map[string]time.Time{}
	for _, c := range cards {
		items = append(items, cardcall.Row(c))
		if !c.At.IsZero() {
			at[c.ID] = c.At
		}
	}
	list := withOn(sdui.List("cards", items, "").WithFocus("none"), sdui.OnSelect, taskEvent(actOpenCard, "Open card", t, map[string]any{"card": sdui.X("item.id")}))
	return []sdui.Node{sdui.VStack(sdui.MutedText(counted("Cards", len(items))), withOn(list, sdui.OnMenu, taskEvent(actDetach, "Detach", t, map[string]any{"card": sdui.X("item.id"), "at": at})))}
}

func attachmentsView(t *Task) []sdui.Node {
	kinds := map[string][]sdui.Item{}
	for i, a := range t.Attachments {
		item := sdui.Item{ID: attachmentID(t.Attachments, i), Label: cmp.Or(a.Title, a.Ref), Detail: attachWords[a.Kind], Icon: attachIcons[a.Kind], Menu: []sdui.MenuEntry{{Action: actDetach, Label: "Remove attachment"}}}
		if a.Kind == attachFile || a.Kind == attachImage {
			item.Truncate = "middle"
		}
		opens := attachmentOf(a, "").Opens
		if item.ID != a.Ref || opens == opensSystem {
			opens = opensEditor
		}
		kinds[opens] = append(kinds[opens], item)
	}
	out := []sdui.Node{sdui.MutedText(counted("Attachments", len(t.Attachments)))}
	for _, list := range []struct {
		opens string
		open  sdui.Action
	}{
		{opensDoc, sdui.Push("docs.doc", map[string]any{"path": sdui.X(stateRoot + " + '/' + item.id")}, sdui.X("item.label"))},
		{opensEditor, taskEvent(actOpenFile, "Open file", t, map[string]any{"ref": sdui.X("item.id")})},
		{opensURL, sdui.Action{Do: sdui.DoOpenURL, Value: sdui.X("item.id")}},
	} {
		if items := kinds[list.opens]; len(items) > 0 {
			node := withOn(sdui.List("attachments-"+list.opens, items, ""), sdui.OnSelect, list.open)
			out = append(out, withOn(node, sdui.OnMenu, taskEvent(actDetach, "Remove attachment", t, map[string]any{"ref": sdui.X("item.id")})))
		}
	}
	drop := sdui.Event(actDrop)
	drop.Offline = sdui.OfflineRefuse
	field := withOn(sdui.WithDrop(sdui.WithFieldLabel(sdui.TextField(attachField, "", "Drop files, paste a link, or @ a file"), "Attachment")), sdui.OnDrop, drop)
	form := withOn(sdui.Form("attach-form", field), sdui.OnSubmit, taskEvent(actAttach, "Attach", t, nil))
	view := sdui.WithGap(sdui.VStack(append(out, whenPointer(form))...), titleGap)
	if len(t.Attachments) == 0 {
		view = whenPointer(view)
	}
	return []sdui.Node{view}
}

func attachmentID(all []Attachment, i int) string {
	a := all[i]
	if slices.IndexFunc(all, func(b Attachment) bool { return b.Ref == a.Ref }) == i {
		return a.Ref
	}
	return strings.Join([]string{a.Kind, a.Title, a.Ref}, "|")
}

func attachmentAt(all []Attachment, id string) int {
	for i := range all {
		if attachmentID(all, i) == id {
			return i
		}
	}
	return -1
}

func emptyView(home bool) sdui.Node {
	form := sdui.Form("new", sdui.HStack(sdui.WithFieldLabel(sdui.TextField(fieldTitle, "", "New task…"), "Title"), sdui.WithVariant(sdui.Button("add", "Add", "plus"), sdui.VariantPrimary)))
	text := emptyText
	if home {
		text = homeEmptyText
	}
	empty := sdui.EmptyState(text, sdui.EmptyProps{Title: "Nothing in the backlog", Icon: "checklist", Center: true})
	empty.Children = []sdui.Node{withOn(form, sdui.OnSubmit, addEvent()), lifecycle()}
	return sdui.Scroll(sdui.VStack(empty))
}
