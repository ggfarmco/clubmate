package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/plural"
)

const peopleGap = 12

func peopleRows(rows ...sdui.Node) sdui.Node { return sdui.WithGap(sdui.VStack(rows...), peopleGap) }

// peopleBody is a page, not a form: its buttons end at the same gutter as its text.
func peopleBody(rows ...sdui.Node) sdui.Node {
	return sdui.WithInset(peopleRows(rows...), sdui.InsetPage)
}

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
	invite := peopleButton("invite", "Invite", sdui.VariantPrimary, peopleSheet(map[string]any{formParam: formNew}))
	rows := []sdui.Node{sdui.HStack(sdui.MutedText(pg.space+" on "+pg.computer), sdui.Spacer(), invite)}
	for _, w := range pg.list.Requests {
		review := peopleButton("review/"+w.Request.ID, "Review code", sdui.VariantPrimary, peopleTo(map[string]any{requestParam: w.Request.ID}, w.Person.Name))
		rows = append(rows, sdui.WithID(sdui.Card(sdui.ToneWarning, "person.badge.clock", sdui.HStack(tight(
			sdui.StrongText(w.Person.Name+" on "+deviceName(w.Request)),
			sdui.MutedText("Requests access to "+pg.space+" on "+pg.computer+" · "+presetWords(w.Access)),
		), sdui.Spacer(), review)), "request/"+w.Request.ID))
	}
	items := []sdui.Item{pg.ownerItem()}
	for _, p := range pg.connectedFirst() {
		items = append(items, pg.personItem(p))
	}
	list := sdui.WithOn(sdui.List("people", items, ""), sdui.OnSelect, peopleTo(map[string]any{personParam: sdui.X("item.id")}, ""))
	list.Props["filter"] = map[string]any{"placeholder": "Find a person", "minRows": peopleFilterFrom}
	list.Props["keepOrder"] = true
	rows = append(rows, list)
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
	return peopleBody(rows...)
}

func named(p contract.Person) string { return p.Name + " @" + p.Handle }

func deviceName(r contract.JoinRequest) string { return cmp.Or(r.DeviceName, r.Model, "a new device") }

func (pg peoplePage) personItem(p contract.PersonAccess) sdui.Item {
	label := named(p.Person)
	if p.ID == pg.by {
		label += " (you)"
	}
	item := sdui.Item{ID: p.ID, Label: label, Icon: "person", Caption: presetWords(p.Access), Devices: deviceLines(pg.devices[p.ID], "")}
	if p.About != "" {
		item.Caption += " · Ask about: " + p.About
	}
	return withPresence(item, anyConnected(pg.devices[p.ID]))
}

// ownerItem is the owner, who opens no page here: nobody changes their access. An admin gets no word about the devices of the owner.
func (pg peoplePage) ownerItem() sdui.Item {
	item := sdui.Item{ID: contract.PersonOwner, Label: pg.computer + " owner", Icon: "person", Disabled: true}
	if pg.isOwner() {
		host := sdui.ItemDevice{ID: hostLine, Label: pg.computer, Icon: computerIcon(pg.model), Host: hostWord(pg.model), Opens: sdui.OpensConnections}
		item.Label, item.Caption = "You", "Owner · All workspaces on "+pg.computer
		item.Devices = append([]sdui.ItemDevice{host}, deviceLines(pg.devices[contract.PersonOwner], sdui.OpensConnections)...)
	}
	return withPresence(item, anyConnected(pg.devices[contract.PersonOwner]))
}

// withPresence is the state of the whole person. A client that draws the devices shows it only for a person with none.
func withPresence(item sdui.Item, connected bool) sdui.Item {
	item.Detail = "Not connected"
	if connected {
		item.Detail, item.Dot = "Connected", sdui.ToneSuccess
	}
	return item
}

func deviceLines(devices []deviceView, opens string) []sdui.ItemDevice {
	out := make([]sdui.ItemDevice, 0, len(devices))
	for _, d := range devices {
		line := sdui.ItemDevice{ID: d.ID, Label: d.label(), Icon: d.icon(), Connected: d.Connected, Opens: opens}
		if !d.Connected && !d.LastSeen.IsZero() {
			line.LastSeen = &d.LastSeen
		}
		out = append(out, line)
	}
	return out
}

