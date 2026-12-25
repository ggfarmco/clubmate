package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	actionNoteOpen       = "noteOpen"
	actionNoteEdit       = "noteEdit"
	actionNoteSave       = "noteSave"
	actionNoteUndo       = "noteUndo"
	actionNoteAccept     = "noteAccept"
	actionNotesAccept    = "notesAccept"
	actionNoteRemove     = "noteRemove"
	actionNoteTranscript = "noteTranscript"
	actionNoteDay        = "noteDay"
	actionRetro          = "retro"

	actionProfileRow  = "profileRow"
	actionProfileBack = "profileBack"

	formNote     = "note"
	formMemory   = "memory"
	formOwn      = "own"
	formTakeover = "takeover"
	queryPart    = "part"
	takeLimit    = "/form/limit"
	takeQuestion = "/form/question"

	iconRetro    = "arrow.triangle.2.circlepath"
	textRunRetro = "Run a retro"

	noteLayout = "Jan 2"

	keepSuffix        = "/keep/"
	undoSuffix        = "/undo/"
	dayRetroSuffix    = "/retro/"
	transcriptSuffix  = "/transcript/"
	instructionsLines = 4
	noneYet           = "none yet"
	textOpenDay       = "Open the retro"
)

var (
	profileParts = []string{formMemory, formOwn}

	errNoTranscript = errors.New("this note has no transcript")
	errNoDayRetro   = errors.New("the daily retro of this note is gone")
)

func (a *app) runtimeNote(ws, runtime string) string {
	infos := a.cachedRuntimes(ws)
	if len(infos) == 0 || a.watches() {
		return ""
	}
	if why, ok := usable(infos, runtime); !ok {
		return "cannot run here: " + why
	}
	return ""
}

func (a *app) profileForm(ws, id string, q url.Values, mac bool) pageForm {
	f := a.form(ws, id)
	if !mac && slices.Contains(profileParts, f.Kind) {
		f = pageForm{}
	}
	if part := q.Get(queryPart); f.Kind == "" && slices.Contains(profileParts, part) {
		f.Kind = part
	}
	return f
}

