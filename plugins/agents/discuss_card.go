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
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actDiscussWay   = "discussWay"
	actDiscussBoard = "discussBoard"
	actDiscussTask  = "discussTask"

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
)

func discussCard(sc screen, held bool) (sdui.Node, bool) {
	sid, d := sc.View.Session.ID, sc.View.Session.discussion()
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
	return sdui.WithDock(sdui.Form(sid+"/"+discussNode, sdui.WithRows(sdui.Card("", "", sdui.WithGap(sdui.VStack(rows...), discussGap)))))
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
	if w.Send == nil {
		return b
	}
	return sdui.WithPopover(b, backlogapi.SendForm{
		ID: id + "/form", Task: task, Choices: *w.Send, Board: board, Pick: actDiscussBoard,
		Action: func(board string) string { return action + "." + backlogapi.BoardRef(board) },
	}.Node())
}

func isDiscussAction(action string) bool {
	verb, _, _ := strings.Cut(action, ".")
	return slices.Contains([]string{actDiscussWay, actDiscussBoard, actDiscussTask}, verb)
}

func (a *app) discussAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, st *sessionUI) error {
	d := s.snapshot().discussion()
	if d == nil {
		return errDiscussOver
	}
	switch ev.Action {
	case actDiscussTask:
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
		board, ok := backlogapi.BoardByRef(boards, ref)
		if !ok {
			return backlogapi.ErrBoardGone
		}
		args["board"] = board.ID
	}
	return a.host.RunCommandFor(ctx, ev.Caller, discussNext[way], ev.WorkspaceID, args, nil)
}
