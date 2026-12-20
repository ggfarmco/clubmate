package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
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
	sent       map[string][32]byte
	fieldError fieldError
	editing    int
	prompt     int
	tagFilter  string
	query      string
	adding     bool
	linking    int
	closing    int
	notes      map[int]*noteState
	pick       agentpick.Pick
	pickTask   int
	views      []string
	behind     []string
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
		w = &workspaceUI{collapsed: map[string]bool{statusDone: true, statusWontDo: true}, pages: map[string]int{}, sent: map[string][32]byte{}}
		b.ui[workspaceID] = w
	}
	return w
}

func (b *backlog) isPresent(workspaceID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.present[workspaceID]
}

func (b *backlog) presentIDs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Collect(maps.Keys(b.present))
}

func (b *backlog) setPresent(workspaceID string, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if on {
		b.present[workspaceID] = true
		return
	}
	delete(b.present, workspaceID)
	if w, ok := b.ui[workspaceID]; ok {
		w.sent = map[string][32]byte{}
	}
}

func (b *backlog) dropUI(workspaceID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.present, workspaceID)
	delete(b.ui, workspaceID)
}

func (b *backlog) loadPresence(ctx context.Context) error {
	present, err := b.h.Presence(ctx)
	if err != nil {
		return err
	}
	for _, id := range present {
		b.setPresent(id, true)
		if screen, err := b.h.UIScreen(ctx, id); err == nil {
			b.setViews(id, screen)
		}
	}
	for _, id := range present {
		b.render(ctx, id)
	}
	return nil
}

func (b *backlog) presenceEvent(ctx context.Context, ev pluginsdk.Event) {
	if ev.Topic == contract.TopicUIScreen {
		b.screenEvent(ctx, ev.Payload)
		return
	}
	if ev.Topic != "ui.opened" && ev.Topic != "ui.idle" {
		return
	}
	var p contract.UIPresence
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		logError(ev.Topic, err)
		return
	}
	b.setPresent(p.Workspace, ev.Topic == "ui.opened")
	if ev.Topic == "ui.opened" {
		b.render(ctx, p.Workspace)
	}
}

func (b *backlog) render(ctx context.Context, workspaceID string) {
	if !b.isPresent(workspaceID) {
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
	selected, collapsed, pages, rev, fieldRev, fieldErr, editing, prompt, filter, query, adding, linking, closing := w.selected, maps.Clone(w.collapsed), maps.Clone(w.pages), w.formRev, w.fieldRev, w.fieldError, w.editing, w.prompt, w.tagFilter, w.query, w.adding, w.linking, w.closing
	pick, pickTask := w.pick, w.pickTask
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
	sidebarErr := b.push(ctx, w, workspaceID, sidebarSlot, sidebarView(tasks, selectedID, collapsed, pages, rev, filter, query, adding))
	detailOf := func(current *Task, id, noteVer int) detail {
		owners := b.ownerLabels(ctx, workspaceID, current)
		var errs map[string]string
		if fieldErr.task == id && fieldErr.text != "" {
			errs = map[string]string{fieldErr.field: fieldErr.text}
		}
		d := detail{owners: owners, linked: byID, hasTasks: len(tasks) > 0, errs: errs, editing: current != nil && editing == current.ID, prompt: current != nil && prompt == current.ID, linking: current != nil && linking == current.ID, closing: current != nil && closing == current.ID, noteVer: noteVer, rev: rev + fieldRev}
		if current != nil {
			if p := primary(current, owners[current.ClaimedBy]); p != nil && p.Action == actStart {
				d.cat = b.catalog(ctx, workspaceID)
			}
			if pickTask == current.ID {
				d.pick = pick
			}
			if !closed(current.Status) {
				d.boards = b.factoryBoards(ctx, workspaceID)
			}
		}
		if !d.hasTasks {
			if ws, err := b.h.GetWorkspace(ctx, workspaceID); err == nil {
				d.home = ws.Home
			}
		}
		return d
	}
	mainErr := b.push(ctx, w, workspaceID, mainSlot, mainView(current, detailOf(current, selected, noteVer)))
	return errors.Join(sidebarErr, mainErr, b.renderViews(ctx, w, workspaceID, tasks, byID, detailOf, pages, rev))
}

func (b *backlog) push(ctx context.Context, w *workspaceUI, workspaceID, slot string, n sdui.Node) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	b.mu.Lock()
	same := w.sent[slot] == sum
	b.mu.Unlock()
	if same {
		return nil
	}
	if _, err := b.h.Render(ctx, workspaceID, slot, n); err != nil {
		return err
	}
	b.mu.Lock()
	w.sent[slot] = sum
	b.mu.Unlock()
	return nil
}

