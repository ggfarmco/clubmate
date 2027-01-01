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
	at     places
	cards  *factoryapi.Refs
	pages  []wikiPage
	root   string
}

func pageView(t *Task, d detail) sdui.Node {
	top := topOf(t, d.owners, d.at, d.linked)
	if d.at.reads {
		return readView(t, d, top)
	}
	state := top.State.header()
	if state == nil {
		state = &sdui.HeaderState{Place: statusLabels[t.Status], Text: "saved", Idle: true}
	}
	header := sdui.Header(t.Title, sdui.HeaderProps{Number: fmt.Sprintf("#%d", t.ID), Field: fieldTitle, State: state, Menu: pageMenu(t, d.owners[t.ClaimedBy], d.at)}, wayButtons(t, top)...)
	header.ID = "heading"
	menu := taskEvent(actionFor(actStatus, statusTodo), "", t, nil, rowFields...)
	// Every entry of the menu goes through this event, so a refusal names the entry and not the status.
	menu.Cant = nil
	header = sdui.WithOn(header, sdui.OnMenu, menu)
	fields := append([]sdui.Node{whenPointer(properties(t)), sdui.Divider()}, description(t, d)...)
	form := []sdui.Node{header, touchFacts(t), sdui.WithGap(sdui.VStack(fields...), sectionGap)}
	save := taskEvent(actSave, "Edit", t, nil, formFields...)
	if t.Description == "" {
		save = sdui.Seq(sdui.Action{Do: sdui.DoSet, State: stateEditing, Value: sdui.X("!empty(field('" + descriptionField + "'))")}, save)
	}
	edit := sdui.WithOn(sdui.WithAutosave(sdui.Form("edit", form...)), sdui.OnSubmit, save)
	return pageOf(t, d, edit, taskNote(t))
}

// readView is the page for a person who may not change tasks: the same facts as text, and only the ways that open a place.
func readView(t *Task, d detail, top topView) sdui.Node {
	state := top.State.header()
	if state == nil {
		state = &sdui.HeaderState{Place: statusLabels[t.Status], Idle: true}
	}
	header := sdui.Header(t.Title, sdui.HeaderProps{Number: fmt.Sprintf("#%d", t.ID), State: state, Menu: pageMenu(t, d.owners[t.ClaimedBy], d.at)}, wayButtons(t, top)...)
	header.ID = "heading"
	menu := taskEvent(wayActions[backlogapi.WayOpenSession], "", t, nil)
	menu.Cant = nil
	parts := []sdui.Node{sdui.WithOn(header, sdui.OnMenu, menu), sdui.VStack(factRows(t)...)}
	if t.Description != "" {
		parts = append(parts, sdui.VStack(sdui.MutedText("Description"), descriptionText(t, d)))
	}
	if t.Note != "" {
		parts = append(parts, sdui.VStack(sdui.MutedText("Note"), sdui.Text(t.Note)))
	}
	return pageOf(t, d, parts...)
}

func pageOf(t *Task, d detail, children ...sdui.Node) sdui.Node {
	children = append(children, linksView(t, d)...)
	children = append(children, cardsView(t, d)...)
	children = append(children, attachmentsView(t, d.at)...)
	if n := len(ownerHistory(*t)); len(handOvers(*t)) >= minLaneMoves {
		children = append(children, whenPointer(sdui.WithOn(ownerLanes(t, d.owners), sdui.OnSelect, sdui.Event(actOpenMove))), ownerRows(t, d.owners))
	} else if n > 0 {
		children = append(children, ownerRows(t, d.owners))
	}
	if t.EditedBy != "" {
		children = append(children, sdui.MutedText("Edited by "+labelOf(d.owners, t.EditedBy)+when(t.EditedAt)))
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
		rows = append(rows, sdui.HStack(onTap(sdui.WithVariant(sdui.Button("reopen", label, "arrow.uturn.backward"), sdui.VariantSecondary), reopen)))
	}
	return whenTouch(sdui.VStack(append(rows, tagFacts(t)...)...))
}

