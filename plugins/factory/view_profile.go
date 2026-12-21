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

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionNoteOpen       = "noteOpen"
	actionNoteEdit       = "noteEdit"
	actionNoteSave       = "noteSave"
	actionNoteUndo       = "noteUndo"
	actionNoteAccept     = "noteAccept"
	actionNoteRemove     = "noteRemove"
	actionNoteTranscript = "noteTranscript"
	actionRetro          = "retro"

	formNote = "note"

	noteLayout = "Jan 2"
)

const profileKeyLine = "E edit · N add a note · R run a retro · Esc back to the team"

var (
	profileKeys = []string{"e", "n", "r", "esc", "cmd+n"}

	errNoTranscript = errors.New("this note has no transcript")
)

func (a *app) runtimeNote(ws, runtime string) string {
	infos := a.cachedRuntimes(ws)
	if len(infos) == 0 {
		return ""
	}
	if why, ok := usable(infos, runtime); !ok {
		return "cannot run here: " + why
	}
	return ""
}

func (a *app) profileView(ws, id, ref string) sdui.Node {
	base, q := pageQuery(ref)
	ag, ok := a.store.agent(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	up := "Team"
	if _, ok := a.store.board(ws, q.Get("board")); !ok {
		up = "Needs you"
	}
	back := sdui.WithAction(sdui.Button(id+"/up", up, "chevron.left"), actionUp)
	edit := sdui.WithAction(sdui.Button(id+"/edit", "Edit", "pencil"), actionEditOpen)
	note := sdui.WithAction(sdui.Button(id+"/note", "Add a note", "plus"), actionNoteOpen)
	header := sdui.Header(ag.Name, sdui.HeaderProps{Icon: "person.crop.circle", Meta: "agent · " + runtimeModel(ag)}, back, edit, note)
	body := []sdui.Node{header}
	if f := a.form(ws, id); f.Kind != "" {
		body = append(body, a.profileForm(ws, id, ag, f))
	}
	body = append(body, a.profileFacts(ws, ag), a.nowNode(ws, id, ag), a.memoryNode(ws, id, ag), a.knowledgeNode(id, ag))
	return pageKeys(id, profileKeys, profileKeyLine, sdui.VStack(sdui.Scroll(sdui.VStack(body...))))
}

func (a *app) boardsOf(ws string, ag Agent) []string {
	var titles []string
	for _, b := range a.store.boards(ws) {
		if slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, b, r) }) {
			titles = append(titles, b.Title)
		}
	}
	return titles
}

func (a *app) profileFacts(ws string, ag Agent) sdui.Node {
	runtime := titleCase(cmp.Or(ag.Runtime, defaultRuntime))
	if why := a.runtimeNote(ws, ag.Runtime); why != "" {
		runtime += " · " + why
	}
	model := cmp.Or(ag.Model, "default")
	if ag.Model == "" {
		for _, r := range a.cachedRuntimes(ws) {
			if r.Name == ag.Runtime && r.Default != "" {
				model = "default (" + r.Default + ")"
			}
		}
	}
	takes := "every step of its roles"
	if len(ag.Steps) > 0 {
		takes = strings.Join(ag.Steps, ", ")
	}
	takes += " · " + countNoun(ag.CardsAtOnce, "card") + " at once"
	role := strings.Join(ag.Roles, ", ")
	if boards := a.boardsOf(ws, ag); len(boards) > 0 {
		role += " · on " + strings.Join(boards, " and ")
	}
	rows := []sdui.Node{
		property("Role", role),
		property("Runtime", runtime),
		property("Model", model),
		property("Effort", cmp.Or(ag.Effort, "default")),
		property("Takes", takes),
		property("Its fallbacks", a.fallbackText(ws, ag)),
		sdui.MutedText("Instructions"),
	}
	if ag.Instructions == "" {
		rows = append(rows, sdui.Text("none"))
	} else {
		rows = append(rows, sdui.Markdown(ag.Instructions))
	}
	return sdui.VStack(rows...)
}

