package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/cardcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/factoryapi"
)

const (
	actAdd         = "add"
	actSave        = "save"
	actNote        = "note"
	actStatus      = "status"
	actPriority    = "priority"
	actStart       = "start"
	actStartNow    = "startNow"
	actDiscuss     = "discuss"
	actSend        = "send"
	actReturn      = "return"
	actKeep        = "keep"
	actWorkHere    = "workHere"
	actTakeBack    = "takeback"
	actRelease     = "release"
	actDone        = "done"
	actClose       = "close"
	actDelete      = "delete"
	actLink        = "link"
	actUnlink      = "unlink"
	actAttach      = "attach"
	actDetach      = "detach"
	actDrop        = "drop"
	actOpenDoc     = "openDoc"
	actOpenFile    = "openFile"
	actOpenSession = "openSession"
	actOpenCard    = "openCard"
	actOpenMove    = "openMove"
	askPrefix      = "ask."
	openPrefix     = "open."
)

var (
	errUserAction = errors.New("is the user's; agents use the backlog commands")
	errNoRow      = errors.New("the press names no row")
	errOnMac      = errors.New("this file opens on the Mac that runs Clubmate")

	wayActions = map[string]string{
		backlogapi.WayStart: actStart, backlogapi.WayDiscuss: actDiscuss, backlogapi.WaySend: actSend, backlogapi.WayReturn: actReturn,
		backlogapi.WayEndDiscuss: actKeep, backlogapi.WayKeep: actKeep, backlogapi.WayWorkHere: actWorkHere, backlogapi.WayTakeBack: actTakeBack,
		backlogapi.WayRelease: actRelease, backlogapi.WayDone: actDone, backlogapi.WayWontDo: actClose, backlogapi.WayDelete: actDelete,
		backlogapi.WayOpenDiscuss: openPrefix + "discussion", backlogapi.WayOpenCard: openPrefix + "card", backlogapi.WayOpenSession: openPrefix + "session",
	}
	askWays = []string{backlogapi.WaySend, backlogapi.WayReturn, backlogapi.WayEndDiscuss, backlogapi.WayDone, backlogapi.WayWontDo, backlogapi.WayDelete}
)

type pressValue struct {
	Task        int                  `json:"task"`
	Title       *string              `json:"title"`
	Description *string              `json:"description"`
	Status      *string              `json:"status"`
	Priority    *string              `json:"priority"`
	TagsText    *string              `json:"tagsText"`
	Note        *string              `json:"note"`
	Reason      string               `json:"reasonText"`
	Board       string               `json:"board"`
	Where       string               `json:"where"`
	Prompt      string               `json:"prompt"`
	Body        string               `json:"body"`
	LinkText    string               `json:"linkText"`
	AttachText  string               `json:"attachText"`
	Link        string               `json:"link"`
	Ref         string               `json:"ref"`
	Card        string               `json:"card"`
	At          map[string]time.Time `json:"at"`
	Session     string               `json:"session"`
}

type press struct {
	pluginsdk.UIEvent
	cmd   pluginsdk.CommandRun
	value pressValue
	text  string
	args  commandArgs
}

type pressFunc func(ctx context.Context, p press) (any, *sdui.Nav, error)

func pressOf(ev pluginsdk.UIEvent) (press, error) {
	p := press{UIEvent: ev, cmd: pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID, RequestID: ev.RequestID}}
	if len(ev.Value) > 0 && ev.Value[0] == '{' {
		if err := json.Unmarshal(ev.Value, &p.value); err != nil {
			return p, fmt.Errorf("invalid_params: %s value: %w", ev.Action, err)
		}
	}
	if len(ev.Value) > 0 && ev.Value[0] == '"' {
		if err := json.Unmarshal(ev.Value, &p.text); err != nil {
			return p, fmt.Errorf("invalid_params: %s value: %w", ev.Action, err)
		}
	}
	id := p.value.Task
	for _, named := range []string{p.text, ev.Item, ev.Params[paramID]} {
		if id == 0 {
			id, _ = strconv.Atoi(named)
		}
	}
	p.args = commandArgs{ID: id, Seen: ev.Seen, Reason: p.value.Reason, request: ev.RequestID}
	return p, nil
}