func (a *app) profileView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	ag, ok := a.store.agent(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	f := a.profileForm(ws, id, q, mac)
	notes, known := a.profileNotes(ag)
	fresh := slices.DeleteFunc(slices.Clone(notes), func(n Note) bool { return !freshNote(n) })
	keyed := agentKeyFacts{Mac: mac, Form: f.Kind}
	if len(fresh) > 0 {
		keyed.Fresh = fresh[len(fresh)-1].ID
	}
	keys := agentActions(keyed)
	note := sdui.WithAction(sdui.Button(id+"/note", "Add a note", "plus"), actionNoteOpen)
	part := func(title, meta string, body sdui.Node, actions ...sdui.Node) sdui.Node {
		props := sdui.HeaderProps{Meta: meta, Large: true}
		if mac {
			props.Back = &sdui.HeaderBack{ID: id + backSuffix, Label: ag.Name, Action: actionProfileBack}
		}
		return pageKeys(id, keys, sdui.VStack(sdui.WithInline(sdui.Header(title, props, actions...)), body))
	}
	form, open := a.profileFormView(ws, id, ag, f, mac)
	switch {
	case f.Kind == formOwn:
		text := sdui.Markdown(prose(ag.Instructions))
		if ag.Instructions == "" {
			text = sdui.MutedText(noneYet)
		}
		return part("Its own instructions", "", asideBody(text), editAgentButton(id))
	case f.Kind == formMemory, f.Kind == formNote && f.At == formMemory && mac:
		actions := []sdui.Node{note}
		if len(fresh) > 1 {
			actions = append(actions, sdui.WithAction(sdui.Button(id+"/read-all", "Mark all read", "checkmark"), actionNotesAccept))
		}
		body := asideBody(a.memoryNodes(ws, id, ag, notes, known)...)
		if open {
			body = sdui.WithAside(sdui.Split("horizontal", body, form))
		}
		return part("Memory", countNoun(len(notes), "note"), body, actions...)
	}

	menu := func(button sdui.Node, label string) sdui.Node {
		return sdui.WithMenu(button, sdui.MenuWords{Label: label})
	}
	retro := sdui.WithAction(sdui.Button(id+"/retro", textRunRetro, iconRetro), actionRetro)
	busy := upperFirst(a.slotsWord(ws, ag))
	if len(a.cardsOf(ws, ag)) > 0 {
		busy = "Working on " + lowerFirst(busy)
	}
	header := sdui.WithInline(sdui.Header(ag.Name, sdui.HeaderProps{Meta: busy, Large: true}, editAgentButton(id), menu(note, "Add a note"), menu(retro, textRunRetro)))
	if open && !mac {
		return pageKeys(id, keys, sdui.VStack(header, form))
	}
	var body []sdui.Node
	if f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	if ag.Instructions != "" {
		body = append(body, sdui.WithLines(sdui.Markdown(prose(ag.Instructions)), instructionsLines))
	}
	main := sdui.WithAction(sdui.List(id+"/body", a.profileRows(ws, q.Get("board"), ag, notes, len(fresh)), ""), actionProfileRow)
	side := sdui.WithAction(sdui.List(id+"/side", profileSide(), ""), actionProfileRow)
	facts := section(append([]sdui.Node{sdui.StrongText("Runs on")}, a.profileFacts(ws, ag, mac)...)...)
	if !mac {
		return pageKeys(id, keys, sdui.VStack(header, asideBody(append(body, main, facts, side)...)))
	}
	at := a.cursor(ws, id)
	left := asideBody(append(body, main.WithFocus(at).WithKeyCursor())...)
	switch {
	case !open:
		form = asideBody(facts, side.WithFocus(at).WithKeyCursor())
	case f.Kind == formEdit:
		return pageKeys(id, keys, sdui.VStack(header, sdui.Split("horizontal", left, form)))
	}
	return pageKeys(id, keys, sdui.VStack(header, sdui.WithAside(sdui.Split("horizontal", left, form))))
}

func editAgentButton(id string) sdui.Node {
	return sdui.WithAction(sdui.Button(id+"/edit", "Edit", "pencil"), actionEditOpen)
}

func (a *app) profileRows(ws, board string, ag Agent, notes []Note, fresh int) []sdui.Item {
	var out, texts []sdui.Item
	head := func(id, title string) { out = append(out, sdui.Item{ID: "head:" + id, Label: title, Section: true}) }
	row := func(id, label, about, icon string) sdui.Item {
		return sdui.Item{ID: id, Label: label, Excerpt: about, ExcerptTone: "neutral", Icon: icon, Strong: true}
	}
	head("now", "Now")
	words := a.agentWords(ws, ag)
	for _, w := range words {
		out = append(out, wordRow(w, ""))
	}
	if len(words) == 0 {
		out = append(out, sdui.Item{ID: "free", Label: "No card now", Disabled: true})
	}
	boards := slices.DeleteFunc(slices.Clone(a.store.boards(ws)), func(b Board) bool {
		return !slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) })
	})
	slices.SortStableFunc(boards, func(x, y Board) int {
		first := func(b Board) int {
			if b.ID == board {
				return 0
			}
			return 1
		}
		return cmp.Compare(first(x), first(y))
	})
	head("roles", "Role and steps")
	for _, b := range boards {
		w := workflowOf(b)
		for _, r := range b.Roles {
			if !fills(ag, r) {
				continue
			}
			out = append(out, row(rowRole+b.ID+":"+r.ID, r.Title, "on "+b.Title, "person.2"))
			for _, s := range roleSteps(b, r) {
				if len(ag.Steps) == 0 || slices.Contains(ag.Steps, s.ID) {
					out = append(out, w.stepItem(rowStep+b.ID+":", s.ID))
				}
			}
			if text, more := textsLine(b, r); text != "" {
				texts = append(texts, row(textsPage(b.ID, r.ID), "From "+b.Title+keySeparator+r.Title, more, iconTexts))
			}
		}
	}
	if len(boards) == 0 {
		out = append(out, sdui.Item{ID: "norole", Label: cmp.Or(strings.Join(ag.Roles, ", "), "No role") + keySeparator + "no board uses it", Disabled: true})
	}
	title := "Memory"
	if len(notes) > 0 {
		title += keySeparator + countNoun(len(notes), "note")
	}
	head("memory", title)
	lessons := row(formMemory, "Lessons from retros and your notes", "", "note.text")
	if fresh > 0 {
		lessons.Excerpt, lessons.ExcerptTone = countNoun(fresh, "new note"), toneAccent
	}
	out = append(out, lessons, row(formNote, "Add a note", "", "plus"))
	head("texts", "Instructions")
	own := row(formOwn, "Its own instructions", "", iconTexts)
	if ag.Instructions == "" {
		own.Excerpt = noneYet
	}
	out = append(append(out, own), texts...)
	wiki := row("wiki", "Wiki pages it reads", cmp.Or(strings.Join(ag.Knowledge, ", "), noneYet), iconTexts)
	wiki.Disabled = true
	out = append(out, wiki)
	for _, b := range boards {
		label := "Its cards in the journal"
		if len(boards) > 1 {
			label += " of " + b.Title
		}
		out = append(out, row(journalPage(b.ID, journalFilter{Agent: ag.ID}), label, "", "clock"))
	}
	return out
}