// rightRows says what an access gives.
func (pg peoplePage) rightRows(g contract.Grant) []sdui.Node {
	rows := []sdui.Node{tight(sdui.MutedText("Across "+pg.space), sdui.Text(rightWords(g.Rights, spaceRights, "No access")))}
	boards := []sdui.Node{sdui.MutedText("Boards")}
	unseen := map[string][]string{}
	if !pg.isOwner() {
		unseen = unlisted(g.Boards, pg.boards)
	}
	for _, line := range boardLines(g.Boards, pg.boards, unseen) {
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
			devices = append(devices, sdui.WithID(sdui.HStack(sdui.Text(d.label()), sdui.Spacer(), seen), "device/"+d.ID))
		}
		rows = append(rows, tight(devices...))
	}
	if p.Fixed != "" {
		return peopleBody(append(rows, sdui.MutedText(p.Fixed))...)
	}
	drop := peopleButton("remove", "Remove from "+pg.space, sdui.VariantDanger, peopleEvent(actPersonRemove, "Remove from "+pg.space, map[string]any{"id": p.ID}))
	drop = sdui.WithConfirmMessage(drop, "Remove "+p.Name+" from "+pg.space+"?", removeWords(p, pg.space, pg.computer, pg.keeps(p), pg.isOwner()))
	return peopleBody(append(rows, pressRow(drop))...)
}

func (pg peoplePage) requestView(w contract.WaitingRequest, code string) sdui.Node {
	press := func(id, label, variant, action string) sdui.Node {
		return peopleButton(id, label, variant, peopleEvent(action, label, map[string]any{"id": w.Request.ID, "seen": w.Seen}))
	}
	name := w.Person.Name
	rows := []sdui.Node{tight(sdui.WithLines(sdui.TitleText("Let "+name+" join "+pg.space+"?"), 50), sdui.MutedText(named(w.Person)+" · "+deviceName(w.Request)+" · "+presetWords(w.Access)))}
	rows = append(rows, pg.rightRows(w.Access)...)
	if slices.Contains(w.Access.Rights, contract.RightAgentPrompt) {
		rows = append(rows, sdui.WithTone(hint(runWarning), sdui.ToneWarning))
	}
	return peopleBody(append(rows,
		sdui.Text("Ask "+name+" to read the code aloud on a call. Someone else may have seen the invitation in chat."),
		tight(sdui.TitleText(strings.ReplaceAll(code, "-", " ")), sdui.MutedText("All 12 characters must match.")),
		pressRow(press("refuse", "Refuse", sdui.VariantSecondary, actJoinRefuse), press("allow", "Codes match · Allow", sdui.VariantPrimary, actJoinAllow)),
	)...)
}

func fieldRow(label string, field sdui.Node) sdui.Node {
	if field.Type == "textField" {
		field = sdui.WithFieldLabel(field, label)
	}
	return sdui.WithGap(sdui.HStack(sdui.MutedText(label), field), peopleGap)
}

func hint(text string) sdui.Node { return sdui.StyledText(text, sdui.StyleCaption) }

func lines(texts []string) []sdui.Node {
	out := make([]sdui.Node, 0, len(texts))
	for _, text := range texts {
		out = append(out, sdui.MutedText(text))
	}
	return out
}

func (pg peoplePage) profileRows(p contract.Person) []sdui.Node {
	return []sdui.Node{
		fieldRow("Name", sdui.TextField(nameField, p.Name, "Vasya")),
		fieldRow("Handle", sdui.TextField(handleField, p.Handle, "vasya")),
		fieldRow("Ask about", sdui.TextField(aboutField, p.About, "Payments and the shop API")),
		hint("Visible to people and agents in " + pg.space + "."),
	}
}

// accessRows are the role, the rights across the workspace and those on its boards.
func (pg peoplePage) accessRows(e accessEdit) []sdui.Node {
	divider := shownIf(sdui.Divider(), "env.idiom == 'desktop'")
	return append(append([]sdui.Node{divider, pg.roleRow(e)}, pg.spaceSets(e)...), sdui.WithGap(sdui.VStack(pg.boardRows(e)...), 8))
}

// roleRow is the choice of the role, with what it gives or how the ticks differ from it.
func (pg peoplePage) roleRow(e accessEdit) sdui.Node {
	options := []sdui.Option{}
	marks, words := []sdui.Node{}, []sdui.Node{}
	for _, p := range contract.Presets() {
		code := presetCode(p.Name)
		this := isField(presetField, code)
		options = append(options, sdui.Option{Value: code, Label: presetLabel(p.Name)})
		if modified := e.modifiedExpr(p); modified != "" {
			marks = append(marks, shownIf(sdui.MutedText("Modified"), this+" && ("+modified+")"))
		}
		var rows []sdui.Node
		for _, line := range e.roleLines(p) {
			rows = append(rows, shownIf(hint(line.words), line.when))
		}
		if len(rows) > 0 {
			words = append(words, shownIf(tight(rows...), this))
		}
	}
	pick := sdui.WithInline(sdui.Select(presetField, options, presetCode(e.preset())))
	row := sdui.WithGap(sdui.HStack(append([]sdui.Node{sdui.StrongText("Role"), pick}, marks...)...), 8)
	return tight(append([]sdui.Node{row}, words...)...)
}