func (b *backlog) addActions(h *pluginsdk.Host) {
	on := func(route, action string, run pressFunc) {
		h.On(route, action, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
			return b.act(ctx, ev, run)
		})
	}
	run := func(command func(context.Context, pluginsdk.CommandRun, commandArgs) (any, error)) pressFunc {
		return func(ctx context.Context, p press) (any, *sdui.Nav, error) {
			reply, err := command(ctx, p.cmd, p.args)
			return reply, nil, err
		}
	}
	shared := map[string]pressFunc{
		actRelease: run(b.releaseCmd), actDone: run(b.doneCmd), actClose: run(b.closeCmd), actReturn: run(b.returnCmd), actKeep: run(b.keepCmd),
		actTakeBack: func(ctx context.Context, p press) (any, *sdui.Nav, error) {
			reply, err := b.takeBack(ctx, p.WorkspaceID, p.args)
			return reply, nil, err
		},
		actWorkHere: func(ctx context.Context, p press) (any, *sdui.Nav, error) {
			_, err := b.workHereCmd(ctx, p.cmd, p.args)
			return nil, nil, err
		},
		actDelete: func(ctx context.Context, p press) (any, *sdui.Nav, error) {
			return nil, &sdui.Nav{Pop: true}, b.deleteTask(ctx, p.WorkspaceID, p.args.ID)
		},
	}
	shared[actStart], shared[actDiscuss] = b.goTo(routeStart, ""), b.goTo(routeDiscuss, "")
	for _, way := range askWays {
		shared[askPrefix+way] = b.goTo(routeAsk, way)
	}
	for _, way := range []string{backlogapi.WayOpenDiscuss, backlogapi.WayOpenCard, backlogapi.WayOpenSession} {
		shared[wayActions[way]] = b.openPlace
	}
	for _, status := range moveTargets {
		shared[actionFor(actStatus, status)] = b.setField(commandArgs{Status: &status})
	}
	for _, priority := range priorities {
		shared[actionFor(actPriority, priority)] = b.setField(commandArgs{Priority: &priority})
	}
	for action, act := range shared {
		on(routeList, action, act)
		on(routeTask, action, act)
	}
	on(routeAsk, actSend, thenPop(b.send))
	for _, way := range askWays[1:] {
		on(routeAsk, wayActions[way], thenPop(shared[wayActions[way]]))
	}
	for _, route := range []string{routeTask, routeEdit} {
		on(route, actSave, b.save)
	}
	on(routeTask, actNote, b.note)
	for _, route := range []string{routeTask, routeNew} {
		on(route, actAdd, b.addFromForm)
	}
	on(routeStart, actStart, b.startFromForm)
	on(routeList, actStartNow, b.startNow)
	on(routeDiscuss, actDiscuss, b.discussFromForm)
	for action, act := range map[string]pressFunc{
		actSend: b.send, actLink: b.link, actUnlink: b.unlink, actAttach: b.attach, actDrop: b.attach, actDetach: b.detach,
		actOpenDoc: b.openDoc, actOpenFile: b.openFile, actOpenSession: b.openSession, actOpenCard: b.openCard, actOpenMove: b.openMove,
	} {
		on(routeTask, action, act)
	}
}

func (b *backlog) act(ctx context.Context, ev pluginsdk.UIEvent, run pressFunc) (sdui.Result, error) {
	if ev.Agent || b.fromSession(ctx, ev.WorkspaceID, ev.Caller) {
		return sdui.Result{}, fmt.Errorf("%q %w", ev.Action, errUserAction)
	}
	p, err := pressOf(ev)
	if err != nil {
		return sdui.Result{}, err
	}
	if p.args.ID == 0 && ev.Action != actAdd {
		return sdui.Result{}, errNoRow
	}
	reply, nav, err := run(ctx, p)
	switch {
	case errors.Is(err, errTaskNotFound):
		return sdui.Result{}, pluginsdk.ErrGone
	case err != nil && pluginsdk.ReasonOf(err) == "":
		return sdui.Result{}, errors.New(automation.Capitalize(err.Error()) + ".")
	case err != nil:
		return sdui.Result{}, err
	}
	if t, ok := reply.(taskReply); ok {
		reply = nil
		if seen := seenAgain(&t.Task, ev.Seen); seen != "" {
			reply = map[string]string{"seen": seen}
		}
	}
	return sdui.Result{Value: reply, Nav: nav}, nil
}