func profileSide() []sdui.Item {
	return []sdui.Item{
		{ID: formTakeover, Label: "Choose who takes over", Icon: iconUser, Strong: true},
		{ID: actionRetro, Label: textRunRetro, Icon: iconRetro, Strong: true},
	}
}

func (a *app) cardsOf(ws string, ag Agent) []Card {
	who := Address(addrAgent + ":" + ag.ID)
	var out []Card
	for _, c := range slices.DeleteFunc(a.store.cardsAll(ws), func(c Card) bool { return a.forgotten(ws, c.Board) }) {
		if a.worksOn(ws, c, who) {
			out = append(out, c)
		}
	}
	return out
}

func (a *app) profileFacts(ws string, ag Agent, mac bool) []sdui.Node {
	runtime := cmp.Or(ag.Runtime, defaultRuntime)
	model := modelLabel(ag.Model)
	if model == "" {
		model = "default"
		for _, r := range a.cachedRuntimes(ws) {
			if r.Name == runtime && r.Default != "" {
				model = "default (" + modelLabel(r.Default) + ")"
			}
		}
	}
	nodes := factRows([][2]string{
		{"Model", titleCase(runtime) + " " + model},
		{"Effort", cmp.Or(ag.Effort, "default")},
		{"At once", a.cardsChoiceOf(ws, ag).fact()},
		{"Takes over", a.takeoverText(ws, ag)},
	}, mac)
	if why := a.runtimeNote(ws, runtime); why != "" {
		nodes = append(nodes, sdui.WithTone(sdui.Text(titleCase(runtime)+" "+why), toneWarning))
	}
	return nodes
}

func factRows(facts [][2]string, mac bool) []sdui.Node {
	width := 0
	for _, f := range facts {
		width = max(width, utf8.RuneCountInString(f[0]))
	}
	rows := make([]sdui.Node, 0, len(facts))
	for _, f := range facts {
		if !mac {
			rows = append(rows, sdui.WithGap(sdui.VStack(sdui.MutedText(f[0]), sdui.Text(f[1])), 2))
			continue
		}
		pad := strings.Repeat("\u00a0", width-utf8.RuneCountInString(f[0])+2)
		rows = append(rows, sdui.HStack(sdui.MutedText(f[0]+pad), sdui.Text(f[1])))
	}
	return rows
}