// spaceSets has the checkboxes of each preset across the workspace. The client shows those of the chosen one.
func (pg peoplePage) spaceSets(e accessEdit) []sdui.Node {
	var out []sdui.Node
	for _, p := range contract.Presets() {
		has, _ := e.starts(p)
		var boxes []sdui.Node
		for _, r := range spaceRights {
			if !e.offers(r) {
				continue
			}
			id := presetRight(p, r)
			boxes = append(boxes, sdui.Checkbox(id, r.label, slices.Contains(has, r.id)))
			if r.id == contract.RightAgentPrompt {
				warning := sdui.WithTone(hint(runWarning), sdui.ToneWarning)
				icon := sdui.WithTone(sdui.Icon("exclamationmark.triangle"), sdui.ToneWarning)
				boxes = append(boxes, shownIf(sdui.WithGap(sdui.WithAlign(sdui.HStack(icon, warning), "top"), 6), "field('"+id+"')"))
			}
		}
		if len(boxes) > 0 {
			set := sdui.WithGap(sdui.VStack(sdui.StrongText("Across "+pg.space), sdui.WithColumns(tight(boxes...), 2)), 8)
			out = append(out, shownIf(set, isField(presetField, presetCode(p.Name))))
		}
	}
	return out
}

// boardBox is off while View cards is off: without it the right gives nothing.
func boardBox(id string, r right, view string, on bool) sdui.Node {
	box := sdui.Checkbox(id, r.label, on)
	if r.id != contract.RightBoardWatch {
		box.Bind = map[string]sdui.Expr{"disabled": sdui.Expr("field('" + view + "') != true")}
	}
	return box
}

func (pg peoplePage) boardRows(e accessEdit) []sdui.Node {
	if e.noBoards {
		rows := []sdui.Node{sdui.StrongText("Boards")}
		if e.known() {
			return append(append(rows, sdui.MutedText("The boards could not be loaded. Board permissions will stay the same.")), lines(e.savedBoards())...)
		}
		for _, p := range contract.Presets() {
			rows = append(rows, shownIf(sdui.MutedText(e.unreadWords(p)), isField(presetField, presetCode(p.Name))))
		}
		return rows
	}
	pick := sdui.WithInline(sdui.Select(boardsField, []sdui.Option{{Value: allBoards, Label: "All boards"}, {Value: namedBoards, Label: "Selected boards"}}, e.boardsMode()))
	all, named := isField(boardsField, allBoards), isField(boardsField, namedBoards)
	row := []sdui.Node{sdui.StrongText("Boards"), pick}
	if !e.givesAll() {
		return append([]sdui.Node{sdui.WithGap(sdui.HStack(row...), 8), shownIf(sdui.MutedText("No access"), all)}, pg.namedRows(e, named)...)
	}
	rows := []sdui.Node{sdui.WithGap(sdui.HStack(append(row, shownIf(hint("Includes future boards"), all))...), 8)}
	for _, p := range contract.Presets() {
		_, has := e.starts(p)
		var boxes []sdui.Node
		for _, r := range boardRights {
			if e.offersAll(r) {
				boxes = append(boxes, boardBox(presetRight(p, r), r, presetRight(p, boardRights[0]), slices.Contains(has, r.id)))
			}
		}
		rows = append(rows, shownIf(sdui.WithColumns(tight(boxes...), 3), all+" && "+isField(presetField, presetCode(p.Name))))
	}
	return append(rows, pg.namedRows(e, named)...)
}

// namedRows are the boards one by one, with their count and the rights on every other board.
func (pg peoplePage) namedRows(e accessEdit, named string) []sdui.Node {
	if len(e.boards) == 0 {
		words := "There is no board yet. Choose All boards to give access to the first one."
		if e.hidden || len(e.outside.ids) > 0 || !e.givesAll() {
			words = "You have no board access to give."
		}
		return append([]sdui.Node{shownIf(sdui.MutedText(words), named)}, pg.outsideRows(e, named)...)
	}
	views := make([]string, 0, len(e.boards))
	folds := make([]sdui.Node, 0, len(e.boards))
	for _, b := range e.boards {
		view := boardRight(b.ID, boardRights[0])
		views = append(views, view)
		has := e.now.Boards.On(b.ID)
		var boxes []sdui.Node
		for _, r := range boardRights {
			if e.offersOn(b.ID, r) {
				boxes = append(boxes, boardBox(boardRight(b.ID, r), r, view, slices.Contains(has, r.id)))
			}
		}
		title := []sdui.Node{sdui.Text(b.Title)}
		for _, p := range contract.Presets() {
			if differs := e.boardModifiedExpr(b.ID, p); differs != "" {
				title = append(title, shownIf(sdui.MutedText("Modified"), differs))
			}
		}
		folds = append(folds, sdui.WithID(sdui.FoldRow(sdui.WithGap(sdui.HStack(title...), 8), sdui.WithColumns(tight(boxes...), 3), "No access"), "board/"+b.ID))
	}
	future := e.futureWords()
	count := sdui.WithTally(sdui.MutedText(future), sdui.TextTally{
		Fields: views, Some: "Access to {0} of " + plural.N(len(views), "board") + ". " + future, None: "No board access yet. " + future,
	})
	rows := []sdui.Node{shownIf(count, named), shownIf(sdui.WithGap(sdui.VStack(folds...), peopleGap), named)}
	return append(rows, pg.outsideRows(e, named)...)
}

