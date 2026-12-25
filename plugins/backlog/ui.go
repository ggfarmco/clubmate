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
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
)

const (
	keptNotes      = 8
	kindDeleted    = "deleted"
	sessionError   = "error"
	sessionRunning = "running"
)

var (
	errUnknownAction = errors.New("unknown action")
	sessionStates    = map[string]string{"done": "turn done", sessionError: "failed"}
)

type workspaceUI struct {
	render     sync.Mutex
	selected   int
	collapsed  map[string]bool
	pages      map[string]int
	formRev    int
	fieldRev   int
	fieldError fieldError
	editing    int
	prompt     int
	tagFilter  string
	query      string
	adding     bool
	linking    int
	noting     int
	open       openWay
	send       sendPick
	notes      map[int]*noteState
	pick       agentpick.Pick
	pickTask   int
	guard      *editorGuard
}

type noteState struct {
	ver   int
	known string
	texts map[int]string
	own   []string
}

type fieldError struct {
	task  int
	field string
	text  string
}

func (b *backlog) workspace(workspaceID string) *workspaceUI {
	b.mu.Lock()
	defer b.mu.Unlock()
	w, ok := b.ui[workspaceID]
	if !ok {
		w = &workspaceUI{collapsed: map[string]bool{statusDone: true, statusWontDo: true}, pages: map[string]int{}}
		b.ui[workspaceID] = w
	}
	return w
}

func (b *backlog) dropUI(workspaceID string) {
	b.painter.Forget(workspaceID)
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.ui, workspaceID)
}

func (b *backlog) loadPresence(ctx context.Context) error {
	present, err := b.painter.Load(ctx, b.h)
	if err != nil {
		return err
	}
	for _, id := range present {
		b.render(ctx, id)
	}
	return nil
}

func (b *backlog) presenceEvent(ctx context.Context, ev pluginsdk.Event) {
	workspaceID, redraw, err := b.painter.Event(ev)
	logError(ev.Topic, err)
	if redraw {
		b.render(ctx, workspaceID)
	}
}

func (b *backlog) render(ctx context.Context, workspaceID string) {
	if !b.painter.Present(workspaceID) {
		tasks, err := b.store.snapshot(ctx, workspaceID)
		if err != nil {
			logError("snapshot "+workspaceID, err)
			return
		}
		b.publishActivities(ctx, workspaceID, tasks)
		return
	}
	logError("render "+workspaceID, b.renderNow(ctx, workspaceID))
}

