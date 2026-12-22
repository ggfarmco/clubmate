package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actOpenWay  = "openWay"
	actNoteOpen = "noteOpen"
	actBoard    = "pickBoard"
	talkWhere   = "talkWhere"
	talkPrompt  = "talkPrompt"
	reasonField = "reasonText"
	talkHint    = "What would you like to discuss? (Optional)"
	reasonHint  = "Why it won't be done"
	releaseKey  = "x"
)

var wayIDs = []string{
	backlogapi.WayStart, backlogapi.WayDiscuss, backlogapi.WaySend, backlogapi.WayOpenDiscuss, backlogapi.WayEndDiscuss,
	backlogapi.WayWorkHere, backlogapi.WayKeep, backlogapi.WayOpenCard, backlogapi.WayReturn, backlogapi.WayOpenSession,
	backlogapi.WayTakeBack, backlogapi.WayRelease, backlogapi.WayDone, backlogapi.WayWontDo, backlogapi.WayDelete,
}

type openWay struct {
	task int
	way  string
}

type sendPick struct {
	task  int
	board string
}

type wayRun struct {
	way   string
	task  int
	board string
}

type wayValue struct {
	startOptions
	Open       *bool  `json:"open"`
	TalkWhere  string `json:"talkWhere"`
	TalkPrompt string `json:"talkPrompt"`
	Reason     string `json:"reasonText"`
}

func wayAction(way string, task int, board string) string {
	action := way + "." + strconv.Itoa(task)
	if board != "" {
		action += "." + backlogapi.BoardRef(board)
	}
	return action
}

func parseWay(action string) (wayRun, bool) {
	parts := strings.SplitN(action, ".", 3)
	if len(parts) < 2 || !slices.Contains(wayIDs, parts[0]) {
		return wayRun{}, false
	}
	id, err := strconv.Atoi(parts[1])
	if err != nil {
		return wayRun{}, false
	}
	run := wayRun{way: parts[0], task: id}
	if len(parts) == 3 {
		run.board = parts[2]
	}
	return run, true
}

func wayButtons(t *Task, d detail, top topView) []sdui.Node {
	var buttons []sdui.Node
	for _, w := range top.Actions {
		variant := sdui.VariantSecondary
		switch {
		case w.Primary:
			variant = sdui.VariantPrimary
		case w.Key == releaseKey:
			variant = sdui.VariantGhost
		}
		buttons = append(buttons, wayButton(t, w, d, variant))
	}
	for _, w := range top.More {
		b := wayButton(t, w, d, sdui.VariantGhost)
		if w.ID == backlogapi.WayDelete {
			buttons = append(buttons, sdui.WithOverflow(b))
			continue
		}
		buttons = append(buttons, sdui.WithSideEnd(b))
	}
	return buttons
}

func wayButton(t *Task, w backlogapi.Way, d detail, variant string) sdui.Node {
	b := sdui.WithVariant(sdui.WithAction(sdui.Button(w.ID, w.Label, w.Icon), wayAction(w.ID, t.ID, "")), variant)
	if w.Key != "" {
		b = sdui.WithShortcut(b, w.Key)
	}
	if w.Detail != "" {
		b = sdui.WithHelp(b, w.Detail)
	}
	if !hasForm(w) {
		return b
	}
	b = sdui.WithPopover(b, wayForm(t, w, d))
	if d.open == w.ID {
		b = sdui.WithOpen(b, true)
	}
	return b
}

func hasForm(w backlogapi.Way) bool {
	return w.ID == backlogapi.WayStart || w.ID == backlogapi.WayDiscuss || w.Send != nil || w.Confirm != nil
}

func wayForm(t *Task, w backlogapi.Way, d detail) sdui.Node {
	switch {
	case w.ID == backlogapi.WayStart:
		return startForm(t, d)
	case w.ID == backlogapi.WayDiscuss:
		return discussForm(t, d)
	case w.Send != nil:
		return backlogapi.SendForm{
			ID: fmt.Sprintf("send-%d", t.ID), Task: t.ID, Choices: *w.Send, Board: d.board, Pick: fmt.Sprintf("%s.%d", actBoard, t.ID),
			Action: func(board string) string { return wayAction(w.ID, t.ID, board) },
		}.Node()
	}
	return confirmForm(t, w)
}

