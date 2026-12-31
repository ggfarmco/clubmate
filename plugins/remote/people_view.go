package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const peopleGap = 12

func peopleRows(rows ...sdui.Node) sdui.Node { return sdui.WithGap(sdui.VStack(rows...), peopleGap) }

func tight(rows ...sdui.Node) sdui.Node { return sdui.WithGap(sdui.VStack(rows...), 4) }

// pressRow puts the buttons of a page at its trailing edge, where Invite is.
func pressRow(buttons ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.HStack(append([]sdui.Node{sdui.Spacer()}, buttons...)...), 8)
}

func peopleTo(params map[string]any, title string) sdui.Action {
	return sdui.Push(routePeople, params, title)
}

func peopleSheet(params map[string]any) sdui.Action {
	return sdui.Action{Do: sdui.DoPresent, Route: routePeople, Params: params, Offline: "refuse"}
}

func peopleButton(id, label, variant string, a sdui.Action) sdui.Node {
	return sdui.WithOn(sdui.WithVariant(sdui.Button(id, label, ""), variant), sdui.OnTap, a)
}

func peopleEvent(action, title string, value map[string]any) sdui.Action {
	a := sdui.Event(action)
	a.Title, a.Value = title, value
	return a
}

func dismissButton(label string) sdui.Node {
	return peopleButton("cancel", label, sdui.VariantSecondary, sdui.Action{Do: sdui.DoDismiss})
}

func shownIf(n sdui.Node, expr string) sdui.Node {
	n.ShowIf = sdui.Expr(expr)
	return n
}

func (pg peoplePage) listView(now time.Time) sdui.Node {
	invite := func(id string) sdui.Node {
		return peopleButton(id, "Invite", sdui.VariantPrimary, peopleSheet(map[string]any{formParam: formNew}))
	}
	if len(pg.list.People)+len(pg.list.Requests)+len(pg.list.Invites) == 0 {
		action := invite("inviteFirst")
		return sdui.EmptyState("Invite somebody to work in "+pg.space+" from their own computer or phone.", sdui.EmptyProps{Title: "No people yet", Icon: "person.2", Action: &action})
	}
	rows := []sdui.Node{sdui.HStack(sdui.MutedText(pg.space+" on "+pg.computer), sdui.Spacer(), invite("invite"))}
	for _, w := range pg.list.Requests {
		review := peopleButton("review/"+w.Request.ID, "Review code", sdui.VariantPrimary, peopleTo(map[string]any{requestParam: w.Request.ID}, w.Person.Name))
		rows = append(rows, sdui.WithID(sdui.Card(sdui.ToneWarning, "person.badge.clock", sdui.HStack(tight(
			sdui.StrongText(w.Person.Name+" on "+deviceName(w.Request)),
			sdui.MutedText("Requests access to "+pg.space+" on "+pg.computer+" · "+presetWords(w.Access)),
		), sdui.Spacer(), review)), "request/"+w.Request.ID))
	}
	if len(pg.list.People) > 0 {
		items := make([]sdui.Item, 0, len(pg.list.People))
		for _, p := range pg.list.People {
			items = append(items, pg.personItem(p))
		}
		list := sdui.WithOn(sdui.List("people", items, ""), sdui.OnSelect, peopleTo(map[string]any{personParam: sdui.X("item.id")}, ""))
		list.Props["filter"] = map[string]any{"placeholder": "Find a person", "minRows": peopleFilterFrom}
		rows = append(rows, list)
	}
	if len(pg.list.Invites) > 0 {
		rows = append(rows, sdui.MutedText("Open invitations"))
	}
	for _, i := range pg.list.Invites {
		about := sdui.MutedText(presetWords(i.Access) + " · one use")
		about.Bind = map[string]sdui.Expr{"text": sdui.Expr("'" + presetWords(i.Access) + " · one use · made ' + ago('" + i.At.UTC().Format(time.RFC3339) + "') + ' ago'")}
		if now.After(i.ExpiresAt) {
			about = sdui.MutedText("Too old")
		}
		back := peopleButton("back/"+i.ID, "Take back", sdui.VariantGhost, peopleEvent(actInviteRevoke, "Take back", map[string]any{"id": i.ID}))
		rows = append(rows, sdui.WithID(sdui.HStack(tight(sdui.Text(named(i.For)), about), sdui.Spacer(), back), "open/"+i.ID))
	}
	return peopleRows(rows...)
}