func (a *app) takeoverText(ws string, ag Agent) string {
	question, limit := ag.Fallbacks[fallbackQuestion], ag.Fallbacks[fallbackLimit]
	switch {
	case question == "" && limit == "":
		return "nobody yet"
	case question == limit:
		return a.shortName(ws, limit)
	}
	var parts []string
	if limit != "" {
		parts = append(parts, a.shortName(ws, limit)+" on a usage limit")
	}
	if question != "" {
		parts = append(parts, a.shortName(ws, question)+" on a question without an answer")
	}
	return strings.Join(parts, "\n")
}

func (a *app) memoryNodes(ws, id string, ag Agent, notes []Note, known bool) []sdui.Node {
	switch {
	case !known:
		return []sdui.Node{sdui.MutedText(notesNotLoaded)}
	case len(notes) == 0:
		return []sdui.Node{sdui.MutedText(textNoNotes + ". They come from retros, and you can add your own.")}
	}
	var fresh []sdui.Node
	items := make([]sdui.Item, 0, len(notes))
	shared := a.sharedNotes(ws, ag.ID, notes)
	for _, n := range slices.Backward(notes) {
		with := shared[n.ID]
		if freshNote(n) {
			fresh = append(fresh, noteCard(id, n, with))
			continue
		}
		menu := []sdui.MenuEntry{{Action: actionNoteEdit, Label: "Edit"}}
		if with.day != "" {
			menu = append(menu, sdui.MenuEntry{Action: actionNoteDay, Label: textOpenDay})
		} else if n.Run != "" {
			menu = append(menu, sdui.MenuEntry{Action: actionNoteTranscript, Label: "Open the transcript of " + n.Source})
		}
		menu = append(menu, sdui.MenuEntry{Action: actionNoteRemove, Label: "Remove", Destructive: true, Confirm: "Remove this note?"})
		items = append(items, sdui.Item{ID: n.ID, Label: n.Text, Caption: joinRow(noteSource(n), with.also()), Menu: menu})
	}
	var nodes []sdui.Node
	if len(fresh) > 0 {
		nodes = append(nodes, section(append([]sdui.Node{sdui.MutedText("New notes are saved and in use. Undo takes one back.")}, fresh...)...))
	}
	if len(items) > 0 {
		nodes = append(nodes, sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/notes", items, ""), actionNoteEdit)))
	}
	return nodes
}

func noteSource(n Note) string {
	line := n.At.In(time.Local).Format(noteLayout)
	source, retro := strings.CutPrefix(n.Source, "retro ")
	switch {
	case retro && !strings.HasPrefix(source, "#"):
		line += " · from the daily retro"
	case retro:
		line += " · from the retro on " + source
	case strings.HasPrefix(n.Source, dayretro.SourceTidy):
		line += " · from the memory cleanup"
	case n.Source != "":
		line += keySeparator + n.Source
	}
	return line
}

func freshNote(n Note) bool {
	return n.New || n.Prev != ""
}

type sharedNote struct {
	day   string
	topic string
	names []string
}

func (s sharedNote) also() string {
	if len(s.names) == 0 {
		return ""
	}
	return "also " + texts.And(s.names)
}

func (a *app) sharedNotes(ws, agent string, notes []Note) map[string]sharedNote {
	days := a.days.Days(ws)
	lessons := dayretro.Lessons(days)
	if len(lessons) == 0 {
		return nil
	}
	all := map[string][]Note{agent: notes}
	for _, ag := range a.store.agents(ws) {
		if ag.ID != agent {
			all[ag.ID], _ = a.profileNotes(ag)
		}
	}
	out := map[string]sharedNote{}
	for _, n := range notes {
		l, ok := dayretro.LessonIn(lessons, agent, n.ID)
		if !ok {
			continue
		}
		with := sharedNote{topic: l.Topic}
		if i := slices.IndexFunc(days, func(d dayretro.Day) bool {
			return slices.ContainsFunc(d.Lessons, func(o dayretro.Lesson) bool { return o.Key == l.Key })
		}); i >= 0 {
			with.day = days[i].ID
		}
		copies := l.Copies(all)
		delete(copies, agent)
		with.names = a.agentNames(ws, slices.Collect(maps.Keys(copies)))
		out[n.ID] = with
	}
	return out
}

func noteCard(id string, n Note, with sharedNote) sdui.Node {
	word := "new"
	if !n.New {
		word = "changed"
	}
	read := sdui.WithAction(sdui.Button(id+keepSuffix+n.ID, "Mark read", ""), actionNoteAccept)
	undo := sdui.WithAction(sdui.Button(id+undoSuffix+n.ID, forAll("Undo", "", len(with.names)+1), ""), actionNoteUndo)
	buttons := []sdui.Node{read, undo}
	if with.day != "" {
		buttons = append(buttons, sdui.WithAction(sdui.Button(id+dayRetroSuffix+n.ID, textOpenDay, ""), actionNoteDay))
	} else if n.Run != "" {
		buttons = append(buttons, sdui.WithAction(sdui.Button(id+transcriptSuffix+n.ID, "Transcript", ""), actionNoteTranscript))
	}
	return sdui.Card("", "",
		sdui.WithGap(sdui.HStack(sdui.Badge(word, "success"), sdui.MutedText(joinRow(noteSource(n), with.also()))), buttonGap),
		sdui.Markdown(prose(n.Text)),
		sdui.HStack(buttons...),
	)
}

func noteOf(ev pluginsdk.UIEvent) (string, error) {
	for _, suffix := range []string{keepSuffix, undoSuffix, transcriptSuffix, dayRetroSuffix} {
		if _, note, ok := strings.Cut(ev.NodeID, suffix); ok {
			return note, nil
		}
	}
	return noteTarget(ev.Value)
}

func (a *app) profileFormView(ws, id string, ag Agent, f pageForm, mac bool) (sdui.Node, bool) {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	switch f.Kind {
	case formEdit:
		runtime, model, effort := cmp.Or(f.Runtime, ag.Runtime), ag.Model, ag.Effort
		if runtime != ag.Runtime {
			model, effort = "", ""
		}
		fields := []sdui.Node{
			labeled("Name", sdui.TextField(id+"/form/name", ag.Name, "Name")),
			labeled("Roles", sdui.TextField(id+"/form/roles", strings.Join(ag.Roles, ", "), "Developer, QA")),
		}
		fields = append(fields, a.runtimeFields(ws, id+"/form", runtime, model, effort)...)
		fields = append(fields,
			labeled("Instructions", sdui.WithLines(sdui.TextField(id+"/form/instructions", ag.Instructions, "Standing instructions"), 6)),
			labeled("Takes", sdui.TextField(id+"/form/steps", strings.Join(ag.Steps, ", "), "Step ids, comma separated; empty: every step of its roles")),
		)
		fields = append(fields, a.cardsFields(ws, id, ag, f, mac)...)
		fields = append(fields,
			labeled("Knowledge", sdui.TextField(id+"/form/knowledge", strings.Join(ag.Knowledge, ", "), "Wiki pages, comma separated")),
		)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		return asideBody(sdui.StrongText("Edit "+ag.Name), sdui.WithAction(sdui.Form(id+"/form", append(fields, sdui.HStack(save, cancel))...), actionSave)), true
	case formTakeover:
		question, limit := ag.Fallbacks[fallbackQuestion], ag.Fallbacks[fallbackLimit]
		models := slices.DeleteFunc(a.whoOptions(ws, limit), func(o sdui.Option) bool {
			return o.Value != "" && !limitFallbackOK(Agent{Runtime: ag.Runtime, Fallbacks: map[string]Address{fallbackLimit: Address(o.Value)}})
		})
		onLimit := []sdui.Node{sdui.Text("When its model is on a usage limit"), sdui.Select(id+takeLimit, models, string(limit))}
		if len(models) == 1 {
			onLimit = append(onLimit, sdui.MutedText("Only a model of another tool can take over, and none is ready on this Mac."))
		}
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		return asideBody(sdui.StrongText("Who takes over"), sdui.WithAction(sdui.Form(id+"/form",
			section(onLimit...),
			section(sdui.Text("When you do not answer its question"), sdui.Select(id+takeQuestion, a.whoOptions(ws, question), string(question))),
			sdui.HStack(save, cancel)), actionSave)), true
	case formNote:
		text := ""
		notes, _ := a.profileNotes(ag)
		if i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == f.Step }); i >= 0 {
			text = notes[i].Text
		}
		field := sdui.WithLines(sdui.TextField(id+"/form/text", text, "Note"), 4)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionNoteSave), sdui.VariantPrimary), "cmd+return"))
		title := "Add a note"
		if f.Step != "" {
			title = "Edit the note"
		}
		return asideBody(sdui.StrongText(title), sdui.WithAction(sdui.Form(id+"/form", field, sdui.HStack(save, cancel)), actionNoteSave)), true
	}
	return sdui.Node{}, false
}