func thenPop(run pressFunc) pressFunc {
	return func(ctx context.Context, p press) (any, *sdui.Nav, error) {
		reply, _, err := run(ctx, p)
		return reply, &sdui.Nav{Pop: true}, err
	}
}

func (b *backlog) goTo(route, way string) pressFunc {
	return func(ctx context.Context, p press) (any, *sdui.Nav, error) {
		if _, err := b.store.get(ctx, p.WorkspaceID, p.args.ID); err != nil {
			return nil, nil, err
		}
		params := sdui.Params{paramID: strconv.Itoa(p.args.ID)}
		if way != "" {
			params[paramWay] = way
		}
		return nil, &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: params}}, nil
	}
}

func (b *backlog) setField(set commandArgs) pressFunc {
	return func(ctx context.Context, p press) (any, *sdui.Nav, error) {
		p.args.Status, p.args.Priority = set.Status, set.Priority
		reply, err := b.updateCmd(ctx, p.cmd, p.args)
		return reply, nil, err
	}
}

func (b *backlog) save(ctx context.Context, p press) (any, *sdui.Nav, error) {
	v := p.value
	p.args.Title, p.args.Description, p.args.Status, p.args.Priority, p.args.Note = v.Title, v.Description, v.Status, v.Priority, v.Note
	if v.TagsText != nil {
		tags := splitTags(*v.TagsText)
		p.args.Tags = &tags
	}
	p.args.form, p.args.keepClaim = true, true
	reply, err := b.updateCmd(ctx, p.cmd, p.args)
	if p.Route == routeEdit {
		return reply, &sdui.Nav{Pop: true}, err
	}
	return reply, nil, err
}

func (b *backlog) note(ctx context.Context, p press) (any, *sdui.Nav, error) {
	if p.value.Note == nil {
		return nil, nil, errors.New("invalid_params: note is required")
	}
	p.args.Note, p.args.form = p.value.Note, true
	reply, err := b.updateCmd(ctx, p.cmd, p.args)
	return reply, nil, err
}

func (b *backlog) addFromForm(ctx context.Context, p press) (any, *sdui.Nav, error) {
	v := p.value
	res, err := b.addCmd(ctx, p.cmd, commandArgs{Title: v.Title, Description: v.Description, Status: v.Status, Priority: v.Priority, request: p.RequestID})
	if err != nil {
		return nil, nil, err
	}
	id := res.(taskReply).ID
	return map[string]int{"task": id}, &sdui.Nav{Replace: &sdui.NavTarget{Route: routeTask, Params: sdui.Params{paramID: strconv.Itoa(id)}}}, nil
}

func (b *backlog) optionsOf(ctx context.Context, p press, cat agentpick.Catalog) (startOptions, error) {
	var fields map[string]any
	if err := json.Unmarshal(p.Value, &fields); err != nil {
		return startOptions{}, fmt.Errorf("invalid_params: %s value: %w", p.Action, err)
	}
	texts := map[string]string{}
	for name, value := range fields {
		if text, ok := value.(string); ok {
			texts[name] = text
		}
	}
	pick, err := agentpick.FormPick(texts, agentpick.Pick{})
	if err != nil {
		return startOptions{}, err
	}
	opts := startOptions{Agent: pick.Agent, Model: pick.Model, Effort: pick.Effort, Mode: texts[modeField+"."+texts["agent"]], Where: p.value.Where, Prompt: p.value.Prompt, phone: !p.IsOwnerHere()}
	if opts.Agent == "" && opts.Mode != "" {
		opts.Agent = cat.Agent("").Agent
	}
	return opts, nil
}

func (b *backlog) startNow(ctx context.Context, p press) (any, *sdui.Nav, error) {
	p.args.startOptions = startOptions{phone: !p.IsOwnerHere()}
	res, err := b.startAgent(ctx, p.WorkspaceID, p.Caller, p.args)
	return map[string]string{"session": res.Session}, nil, err
}