func named(p contract.Person) string { return p.Name + " @" + p.Handle }

func deviceName(r contract.JoinRequest) string { return cmp.Or(r.DeviceName, r.Model, "a new device") }

func (pg peoplePage) personItem(p contract.PersonAccess) sdui.Item {
	label := named(p.Person)
	if p.ID == pg.by {
		label += " (you)"
	}
	item := sdui.Item{ID: p.ID, Label: label, Icon: "person", Caption: presetWords(p.Access), Detail: "Not connected"}
	if p.About != "" {
		item.Caption += " · Ask about: " + p.About
	}
	for _, d := range pg.devices[p.ID] {
		if d.Connected {
			item.Detail, item.Dot = "Connected", sdui.ToneSuccess
		}
	}
	return item
}

// rightRows says what an access gives.
func (pg peoplePage) rightRows(g contract.Grant) []sdui.Node {
	rows := []sdui.Node{tight(sdui.MutedText("Across "+pg.space), sdui.Text(rightWords(g.Rights, spaceRights, "No access")))}
	boards := []sdui.Node{sdui.MutedText("Boards")}
	for _, line := range boardLines(g.Boards, pg.boards) {
		boards = append(boards, sdui.Text(line))
	}
	return append(rows, tight(boards...))
}

func (pg peoplePage) personView(p contract.PersonAccess) sdui.Node {
	head := []sdui.Node{sdui.TitleText(named(p.Person)), sdui.MutedText(presetWords(p.Access))}
	if p.About != "" {
		head = append(head, sdui.Text("Ask about: "+p.About))
	}
	top := []sdui.Node{tight(head...), sdui.Spacer()}
	if p.Fixed == "" {
		top = append(top, peopleButton("edit", "Edit access", sdui.VariantSecondary, peopleSheet(map[string]any{personParam: p.ID, formParam: formEdit})))
	}
	rows := append([]sdui.Node{sdui.HStack(top...)}, pg.rightRows(p.Access)...)
	if list := pg.devices[p.ID]; len(list) > 0 {
		devices := []sdui.Node{sdui.MutedText("Devices")}
		for _, d := range list {
			// Only a device on the line has a dot.
			seen := d.presence()
			if !d.Connected {
				seen = seen.Children[1]
			}
			devices = append(devices, sdui.WithID(sdui.HStack(sdui.Text(cmp.Or(d.Name, d.Model, "Unnamed device")), sdui.Spacer(), seen), "device/"+d.ID))
		}
		rows = append(rows, tight(devices...))
	}
	if p.Fixed != "" {
		return peopleRows(append(rows, sdui.MutedText(p.Fixed))...)
	}
	drop := peopleButton("remove", "Remove from "+pg.space, sdui.VariantDanger, peopleEvent(actPersonRemove, "Remove from "+pg.space, map[string]any{"id": p.ID}))
	drop = sdui.WithConfirmMessage(drop, "Remove "+p.Name+" from "+pg.space+"?", removeWords(p, pg.space, pg.computer, pg.keeps(p), pg.isOwner()))
	return peopleRows(append(rows, pressRow(drop))...)
}

func (pg peoplePage) requestView(w contract.WaitingRequest, code string) sdui.Node {
	press := func(id, label, variant, action string) sdui.Node {
		return peopleButton(id, label, variant, peopleEvent(action, label, map[string]any{"id": w.Request.ID, "seen": w.Seen}))
	}
	name := w.Person.Name
	rows := []sdui.Node{tight(sdui.WithLines(sdui.TitleText("Let "+name+" join "+pg.space+"?"), 50), sdui.MutedText(named(w.Person)+" · "+deviceName(w.Request)+" · "+presetWords(w.Access)))}
	rows = append(rows, pg.rightRows(w.Access)...)
	if slices.Contains(w.Access.Rights, contract.RightAgentPrompt) {
		rows = append(rows, sdui.WithTone(sdui.Text(runWarning), sdui.ToneWarning))
	}
	return peopleRows(append(rows,
		sdui.Text("Ask "+name+" to read the code aloud on a call. Someone else may have seen the invitation in chat."),
		tight(sdui.TitleText(strings.ReplaceAll(code, "-", " ")), sdui.MutedText("All 12 characters must match.")),
		pressRow(press("refuse", "Refuse", sdui.VariantSecondary, actJoinRefuse), press("allow", "Codes match · Allow", sdui.VariantPrimary, actJoinAllow)),
	)...)
}