func confirmForm(t *Task, w backlogapi.Way) sdui.Node {
	c, id := *w.Confirm, fmt.Sprintf("%s-%d", w.ID, t.ID)
	rows := []sdui.Node{backlogapi.FormTitle(w.Icon, c.Title)}
	if c.Reason {
		rows = append(rows, sdui.WithLines(sdui.TextField(reasonField, "", reasonHint), formReasonLines))
	}
	if c.Message != "" {
		rows = append(rows, sdui.Text(c.Message))
	}
	if c.Detail != "" {
		rows = append(rows, sdui.MutedText(c.Detail))
	}
	variant := sdui.VariantPrimary
	if c.Danger {
		variant = sdui.VariantDanger
	}
	form := sdui.WithAction(sdui.Form(id, append(rows, backlogapi.Footer(id, c.Button, variant))...), wayAction(w.ID, t.ID, ""))
	if c.Reason {
		form = sdui.WithNeedsAny(form, []string{reasonField})
	}
	return form
}

func discussForm(t *Task, d detail) sdui.Node {
	id, cat, pick := fmt.Sprintf("%s-%d", backlogapi.WayDiscuss, t.ID), talkCatalog(d.cat), talkPick(d.pick)
	return sdui.WithAction(sdui.Form(id,
		backlogapi.FormTitle("bubble.left", fmt.Sprintf("Discuss #%d", t.ID)),
		sdui.HStack(sdui.MutedText("Agent"), agentpick.Control(cat, pick, agentpick.Panel{Owner: id, Action: agentpick.DraftAction})),
		sdui.HStack(sdui.MutedText("Where"), sdui.Select(talkWhere, whereOptions(t), "")),
		sdui.HStack(sdui.MutedText("Start with"), sdui.WithLines(sdui.TextField(talkPrompt, "", talkHint), formReasonLines)),
		sdui.MutedText(fmt.Sprintf(discussText, cat.Agent(pick.Agent).Label)),
		backlogapi.Footer(id, "Discuss", sdui.VariantPrimary),
	), wayAction(backlogapi.WayDiscuss, t.ID, ""))
}

func talkAgent(id string) bool {
	return id == agentClaude || id == agentCodex
}

func talkCatalog(cat agentpick.Catalog) agentpick.Catalog {
	cat.Agents = slices.DeleteFunc(slices.Clone(cat.Agents), func(a agentpick.Agent) bool { return !talkAgent(a.Agent) })
	return cat
}

func talkPick(p agentpick.Pick) agentpick.Pick {
	if p.Agent != "" && !talkAgent(p.Agent) {
		return agentpick.Pick{}
	}
	return p
}

func taskMenu(t Task, cur owner, boards bool) []sdui.MenuEntry {
	var menu []sdui.MenuEntry
	group := func(entries ...sdui.MenuEntry) {
		if len(entries) > 0 && len(menu) > 0 {
			entries[0].Divider = true
		}
		menu = append(menu, entries...)
	}
	for _, w := range ways(&t, cur, boards) {
		menu = append(menu, wayEntry(w, w.Label))
	}
	var moves, order []sdui.MenuEntry
	for _, s := range moveTargets {
		if s != t.Status && t.Board == nil {
			moves = append(moves, sdui.MenuEntry{Action: actionFor("status", s), Label: "Move to " + statusLabels[s]})
		}
	}
	remove := sdui.MenuEntry{Action: backlogapi.WayDelete, Label: "Delete", Confirm: deleteConfirm(t.ID)}
	for _, w := range moreWays(&t) {
		switch {
		case w.ID == backlogapi.WayDone:
			moves = append(moves, wayEntry(w, dotted("Mark Done", w)))
		case w.ID == backlogapi.WayWontDo:
			moves = append(moves, wayEntry(w, dotted("Won't Do", w)))
		case w.Confirm.Message != "":
			remove = wayEntry(w, dotted("Delete", w))
			remove.Destructive = true
		}
	}
	for _, p := range priorities {
		if p != t.Priority {
			order = append(order, sdui.MenuEntry{Action: actionFor("priority", p), Label: "Priority " + automation.Capitalize(p)})
		}
	}
	group(moves...)
	group(order...)
	group(remove)
	return menu
}

func wayEntry(w backlogapi.Way, label string) sdui.MenuEntry {
	entry := sdui.MenuEntry{Action: w.ID, Label: label}
	if hasForm(w) || w.ID == backlogapi.WaySend {
		entry.Action = actOpenWay + "." + w.ID
	}
	if slices.Contains([]string{backlogapi.WayDone, backlogapi.WayWontDo, backlogapi.WayDelete}, w.ID) {
		return entry
	}
	entry.Key = w.Key
	return entry
}

func dotted(label string, w backlogapi.Way) string {
	if w.Confirm != nil {
		return label + "…"
	}
	return label
}