func (a *app) leaveProfile(ctx context.Context, ws, id string, q url.Values, mac bool) (any, error) {
	f := a.profileForm(ws, id, q, mac)
	next := pageForm{}
	if f.Kind == formNote {
		next.Kind = f.At
	}
	a.setForm(ws, id, next)
	if !mac {
		return nil, nil
	}
	if next.Kind == "" && slices.Contains(profileParts, f.Kind) && q.Get(queryPart) != "" {
		_, ref := pageOf(id)
		agent, _ := pageQuery(ref)
		return a.show(ctx, ws, agentPage(agent, q.Get("board")), true)
	}
	return nil, a.focusKeys(ctx, ws, id)
}

func (a *app) openProfilePart(ws, id string, ag Agent, q url.Values, kind string, mac bool) any {
	if mac {
		a.setForm(ws, id, pageForm{Kind: kind})
		return nil
	}
	q = maps.Clone(q)
	q.Set(queryPart, kind)
	return openPage(kindAgent + ":" + ag.ID + "?" + q.Encode())
}

func (a *app) openProfileRow(ctx context.Context, ev pluginsdk.UIEvent, id string, ag Agent, q url.Values, row string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	for _, prefix := range []string{rowRole, rowStep} {
		rest, ok := strings.CutPrefix(row, prefix)
		if !ok {
			continue
		}
		board, ref, _ := strings.Cut(rest, ":")
		b, ok := a.store.board(ws, board)
		if !ok {
			return nil, errBoardNotFound
		}
		if prefix == rowRole {
			return a.showRole(ctx, ws, b, ref, mac)
		}
		return a.showStep(ctx, ws, b, ref, mac)
	}
	switch row {
	case formMemory, formOwn:
		return a.openProfilePart(ws, id, ag, q, row, mac), nil
	case formNote, formTakeover:
		if row == formTakeover {
			a.warmRuntimes(ctx, ws)
		}
		a.setForm(ws, id, pageForm{Kind: row})
		return nil, nil
	case actionRetro:
		return a.startRetro(ctx, ev, id, ag)
	}
	switch kind, _ := pageOf(row); kind {
	case kindCard, kindTeam, kindJournal:
		return a.show(ctx, ws, row, mac)
	}
	return nil, nil
}