func factRows(t *Task) []sdui.Node {
	return append([]sdui.Node{sdui.HStack(statusFacts(t)...)}, tagFacts(t)...)
}

func tagFacts(t *Task) []sdui.Node {
	if len(t.Tags) == 0 {
		return nil
	}
	return []sdui.Node{sdui.HStack(sdui.MutedText("Tags"), sdui.Text(strings.Join(t.Tags, ", ")))}
}

func statusFacts(t *Task) []sdui.Node {
	words := statusLabels[t.Status]
	if _, mark := priorityWords(t.Priority); mark != "" {
		words += " · " + priorityText[t.Priority]
	}
	return []sdui.Node{sdui.Icon(statusIcons[t.Status]), sdui.Text(words)}
}

func ownerRows(t *Task, owners map[string]owner) sdui.Node {
	history := ownerHistory(*t)
	items := make([]sdui.Item, 0, len(history))
	for i, m := range history {
		item := sdui.Item{ID: fmt.Sprintf("%s%s%d", m.Owner, ownerMark, i), Label: cmp.Or(m.RunTitle, labelOf(owners, m.Owner)), Caption: moveWords(m) + when(m.At), Icon: personIcon, Disabled: true}
		if strings.HasPrefix(m.Owner, sessionPfx) {
			item.Icon, item.Disabled = "sparkles", false
		}
		if m.failed() {
			item.Icon, item.Tone = failedIcon, toneDanger
		}
		items = append(items, item)
	}
	list := sdui.WithOn(sdui.List("owner-rows", items, ""), sdui.OnSelect, taskEvent(actOpenSession, "Open session", t, map[string]any{"session": sdui.X("item.id")}))
	return whenTouch(sdui.VStack(sdui.MutedText(counted("Owners", len(items))), list))
}

func properties(t *Task) sdui.Node {
	status := statusControl(t)
	if status.Type == "select" {
		status = sdui.WithPlain(sdui.WithShortcut(status, "s"))
	}
	return sdui.WithGap(sdui.VStack(
		sdui.HStack(sdui.MutedText("Status"), status),
		sdui.HStack(sdui.MutedText("Priority"), sdui.WithPlain(sdui.WithShortcut(sdui.Select(fieldPriority, options(priorities, priorityText), t.Priority), "p"))),
		sdui.HStack(sdui.MutedText("Tags"), sdui.WithPlain(sdui.WithFieldLabel(sdui.TextField(tagsField, strings.Join(t.Tags, ", "), "Tags — comma-separated words"), "Tags"))),
	), rowGap)
}

// Keep Note outside the task edit form. Only the note can wait offline.
func taskNote(t *Task) sdui.Node {
	note := sdui.WithPlain(sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(noteField, t.Note, "Note — progress or result, from you or an agent"), "Note"), noteLines))
	note = sdui.WithOn(sdui.WithAutosave(sdui.Form("noting", note)), sdui.OnSubmit, taskEvent(actNote, "Note", t, nil, fieldNote))
	notes := []sdui.Node{sdui.MutedText("Note"), note}
	if t.Note == "" {
		start := sdui.Seq(sdui.Action{Do: sdui.DoSet, State: stateNoting, Value: true}, sdui.Action{Do: sdui.DoFocus, Target: noteField})
		add := onTap(sdui.WithVariant(sdui.Button("noteOpen", "Add a note", "plus"), sdui.VariantGhost), start)
		shown := stateNoting + " || !empty(field('" + noteField + "'))"
		notes = []sdui.Node{sdui.MutedText("Note"), showIf(add, "!("+shown+")"), showIf(note, shown)}
	}
	return sdui.WithGap(sdui.HStack(notes...), noteGap)
}