func (b *backlog) startFromForm(ctx context.Context, p press) (any, *sdui.Nav, error) {
	opts, err := b.optionsOf(ctx, p, b.catalog(ctx, p.WorkspaceID))
	if err != nil {
		return nil, nil, err
	}
	if markOf(opts.Prompt) == p.value.Body {
		opts.Prompt = ""
	}
	p.args.startOptions = opts
	res, err := b.startAgent(ctx, p.WorkspaceID, p.Caller, p.args)
	return map[string]string{"session": res.Session}, &sdui.Nav{Pop: true}, err
}

func (b *backlog) discussFromForm(ctx context.Context, p press) (any, *sdui.Nav, error) {
	opts, err := b.optionsOf(ctx, p, agentpick.Catalog{})
	if err != nil {
		return nil, nil, err
	}
	p.args.startOptions = opts
	p.cmd.Caller = p.Caller
	res, err := b.discussCmd(ctx, p.cmd, p.args)
	if err != nil {
		return nil, nil, err
	}
	return agentcall.Open(res.(startResult).Session, 0), &sdui.Nav{Pop: true}, nil
}

func (b *backlog) send(ctx context.Context, p press) (any, *sdui.Nav, error) {
	boards := b.boardsOf(p.WorkspaceID)
	if !slices.ContainsFunc(boards, func(board backlogapi.Board) bool { return board.ID == p.value.Board }) {
		return nil, nil, backlogapi.ErrBoardGone
	}
	p.args.Board = p.value.Board
	reply, err := b.sendCmd(ctx, p.cmd, p.args)
	return reply, nil, err
}

func (b *backlog) refs(ctx context.Context, p press, change func(t *Task) error) (any, *sdui.Nav, error) {
	t, cursor, err := b.change(ctx, p.WorkspaceID, p.args.ID, edit{request: p.RequestID}, kindUpdated, "", change)
	if failed(err) {
		return nil, nil, err
	}
	return b.taskReply(ctx, p.WorkspaceID, t, cursor), nil, nil
}

func (b *backlog) link(ctx context.Context, p press) (any, *sdui.Nav, error) {
	l, err := parseLink(p.value.LinkText)
	if err != nil {
		return nil, nil, err
	}
	return b.refs(ctx, p, func(t *Task) error {
		links := append(slices.Clone(t.Links), l)
		return applyLists(t, commandArgs{Links: &links})
	})
}

func (b *backlog) unlink(ctx context.Context, p press) (any, *sdui.Nav, error) {
	other, err := strconv.Atoi(p.value.Link)
	if err != nil {
		return nil, nil, errNoRow
	}
	return b.refs(ctx, p, func(t *Task) error {
		t.Links = slices.DeleteFunc(slices.Clone(t.Links), func(l Link) bool { return l.Task == other })
		return nil
	})
}

func (b *backlog) attach(ctx context.Context, p press) (any, *sdui.Nav, error) {
	refs := []string{p.value.AttachText}
	if p.Action == actDrop {
		var paths []string
		if err := json.Unmarshal(p.Value, &paths); err != nil {
			return nil, nil, fmt.Errorf("invalid_params: drop value: %w", err)
		}
		var err error
		if refs, err = dropRefs(b.root(ctx, p.WorkspaceID), paths); err != nil {
			return nil, nil, err
		}
	}
	return b.refs(ctx, p, func(t *Task) error {
		attachments := slices.Clone(t.Attachments)
		for _, ref := range refs {
			attachments = append(attachments, parseAttachment(ref))
		}
		return applyLists(t, commandArgs{Attachments: &attachments})
	})
}

func (b *backlog) detach(ctx context.Context, p press) (any, *sdui.Nav, error) {
	if p.value.Card != "" {
		var done factoryapi.Detached
		place := factoryapi.PinPlace{Kind: factoryapi.PlaceTask, Ref: strconv.Itoa(p.args.ID)}
		err := b.h.RunCommand(ctx, cmdid.FactoryDetach, p.WorkspaceID, factoryapi.Detach{Card: p.value.Card, PinPlace: place, At: p.value.At[p.value.Card]}, &done)
		return done, nil, err
	}
	if p.value.Ref == "" {
		return nil, nil, errNoRow
	}
	return b.refs(ctx, p, func(t *Task) error {
		if i := attachmentAt(t.Attachments, p.value.Ref); i >= 0 {
			t.Attachments = slices.Delete(slices.Clone(t.Attachments), i, i+1)
		}
		return nil
	})
}