func fieldRow(label string, field sdui.Node) sdui.Node {
	if field.Type == "textField" {
		field = sdui.WithFieldLabel(field, label)
	}
	return tight(sdui.MutedText(label), field)
}

func (pg peoplePage) profileRows(p contract.Person) []sdui.Node {
	return []sdui.Node{
		fieldRow("Name", sdui.TextField(nameField, p.Name, "Vasya")),
		fieldRow("Handle", sdui.TextField(handleField, p.Handle, "vasya")),
		fieldRow("Ask about", sdui.TextField(aboutField, p.About, "Payments and the shop API")),
		sdui.MutedText("Visible to people and agents in " + pg.space + "."),
	}
}

func (pg peoplePage) accessRows(e accessEdit) []sdui.Node {
	var options []sdui.Option
	var sets []sdui.Node
	marks := []sdui.Node{}
	for _, p := range contract.Presets() {
		code := presetCode(p.Name)
		options = append(options, sdui.Option{Value: code, Label: presetLabel(p.Name)})
		marks = append(marks, shownIf(sdui.MutedText("Modified"), isField(presetField, code)+" && ("+e.modifiedExpr(p)+")"))
		sets = append(sets, shownIf(pg.presetSet(e, p), isField(presetField, code)))
	}
	pick := sdui.WithSegmented(sdui.Select(presetField, options, presetCode(e.preset())))
	return append([]sdui.Node{tight(sdui.MutedText("Access"), sdui.HStack(append([]sdui.Node{pick}, marks...)...))}, append(sets, pg.boardRows(e)...)...)
}

// presetSet has the checkboxes of one preset: across the workspace and, for all boards, on each board.
func (pg peoplePage) presetSet(e accessEdit, p contract.Preset) sdui.Node {
	space, boards := e.starts(p)
	rows := []sdui.Node{sdui.MutedText("Across " + pg.space)}
	for _, r := range spaceRights {
		if !e.offers(r) {
			continue
		}
		id := presetRight(p, r)
		rows = append(rows, sdui.Checkbox(id, r.label, slices.Contains(space, r.id)))
		if r.id == contract.RightAgentPrompt {
			rows = append(rows, shownIf(sdui.WithTone(sdui.Text(runWarning), sdui.ToneWarning), "field('"+id+"') == true"))
		}
	}
	if e.noBoards {
		return tight(rows...)
	}
	all := []sdui.Node{sdui.MutedText("On every board")}
	for _, r := range boardRights {
		if e.offers(r) {
			all = append(all, e.boardBox(presetRight(p, r), r, presetRight(p, boardRights[0]), slices.Contains(boards, r.id)))
		}
	}
	return tight(append(rows, shownIf(tight(all...), isField(boardsField, allBoards)))...)
}

// boardBox is off while View cards is off: without it the right gives nothing.
func (e accessEdit) boardBox(id string, r right, view string, on bool) sdui.Node {
	box := sdui.Checkbox(id, r.label, on)
	if r.id != contract.RightBoardWatch {
		box.Bind = map[string]sdui.Expr{"disabled": sdui.Expr("field('" + view + "') != true")}
	}
	return box
}

func (pg peoplePage) boardRows(e accessEdit) []sdui.Node {
	if e.noBoards {
		if e.known() {
			return []sdui.Node{sdui.MutedText("The boards were not read, so their rights stay as they are.")}
		}
		return []sdui.Node{sdui.MutedText("The boards were not read. The invitation gives the rights of the preset on every board.")}
	}
	rows := []sdui.Node{tight(sdui.MutedText("Boards"), sdui.WithSegmented(sdui.Select(boardsField, []sdui.Option{{Value: allBoards, Label: "All"}, {Value: namedBoards, Label: "These"}}, e.boardsMode())))}
	for _, b := range e.boards {
		has := e.now.Boards.On(b.ID)
		boxes := []sdui.Node{}
		for _, r := range boardRights {
			if e.offers(r) {
				boxes = append(boxes, e.boardBox(boardRight(b.ID, r), r, boardRight(b.ID, boardRights[0]), slices.Contains(has, r.id)))
			}
		}
		title := []sdui.Node{sdui.Text(b.Title)}
		for _, p := range contract.Presets() {
			if differs := e.boardModifiedExpr(b.ID, p); differs != "" {
				title = append(title, shownIf(sdui.MutedText("Modified"), differs))
			}
		}
		rows = append(rows, shownIf(tight(sdui.HStack(title...), sdui.WithGap(sdui.WithWrap(sdui.HStack(boxes...)), peopleGap)), isField(boardsField, namedBoards)))
	}
	if len(e.boards) == 0 {
		rows = append(rows, shownIf(sdui.MutedText("There is no board yet. Choose All to give access to the first one."), isField(boardsField, namedBoards)))
	}
	return rows
}