func description(t *Task, d detail) []sdui.Node {
	// Keep the editor at the same position when the first save adds the preview.
	header := sdui.HStack(sdui.MutedText("Description"), sdui.Spacer())
	field := whenPointer(sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(descriptionField, t.Description, "Description — markdown"), "Description"), formLines))
	if t.Description == "" {
		return []sdui.Node{whenPointer(header), field}
	}
	toggle := func(id, label, shown string) sdui.Node {
		steps := []sdui.Action{{Do: sdui.DoToggle, State: stateEditing}}
		if id == "describe" {
			steps = append(steps, sdui.Action{Do: sdui.DoFocus, Target: descriptionField})
		}
		return whenPointer(showIf(onTap(sdui.WithShortcut(sdui.WithVariant(sdui.Button(id, label, "pencil"), sdui.VariantGhost), "e"), sdui.Seq(steps...)), shown))
	}
	header.Children = append(header.Children, toggle("describe", "Edit", "!"+stateEditing), toggle("described", "Done editing", stateEditing))
	return []sdui.Node{header, showIf(field, stateEditing), showIf(descriptionText(t, d), "!"+stateEditing)}
}

func descriptionText(t *Task, d detail) sdui.Node {
	html := describe(t.Description, d.linked, d.cards)
	return sdui.WithOn(sdui.Document("doc", sdui.DocumentProps{HTML: html, Rev: descriptionRev(html), Size: sdui.SizeFit}), sdui.OnSelect, sdui.Event(actOpenDoc))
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
		item := sdui.Item{
			ID: strconv.Itoa(l.Task), Label: titleOf(&o), Detail: linkWords[l.Kind] + " · " + strings.ToLower(statusLabels[o.Status]), Icon: statusIcons[o.Status],
			Activity: taskActivityID(l.Task),
		}
		if !d.at.reads {
			item.Menu = []sdui.MenuEntry{{Action: actUnlink, Label: "Remove link"}}
		}
		items = append(items, item)
	}
	pages, sessions := pageItems(t, d.pages), sessionItems(t, d.owners)
	all := len(items) + len(pages) + len(sessions)
	if d.at.reads && all == 0 {
		return nil
	}
	open := sdui.Seq(sdui.Action{Do: sdui.DoToggle, State: stateLinking}, sdui.Action{Do: sdui.DoFocus, Target: linkField})
	add := whenPointer(onTap(sdui.WithVariant(sdui.Button("linkOpen", "Link", "plus"), sdui.VariantGhost), open))
	out := []sdui.Node{sdui.HStack(sdui.MutedText(counted("Links", all)))}
	if !d.at.reads {
		out[0].Children = append(out[0].Children, sdui.Spacer(), add)
	}
	if len(items) > 0 {
		list := sdui.WithOn(sdui.List("links", items, ""), sdui.OnSelect, sdui.Push(routeTask, map[string]any{paramID: sdui.X("item.id")}, sdui.X("item.label")))
		out = append(out, d.at.withMenu(list, taskEvent(actUnlink, "Remove link", t, map[string]any{"link": sdui.X("item.id")})))
	}
	if len(pages) > 0 {
		out = append(out, sdui.WithOn(sdui.List("pages", pages, ""), sdui.OnSelect, sdui.Push("wiki.page", map[string]any{"page": sdui.X("item.id")}, sdui.X("item.label"))))
	}
	if len(sessions) > 0 {
		out = append(out, sdui.WithOn(sdui.List("sessions", sessions, ""), sdui.OnSelect, taskEvent(actOpenSession, "Open session", t, map[string]any{"session": sdui.X("item.id")})))
	}
	if d.at.reads {
		return []sdui.Node{sdui.VStack(out...)}
	}
	form := sdui.Form("link-form", sdui.WithFieldLabel(sdui.TextField(linkField, "", "Link a task — blocks #3, blocked by #5, relates #7"), "Link"))
	submit := sdui.Seq(taskEvent(actLink, "Link", t, nil), sdui.Action{Do: sdui.DoSet, State: stateLinking, Value: false})
	view := sdui.VStack(append(out, whenPointer(showIf(sdui.WithOn(form, sdui.OnSubmit, submit), stateLinking)))...)
	if all == 0 {
		view = whenPointer(view)
	}
	return []sdui.Node{view}
}