func fieldOr(fields map[string]string, key, current string) string {
	if v, ok := fields[key]; ok {
		return v
	}
	return current
}

func (a *app) profileAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	ag, ok := a.store.agent(ws, base)
	if !ok {
		return nil, errAgentNotFound
	}
	openNote := func(note string) {
		from := a.profileForm(ws, id, q, mac)
		if from.Kind != formMemory {
			from.Kind = ""
		}
		a.setForm(ws, id, pageForm{Kind: formNote, Step: note, At: from.Kind})
	}
	fields := fieldsValue(ev.Value)
	switch ev.Action {
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.profileKey(ctx, ev, id, ag, q, combo, mac)
	case actionEditOpen:
		a.setForm(ws, id, pageForm{Kind: formEdit})
	case actionNoteOpen:
		openNote("")
	case actionProfileRow:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if mac {
			a.moveCursor(ws, id, func(string) string { return row })
		}
		return a.openProfileRow(ctx, ev, id, ag, q, row, mac)
	case actionRetro:
		return a.startRetro(ctx, ev, id, ag)
	case actionCloseForm, actionProfileBack:
		return a.leaveProfile(ctx, ws, id, q, mac)
	case actionPickRuntime:
		runtime, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		a.editForm(ws, id, func(f *pageForm) { f.Kind, f.Runtime = formEdit, runtime })
	case actionPickCards, actionPickPer:
		return nil, a.pickCards(ev, id)
	case actionSave:
		f := a.form(ws, id)
		cards, err := strconv.Atoi(strings.TrimSpace(fieldOr(fields, id+"/form/cards", strconv.Itoa(cmp.Or(f.Cards, ag.slots())))))
		if err != nil {
			return nil, errCardsAtOnce
		}
		roles := splitNames(fieldOr(fields, id+"/form/roles", strings.Join(ag.Roles, ", ")))
		steps := splitNames(fieldOr(fields, id+"/form/steps", strings.Join(ag.Steps, ", ")))
		knowledge := splitNames(fieldOr(fields, id+"/form/knowledge", strings.Join(ag.Knowledge, ", ")))
		var fallbacks []string
		for kind, field := range map[string]string{fallbackQuestion: takeQuestion, fallbackLimit: takeLimit} {
			if to := fieldOr(fields, id+field, string(ag.Fallbacks[kind])); to != "" {
				fallbacks = append(fallbacks, kind+"="+to)
			}
		}
		runtime := fieldOr(fields, id+"/form/runtime", ag.Runtime)
		model := fieldOr(fields, id+"/form/model", ag.Model)
		effort := fieldOr(fields, id+"/form/effort", ag.Effort)
		instructions := fieldOr(fields, id+"/form/instructions", ag.Instructions)
		args := agentWriteArgs{
			Agent: ag.ID, Name: fieldOr(fields, id+"/form/name", ag.Name), Roles: roles,
			Runtime: &runtime, Model: &model, Effort: &effort, Instructions: &instructions,
			Steps: &steps, CardsAtOnce: &cards, CardsPer: perArg(f.Per), Knowledge: &knowledge, Fallbacks: &fallbacks,
		}
		_, err = a.run(ctx, ev, cmdid.FactoryAgentWrite, args)
		return nil, a.closeAfter(ws, id, err)
	case actionNoteEdit:
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		openNote(note)
	case actionNoteSave:
		_, err := a.run(ctx, ev, cmdid.FactoryMemoryNote, memoryNoteArgs{Agent: ag.ID, Text: fields[id+"/form/text"], Note: a.form(ws, id).Step})
		if err != nil {
			return nil, err
		}
		return a.leaveProfile(ctx, ws, id, q, mac)
	case actionNoteUndo:
		note, err := noteOf(ev)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryRetroUndo, retroUndoArgs{Agent: ag.ID, Note: note})
		return nil, err
	case actionNoteAccept:
		note, err := noteOf(ev)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryRetroAccept, retroAcceptArgs{Agent: ag.ID, Note: note})
		return nil, err
	case actionNotesAccept:
		_, err := a.run(ctx, ev, cmdid.FactoryRetroAccept, retroAcceptArgs{Agent: ag.ID, All: true})
		return nil, err
	case actionNoteRemove:
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryMemoryNote, memoryNoteArgs{Agent: ag.ID, Note: note, Remove: true})
		return nil, err
	case actionNoteTranscript:
		note, err := noteOf(ev)
		if err != nil {
			return nil, err
		}
		notes, _ := a.profileNotes(ag)
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == note })
		if i < 0 || notes[i].Run == "" {
			return nil, errNoTranscript
		}
		return a.openTranscript(ctx, ev, notes[i].Run, mac)
	case actionNoteDay:
		note, err := noteOf(ev)
		if err != nil {
			return nil, err
		}
		notes, _ := a.profileNotes(ag)
		from := a.sharedNotes(ws, ag.ID, notes)[note]
		if from.day == "" {
			return nil, errNoDayRetro
		}
		return a.openTopic(ctx, ws, from.day, from.topic, mac)
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return nil, nil
}