func formTitle(icon, text string) sdui.Node {
	return sdui.HStack(sdui.Icon(icon), sdui.TitleText(text))
}

func (pg peoplePage) inviteForm() sdui.Node {
	e := pg.edit(contract.Grant{})
	rows := []sdui.Node{formTitle("person.badge.plus", "New invitation")}
	profile, rights := pg.profileRows(contract.Person{}), pg.accessRows(e)
	fields := []string{nameField, handleField, aboutField, presetField}
	if options := pg.whoOptions(); len(options) > 1 {
		rows = append(rows, fieldRow("For", sdui.Select(whoField, options, whoNew)),
			shownIf(tight(profile...), isField(whoField, whoNew)),
			shownIf(sdui.MutedText("This invitation adds one more device. The access stays as it is."), "contains(field('"+whoField+"'), '"+whoMember+"')"),
			shownIf(peopleRows(rights...), "!contains(field('"+whoField+"'), '"+whoMember+"')"))
		fields = append(fields, whoField)
	} else {
		rows = append(append(rows, tight(profile...)), peopleRows(rights...))
	}
	rows = append(rows, sdui.MutedText("One use · 24 h. Send by chat. Only you can approve the request."))
	send := peopleEvent(actPersonInvite, "Copy invitation", map[string]any{"way": byLink})
	send.Secret = true
	qr := peopleEvent(actPersonInvite, "Show QR", map[string]any{"way": byQR})
	qr.Secret = true
	for _, id := range append(fields, e.fields()...) {
		qr.Value.(map[string]any)[id] = sdui.X("field('" + id + "')")
	}
	rows = append(rows, sdui.HStack(peopleButton("showQR", "Show QR", sdui.VariantSecondary, qr)),
		sdui.HStack(dismissButton("Cancel"), sdui.WithVariant(sdui.Button("submit", "Copy invitation", ""), sdui.VariantPrimary)))
	return sdui.WithOn(sdui.Form("invitation", rows...), sdui.OnSubmit, send)
}

func (pg peoplePage) whoOptions() []sdui.Option {
	options := []sdui.Option{{Value: whoNew, Label: "A new person"}}
	for _, p := range pg.list.Known {
		options = append(options, sdui.Option{Value: p.ID, Label: named(p)})
	}
	// Only the owner adds a device of a person who is known here.
	for _, p := range pg.list.People {
		if p.Fixed == "" && pg.by == contract.PersonOwner {
			options = append(options, sdui.Option{Value: whoMember + p.ID, Label: named(p.Person)})
		}
	}
	return options
}

// fields are the ids of all fields of the access that the form draws.
func (e accessEdit) fields() []string {
	var out []string
	if !e.noBoards {
		out = append(out, boardsField)
	}
	for _, p := range contract.Presets() {
		for _, r := range slices.Concat(spaceRights, boardRights) {
			if e.offers(r) && (!e.noBoards || slices.Contains(spaceRights, r)) {
				out = append(out, presetRight(p, r))
			}
		}
	}
	for _, b := range e.boards {
		for _, r := range boardRights {
			if e.offers(r) {
				out = append(out, boardRight(b.ID, r))
			}
		}
	}
	return out
}

func (pg peoplePage) editForm(p contract.PersonAccess) sdui.Node {
	e := pg.edit(p.Access)
	rows := []sdui.Node{formTitle("person", "Edit access"), tight(pg.profileRows(p.Person)...), peopleRows(pg.accessRows(e)...)}
	for i, c := range e.changes(p.Name, pg.space) {
		rows = append(rows, shownIf(sdui.WithID(sdui.Text(c.words), "change/"+strconv.Itoa(i)), c.when))
	}
	save := peopleEvent(actPersonSave, "Save changes", map[string]any{"id": p.ID, "seen": shownSeen(p)})
	rows = append(rows, sdui.HStack(dismissButton("Cancel"), sdui.WithVariant(sdui.Button("submit", "Save changes", ""), sdui.VariantPrimary)))
	return sdui.WithOn(sdui.Form("access", rows...), sdui.OnSubmit, save)
}