func (b *backlog) renderNow(ctx context.Context, workspaceID string) error {
	w := b.workspace(workspaceID)
	w.render.Lock()
	defer w.render.Unlock()
	tasks, err := b.store.snapshot(ctx, workspaceID)
	if err != nil {
		return err
	}
	b.publishActivities(ctx, workspaceID, tasks)
	b.mu.Lock()
	if w.tagFilter != "" && tagCounts(tasks)[w.tagFilter] == 0 {
		w.tagFilter = ""
	}
	selected, collapsed, pages, rev, fieldRev, fieldErr, editing, prompt, filter, query, adding, linking, noting := w.selected, maps.Clone(w.collapsed), maps.Clone(w.pages), w.formRev, w.fieldRev, w.fieldError, w.editing, w.prompt, w.tagFilter, w.query, w.adding, w.linking, w.noting
	pick, pickTask, open, send := w.pick, w.pickTask, w.open, w.send
	var guard editorGuard
	if w.guard != nil {
		guard = *w.guard
	}
	b.mu.Unlock()
	var current *Task
	byID := make(map[int]Task, len(tasks))
	for i := range tasks {
		byID[tasks[i].ID] = tasks[i]
		if tasks[i].ID == selected {
			current = &tasks[i]
		}
	}
	noteVer := 0
	if current != nil {
		noteVer = b.noteShown(w, current.ID, current.Note)
	}
	selectedID := ""
	if current != nil {
		selectedID = strconv.Itoa(current.ID)
	}
	boards := b.boardsOf(workspaceID)
	cards := b.cards.Draw(workspaceID, func() { b.redraw(context.WithoutCancel(ctx), workspaceID) })
	live := b.roster(ctx, workspaceID)
	rows := rowInfo{owners: b.rowOwners(tasks, live), boards: len(boards) > 0}
	sidebarErr := b.painter.Push(ctx, b.h, workspaceID, sidebarSlot, sidebarView(tasks, rows, selectedID, collapsed, pages, rev, filter, query, adding))
	detailOf := func(current *Task, id, noteVer int) detail {
		owners := b.ownerLabels(current, live)
		var errs map[string]string
		if fieldErr.task == id && fieldErr.text != "" {
			errs = map[string]string{fieldErr.field: fieldErr.text}
		}
		d := detail{owners: owners, linked: byID, hasTasks: len(tasks) > 0, errs: errs, editing: current != nil && editing == current.ID, prompt: current != nil && prompt == current.ID, linking: current != nil && linking == current.ID, noting: current != nil && noting == current.ID, boards: boards, noteVer: noteVer, rev: rev + fieldRev, cards: cards}
		d.agreed = current != nil && guard.task == current.ID && strings.HasPrefix(current.Description, guard.head)
		if current != nil {
			d.pages = b.wikiPages(ctx, workspaceID)
			if p := primary(current, owners[current.ClaimedBy]); p != nil && p.Action == actStart {
				d.cat = b.catalog(ctx, workspaceID)
			}
			if pickTask == current.ID {
				d.pick = pick
			}
			if send.task == current.ID {
				d.board = send.board
			}
			if open.task == current.ID {
				d.open = b.stillOpen(w, open, topOf(current, owners, boards, byID))
			}
		}
		if !d.hasTasks {
			if ws, err := b.h.GetWorkspace(ctx, workspaceID); err == nil {
				d.home = ws.Home
			}
		}
		return d
	}
	mainErr := b.painter.Push(ctx, b.h, workspaceID, mainSlot, mainView(current, detailOf(current, selected, noteVer)))
	return errors.Join(sidebarErr, mainErr, b.renderViews(ctx, w, workspaceID, tasks, byID, detailOf, rows, pages, rev))
}

type roster struct {
	list    map[string]agentsapi.Session
	known   bool
	refresh func(id string) (map[string]agentsapi.Session, bool)
}

func (b *backlog) roster(ctx context.Context, workspaceID string) *roster {
	list, known := b.live.all(ctx, workspaceID)
	return &roster{list: list, known: known, refresh: func(id string) (map[string]agentsapi.Session, bool) {
		gone := b.live.stale(ctx, workspaceID, id)
		list, ok := b.live.all(ctx, workspaceID)
		_, found := list[id]
		return list, ok && (gone || found)
	}}
}

func (r *roster) find(id string) (agentsapi.Session, bool) {
	s, found := r.list[id]
	if !found && r.known && r.refresh != nil {
		r.list, r.known = r.refresh(id)
		r.refresh = nil
		s, found = r.list[id]
	}
	return s, found && s.Closed() || !found && r.known
}

func (b *backlog) ownerLabels(current *Task, live *roster) map[string]owner {
	ids := map[string]bool{}
	if current != nil {
		for _, m := range ownerHistory(*current) {
			ids[m.Owner] = true
		}
		ids[current.ClaimedBy], ids[current.LastClaimedBy], ids[current.CreatedBy] = true, true, true
		if current.Discussion != nil {
			ids[current.Discussion.Session] = true
		}
		delete(ids, "")
	}
	owners := make(map[string]owner, len(ids))
	for id := range ids {
		if !strings.HasPrefix(id, sessionPfx) {
			owners[id] = owner{label: ownerLabel(id, "", false)}
			continue
		}
		owners[id] = ownerOf(live, id)
	}
	return owners
}

func (b *backlog) rowOwners(tasks []Task, live *roster) map[string]owner {
	owners := map[string]owner{}
	for _, t := range tasks {
		if t.Status == statusInProgress && strings.HasPrefix(t.ClaimedBy, sessionPfx) {
			owners[t.ClaimedBy] = ownerOf(live, t.ClaimedBy)
		}
	}
	return owners
}