func (a *app) profileKey(ctx context.Context, ev pluginsdk.UIEvent, id string, ag Agent, q url.Values, combo string, mac bool) (any, error) {
	ws, f := ev.WorkspaceID, a.profileForm(ev.WorkspaceID, id, q, mac)
	if down, ok := stepsDown(combo); ok && f.Kind == "" {
		a.moveCursor(ws, id, func(at string) string { return nextStop(a.profileStops(ws, q, ag), at, down) })
		return nil, nil
	}
	switch combo {
	case keyReturn:
		if at := a.cursor(ws, id); f.Kind == "" && slices.Contains(a.profileStops(ws, q, ag), at) {
			return a.openProfileRow(ctx, ev, id, ag, q, at, mac)
		}
	case "e":
		a.setForm(ws, id, pageForm{Kind: formEdit})
	case "n":
		ev.Action = actionNoteOpen
		_, ref := pageOf(id)
		return a.profileAct(ctx, ev, id, ref, mac)
	case "r":
		return a.startRetro(ctx, ev, id, ag)
	case "u":
		notes, _ := a.profileNotes(ag)
		for _, n := range slices.Backward(notes) {
			if freshNote(n) {
				_, err := a.run(ctx, ev, cmdid.FactoryRetroUndo, retroUndoArgs{Agent: ag.ID, Note: n.ID})
				return nil, err
			}
		}
	case "m":
		_, err := a.run(ctx, ev, cmdid.FactoryRetroAccept, retroAcceptArgs{Agent: ag.ID, All: true})
		return nil, err
	case "esc", "cmd+[":
		if f.Kind != "" {
			return a.leaveProfile(ctx, ws, id, q, mac)
		}
		if !mac {
			return nil, nil
		}
		return a.goBack(ctx, ws, id)
	case "cmd+n":
		return a.show(ctx, ws, pageIdea, mac)
	}
	return nil, nil
}