// withMenu gives the rows their menu. A reader has no entry in it.
func (p places) withMenu(n sdui.Node, press sdui.Action) sdui.Node {
	if p.reads {
		return n
	}
	return sdui.WithOn(n, sdui.OnMenu, press)
}

func cardsView(t *Task, d detail) []sdui.Node {
	cards := d.cards.OnTask(t.ID)
	if len(cards) == 0 {
		return nil
	}
	items, at := make([]sdui.Item, 0, len(cards)), map[string]time.Time{}
	for _, c := range cards {
		row := cardcall.Row(c)
		if d.at.reads {
			row.Menu = nil
		}
		items = append(items, row)
		if !c.At.IsZero() {
			at[c.ID] = c.At
		}
	}
	list := sdui.WithOn(sdui.List("cards", items, "").WithFocus("none"), sdui.OnSelect, taskEvent(actOpenCard, "Open card", t, map[string]any{"card": sdui.X("item.id")}))
	return []sdui.Node{sdui.VStack(sdui.MutedText(counted("Cards", len(items))), d.at.withMenu(list, sdui.WithCant(taskEvent(actDetach, "Detach", t, map[string]any{"card": sdui.X("item.id"), "at": at}), "detach this card")))}
}

func attachmentRow(all []Attachment, i int, at places) sdui.Item {
	a := all[i]
	item := sdui.Item{ID: attachmentID(all, i), Label: cmp.Or(a.Title, a.Ref), Detail: attachWords[a.Kind], Icon: attachIcons[a.Kind]}
	if !at.reads {
		item.Menu = []sdui.MenuEntry{{Action: actDetach, Label: "Remove attachment"}}
	}
	if a.Kind == attachFile || a.Kind == attachImage {
		item.Truncate = "middle"
	}
	return item
}

func attachmentsView(t *Task, at places) []sdui.Node {
	if at.reads && len(t.Attachments) == 0 {
		return nil
	}
	kinds := map[string][]sdui.Item{}
	for i, a := range t.Attachments {
		item := attachmentRow(t.Attachments, i, at)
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
			node := sdui.WithOn(sdui.List("attachments-"+list.opens, items, ""), sdui.OnSelect, list.open)
			out = append(out, at.withMenu(node, taskEvent(actDetach, "Remove attachment", t, map[string]any{"ref": sdui.X("item.id")})))
		}
	}
	if at.reads {
		return []sdui.Node{sdui.WithGap(sdui.VStack(out...), titleGap)}
	}
	drop := sdui.WithCant(sdui.Event(actDrop), cantWords(actDrop))
	drop.Offline = sdui.OfflineRefuse
	field := sdui.WithOn(sdui.WithDrop(sdui.WithFieldLabel(sdui.TextField(attachField, "", "Drop files, paste a link, or @ a file"), "Attachment")), sdui.OnDrop, drop)
	form := sdui.WithOn(sdui.Form("attach-form", field), sdui.OnSubmit, taskEvent(actAttach, "Attach", t, nil))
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

func emptyView(home, reads bool) sdui.Node {
	form := sdui.Form("new", sdui.HStack(sdui.WithFieldLabel(sdui.TextField(fieldTitle, "", "New task"), "Title"), sdui.WithVariant(sdui.Button("add", "Add", "plus"), sdui.VariantPrimary)))
	text := emptyText
	if home {
		text = homeEmptyText
	}
	empty := sdui.EmptyState(text, sdui.EmptyProps{Title: "Nothing in the backlog", Icon: "checklist", Center: true})
	empty.Children = []sdui.Node{sdui.WithOn(form, sdui.OnSubmit, addEvent()), lifecycle()}
	if reads {
		empty.Children = []sdui.Node{lifecycle()}
	}
	return sdui.Scroll(sdui.VStack(empty))
}
