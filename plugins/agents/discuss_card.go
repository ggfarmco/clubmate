package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actDiscussWay   = "discussWay"
	actDiscussBoard = "discussBoard"
	actDiscussTask  = "discussTask"

	routeBacklogAsk = "backlog.ask"

	discussNode    = "discuss"
	discussUpdated = "#%d is updated"
	discussHeld    = "Choose what's next after this request."
	discussChanges = "See changes"
	discussGap     = 8

	discussWord  = "Discussion only"
	discussTitle = "Discussion"
	discussHelp  = "This chat is about backlog task #%d. The agent changes no files until you start the work."
)

var (
	discussNext = map[string]string{backlogapi.WayWorkHere: cmdid.BacklogWorkHere, backlogapi.WaySend: cmdid.BacklogSend, backlogapi.WayKeep: cmdid.BacklogKeep}

	errDiscussOver = errors.New("the discussion is over: open the task in Backlog")
	errNoBoard     = errors.New("you have no right to send a task to a board here")
)

func discussCard(sc screen, held bool) (sdui.Node, bool) {
	sid, d := sc.View.Session.ID, sc.View.Session.discussion()
	if talk := sc.View.Session.cardTalk(); talk != nil {
		return sc.talk(*talk, held).node(sid), true
	}
	if d == nil || d.Updated.IsZero() {
		return sdui.Node{}, false
	}
	title := sdui.StrongText(fmt.Sprintf(discussUpdated, d.Task))
	if held {
		return discussBox(sid, sdui.WithGap(sdui.HStack(title, sdui.MutedText(discussHeld)), discussGap)), true
	}
	id := sid + "/" + discussNode
	var buttons []sdui.Node
	for _, w := range d.Ways {
		if discussNext[w.ID] == "" {
			continue
		}
		buttons = append(buttons, discussButton(id, w, d.Task, len(buttons), sc.DiscussBoard))
	}
	see := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/changes", discussChanges, ""), actDiscussTask), sdui.VariantGhost)
	return discussBox(sid, sdui.HStack(title, sdui.Spacer(), see), sdui.WithGap(sdui.HStack(buttons...), discussGap)), true
}

func discussBox(sid string, rows ...sdui.Node) sdui.Node {
	return discussDock(sid, discussRows(rows...))
}

func discussRows(rows ...sdui.Node) sdui.Node {
	return sdui.WithRows(sdui.Card("", "", sdui.WithGap(sdui.VStack(rows...), discussGap)))
}

func discussDock(sid string, body sdui.Node) sdui.Node {
	return sdui.WithDock(sdui.Form(sid+"/"+discussNode, body))
}

// mayTakeTask reports whether the one who asks may send a task to this board.
func mayTakeTask(ctx context.Context, b backlogapi.Board) bool {
	return pluginsdk.MayOn(ctx, b.ID, contract.RightBoardAct)
}

// discussionFor keeps the boards where the one who asks may send the task. The record holds them all.
func discussionFor(ctx context.Context, d *agentsapi.Discussion) *agentsapi.Discussion {
	if d == nil {
		return nil
	}
	own := *d
	own.Ways = nil
	for _, w := range d.Ways {
		if w.Send != nil {
			send := *w.Send
			send.Boards = slices.DeleteFunc(slices.Clone(send.Boards), func(b backlogapi.Board) bool { return !mayTakeTask(ctx, b) })
			if len(send.Boards) == 0 {
				continue
			}
			w.Send = &send
		}
		own.Ways = append(own.Ways, w)
	}
	return &own
}

func discussButton(id string, w backlogapi.Way, task, place int, board string) sdui.Node {
	variant := sdui.VariantSecondary
	switch {
	case place == 0:
		variant = sdui.VariantPrimary
	case w.ID == backlogapi.WayKeep:
		variant = sdui.VariantGhost
	}
	action := actDiscussWay + "." + w.ID
	b := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/"+w.ID, w.Label, w.Icon), action), variant)
	b = sdui.WithShortcut(b, "opt+"+strconv.Itoa(place+1))
	if w.Send == nil || len(w.Send.Boards) == 0 {
		return b
	}
	form := backlogapi.SendForm{
		ID: id + "/form", Task: task, Choices: *w.Send, Board: board, Pick: actDiscussBoard,
		Action: func(board string) string { return action + "." + backlogapi.BoardRef(board) },
	}.Node()
	// The screen is drawn once for all and the form names each board, so only the owner gets it. For the others the core takes it
	// out, and the button opens the sheet of Backlog, which is drawn for its person.
	form.Right = contract.RightOwner
	return sdui.WithPopover(b, form)
}

