package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

	formNote = "note"

	noteLayout = "Jan 2"

	keepSuffix        = "/keep/"
	undoSuffix        = "/undo/"
	dayRetroSuffix    = "/retro/"
	transcriptSuffix  = "/transcript/"
	instructionsLines = 12
	noneYet           = "none yet"
	textOpenDay       = "Open the retro"
)

const (
	profileKeyLine = "E edit · N add a note · R run a retro · Esc back"
	formKeyLine    = "⌘↩ save · Esc cancel"
	undoKeyLine    = "E edit · U undo the new note · M mark all read · N add a note · R run a retro · Esc back"
)

var (
	profileKeys = []string{"e", "n", "r", "u", "m", "esc", "cmd+[", "cmd+n"}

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

func (a *app) profileLine(ws, id, ref string) string {
	base, _ := pageQuery(ref)
	if f := a.form(ws, id).Kind; f == formEdit || f == formNote {
		return formKeyLine
	}
	if ag, ok := a.store.agent(ws, base); ok {
		if notes, _ := a.profileNotes(ag); slices.ContainsFunc(notes, freshNote) {
			return undoKeyLine
		}
	}
	return profileKeyLine
}

func (a *app) profileView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	ag, ok := a.store.agent(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	cards := a.cardsOf(ws, ag)
	edit := sdui.WithAction(sdui.Button(id+"/edit", "Edit", "pencil"), actionEditOpen)
	note := sdui.WithAction(sdui.Button(id+"/note", "Add a note", "plus"), actionNoteOpen)
	retro := sdui.WithAction(sdui.Button(id+"/retro", "Run a retro", "arrow.triangle.2.circlepath"), actionRetro)
	meta := []string{cmp.Or(strings.Join(ag.Roles, ", "), "no role")}
	if b, ok := a.store.board(ws, q.Get("board")); ok && slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) }) {
		meta = append(meta, b.Title)
	} else if boards := a.boardsOf(ws, ag); len(boards) > 0 {
		meta = append(meta, strings.Join(boards, ", "))
	}
	meta = append(meta, "agent", fmt.Sprintf("%d / %s", len(cards), countNoun(a.cardsChoiceOf(ws, ag).most(), "card")))
	header := sdui.WithInline(sdui.Header(ag.Name, sdui.HeaderProps{Icon: "person.crop.circle", Meta: strings.Join(meta, keySeparator), Badges: []sdui.HeaderBadge{agentState(cards)}, Large: true}, edit, note, retro))

	var left []sdui.Node
	if f := a.form(ws, id); f.Kind != "" {
		left = append(left, a.profileForm(ws, id, ag, f, mac))
	}
	left = append(left, instructionsNode(ag))
	if boards, ok := a.boardTextsNode(ws, id, ag); ok {
		left = append(left, boards)
	}
	left = append(left, a.nowNode(ws, id, cards), a.memoryNode(ws, id, ag), a.knowledgeNode(id, ag))
	main := sdui.WithInset(sdui.WithGap(sdui.VStack(left...), sectionGap), sdui.InsetPage)
	facts := sdui.WithInset(a.profileFacts(ws, ag, mac), sdui.InsetPage)
	if !mac {
		return pageKeys(id, profileKeys, a.profileLine(ws, id, ref), sdui.VStack(header, sdui.Scroll(sdui.VStack(main, facts))))
	}
	return pageKeys(id, profileKeys, a.profileLine(ws, id, ref), sdui.VStack(header, sdui.WithAside(sdui.Split("horizontal", sdui.Scroll(main), sdui.Scroll(facts)))))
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

func agentState(cards []Card) sdui.HeaderBadge {
	if slices.ContainsFunc(cards, func(c Card) bool { return needsYou(c.State) }) {
		return sdui.HeaderBadge{Text: "Needs you", Tone: "warning"}
	}
	if slices.ContainsFunc(cards, func(c Card) bool { return c.State == stateWorking || c.State == stateCouncil }) {
		return sdui.HeaderBadge{Text: "Working", Tone: "success"}
	}
	return sdui.HeaderBadge{Text: "Idle"}
}

func instructionsNode(ag Agent) sdui.Node {
	if ag.Instructions == "" {
		return section(sdui.StrongText("Instructions"), sdui.MutedText(noneYet))
	}
	return section(sdui.StrongText("Instructions"), sdui.WithLines(sdui.Markdown(prose(ag.Instructions)), instructionsLines))
}