func (b *backlog) stillOpen(w *workspaceUI, open openWay, top topView) string {
	if hasWay(top.Actions, open.way) || hasWay(top.More, open.way) {
		return open.way
	}
	b.closeWay(w, open.task, open.way)
	return ""
}

func ownerOf(live *roster, id string) owner {
	s, stale := live.find(id)
	o := owner{session: true, stale: stale, agent: s.Agent, status: s.Status, needsYou: s.NeedsYou}
	if failure := failureOf(s); failure != sessionError {
		o.failure = failure
	}
	title := s.Title
	if s.Run != nil {
		o.run, o.runTitle = s.Run.ID, s.Run.Title
		title = cmp.Or(s.Run.Title+" · "+s.Title, title)
	}
	o.label = ownerLabel(id, title, o.stale)
	if !o.stale {
		o.state = cmp.Or(sessionStates[s.Status], s.Status)
		switch failure := failureOf(s); {
		case s.Status == sessionRunning && s.Turns > 0:
			o.state += fmt.Sprintf(" · turn %d", s.Turns)
		case failure != "" && failure != sessionError:
			o.state += " · " + failure
		}
		if s.NeedsYou {
			o.state = "needs you"
		}
	}
	return o
}

func (b *backlog) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	var reply any
	err := b.act(ctx, ev, func(path string) (err error) {
		reply, err = editorcall.Open(ctx, b.h, ev, editorapi.OpenArgs{Path: path})
		return err
	})
	b.render(ctx, ev.WorkspaceID)
	return reply, err
}