var discussActions = []string{actDiscussWay, actDiscussBoard, actDiscussTask, actTalkWay, actTalkSteps, actTalkStep, actTalkSend, actTalkReview, actTalkWhole, actTalkCard, actTalkKey}

func (a *app) discussAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, st *sessionUI) error {
	if talk := s.snapshot().cardTalk(); talk != nil {
		return a.talkAct(ctx, ev, *talk, st)
	}
	d := s.snapshot().discussion()
	if d == nil {
		return errDiscussOver
	}
	switch ev.Action {
	case actDiscussTask:
		if !ev.IsPerson() {
			return errUserAction
		}
		if goesTo(ctx, routeTask, sdui.Params{"id": strconv.Itoa(d.Task)}) {
			return nil
		}
		return a.revealTask(ctx, ev.WorkspaceID, d.Task)
	case actDiscussBoard:
		var board string
		if err := json.Unmarshal(ev.Value, &board); err != nil {
			return fmt.Errorf("%s value: %w", ev.Action, err)
		}
		a.uiMu.Lock()
		defer a.uiMu.Unlock()
		st.discussBoard = board
		return nil
	}
	way, ref, _ := strings.Cut(strings.TrimPrefix(ev.Action, actDiscussWay+"."), ".")
	i := slices.IndexFunc(d.Ways, func(w backlogapi.Way) bool { return w.ID == way })
	if i < 0 || discussNext[way] == "" {
		return fmt.Errorf("%w: %s", errUnknownAction, ev.Action)
	}
	args := map[string]any{"id": d.Task}
	if way == backlogapi.WaySend {
		var boards []backlogapi.Board
		if d.Ways[i].Send != nil {
			boards = d.Ways[i].Send.Boards
		}
		if ref == "" {
			return openSend(ctx, d.Task, boards)
		}
		board, ok := backlogapi.BoardByRef(boards, ref)
		if !ok {
			return backlogapi.ErrBoardGone
		}
		if !mayTakeTask(ctx, board) {
			return pluginsdk.ErrBoardRight
		}
		args["board"] = board.ID
	}
	return a.host.RunCommandFor(ctx, ev.Caller, discussNext[way], ev.WorkspaceID, args, nil)
}

// openSend opens the sheet with the boards of the one who pressed.
func openSend(ctx context.Context, task int, boards []backlogapi.Board) error {
	if !slices.ContainsFunc(boards, func(b backlogapi.Board) bool { return mayTakeTask(ctx, b) }) {
		return errNoBoard
	}
	if !goesTo(ctx, routeBacklogAsk, sdui.Params{"id": strconv.Itoa(task), "way": backlogapi.WaySend}) {
		return backlogapi.ErrBoardGone
	}
	return nil
}

func (sc screen) talk(c agentsapi.CardDiscussion, held bool) talkScreen {
	return talkScreen{Talk: c, Dock: sc.TalkDock, Need: sc.TalkNeed, Agent: agentLabel(sc.View.Session.Agent), Held: held, Narrow: sc.Code != nil, Now: sc.Now}
}

func (a *app) talkAct(ctx context.Context, ev pluginsdk.UIEvent, c agentsapi.CardDiscussion, st *sessionUI) error {
	sid, _, _ := strings.Cut(ev.NodeID, "/")
	verb, rest, _ := strings.Cut(ev.Action, ".")
	switch verb {
	case actTalkCard:
		return a.revealCard(ctx, ev.WorkspaceID, c.Card.ID)
	case actTalkWay:
		p, ok := talkPressOf(ev.Action)
		if !ok {
			return fmt.Errorf("%w: %s", errUnknownAction, ev.Action)
		}
		return a.answerTalk(ctx, ev, sid, c, p, "")
	}
	a.uiMu.Lock()
	dock := st.talk
	a.uiMu.Unlock()
	switch verb {
	case actTalkSend:
		var values map[string]any
		if err := decode(ev.Value, &values); err != nil {
			return err
		}
		rev, err := strconv.Atoi(rest)
		if err != nil {
			return fmt.Errorf("%w: %s", errUnknownAction, ev.Action)
		}
		to, ok := dock.returns(sid, c).Of(values)
		if !ok {
			_, to = dock.returns(sid, c).Node()
		}
		text, _ := values[talkNode(sid)+"/text"].(string)
		if strings.TrimSpace(text) == "" {
			return errTalkEmpty
		}
		return a.answerTalk(ctx, ev, sid, c, talkPress{Way: backlogapi.WayReturn, Rev: rev, Step: to.ID}, text)
	case actTalkSteps:
		if dock.Open = !dock.Open; dock.Open {
			dock = dock.opened(c)
		}
	case actTalkKey:
		dock.Open = false
	case actTalkReview:
		dock.Rev, dock.Again = c.Rev, true
	case actTalkWhole:
		dock.Whole = !dock.Whole
	case actTalkStep:
		var values map[string]any
		if err := decode(ev.Value, &values); err != nil {
			return err
		}
		list := dock.returns(sid, c)
		if list.More(values) {
			dock.Level++
		} else if to, ok := list.Of(values); ok {
			dock.Picked = to.ID
		}
	}
	a.uiMu.Lock()
	st.talk = dock
	a.uiMu.Unlock()
	if ev.Route != "" {
		return nil
	}
	switch {
	case verb == actTalkSteps && dock.Open:
		a.focusAfterNode(ev.WorkspaceID, ev.Slot, talkNode(sid)+talkKeysNode)
	case verb == actTalkSteps, verb == actTalkKey:
		a.focusAfterNode(ev.WorkspaceID, ev.Slot, sid+"/composer")
	}
	return nil
}