func (a *app) boardsOf(ws string, ag Agent) []string {
	var titles []string
	for _, b := range a.store.boards(ws) {
		if slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) }) {
			titles = append(titles, b.Title)
		}
	}
	return titles
}

func (a *app) profileFacts(ws string, ag Agent, mac bool) sdui.Node {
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
	runs := titleCase(runtime) + keySeparator + model
	if why := a.runtimeNote(ws, ag.Runtime); why != "" {
		runs += keySeparator + why
	}
	takes := "every step of its roles"
	if len(ag.Steps) > 0 {
		takes = strings.Join(ag.Steps, ", ")
	}
	role := cmp.Or(strings.Join(ag.Roles, ", "), noneYet)
	if boards := a.boardsOf(ws, ag); len(boards) > 0 {
		role += keySeparator + "on " + strings.Join(boards, " and ")
	}
	config := [][2]string{{"Runs on", runs}, {"Effort", cmp.Or(ag.Effort, "default")}}
	assign := [][2]string{{"Role", role}, {"Takes", takes}, {"At once", a.cardsChoiceOf(ws, ag).fact()}, {"Its fallbacks", a.fallbackText(ws, ag)}}
	width := 0
	for _, f := range append(slices.Clone(config), assign...) {
		width = max(width, utf8.RuneCountInString(f[0]))
	}
	return sdui.WithGap(sdui.VStack(
		section(append([]sdui.Node{sdui.StrongText("Configuration")}, factRows(config, width, mac)...)...),
		section(append([]sdui.Node{sdui.StrongText("Assignment")}, factRows(assign, width, mac)...)...),
	), sectionGap)
}

func factRows(facts [][2]string, width int, mac bool) []sdui.Node {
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

func (a *app) nowNode(ws, id string, cards []Card) sdui.Node {
	var items []sdui.Item
	for _, c := range cards {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			continue
		}
		state, tone := a.stateLine(ws, b, c)
		target := a.cardTarget(ws, c.ID)
		items = append(items, sdui.Item{ID: target, Label: cardTitle(c), Detail: b.Title, Caption: pipLine(b, c) + state, Tone: tone, Icon: "rectangle.portrait", Activity: pageActivity(target)})
	}
	if len(items) == 0 {
		return section(sdui.StrongText("Now"), sdui.MutedText("no card"))
	}
	return section(sdui.StrongText("Now"), sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/now", items, ""), actionOpen)))
}

func (a *app) knowledgeNode(id string, ag Agent) sdui.Node {
	title := headingNote("Knowledge", "wiki pages it reads")
	if len(ag.Knowledge) == 0 {
		return section(title, sdui.MutedText(noneYet))
	}
	items := make([]sdui.Item, 0, len(ag.Knowledge))
	for _, page := range ag.Knowledge {
		items = append(items, sdui.Item{ID: page, Label: page, Icon: "doc.text", Disabled: true})
	}
	return section(title, sdui.List(id+"/knowledge", items, ""))
}

func (a *app) fallbackText(ws string, ag Agent) string {
	if len(ag.Fallbacks) == 0 {
		return noneYet
	}
	var parts []string
	for _, kind := range slices.Sorted(maps.Keys(ag.Fallbacks)) {
		name := kind
		switch kind {
		case fallbackQuestion:
			name = "questions you don't answer"
		case fallbackLimit:
			name = "on a usage limit"
		}
		parts = append(parts, name+" → "+a.whoName(ws, ag.Fallbacks[kind]))
	}
	return strings.Join(parts, "\n")
}

func fallbackFields(ag Agent) string {
	parts := make([]string, 0, len(ag.Fallbacks))
	for _, kind := range slices.Sorted(maps.Keys(ag.Fallbacks)) {
		parts = append(parts, kind+"="+string(ag.Fallbacks[kind]))
	}
	return strings.Join(parts, ", ")
}

func (a *app) memoryNode(ws, id string, ag Agent) sdui.Node {
	title, fresh := headingNote("Memory", "grows from retros"), 0
	notes, ok := a.profileNotes(ag)
	if !ok {
		return section(title, sdui.MutedText(notesNotLoaded))
	}
	if len(notes) == 0 {
		return section(title, sdui.MutedText(noneYet))
	}
	for _, n := range notes {
		if freshNote(n) {
			fresh++
		}
	}
	if fresh > 1 {
		all := sdui.WithAction(sdui.Button(id+"/read-all", "Mark all read", "checkmark"), actionNotesAccept)
		title = sdui.HStack(sdui.StrongText("Memory"), sdui.Spacer(), all)
	}
	nodes := []sdui.Node{title}
	if fresh > 0 {
		nodes = append(nodes, sdui.MutedText("New notes are saved and in use. Undo takes one back."))
	}
	items := make([]sdui.Item, 0, len(notes))
	shared := a.sharedNotes(ws, ag.ID, notes)
	for _, n := range slices.Backward(notes) {
		with := shared[n.ID]
		if freshNote(n) {
			nodes = append(nodes, noteCard(id, n, with))
			continue
		}
		menu := []sdui.MenuEntry{{Action: actionNoteEdit, Label: "Edit"}}
		if with.day != "" {
			menu = append(menu, sdui.MenuEntry{Action: actionNoteDay, Label: textOpenDay})
		} else if n.Run != "" {
			menu = append(menu, sdui.MenuEntry{Action: actionNoteTranscript, Label: "Open the transcript of " + n.Source})
		}
		menu = append(menu, sdui.MenuEntry{Action: actionNoteRemove, Label: "Remove", Destructive: true, Confirm: "Remove this note?"})
		items = append(items, sdui.Item{ID: n.ID, Label: n.Text, Caption: joinRow(noteSource(n), with.also()), Icon: "note.text", Menu: menu})
	}
	if len(items) > 0 {
		nodes = append(nodes, sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/notes", items, ""), actionNoteEdit)))
	}
	return section(nodes...)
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

func (a *app) profileForm(ws, id string, ag Agent, f pageForm, mac bool) sdui.Node {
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
			labeled("Fallbacks", sdui.TextField(id+"/form/fallbacks", fallbackFields(ag), "question=model:fable")),
		)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		return sdui.WithAction(sdui.Form(id+"/form", append(fields, sdui.HStack(save, cancel))...), actionSave)
	case formNote:
		text := ""
		notes, _ := a.profileNotes(ag)
		if i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == f.Step }); i >= 0 {
			text = notes[i].Text
		}
		field := sdui.WithLines(sdui.TextField(id+"/form/text", text, "Note"), 4)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionNoteSave), sdui.VariantPrimary), "cmd+return"))
		return sdui.WithAction(sdui.Form(id+"/form", field, sdui.HStack(save, cancel)), actionNoteSave)
	case formResult:
		return resultNode(id, f)
	}
	return sdui.Empty("")
}