func (b *backlog) openWay(ctx context.Context, workspaceID string, w *workspaceUI, id int, way string) error {
	if !slices.Contains(wayIDs, way) {
		return fmt.Errorf("%w: %q", errUnknownAction, way)
	}
	b.mu.Lock()
	w.selectTask(id)
	w.open = openWay{task: id, way: way}
	b.mu.Unlock()
	return nil
}

func (b *backlog) closeWay(w *workspaceUI, id int, way string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if w.open == (openWay{task: id, way: way}) {
		w.open = openWay{}
	}
}

func (b *backlog) runWay(ctx context.Context, ev pluginsdk.UIEvent, w *workspaceUI, run wayRun) error {
	var v wayValue
	if len(ev.Value) > 0 && ev.Value[0] == '{' {
		if err := json.Unmarshal(ev.Value, &v); err != nil {
			return fmt.Errorf("%s value: %w", run.way, err)
		}
	}
	if v.Open != nil {
		if *v.Open {
			return b.openWay(ctx, ev.WorkspaceID, w, run.task, run.way)
		}
		b.closeWay(w, run.task, run.way)
		return nil
	}
	b.closeWay(w, run.task, run.way)
	b.mu.Lock()
	pick := agentpick.Pick{}
	if w.pickTask == run.task {
		pick = w.pick
	}
	b.mu.Unlock()
	user := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID, Caller: ev.Caller}
	args := commandArgs{ID: run.task, Reason: v.Reason}
	var err error
	switch run.way {
	case backlogapi.WayStart:
		opts := v.startOptions
		if opts.Agent == "" {
			opts.Agent, opts.Model, opts.Effort = pick.Agent, pick.Model, pick.Effort
		}
		if opts.Mode != "" && !slices.ContainsFunc(modeOptions(b.catalog(ctx, ev.WorkspaceID), opts.Agent), func(o sdui.Option) bool { return o.Value == opts.Mode }) {
			opts.Mode = ""
		}
		_, err = b.startAgent(ctx, ev.WorkspaceID, ev.Caller, run.task, "", opts)
	case backlogapi.WayDiscuss:
		pick = talkPick(pick)
		args.startOptions = startOptions{Agent: pick.Agent, Model: pick.Model, Effort: pick.Effort, Where: v.TalkWhere, Prompt: v.TalkPrompt}
		_, err = b.discussCmd(ctx, user, args)
	case backlogapi.WaySend:
		boards := b.boardsOf(ev.WorkspaceID)
		board, ok := backlogapi.BoardByRef(boards, run.board)
		if !ok {
			return backlogapi.ErrBoardGone
		}
		args.Board = board.ID
		_, err = b.sendCmd(ctx, user, args)
	case backlogapi.WayOpenDiscuss, backlogapi.WayOpenSession, backlogapi.WayOpenCard:
		return b.openPlace(ctx, ev.WorkspaceID, run.task)
	case backlogapi.WayEndDiscuss, backlogapi.WayKeep:
		_, err = b.keepCmd(ctx, user, args)
	case backlogapi.WayWorkHere:
		_, err = b.workHereCmd(ctx, user, args)
	case backlogapi.WayReturn:
		_, err = b.returnCmd(ctx, user, args)
	case backlogapi.WayTakeBack:
		_, err = b.takeBack(ctx, ev.WorkspaceID, run.task, "")
	case backlogapi.WayRelease:
		_, err = b.releaseCmd(ctx, user, args)
	case backlogapi.WayDone:
		_, err = b.doneCmd(ctx, user, args)
	case backlogapi.WayWontDo:
		_, err = b.closeCmd(ctx, user, args)
	case backlogapi.WayDelete:
		err = b.deleteTask(ctx, ev.WorkspaceID, run.task)
	}
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if run.way == backlogapi.WayDelete && w.selected == run.task {
		w.selectTask(0)
	}
	if run.way == backlogapi.WayStart || run.way == backlogapi.WayDiscuss {
		w.prompt, w.pickTask = 0, 0
	}
	return nil
}

func (b *backlog) openPlace(ctx context.Context, workspaceID string, id int) error {
	t, err := b.store.get(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	switch {
	case t.Board != nil:
		return b.h.RunCommand(ctx, cmdid.FactoryReveal, workspaceID, map[string]string{"card": t.Board.Card}, nil)
	case t.Discussion != nil:
		return b.openOwner(ctx, workspaceID, t.Discussion.Session)
	case t.Status == statusInProgress:
		return b.openOwner(ctx, workspaceID, t.ClaimedBy)
	}
	return fmt.Errorf("task #%d has nothing to open: it is in %s", id, cmp.Or(statusLabels[t.Status], t.Status))
}