func (a *app) answerTalk(ctx context.Context, ev pluginsdk.UIEvent, sid string, c agentsapi.CardDiscussion, p talkPress, notes string) error {
	args := map[string]any{"card": c.Card.ID, "request": c.Request, "session": sid, "way": p.Way, "step": p.Step, "rev": p.Rev, "shown": p.Shown, "notes": notes}
	return a.host.RunCommandFor(ctx, ev.Caller, cmdid.FactoryDiscussAnswer, ev.WorkspaceID, args, nil)
}

func discussionItem(rec record) string {
	if c := rec.cardTalk(); c != nil {
		return c.Request
	}
	if v := rec.discussion(); v != nil {
		return strconv.Itoa(v.Task)
	}
	return ""
}

func columnDock(p sdui.Params, rec record) talkDock {
	rev, _ := strconv.Atoi(p["rev"])
	level, _ := strconv.Atoi(p["level"])
	dock := talkDock{Whole: p["whole"] == "1", Open: p["form"] == "steps", Picked: p["step"], Rev: rev, Level: level, Again: p["again"] == "1"}
	if c := rec.cardTalk(); c != nil && dock.Open && c.Rev == rev {
		dock.Draft = c.Note
	}
	return dock
}

// The manifest authorizes the verb. Keep the revision and the target
// shown on the button in its id, including when a later frame arrives.
func discussionEvents(n sdui.Node) sdui.Node {
	return onEach(n, func(n sdui.Node) sdui.Node {
		action, _ := n.Props["action"].(string)
		verb, rest, ok := strings.Cut(action, ".")
		if ok && slices.Contains(discussActions, verb) {
			n.ID += "/way/" + rest
			n = sdui.WithAction(n, verb)
		}
		return n
	})
}

func (a *app) discussRoute(ctx context.Context, ev pluginsdk.UIEvent, s *session) (sdui.Result, error) {
	rec := s.snapshot()
	item := discussionItem(rec)
	if item == "" || !strings.HasPrefix(ev.NodeID, rec.ID+"/") {
		return sdui.Result{}, errDiscussOver
	}
	p := sdui.Params{paramSession: rec.ID, paramItem: item}
	if ev.Route == routeDiscuss {
		p = ev.Params
	}
	if _, rest, ok := strings.Cut(ev.NodeID, "/way/"); ok {
		ev.Action += "." + rest
	}
	st := &sessionUI{talk: columnDock(p, rec), discussBoard: p["board"]}
	if err := a.discussAct(ctx, ev, s, st); err != nil {
		return sdui.Result{}, err
	}
	switch verbOf(ev.Action) {
	case actDiscussBoard, actTalkSteps, actTalkStep, actTalkKey, actTalkWhole, actTalkReview:
		p = sdui.Params{paramSession: rec.ID, paramItem: item}
		if st.discussBoard != "" {
			p["board"] = st.discussBoard
		}
		dock := st.talk
		if dock.Whole {
			p["whole"] = "1"
		}
		if dock.Again {
			p["again"] = "1"
		}
		if dock.Open {
			p["form"] = "steps"
			p["step"] = dock.Picked
			p["level"] = strconv.Itoa(dock.Level)
		}
		if dock.Rev > 0 {
			p["rev"] = strconv.Itoa(dock.Rev)
		}
		if ev.Route == routeDiscuss {
			return replaceColumn(routeDiscuss, p), nil
		}
		goesTo(ctx, routeDiscuss, p)
	}
	return sdui.Result{}, nil
}