func (b *backlog) act(ctx context.Context, ev pluginsdk.UIEvent, open opener) error {
	w := b.workspace(ev.WorkspaceID)
	ev = fromHeading(b.fromView(w, ev))
	user := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID}
	verb, value := parseAction(ev.Action)
	run, isWay := parseWay(ev.Action)
	switch {
	case changesTasks(ev, verb) && (ev.Agent || b.fromSession(ctx, ev.WorkspaceID, ev.Caller)):
		return fmt.Errorf("%w: %q is the user's; agents use the backlog commands", errUnknownAction, ev.Action)
	case ev.NodeID == attachNode && ev.Action == "select" && (ev.Agent || b.fromSession(ctx, ev.WorkspaceID, ev.Caller)):
		return fmt.Errorf("%w: %q opens a file on the user's Mac", errUnknownAction, ev.Action)
	case ev.NodeID == "new" && ev.Action == "add":
		var args commandArgs
		if err := json.Unmarshal(ev.Value, &args); err != nil {
			return fmt.Errorf("add value: %w", err)
		}
		res, err := b.addCmd(ctx, user, commandArgs{Title: args.Title})
		if err != nil {
			return err
		}
		b.mu.Lock()
		w.selectTask(res.(taskReply).ID)
		w.formRev++
		b.mu.Unlock()
		if ev.Slot != sidebarSlot {
			return nil
		}
		return b.focusNew(ctx, ev.WorkspaceID)
	case ev.Slot == sidebarSlot && ev.Action == actNewClose:
		b.mu.Lock()
		w.adding = false
		b.mu.Unlock()
	case ev.NodeID == tagMenu && ev.Action == actFilter:
		var tag string
		if err := json.Unmarshal(ev.Value, &tag); err != nil {
			return fmt.Errorf("filter value: %w", err)
		}
		if tag != "" {
			b.mu.Lock()
			w.tagFilter = tag
			b.mu.Unlock()
		}
		return nil
	case ev.Slot == mainSlot && isWay:
		return b.runWay(ctx, ev, w, run)
	case ev.Slot == mainSlot && verb == actBoard:
		var board string
		if err := json.Unmarshal(ev.Value, &board); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		id, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("task id %q: %w", value, err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		w.send = sendPick{task: id, board: board}
		return nil
	case ev.Slot == mainSlot && ev.Action == actNoteOpen:
		b.mu.Lock()
		w.noting = w.selected
		b.mu.Unlock()
		b.render(ctx, ev.WorkspaceID)
		return b.h.FocusNode(ctx, ev.WorkspaceID, sectionID, mainSlot, noteField)
	case ev.Slot == mainSlot && ev.Action == actLinkOpen:
		if !b.toggle(w, &w.linking) {
			return nil
		}
		b.render(ctx, ev.WorkspaceID)
		return b.h.FocusNode(ctx, ev.WorkspaceID, sectionID, mainSlot, linkField)
	case ev.NodeID == "edit":
		verb, value := parseAction(ev.Action)
		if verb != "save" {
			return fmt.Errorf("%w: %s %q", errUnknownAction, ev.NodeID, ev.Action)
		}
		idText, verText, _ := strings.Cut(value, ".")
		id, err := strconv.Atoi(idText)
		if err != nil {
			return fmt.Errorf("save task id %q: %w", value, err)
		}
		verText, agreed, _ := strings.Cut(verText, ".")
		ver, _ := strconv.Atoi(verText)
		var args commandArgs
		var form struct {
			TagsText *string `json:"tagsText"`
			Note     *string `json:"note"`
		}
		if err := json.Unmarshal(ev.Value, &args); err != nil {
			return fmt.Errorf("save value: %w", err)
		}
		if err := json.Unmarshal(ev.Value, &form); err != nil {
			return fmt.Errorf("save value: %w", err)
		}
		args.ID = id
		args.Note, args.Owner, args.Tags, args.Agreed, args.keepClaim = nil, "", nil, nil, true
		args.merge = func(text string) string { return b.mergeEditor(w, id, agreed != "", text) }
		if form.Note != nil {
			b.mu.Lock()
			if w.selected == id {
				w.noting = id
			}
			b.mu.Unlock()
		}
		if form.Note != nil && b.noteToSave(w, id, ver, *form.Note) {
			args.Note = form.Note
		}
		if form.TagsText != nil {
			tags := splitTags(*form.TagsText)
			args.Tags = &tags
		}
		_, err = b.updateCmd(ctx, user, args)
		b.mu.Lock()
		defer b.mu.Unlock()
		w.fieldError = fieldError{}
		switch {
		case errors.Is(err, errTitleEmpty) || errors.Is(err, errTitleLine) || errors.Is(err, errTitleLong):
			w.fieldError = fieldError{task: id, field: "title", text: caption(err)}
			return nil
		case errors.Is(err, errTagChars) || errors.Is(err, errTagLong) || errors.Is(err, errTooManyTags):
			w.fieldError = fieldError{task: id, field: tagsField, text: caption(err)}
			return nil
		}
		return err
	case ev.NodeID == searchNode && ev.Action == actSearch:
		var query string
		if err := json.Unmarshal(ev.Value, &query); err != nil {
			return fmt.Errorf("search value: %w", err)
		}
		query = strings.TrimSpace(query)
		pin := 0
		if id, ok := exactID(query); ok {
			_, err := b.store.get(ctx, ev.WorkspaceID, id)
			switch {
			case err == nil:
				pin = id
			case !errors.Is(err, errTaskNotFound):
				return err
			}
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if pin != 0 && query != w.query {
			w.selectTask(pin)
		}
		w.query = query
		return nil
	case ev.NodeID == tagsNode && ev.Action == actFilter:
		var item string
		if err := json.Unmarshal(ev.Value, &item); err != nil {
			return fmt.Errorf("filter value: %w", err)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		switch item {
		case tagAll:
			w.tagFilter = ""
		default:
			w.tagFilter, _ = strings.CutPrefix(item, tagPrefix)
		}
		return nil
	case ev.Slot == mainSlot && ev.NodeID == attachField && ev.Action == actDrop:
		var paths []string
		if err := json.Unmarshal(ev.Value, &paths); err != nil {
			return fmt.Errorf("drop value: %w", err)
		}
		refs, err := dropRefs(b.root(ctx, ev.WorkspaceID), paths)
		return b.addRef(ctx, ev.WorkspaceID, w, attachField, refs, err)
	case ev.Slot == mainSlot && (ev.NodeID == linkField || ev.NodeID == attachField):
		var text string
		if err := json.Unmarshal(ev.Value, &text); err != nil {
			return fmt.Errorf("%s value: %w", ev.NodeID, err)
		}
		return b.addRef(ctx, ev.WorkspaceID, w, ev.NodeID, []string{text}, nil)
	case ev.Slot == mainSlot && strings.HasPrefix(ev.NodeID, cardsNode):
		return cardcall.Press(ctx, b.h, ev, factoryapi.PlaceTask, strings.TrimPrefix(ev.NodeID, cardsNode))
	case ev.Slot == mainSlot && (ev.NodeID == linksNode || ev.NodeID == attachNode || ev.Action == actOpenDoc):
		var item string
		if err := json.Unmarshal(ev.Value, &item); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		if card, ok := docrender.CardID(item); ok && ev.Action == actOpenDoc {
			return cardcall.Open(ctx, b.h, ev, card)
		}
		return b.refAction(ctx, ev, w, ev.NodeID, ev.Action, item, open)
	case ev.Slot == mainSlot && ev.NodeID == placesNode && ev.Action == "select":
		return b.openLinked(ctx, ev)
	case ev.Slot == mainSlot && ev.NodeID == ownersNode && ev.Action == actOpenMove:
		var ref string
		if err := json.Unmarshal(ev.Value, &ref); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		if run, ok := strings.CutPrefix(ref, runRef); ok {
			return b.h.RunCommand(ctx, cmdid.AgentsGraphReveal, ev.WorkspaceID, map[string]string{"id": run}, nil)
		}
		return b.openOwner(ctx, ev.WorkspaceID, ref)
	case ev.Slot == mainSlot && ev.Action == agentpick.DraftAction:
		pick, err := agentpick.Picked(ev.NodeID, ev.Value)
		if err != nil {
			return nil
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		w.pick, w.pickTask = pick, w.selected
		return nil
	case ev.Slot == mainSlot && ev.Action == actEditPrompt:
		b.mu.Lock()
		defer b.mu.Unlock()
		w.prompt = w.selected
		return nil
	case ev.Slot == mainSlot && ev.Action == actDescribe:
		b.mu.Lock()
		w.guard = nil
		b.mu.Unlock()
		if !b.toggle(w, &w.editing) {
			return nil
		}
		b.render(ctx, ev.WorkspaceID)
		return b.h.FocusNode(ctx, ev.WorkspaceID, sectionID, mainSlot, descriptionField)
	case ev.NodeID != "tasks":
		return fmt.Errorf("%w: %s %q", errUnknownAction, ev.NodeID, ev.Action)
	}
	var item string
	if err := json.Unmarshal(ev.Value, &item); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if item == missingRow {
		return nil
	}
	if status, ok := strings.CutPrefix(item, moreRow); ok {
		b.mu.Lock()
		if ev.Action == "select" {
			w.pages[status]++
		}
		b.mu.Unlock()
		return nil
	}
	if status, ok := strings.CutPrefix(item, groupPrefix); ok {
		b.mu.Lock()
		if w.query == "" && (ev.Action == "expand" || ev.Action == "collapse") {
			w.collapsed[status] = ev.Action == "collapse"
			delete(w.pages, status)
		}
		b.mu.Unlock()
		return nil
	}
	id, err := strconv.Atoi(item)
	if err != nil {
		return fmt.Errorf("task id %q: %w", item, err)
	}
	switch ev.Action {
	case "select":
		b.mu.Lock()
		w.selectTask(id)
		b.mu.Unlock()
		return nil
	}
	switch {
	case verb == actOpenWay:
		if err := b.openWay(ctx, ev.WorkspaceID, w, id, strings.TrimPrefix(ev.Action, actOpenWay+".")); err != nil || !ev.ByUser() {
			return err
		}
		return b.focusTask(ctx, ev.WorkspaceID, id)
	case slices.Contains(wayIDs, ev.Action):
		ev.Value = nil
		return b.runWay(ctx, ev, w, wayRun{way: ev.Action, task: id})
	case verb == "status":
		_, err = b.updateCmd(ctx, user, commandArgs{ID: id, Status: &value})
	case verb == "priority":
		_, err = b.updateCmd(ctx, user, commandArgs{ID: id, Priority: &value})
	default:
		err = fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
	}
	return err
}

func fromHeading(ev pluginsdk.UIEvent) pluginsdk.UIEvent {
	if id, ok := strings.CutPrefix(ev.NodeID, headingNode); ok && ev.Slot == mainSlot {
		ev.NodeID, ev.Value = "tasks", json.RawMessage(strconv.Quote(id))
	}
	return ev
}

var taskVerbs = append([]string{actOpenWay, actBoard, "status", "priority", actDrop, actUnlink, actDetach}, wayIDs...)

func (b *backlog) fromSession(ctx context.Context, workspaceID, caller string) bool {
	if caller == "" {
		return false
	}
	return b.live.maybeSession(ctx, workspaceID, caller)
}

func changesTasks(ev pluginsdk.UIEvent, verb string) bool {
	switch ev.NodeID {
	case "new", "edit", linkField, attachField:
		return true
	}
	return slices.Contains(taskVerbs, verb)
}

func caption(err error) string {
	text := err.Error()
	return strings.ToUpper(text[:1]) + text[1:]
}

func (b *backlog) selected(w *workspaceUI) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return w.selected
}

func (b *backlog) addRef(ctx context.Context, workspaceID string, w *workspaceUI, field string, refs []string, err error) error {
	id := b.selected(w)
	t, gerr := b.store.get(ctx, workspaceID, id)
	if gerr != nil {
		return gerr
	}
	args := commandArgs{ID: id, keepClaim: true}
	if field == linkField {
		l, perr := parseLink(refs[0])
		err = perr
		links := append(slices.Clone(t.Links), l)
		args.Links = &links
	} else {
		attachments := slices.Clone(t.Attachments)
		for _, ref := range refs {
			attachments = append(attachments, parseAttachment(ref))
		}
		args.Attachments = &attachments
	}
	if err == nil {
		_, err = b.updateCmd(ctx, pluginsdk.CommandRun{WorkspaceID: workspaceID}, args)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	w.fieldError = fieldError{}
	if err != nil {
		w.fieldError = fieldError{task: id, field: field, text: caption(err)}
		return nil
	}
	w.fieldRev++
	if field == linkField {
		w.linking = 0
	}
	return nil
}

func (b *backlog) toggle(w *workspaceUI, field *int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if *field == w.selected {
		*field = 0
		return false
	}
	*field = w.selected
	return true
}

func (b *backlog) focusNew(ctx context.Context, workspaceID string) error {
	b.render(ctx, workspaceID)
	return b.h.FocusNode(ctx, workspaceID, sectionID, sidebarSlot, newTitleNode)
}

func (b *backlog) noteShown(w *workspaceUI, id int, note string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, ok := w.notes[id]
	switch {
	case !ok:
		if w.notes == nil {
			w.notes = map[int]*noteState{}
		}
		n = &noteState{ver: 1, known: note, texts: map[int]string{1: note}}
		w.notes[id] = n
	case note == n.known:
		n.own = nil
	case slices.Contains(n.own, note):
	default:
		n.ver++
		n.known, n.texts[n.ver] = note, note
		delete(n.texts, n.ver-keptNotes)
	}
	return n.ver
}

func (b *backlog) noteToSave(w *workspaceUI, id, ver int, note string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, ok := w.notes[id]
	if !ok {
		return true
	}
	if note == n.known {
		return false
	}
	if base, seen := n.texts[ver]; seen && ver != n.ver && base == note {
		return false
	}
	n.known, n.texts[n.ver] = note, note
	n.own = append(n.own[max(0, len(n.own)-keptNotes+1):], note)
	return true
}

func (b *backlog) refAction(ctx context.Context, ev pluginsdk.UIEvent, w *workspaceUI, node, action, item string, open opener) error {
	workspaceID := ev.WorkspaceID
	id := b.selected(w)
	if action == actOpenDoc {
		n, ok := strings.CutPrefix(item, docrender.TaskPath)
		if !ok {
			return fmt.Errorf("%w: %s %q", errUnknownAction, action, item)
		}
		item, action, node = n, "select", linksNode
	}
	n, err := strconv.Atoi(item)
	if err != nil {
		return fmt.Errorf("%s item %q: %w", node, item, err)
	}
	switch {
	case action == "select" && node == linksNode:
		if _, err := b.store.get(ctx, workspaceID, n); err != nil {
			return err
		}
		b.mu.Lock()
		w.selectTask(n)
		b.mu.Unlock()
		if !ev.ByUser() {
			return nil
		}
		return b.focusTask(ctx, workspaceID, n)
	case action == "select":
		t, err := b.store.get(ctx, workspaceID, id)
		if err != nil {
			return err
		}
		if n < 0 || n >= len(t.Attachments) {
			return fmt.Errorf("task #%d has no attachment %d", id, n)
		}
		return b.openAttachment(ctx, workspaceID, t.Attachments[n], open)
	case action == actUnlink:
		t, err := b.store.get(ctx, workspaceID, id)
		if err != nil {
			return err
		}
		links := slices.DeleteFunc(slices.Clone(t.Links), func(l Link) bool { return l.Task == n })
		_, err = b.updateCmd(ctx, pluginsdk.CommandRun{WorkspaceID: workspaceID}, commandArgs{ID: id, Links: &links, keepClaim: true})
		return err
	case action == actDetach:
		t, err := b.store.get(ctx, workspaceID, id)
		if err != nil {
			return err
		}
		if n < 0 || n >= len(t.Attachments) {
			return fmt.Errorf("task #%d has no attachment %d", id, n)
		}
		attachments := slices.Delete(slices.Clone(t.Attachments), n, n+1)
		_, err = b.updateCmd(ctx, pluginsdk.CommandRun{WorkspaceID: workspaceID}, commandArgs{ID: id, Attachments: &attachments, keepClaim: true})
		return err
	}
	return fmt.Errorf("%w: %s %q", errUnknownAction, node, action)
}

func (b *backlog) openOwner(ctx context.Context, workspaceID, owner string) error {
	if !strings.HasPrefix(owner, sessionPfx) {
		return fmt.Errorf("%q is not an agent session", owner)
	}
	if s, ok := b.live.session(ctx, workspaceID, owner); ok && s.Run != nil {
		return b.h.RunCommand(ctx, cmdid.AgentsGraphReveal, workspaceID, map[string]string{"id": s.Run.ID}, nil)
	}
	return agentcall.Reveal(ctx, b.h, workspaceID, owner)
}

func (b *backlog) reveal(ctx context.Context, workspaceID string, id int) error {
	t, err := b.store.get(ctx, workspaceID, id)
	if err != nil || pluginsdk.ViewerFrom(ctx) != "" {
		return err
	}
	w := b.workspace(workspaceID)
	b.mu.Lock()
	w.selectTask(id)
	if w.tagFilter != "" && !slices.Contains(t.Tags, w.tagFilter) {
		w.tagFilter = ""
	}
	if !matches(t, w.query) {
		w.query = ""
	}
	w.collapsed[t.Status] = false
	b.mu.Unlock()
	return b.focusTask(ctx, workspaceID, id)
}

func (b *backlog) focusTask(ctx context.Context, workspaceID string, id int) error {
	b.render(ctx, workspaceID)
	return b.h.Focus(ctx, workspaceID, sectionID, b.painter.Slot(taskLocal+strconv.Itoa(id)))
}

func (w *workspaceUI) selectTask(id int) {
	if w.open.task != id {
		w.open = openWay{}
	}
	if w.noting != id {
		w.noting = 0
	}
	if w.send.task != id {
		w.send = sendPick{}
	}
	w.selected = id
}