func (a *app) nowNode(ws, id string, ag Agent) sdui.Node {
	who := Address(addrAgent + ":" + ag.ID)
	var items []sdui.Item
	for _, c := range a.store.cards(ws, "") {
		cl, ok := a.store.claim(ws, c.ID)
		if !ok || cl.Agent != who {
			continue
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			continue
		}
		state, tone := a.stateLine(b, c)
		target := a.cardTarget(ws, c.ID)
		items = append(items, sdui.Item{ID: target, Label: "#" + strconv.Itoa(c.Number) + " " + c.Title, Detail: b.Title, Caption: state, Tone: tone, Icon: "rectangle.portrait", Activity: pageActivity(target)})
	}
	if len(items) == 0 {
		return sdui.VStack(sdui.MutedText("Now"), sdui.MutedText("no card"))
	}
	return sdui.VStack(sdui.MutedText("Now · ↩ open the card"), sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/now", items, ""), actionOpen)))
}

func (a *app) knowledgeNode(id string, ag Agent) sdui.Node {
	if len(ag.Knowledge) == 0 {
		return sdui.VStack(sdui.MutedText("Knowledge · in the wiki"), sdui.MutedText("none"))
	}
	items := make([]sdui.Item, 0, len(ag.Knowledge))
	for _, page := range ag.Knowledge {
		items = append(items, sdui.Item{ID: page, Label: page, Icon: "doc.text"})
	}
	return sdui.VStack(sdui.MutedText("Knowledge · in the wiki"), sdui.List(id+"/knowledge", items, ""))
}

func (a *app) fallbackText(ws string, ag Agent) string {
	if len(ag.Fallbacks) == 0 {
		return "none"
	}
	var parts []string
	for _, kind := range slices.Sorted(maps.Keys(ag.Fallbacks)) {
		name := kind
		switch kind {
		case fallbackQuestion:
			name = "questions while you are away"
		case fallbackLimit:
			name = "on a usage limit"
		}
		parts = append(parts, name+" → "+a.whoName(ws, ag.Fallbacks[kind]))
	}
	return strings.Join(parts, " · ")
}

func fallbackFields(ag Agent) string {
	parts := make([]string, 0, len(ag.Fallbacks))
	for _, kind := range slices.Sorted(maps.Keys(ag.Fallbacks)) {
		parts = append(parts, kind+"="+string(ag.Fallbacks[kind]))
	}
	return strings.Join(parts, ", ")
}

func (a *app) memoryNode(ws, id string, ag Agent) sdui.Node {
	notes, ok := a.profileNotes(ag)
	if !ok {
		return sdui.VStack(sdui.MutedText("Memory"), sdui.Empty(notesNotLoaded))
	}
	if len(notes) == 0 {
		return sdui.VStack(sdui.MutedText("Memory"), sdui.Empty("No notes yet"))
	}
	items := make([]sdui.Item, 0, len(notes))
	undoable := false
	for _, n := range slices.Backward(notes) {
		caption := n.At.In(time.Local).Format(noteLayout)
		if n.Source != "" {
			caption += " · " + n.Source
		}
		item := sdui.Item{ID: n.ID, Label: n.Text, Caption: caption, Icon: "note.text"}
		menu := []sdui.MenuEntry{{Action: actionNoteEdit, Label: "Edit"}}
		if n.Run != "" {
			menu = append(menu, sdui.MenuEntry{Action: actionNoteTranscript, Label: "Open the transcript of " + n.Source})
		}
		if n.New || n.Prev != "" {
			undoable = true
			menu = append(menu, sdui.MenuEntry{Action: actionNoteAccept, Label: "Accept"}, sdui.MenuEntry{Action: actionNoteUndo, Label: "Undo"})
		}
		if n.New {
			item.Detail = "new"
			item.Tone = "success"
		}
		menu = append(menu, sdui.MenuEntry{Action: actionNoteRemove, Label: "Remove", Destructive: true, Confirm: "Remove this note?"})
		item.Menu = menu
		items = append(items, item)
	}
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/notes", items, ""), actionNoteEdit))
	nodes := []sdui.Node{sdui.MutedText("Memory · ↩ edit a note")}
	if undoable {
		undo := sdui.WithYieldsToText(sdui.WithShortcut(sdui.WithCursorOf(sdui.WithAction(sdui.Button(id+"/undo", "Undo a new note", "arrow.uturn.backward"), actionNoteUndo), id+"/notes"), "u"))
		accept := sdui.WithAction(sdui.WithCursorOf(sdui.Button(id+"/accept", "Accept a new note", "checkmark"), id+"/notes"), actionNoteAccept)
		nodes = append(nodes, sdui.HStack(accept, undo))
	}
	return sdui.VStack(append(nodes, list)...)
}

func (a *app) profileForm(ws, id string, ag Agent, f pageForm) sdui.Node {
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
			labeled("Cards at once", sdui.TextField(id+"/form/cards", strconv.Itoa(ag.CardsAtOnce), "1")),
			labeled("Knowledge", sdui.TextField(id+"/form/knowledge", strings.Join(ag.Knowledge, ", "), "Wiki pages, comma separated")),
			labeled("Fallbacks", sdui.TextField(id+"/form/fallbacks", fallbackFields(ag), "question=model:fable")),
		)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		return sdui.Form(id+"/form", append(fields, sdui.HStack(save, cancel))...)
	case formNote:
		text := ""
		notes, _ := a.profileNotes(ag)
		if i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == f.Step }); i >= 0 {
			text = notes[i].Text
		}
		field := sdui.WithLines(sdui.TextField(id+"/form/text", text, "Note"), 4)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionNoteSave), sdui.VariantPrimary), "cmd+return"))
		return sdui.Form(id+"/form", field, sdui.HStack(save, cancel))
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
	base, q := pageQuery(ref)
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
		return a.profileKey(ctx, ev, id, ag, q.Get("board"), combo, mac)
	case actionUp:
		return a.profileBack(ctx, ws, q.Get("board"), mac)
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
		a.setForm(ws, id, pageForm{Kind: formEdit, Runtime: runtime})
	case actionSave:
		cards, err := strconv.Atoi(strings.TrimSpace(fieldOr(fields, id+"/form/cards", strconv.Itoa(ag.CardsAtOnce))))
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
			Steps: &steps, CardsAtOnce: &cards, Knowledge: &knowledge, Fallbacks: &fallbacks,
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
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryRetroUndo, retroUndoArgs{Agent: ag.ID, Note: note})
		return nil, err
	case actionNoteAccept:
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryRetroAccept, retroAcceptArgs{Agent: ag.ID, Note: note})
		return nil, err
	case actionNoteRemove:
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		_, err = a.run(ctx, ev, cmdid.FactoryMemoryNote, memoryNoteArgs{Agent: ag.ID, Note: note, Remove: true})
		return nil, err
	case actionNoteTranscript:
		note, err := noteTarget(ev.Value)
		if err != nil {
			return nil, err
		}
		notes, _ := a.profileNotes(ag)
		i := slices.IndexFunc(notes, func(n Note) bool { return n.ID == note })
		if i < 0 || notes[i].Run == "" {
			return nil, errNoTranscript
		}
		return a.openTranscript(ctx, ev, notes[i].Run, mac)
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return nil, nil
}

func (a *app) profileKey(ctx context.Context, ev pluginsdk.UIEvent, id string, ag Agent, board, combo string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch combo {
	case "e":
		a.setForm(ws, id, pageForm{Kind: formEdit})
	case "n":
		a.setForm(ws, id, pageForm{Kind: formNote})
	case "r":
		return a.startRetro(ctx, ev, id, ag)
	case "esc":
		if a.form(ws, id).Kind != "" {
			a.setForm(ws, id, pageForm{})
			return nil, nil
		}
		return a.profileBack(ctx, ws, board, mac)
	case "cmd+n":
		return a.show(ctx, ws, pageIdea, mac)
	}
	return nil, nil
}

func (a *app) profileBack(ctx context.Context, ws, board string, mac bool) (any, error) {
	if _, ok := a.store.board(ws, board); ok {
		return a.show(ctx, ws, kindTeam+":"+board, mac)
	}
	return a.show(ctx, ws, pageNeeds, mac)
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