func (b *backlog) ownerLabels(ctx context.Context, workspaceID string, current *Task) map[string]owner {
	ids := map[string]bool{}
	if current != nil {
		for _, m := range ownerHistory(*current) {
			ids[m.Owner] = true
		}
		ids[current.ClaimedBy], ids[current.LastClaimedBy], ids[current.CreatedBy] = true, true, true
		delete(ids, "")
	}
	owners := make(map[string]owner, len(ids))
	for id := range ids {
		if !strings.HasPrefix(id, sessionPfx) {
			owners[id] = owner{label: ownerLabel(id, "", false)}
			continue
		}
		s, _ := b.live.session(ctx, workspaceID, id)
		o := owner{session: true, stale: b.live.stale(ctx, workspaceID, id)}
		title := s.Title
		if s.Run != nil {
			o.run, o.runTitle = s.Run.ID, s.Run.Title
			title = cmp.Or(s.Run.Title+" · "+s.Title, title)
		}
		o.label = ownerLabel(id, title, o.stale)
		if !o.stale {
			o.state = cmp.Or(sessionStates[s.Status], s.Status)
			switch failure := s.failure(); {
			case s.Status == sessionRunning && s.Turns > 0:
				o.state += fmt.Sprintf(" · turn %d", s.Turns)
			case failure != "" && failure != sessionError:
				o.state += " · " + failure
			}
			if s.NeedsYou {
				o.state = "needs you"
			}
		}
		owners[id] = o
	}
	return owners
}

func (b *backlog) uiEvent(ctx context.Context, _ *pluginsdk.Host, ev pluginsdk.UIEvent) (any, error) {
	err := b.act(ctx, ev)
	b.render(ctx, ev.WorkspaceID)
	return nil, err
}

func (b *backlog) act(ctx context.Context, ev pluginsdk.UIEvent) error {
	w := b.workspace(ev.WorkspaceID)
	ev = b.fromView(w, ev)
	user := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID}
	verb, _ := parseAction(ev.Action)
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
	case ev.Slot == sidebarSlot && (ev.Action == actNewOpen || ev.Action == actNewClose):
		b.mu.Lock()
		w.adding = ev.Action == actNewOpen
		b.mu.Unlock()
		if ev.Action == actNewClose {
			return nil
		}
		return b.focusNew(ctx, ev.WorkspaceID)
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
	case ev.Slot == mainSlot && ev.Action == actCloseOpen:
		return b.openClose(ctx, ev.WorkspaceID, w, b.selected(w))
	case ev.Slot == mainSlot && ev.Action == actCloseShut:
		b.mu.Lock()
		defer b.mu.Unlock()
		w.closing = 0
		if w.fieldError.field == reasonField {
			w.fieldError = fieldError{}
		}
		return nil
	case ev.Slot == mainSlot && ev.NodeID == reasonField:
		var reason string
		if err := json.Unmarshal(ev.Value, &reason); err != nil {
			return fmt.Errorf("%s value: %w", ev.NodeID, err)
		}
		id := b.closingTask(w)
		if id == 0 {
			return nil
		}
		_, err := b.closeCmd(ctx, user, commandArgs{ID: id, Reason: reason})
		b.mu.Lock()
		defer b.mu.Unlock()
		w.fieldError = fieldError{}
		if err != nil {
			w.fieldError = fieldError{task: id, field: reasonField, text: caption(err)}
			return nil
		}
		w.closing = 0
		w.fieldRev++
		return nil
	case ev.Slot == mainSlot && ev.Action == actLinkOpen:
		b.mu.Lock()
		defer b.mu.Unlock()
		if w.linking == w.selected {
			w.linking = 0
		} else {
			w.linking = w.selected
		}
		return nil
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
		args.Note, args.Owner, args.Tags, args.keepClaim = nil, "", nil, true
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
	case ev.Slot == mainSlot && (ev.NodeID == linksNode || ev.NodeID == attachNode || ev.Action == actOpenDoc):
		var item string
		if err := json.Unmarshal(ev.Value, &item); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		return b.refAction(ctx, ev.WorkspaceID, w, ev.NodeID, ev.Action, item)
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
	case ev.Slot == mainSlot && ev.Action == actStart:
		var opts startOptions
		if len(ev.Value) > 0 && string(ev.Value) != "null" {
			if err := json.Unmarshal(ev.Value, &opts); err != nil {
				return fmt.Errorf("start value: %w", err)
			}
		}
		selected := b.selected(w)
		b.mu.Lock()
		if opts.Agent == "" && w.pickTask == selected {
			opts.Agent, opts.Model, opts.Effort = w.pick.Agent, w.pick.Model, w.pick.Effort
		}
		b.mu.Unlock()
		if opts.Mode != "" && !slices.ContainsFunc(modeOptions(b.catalog(ctx, ev.WorkspaceID), opts.Agent), func(o sdui.Option) bool { return o.Value == opts.Mode }) {
			opts.Mode = ""
		}
		if _, err := b.startAgent(ctx, ev.WorkspaceID, ev.Caller, selected, "", opts); err != nil {
			return err
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		w.prompt, w.pickTask = 0, 0
		return nil
	case ev.Slot == mainSlot && ev.Action == actEditPrompt:
		b.mu.Lock()
		defer b.mu.Unlock()
		w.prompt = w.selected
		return nil
	case ev.Slot == mainSlot && ev.Action == actDescribe:
		b.mu.Lock()
		defer b.mu.Unlock()
		if w.editing == w.selected {
			w.editing = 0
		} else {
			w.editing = w.selected
		}
		return nil
	case ev.Slot == mainSlot && ev.NodeID == boardNode:
		var board string
		if err := json.Unmarshal(ev.Value, &board); err != nil {
			return fmt.Errorf("%s value: %w", ev.NodeID, err)
		}
		return b.sendToBoard(ctx, ev.WorkspaceID, w, b.selected(w), board)
	case ev.Slot == mainSlot:
		return b.taskAction(ctx, ev.WorkspaceID, w, ev.Action, b.selected(w))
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
	case actCloseOpen:
		return b.openClose(ctx, ev.WorkspaceID, w, id)
	}
	return b.taskAction(ctx, ev.WorkspaceID, w, ev.Action, id)
}