func (a *app) profileStops(ws string, q url.Values, ag Agent) []string {
	return rowStops(append(a.profileRows(ws, q.Get("board"), ag, nil, 0), profileSide()...))
}

func (a *app) startRetro(ctx context.Context, ev pluginsdk.UIEvent, id string, ag Agent) (any, error) {
	out, err := a.run(ctx, ev, cmdid.FactoryRetro, retroArgs{Agent: ag.ID})
	if err != nil {
		return nil, err
	}
	reply, _ := out.(retroReply)
	line := "A retro runs as a session. Its notes appear here, marked new."
	if c, ok := a.store.card(ev.WorkspaceID, reply.Card); ok {
		line = fmt.Sprintf("A retro on #%d %s runs as a session. Its notes appear here, marked new.", c.Number, c.Title)
	}
	a.setForm(ev.WorkspaceID, id, pageForm{Kind: formResult, Step: "Retro started", Lines: []string{line}})
	return nil, nil
}

func noteTarget(raw json.RawMessage) (string, error) {
	var id string
	if err := json.Unmarshal(raw, &id); err == nil && id != "" {
		return id, nil
	}
	var cursor struct {
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal(raw, &cursor); err != nil || cursor.Cursor == "" {
		return "", fmt.Errorf("invalid_params: pick a note first")
	}
	return cursor.Cursor, nil
}

func (a *app) openTranscript(ctx context.Context, ev pluginsdk.UIEvent, run string, mac bool) (any, error) {
	act, gone := a.transcriptActionFor(run, !mac)
	if gone != "" {
		return nil, errors.New(gone)
	}
	raw, _ := json.Marshal(run)
	ev.Action, ev.Value = act.Action, raw
	return a.openSession(ctx, ev, mac)
}