func fieldOr(fields map[string]string, key, current string) string {
	if v, ok := fields[key]; ok {
		return v
	}
	return current
}

func (a *app) profileAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, _ := pageQuery(ref)
	ag, ok := a.store.agent(ws, base)
	if !ok {
		return nil, errAgentNotFound
	}
	fields := fieldsValue(ev.Value)
	switch ev.Action {
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.profileKey(ctx, ev, id, ag, combo, mac)
	case actionEditOpen:
		a.setForm(ws, id, pageForm{Kind: formEdit})
	case actionNoteOpen:
		a.setForm(ws, id, pageForm{Kind: formNote})
	case actionRetro:
		return a.startRetro(ctx, ev, id, ag)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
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
		fallbacks := splitNames(fieldOr(fields, id+"/form/fallbacks", fallbackFields(ag)))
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
		a.setForm(ws, id, pageForm{Kind: formNote, Step: note})
	case actionNoteSave:
		_, err := a.run(ctx, ev, cmdid.FactoryMemoryNote, memoryNoteArgs{Agent: ag.ID, Text: fields[id+"/form/text"], Note: a.form(ws, id).Step})
		return nil, a.closeAfter(ws, id, err)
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

func (a *app) profileKey(ctx context.Context, ev pluginsdk.UIEvent, id string, ag Agent, combo string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch combo {
	case "e":
		a.setForm(ws, id, pageForm{Kind: formEdit})
	case "n":
		a.setForm(ws, id, pageForm{Kind: formNote})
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
		if combo == "esc" && a.form(ws, id).Kind != "" {
			a.setForm(ws, id, pageForm{})
			return nil, nil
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

func pipLine(b Board, c Card) string {
	var line strings.Builder
	for _, dot := range routeDots(b, c) {
		switch dot {
		case "done", "here":
			line.WriteString("●")
		case "skipped":
			line.WriteString("–")
		default:
			line.WriteString("○")
		}
	}
	if line.Len() == 0 {
		return ""
	}
	return line.String() + " "
}