var taskVerbs = []string{actStart, actTakeBack, "release", "done", "status", "priority", "delete", actDrop, actUnlink, actDetach}

func (b *backlog) fromSession(ctx context.Context, workspaceID, caller string) bool {
	if caller == "" {
		return false
	}
	return b.live.maybeSession(ctx, workspaceID, caller)
}

func changesTasks(ev pluginsdk.UIEvent, verb string) bool {
	switch ev.NodeID {
	case "new", "edit", linkField, attachField, reasonField, boardNode:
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

func (b *backlog) closingTask(w *workspaceUI) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if w.closing == w.selected || w.fieldError.field == reasonField && w.fieldError.task == w.selected {
		return w.selected
	}
	return 0
}

func (b *backlog) taskAction(ctx context.Context, workspaceID string, w *workspaceUI, action string, id int) error {
	user := pluginsdk.CommandRun{WorkspaceID: workspaceID}
	args := commandArgs{ID: id}
	var err error
	verb, value := parseAction(action)
	switch verb {
	case actStart:
		_, err = b.startAgent(ctx, workspaceID, "", id, "", startOptions{})
	case actTakeBack:
		_, err = b.takeBack(ctx, workspaceID, id, "")
	case "release":
		_, err = b.releaseCmd(ctx, user, args)
	case "done":
		_, err = b.doneCmd(ctx, user, args)
	case "status":
		args.Status = &value
		_, err = b.updateCmd(ctx, user, args)
	case "priority":
		args.Priority = &value
		_, err = b.updateCmd(ctx, user, args)
	case actReveal, actRevealLast:
		var t Task
		if t, err = b.store.get(ctx, workspaceID, id); err != nil {
			return err
		}
		target := t.ClaimedBy
		if verb == actRevealLast {
			target = t.LastClaimedBy
		} else if t.Status != statusInProgress {
			target = ""
		}
		err = b.openOwner(ctx, workspaceID, target)
	case "delete":
		if err = b.store.remove(ctx, workspaceID, id); err != nil {
			return err
		}
		b.mu.Lock()
		if w.selected == id {
			w.selectTask(0)
		}
		b.mu.Unlock()
		b.changed(ctx, workspaceID, id, kindDeleted)
	default:
		err = fmt.Errorf("%w: %q", errUnknownAction, action)
	}
	return err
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

func (b *backlog) openClose(ctx context.Context, workspaceID string, w *workspaceUI, id int) error {
	if id == 0 {
		return nil
	}
	b.mu.Lock()
	w.selected, w.closing = id, id
	if w.fieldError.field == reasonField {
		w.fieldError = fieldError{}
	}
	b.mu.Unlock()
	b.render(ctx, workspaceID)
	return b.h.FocusNode(ctx, workspaceID, sectionID, mainSlot, reasonField)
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

func (b *backlog) refAction(ctx context.Context, workspaceID string, w *workspaceUI, node, action, item string) error {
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
		return nil
	case action == "select":
		t, err := b.store.get(ctx, workspaceID, id)
		if err != nil {
			return err
		}
		if n < 0 || n >= len(t.Attachments) {
			return fmt.Errorf("task #%d has no attachment %d", id, n)
		}
		return b.openAttachment(ctx, workspaceID, t.Attachments[n])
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
	if err != nil {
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
	b.render(ctx, workspaceID)
	return b.h.Focus(ctx, workspaceID, sectionID, sidebarSlot)
}

func (w *workspaceUI) selectTask(id int) {
	if w.closing != id {
		w.closing = 0
	}
	w.selected = id
}