// outsideRows names the rights on boards that are not in the list: Save keeps them, or is refused while they are not known.
func (pg peoplePage) outsideRows(e accessEdit, named string) []sdui.Node {
	kept := e.keptBoards()
	if e.fromAll() && e.outside.unread {
		kept = []string{"Clubmate can’t check these boards now, so Selected boards can’t be saved. Try again, or choose All boards."}
	}
	if len(kept) == 0 {
		return nil
	}
	return []sdui.Node{shownIf(tight(append([]sdui.Node{sdui.StrongText("Boards outside this list")}, lines(kept)...)...), named)}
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
		member := "contains(field('" + whoField + "'), '" + whoMember + "')"
		rows = append(rows, fieldRow("For", sdui.Select(whoField, options, whoNew)))
		for _, row := range profile {
			rows = append(rows, shownIf(row, isField(whoField, whoNew)))
		}
		rows = append(rows, shownIf(sdui.MutedText("This invitation adds one more device. The access stays as it is."), member))
		for _, row := range rights {
			rows = append(rows, shownToo(row, "!"+member))
		}
		fields = append(fields, whoField)
	} else {
		rows = append(append(rows, profile...), rights...)
	}
	send := peopleEvent(actPersonInvite, "Copy invitation", map[string]any{"way": byLink})
	send.Secret = true
	qr := peopleEvent(actPersonInvite, "Show QR", map[string]any{"way": byQR})
	qr.Secret = true
	for _, id := range append(fields, e.fields()...) {
		qr.Value.(map[string]any)[id] = sdui.X("field('" + id + "')")
	}
	show := peopleButton("showQR", "Show QR", sdui.VariantSecondary, qr)
	show.Props["icon"] = "qrcode"
	foot := sdui.WithInset(tight(sdui.Text("One use · 24 h"), hint("Send by chat. Only you can approve the request."), show), sdui.InsetFoot)
	rows = append(rows, foot, sdui.HStack(dismissButton("Cancel"), sdui.WithVariant(sdui.Button("submit", "Copy invitation", "doc.on.doc"), sdui.VariantPrimary)))
	return sdui.WithOn(sdui.WithFrame(sdui.Form("invitation", rows...), whoField, nameField), sdui.OnSubmit, send)
}

// shownToo adds a condition to the one that the node has.
func shownToo(n sdui.Node, expr string) sdui.Node {
	if n.ShowIf != "" {
		expr = string(n.ShowIf) + " && " + expr
	}
	return shownIf(n, expr)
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
	add := func(offered bool, id string) {
		if offered {
			out = append(out, id)
		}
	}
	for _, p := range contract.Presets() {
		for _, r := range spaceRights {
			add(e.offers(r), presetRight(p, r))
		}
		for _, r := range boardRights {
			add(!e.noBoards && e.offersAll(r), presetRight(p, r))
		}
	}
	for _, b := range e.boards {
		for _, r := range boardRights {
			add(e.offersOn(b.ID, r), boardRight(b.ID, r))
		}
	}
	return out
}

func (pg peoplePage) editForm(p contract.PersonAccess) sdui.Node {
	e := pg.edit(p.Access)
	rows := append(append([]sdui.Node{formTitle("person", "Edit access")}, pg.profileRows(p.Person)...), pg.accessRows(e)...)
	for i, c := range e.changes(pg.space) {
		line := sdui.WithChange(sdui.Text(c.sentence(p.Name)), sdui.TextChange{Place: c.place.title, Turn: c.turn, Right: c.right})
		rows = append(rows, shownIf(sdui.WithID(line, "change/"+strconv.Itoa(i)), c.when))
	}
	save := peopleEvent(actPersonSave, "Save changes", map[string]any{"id": p.ID, "seen": shownSeen(p), "outside": e.outside.mark()})
	rows = append(rows, sdui.HStack(dismissButton("Cancel"), sdui.WithVariant(sdui.Button("submit", "Save changes", ""), sdui.VariantPrimary)))
	return sdui.WithOn(sdui.WithFrame(sdui.Form("access", rows...), nameField), sdui.OnSubmit, save)
}