func (b *backlog) openDoc(ctx context.Context, p press) (any, *sdui.Nav, error) {
	if card, ok := docrender.CardID(p.text); ok {
		return b.openCardAt(ctx, p, card)
	}
	id, ok := docrender.TaskID(p.text)
	if !ok {
		return nil, nil, fmt.Errorf("this link cannot open here: %q", p.text)
	}
	p.args.ID = id
	return b.goTo(routeTask, "")(ctx, p)
}

func (b *backlog) openFile(ctx context.Context, p press) (any, *sdui.Nav, error) {
	t, err := b.store.get(ctx, p.WorkspaceID, p.args.ID)
	if err != nil {
		return nil, nil, err
	}
	i := attachmentAt(t.Attachments, p.value.Ref)
	if i < 0 {
		return nil, nil, pluginsdk.ErrGone
	}
	if attachmentOf(t.Attachments[i], "").Opens != opensEditor && !p.IsOwnerHere() {
		return nil, nil, errOnMac
	}
	var reply any
	err = b.openAttachment(ctx, p.WorkspaceID, t.Attachments[i], func(path string) (err error) {
		reply, err = editorcall.Open(ctx, b.h, p.UIEvent, editorapi.OpenArgs{Path: path})
		return err
	})
	return reply, nil, err
}

func (b *backlog) openCard(ctx context.Context, p press) (any, *sdui.Nav, error) {
	return b.openCardAt(ctx, p, p.value.Card)
}

func (b *backlog) openCardAt(ctx context.Context, p press, card string) (any, *sdui.Nav, error) {
	if away(p) {
		return cardcall.Place(card), nil, nil
	}
	return nil, nil, cardcall.Open(ctx, b.h, p.UIEvent, card)
}

func away(p press) bool { return p.By.RemoteApp() || p.IsOwner() && !p.IsOwnerHere() }

func (b *backlog) openSession(ctx context.Context, p press) (any, *sdui.Nav, error) {
	session, _, _ := strings.Cut(p.value.Session, ownerMark)
	if away(p) && strings.HasPrefix(session, sessionPfx) {
		return agentcall.Open(session, 0), nil, nil
	}
	return agentcall.Open(session, 0), nil, b.openOwner(ctx, p.WorkspaceID, session)
}

func (b *backlog) openMove(ctx context.Context, p press) (any, *sdui.Nav, error) {
	if run, ok := strings.CutPrefix(p.text, runRef); ok {
		return nil, nil, b.h.RunCommand(ctx, cmdid.AgentsGraphReveal, p.WorkspaceID, map[string]string{"id": run}, nil)
	}
	p.value.Session = p.text
	return b.openSession(ctx, p)
}

func (b *backlog) openPlace(ctx context.Context, p press) (any, *sdui.Nav, error) {
	t, err := b.store.get(ctx, p.WorkspaceID, p.args.ID)
	if err != nil {
		return nil, nil, err
	}
	if t.Board != nil {
		if !pluginsdk.MayOn(ctx, t.Board.Board, contract.RightBoardWatch) {
			return nil, nil, errClosedBoard(t.ID)
		}
		return b.openCardAt(ctx, p, t.Board.Card)
	}
	if p.value.Session = t.worker(); p.value.Session == "" {
		return nil, nil, fmt.Errorf("task #%d has nothing to open: it is in %s", t.ID, statusLabels[t.Status])
	}
	return b.openSession(ctx, p)
}

func (b *backlog) openOwner(ctx context.Context, ws, owner string) error {
	if !strings.HasPrefix(owner, sessionPfx) {
		return fmt.Errorf("%q is not an agent session", owner)
	}
	if s, ok := b.live.session(ctx, ws, owner); ok && s.Run != nil {
		return b.h.RunCommand(ctx, cmdid.AgentsGraphReveal, ws, map[string]string{"id": s.Run.ID}, nil)
	}
	return agentcall.Reveal(ctx, b.h, ws, owner)
}
