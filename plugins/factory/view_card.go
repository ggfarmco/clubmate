package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionEntry       = "entry"
	actionPost        = "post"
	actionAnswer      = "answer"
	actionAgents      = "agents"
	actionCardSession = "openCardSession"
	actionReview      = "review"
	actionMove        = "move"
	actionSave        = "save"
	actionPriority    = "priority"
	actionCloseForm   = "closeForm"
	actionMoveOpen    = "moveOpen"
	actionEditOpen    = "editOpen"

	actionPriorityOpen = "priorityOpen"
	actionDetailsOpen  = "detailsOpen"
	actionThreadOpen   = "threadOpen"

	actionGateApply = "gateApply"
	actionRevert    = "revert"
	actionBringBack = "bringBack"
	actionGiveBack  = "giveBack"
	actionWontDo    = "wontDo"

	moveStep     = "moveStep"
	formMove     = "move"
	formEdit     = "edit"
	formPriority = "priority"

	entryLayout = "Jan 2 15:04"

	postLabel    = "Write to thread"
	postLinesMax = 12
	titleLines   = 3

	menuOpen  = "open"
	menuCard  = "card"
	menuLink  = "link"
	menuClose = "close"
)

var (
	errUserOnlyAnswerCard = errors.New("only the user answers a card's question")
	errNoCardQuestion     = errors.New("this card asks nothing now")
	errStaleAnswer        = errors.New("stale: this question is answered already or another one is open; the answer was not sent")
	errAnswerText         = fmt.Errorf("invalid_params: text must be 1 to %d characters", maxText)
)

const (
	gateKey = "return"
)

type answerArgs struct {
	Card string `json:"card"`
	Text string `json:"text,omitempty"`

	Answers []FieldAnswer `json:"answers,omitempty"`
	Asked   string        `json:"asked,omitempty"`
}

type answerReply struct {
	Request string `json:"request"`
}

func answerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args answerArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyAnswerCard
	}
	if len(args.Answers) == 0 && strings.TrimSpace(args.Text) == "" || len([]rune(args.Text)) > maxText {
		return nil, errAnswerText
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	q, ok := a.cardQuestion(ws, c.ID)
	if !ok || !a.asksNow(ws, c) || q.Run == "" {
		return nil, errNoCardQuestion
	}
	if q.Doc != nil {
		return nil, errAskedInDoc
	}
	if args.Asked != "" && args.Asked != q.asked() {
		return nil, errStaleAnswer
	}
	if err := q.Form.accepts(args.Answers); err != nil {
		return nil, err
	}
	if err := a.exec.Answer(ctx, q.Run, q.ExecRequest, Reply{Text: args.Text, Fields: args.Answers}); err != nil {
		return nil, err
	}
	return answerReply{Request: q.ID}, nil
}

func (a *app) prepare(ctx context.Context, ws, id string) {
	kind, ref := pageOf(id)
	base, q := pageQuery(ref)
	switch kind {
	case kindCard:
		if q.Get(queryForm) == formAttach {
			a.warmPlaces(ctx, ws)
		}
		a.warmTalk(ctx, ws, cardNodes(ref))
		if c, ok := a.store.card(ws, base); ok && a.form(ws, cardNodes(ref)).Kind == formEdit {
			if b, ok := a.store.board(ws, c.Board); ok {
				a.warmBranches(ctx, ws, b.Repo)
			}
		}
	case kindDetails:
		if a.form(ws, id).Kind == formAttach {
			a.warmPlaces(ctx, ws)
		}
	case pageNeeds:
		base = a.pickedNeedCard(ws, id)
	case kindTimeline, kindText, kindSteps:
	case kindDoc:
		a.prepareDoc(ctx, ws, id)
		return
	case kindTeam, kindAgent:
		a.warmRuntimes(ctx, ws)
		return
	case kindHowto:
		if q.Get(queryForm) != "" || a.form(ws, id).Kind == formMerge {
			a.warmRuntimes(ctx, ws)
		}
		if b, ok := a.store.board(ws, base); ok && (q.Get(queryForm) == formBranches || a.form(ws, id).Kind == formBranches) {
			a.warmBranches(ctx, ws, b.Repo)
		}
		return
	default:
		return
	}
	if base == "" {
		return
	}
	if c, ok := a.store.card(ws, base); ok {
		logUI("load the timeline of "+base, a.tl.load(ctx, ws, base))
		a.warmFiles(ctx, ws, c)
	}
}

func (a *app) openForm(ctx context.Context, ws, id, kind string, mac bool) error {
	a.setForm(ws, id, pageForm{Kind: kind})
	if !mac {
		return nil
	}
	return a.focusKeys(ctx, ws, id)
}

// shownForm is the open form, without one that has nothing to show here now.
func (a *app) shownForm(ws, id string, c Card, q url.Values, mac bool) pageForm {
	f := a.waitForm(ws, id, c, q)
	if !mac && f.Kind == formReview || f.Kind == formMove && c.Part != nil && len(a.partMovesOf(ws, c)) == 0 {
		return pageForm{}
	}
	return f
}

// openMove refuses a part that does not wait for the user: its page has no Move then, but an old page or the key S can still ask.
func (a *app) openMove(ctx context.Context, ws, id string, c Card, mac bool) error {
	if parent, part := a.parentOf(ws, c); part && len(a.partMovesOf(ws, c)) == 0 {
		return partFollows(parent)
	}
	return a.openForm(ctx, ws, id, formMove, mac)
}

func priorityItems() []sdui.Item {
	return []sdui.Item{{ID: "0", Label: "No priority"}, {ID: "1", Label: "Low"}, {ID: "2", Label: "Normal"}, {ID: "3", Label: "High"}}
}

func stepItems(b Board, steps []string) []sdui.Item {
	names := stepNames(b, routeOrder(b))
	items := make([]sdui.Item, 0, len(steps))
	for _, stepID := range steps {
		items = append(items, sdui.Item{ID: stepID, Label: cmp.Or(names[stepID], stepID)})
	}
	return items
}

func pickList(id, action, pick string, items []sdui.Item, mac bool) sdui.Node {
	list := sdui.List(id, items, "").WithFocus(pick)
	if mac {
		list = list.WithKeyCursor()
	}
	return sdui.WithAction(list, action)
}

func (a *app) pickKey(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, c Card, combo string) (bool, error) {
	ws := ev.WorkspaceID
	f := a.form(ws, id)
	if f.Kind != formPriority {
		return false, nil
	}
	items := priorityItems()
	at := cmp.Or(f.Step, strconv.Itoa(c.Priority))
	switch {
	case slices.Contains(stepCombos, combo) && len(items) > 0:
		step := 1
		if combo == "k" || combo == "up" {
			step = -1
		}
		i := slices.IndexFunc(items, func(it sdui.Item) bool { return it.ID == at }) + step
		f.Step = items[min(max(i, 0), len(items)-1)].ID
		a.setForm(ws, id, f)
		return true, nil
	case combo == keyReturn:
		return true, a.savePriority(ctx, ev, id, c, at)
	}
	return false, nil
}

func (a *app) savePriority(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, value string) error {
	p, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid_params: priority %q", value)
	}
	_, err = a.run(ctx, ev, cmdid.FactoryCardSet, cardSetArgs{Card: c.ID, Priority: &p})
	return a.closeAfter(ev.WorkspaceID, id, err)
}

func formOnTop(kind string) bool {
	return kind != "" && !slices.Contains([]string{formAsk, formBack, formAskRun, formDiscuss, formWithout, formWait, formWaits, formAttach, formReview}, kind)
}

func (a *app) offersWaysOut(c Card, isPart bool) bool {
	return (c.State == stateBlocked || c.State == stateCapReached) && !isPart && !a.watches()
}

func wayOutButtons(id string, b Board, keys, retried bool) []sdui.Node {
	button := func(node, label, icon, action, variant string) sdui.Node {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/stuck/"+node, label, icon), action), variant)
	}
	var out []sdui.Node
	if !retried {
		again := button("again", labelAgain, "arrow.clockwise", actionTryAgain, sdui.VariantPrimary)
		if keys {
			again = sdui.WithShortcut(again, keySend)
		}
		out = append(out, again)
	}
	out = append(out, button(actByHand, labelByHand, "", actByHand, sdui.VariantSecondary))
	if _, ok := backToAnalyst(b); ok {
		out = append(out, button(actToAnalyst, labelToAnalyst, "", actToAnalyst, sdui.VariantSecondary))
	}
	return append(out, button("move", "Move", "", actionMoveOpen, sdui.VariantSecondary))
}

func (a *app) headState(ws string, b Board, c Card, line lineWords) *sdui.HeaderState {
	state := func(place, tone string) *sdui.HeaderState { return &sdui.HeaderState{Place: place, Tone: tone} }
	switch {
	case c.State == stateDone:
		return state("Done", "success")
	case c.State == stateWontDo:
		return state(cmp.Or(endStates[endedWhy(c)], "Won't do"), "")
	case c.State == stateDraft:
		return state("Draft", "")
	case a.stuckCard(ws, b, c), mergeGroup(c) == groupStuck:
		return state("Stuck", toneDanger)
	case a.cardNeedsYou(ws, c), line.Primary:
		return state(a.voice("Needs you", "Waits for %s"), a.alert(toneWarning))
	case line.People:
		return state(line.Text, "")
	case a.waitsForCard(ws, b, c):
		return state("Waits for a card", "")
	case c.State == stateWaitsForLimit:
		return state("At usage limit", "")
	case c.State == stateQueued:
		return state("Queued", "")
	}
	return state("In progress", "")
}

func (a *app) opens(ws string, b Board, c Card, session string) bool {
	return session != "" && slices.ContainsFunc(a.spendSessions(ws, b, c), func(s spendSession) bool { return s.Session == session && !s.Gone })
}

func (a *app) hasWorktree(card string) bool {
	if a.reviewTree == nil {
		return false
	}
	_, ok := a.reviewTree(card)
	return ok
}

// hasFolder says that the worktree of the card itself is on the disk. The record of it stays after a landing, so hasWorktree is not enough for a page that reads the folder.
func (a *app) hasFolder(card string) bool {
	if a.reviewTree == nil {
		return false
	}
	tree, ok := a.reviewTree(card)
	if !ok {
		return false
	}
	_, err := os.Stat(tree)
	return err == nil
}

func (a *app) questionNode(ws, id string, b Board, c Card, mac, free bool) sdui.Node {
	q, ok := a.cardQuestion(ws, c.ID)
	if a.watches() {
		return a.askedNode(ws, c, q)
	}
	if !ok {
		move := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/answer/move", "Move", "arrow.right"), actionMoveOpen), sdui.VariantPrimary)
		ask := sdui.Markdown(cmp.Or(a.cardAsk(ws, c), a.voice("This step waits for you", "This step waits for %s")))
		if c.Part != nil && len(a.partMovesOf(ws, c)) == 0 {
			return ask
		}
		return sdui.WithGap(sdui.VStack(ask, sdui.HStack(move)), answerGap)
	}
	_, linked := a.exec.TranscriptLink(q.Run)
	n, _ := a.needOf(ws, b, c)
	return questionView{id: answerForm(id, q.asked()), rows: q.rowPrefix(), heading: cmp.Or(n.Question, agentsapi.AskHeading), ask: cmp.Or(q.Ask, c.Ask), form: q.Form, linked: linked, doc: linked && q.asksInDoc(), mac: mac, keys: free && q.takesKeys()}.node()
}

func (a *app) askedNode(ws string, c Card, q Request) sdui.Node {
	ask := a.askWords(ws, c, cmp.Or(q.Ask, c.Ask))
	if q.Form != nil {
		if text := q.Form.markdown(); strings.TrimSpace(text) != "" {
			ask = text
		}
	}
	return sdui.Markdown(cmp.Or(ask, a.voice("This step waits for you", "This step waits for %s")))
}

func (a *app) postNote(ws string, b Board, c Card) string {
	note := a.postHolder(ws, b, c)
	if c.State == stateAsksYou {
		note += " This does not answer the question."
	}
	return note
}

func postForm(id string, f postField, mac bool) sdui.Node {
	name, note := id+"/post/text", f.Note
	field := sdui.WithMentions(sdui.WithLines(sdui.TextField(name, "", postLabel), 2), f.List)
	send := sdui.WithForm(sdui.WithAction(sdui.Button(id+"/post/send", "Post to thread", ""), actionPost))
	if !mac {
		return sdui.WithFolded(sdui.WithAction(sdui.Form(id+"/post", append(f.notes(name), field, send)...), actionPost), sdui.FormFold{Label: postLabel, Note: note})
	}
	send = sdui.WithShortcut(sdui.WithVariant(send, sdui.VariantPrimary), sendKey)
	rows := []sdui.Node{field, sdui.HStack(send)}
	if len(f.People) > 0 {
		rows, note = append(f.notes(name), rows...), ""
	}
	return sdui.WithFolded(sdui.WithAction(sdui.Form(id+"/post", rows...), actionPost), sdui.FormFold{Label: postLabel, Key: "t", Title: "Thread", Note: note, Close: "Close", Open: f.Open})
}

func (a *app) routeSteps(ws, shown string, b Board, c Card, tm cardTime, spend spendView) []sdui.RouteStep {
	links := sessionLinks{shown: shown, dated: tm.dated(), name: func(by Address) string { return a.whoName(ws, by) }}
	order := routeOrder(b)
	dots := routeDots(b, c)
	skipped := a.skippedByAnalyst(ws, c)
	inParts, codeStep := a.inParts(ws, b, c)
	expertAsking := ""
	if q, ok := a.expertAsks(ws, c); ok {
		expertAsking = c.atWork().seatOf(q.Run).Name()
	}
	waited := a.waitedPeople(ws, c)
	steps := make([]sdui.RouteStep, 0, len(order)+2)
	for i, stepID := range order {
		s, _ := stepOf(b, stepID)
		step := sdui.RouteStep{ID: stepID, State: sdui.StepAhead}
		label, role := stepAndRole(b, s)
		step.Label = label
		if r, ok := roleOf(b, s.Role); ok && isHuman(r.Filler) {
			step.Role = role
		}
		visits := tm.of(stepID)
		here := dots[i] == "here"
		var notes []string
		switch dots[i] {
		case "done":
			step.State = sdui.StepDone
			if len(visits) == 0 && len(tm.Visits) > 0 && columnKind(b, s.Column) != columnDone {
				step.State = sdui.StepUnvisited
			}
		case "skipped":
			step.State = sdui.StepSkipped
		case "here":
			step.State = sdui.StepHere
			notes = append(notes, "here")
			if k := c.atWork(); k != nil && k.Kind == councilVotes {
				notes = append(notes, "experts vote")
			}
			switch {
			case expertAsking != "":
				step.State, notes[0] = sdui.StepWaits, expertAsking+a.voice(" waits for you", " waits for %s")
			case a.asksNow(ws, c) || c.State == stateWaitsForApproval || c.State == statePRClosed:
				step.State, notes[0] = sdui.StepWaits, a.voice("needs you", "waits for %s")
			case len(waited) > 0:
				notes[0] = leadWaitsFor + texts.And(waited)
			case c.State == stateWaitsForCard:
				notes[0] = a.heldNote(b, c)
			case c.State == statePullRequest && c.PR != nil:
				notes[0] = prName(*c.PR) + " is open"
			case needsYou(c.State):
				step.State, notes[0] = sdui.StepBlocked, "stuck"
			}
		}
		if inParts != "" && stepID == codeStep {
			if c.State == stateParts {
				notes = nil
			}
			notes = append(notes, inParts)
		}
		if skip := c.Marks.SkippedByHand; skip != nil && skip.Gate == stepID {
			notes = append(notes, "skipped by hand · "+a.whoName(ws, skip.By)+", "+skip.At.In(time.Local).Format(clockLayout))
		} else if why, ok := skipped[stepID]; ok {
			if step.State == sdui.StepDone || step.State == sdui.StepUnvisited {
				step.State = sdui.StepSkipped
			}
			notes = append(notes, why)
			if s.Gate != nil && gateApplies(*s.Gate, c) {
				notes = append(notes, "applies from the next pass")
			}
		}
		if n, limit := roundsInto(b, c, stepID); here && n > 0 {
			round := "↺ " + strconv.Itoa(n)
			if limit > 0 {
				round += " of " + strconv.Itoa(limit)
			}
			notes = append(notes, round)
		}
		step.Note = strings.Join(notes, keySeparator)
		if isGate(s) && (here || dots[i] == "ahead") {
			step.Gate = a.gateBrief(ws, b, s)
		}
		a.waiter().stepTime(tm, visits, &step, here && !closed(c.State) || s.Gate != nil && s.Gate.Final)
		if spent, ok := spend.step(stepID); ok {
			spend.onStep(&step, spent, visits)
			if !isGate(s) {
				spent.linkTimes(&step, len(visits))
			}
			if !here && len(visits) == 1 {
				if k, ok := a.councilSpendOf(ws, b, c, s, visits[0], spent.amount); ok {
					spend.councilLines(&step, k, roleTitle(b, s), withLandings(visits)[partWork])
				}
			}
		}
		links.linkSessions(&step, spend.heldIn(visits))
		steps = append(steps, step)
		if row, ok := a.talkRow(ws, c, stepID, spend, links); ok {
			steps = append(steps, row)
		}
	}
	spent, some := spend.removed(b)
	if gone := tm.removed(b); some || len(gone) > 0 {
		step := sdui.RouteStep{ID: removedSteps, Label: removedLabel, State: sdui.StepDone}
		a.waiter().stepTime(tm, gone, &step, false)
		links.linkSessions(&step, spend.heldIn(gone))
		step.Usage = spent.usage()
		if spent.USD > 0 {
			step.Spend, step.Share = spent.money(), spend.shareOf(spent.amount)
		}
		steps = append(steps, step)
	}
	foldUnvisited(steps)
	if row, ok := spend.retroRow(tm, c.State == stateDone, links); ok {
		steps = append(steps, row)
	}
	return steps
}

func stepAndRole(b Board, s Step) (step, role string) {
	role = roleTitle(b, s)
	if s.Title == "" || s.Title == role {
		return role, ""
	}
	return s.Title, role
}

func roundsInto(b Board, c Card, step string) (int, int) {
	rounds, limit := 0, 0
	for _, m := range b.Moves {
		if n := c.Loops[m.From+">"+m.To]; m.Back && m.To == step && n > rounds {
			rounds, limit = n, m.Cap
		}
	}
	return rounds, limit
}

func (a *app) skippedByAnalyst(ws string, c Card) map[string]string {
	out := map[string]string{}
	for _, e := range a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)) {
		if e.Kind == entryMark && strings.HasPrefix(e.Text, markSkippedByAnalyst) {
			out[e.Step] = e.Text
		}
	}
	return out
}

func (a *app) cardForm(ws, id string, b Board, c Card, f pageForm, mac bool) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	switch f.Kind {
	case formMove:
		items := stepItems(b, a.movesOf(ws, b, c))
		pick := cmp.Or(f.Step, firstID(items))
		a.cardStateDefault(moveStep, "string", pick)
		list := sdui.List(id+"/form/steps", items, pick)
		list.Bind = map[string]sdui.Expr{"selected": moveStep}
		list.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoSet, State: moveStep, Value: sdui.X("item.id")}}
		why := sdui.TextField(id+"/form/why", "", "Why (optional)")
		move := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/move", "Move", ""), actionMove), sdui.VariantPrimary), "cmd+return"))
		rows := []sdui.Node{sdui.StrongText("Move to a step"), sdui.MutedText("A move past a gate is recorded as skipped by hand."), list}
		for _, item := range items {
			if warn, ok := a.stopWarning(ws, b, c, item.ID); ok {
				warn.ShowIf = sdui.Expr(moveStep + " == '" + item.ID + "'")
				rows = append(rows, warn)
			}
		}
		return sdui.WithAction(sdui.Form(id+"/form", append(rows, why, sdui.WithGap(sdui.HStack(move, cancel), buttonGap))...), actionMove)
	case formStop:
		stop := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/stop", "Stop and close", ""), actionStopClose), sdui.VariantPrimary)
		return sdui.Form(id+"/form", sdui.StrongText("Stop work on #"+cardNo(c)+"?"), sdui.WithGap(sdui.HStack(sdui.WithVariant(cancel, sdui.VariantGhost), stop), buttonGap))
	case formLeaveOut:
		parent, _ := a.parentOf(ws, c)
		return leaveForm(id, parent, c)
	case formEdit:
		seen := editRevision(c, b)
		title := sdui.TextField(id+"/form/title", c.Title, "Title")
		text := sdui.WithLines(sdui.TextField(id+"/form/text", c.Text, "Text"), 6)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		save = withSeen(save, actionSave, seen)
		branch := a.editRows(ws, id, b, c)
		rows := append([]sdui.Node{title, text}, branch...)
		if f.BranchFirst {
			rows = append(branch, title, text)
		}
		form := sdui.WithAction(sdui.Form(id+"/form", append(rows, sdui.WithGap(sdui.HStack(save, cancel), buttonGap))...), actionSave)
		return withSeen(form, actionSave, seen)
	case formWithout:
		return a.withoutForm(id, b, c, f.Step)
	case formPriority:
		pick := cmp.Or(f.Step, strconv.Itoa(c.Priority))
		list := pickList(id+"/form/priority", actionPriority, pick, priorityItems(), mac)
		return sdui.Form(id+"/form", sdui.StrongText("Priority"), list, cancel)
	}
	return sdui.Empty("")
}

func listOf(id string, n int) string {
	if n == 0 {
		return id
	}
	return id + "/" + strconv.Itoa(n)
}

func (a *app) toggleEntry(ws, id, entry string) {
	next := entry
	if a.form(ws, id+entryKey).Step == entry {
		next = ""
	}
	a.setForm(ws, id+entryKey, pageForm{Kind: formPick, Step: next})
}

func firstID(items []sdui.Item) string {
	if len(items) == 0 {
		return ""
	}
	return items[0].ID
}

func (a *app) cardAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	if _, q := pageQuery(ref); asksTimeline(q) {
		return a.timelineAct(ctx, ev, id, ref, mac)
	}
	return a.onCard(ctx, ev, id, ref, mac)
}

// openedGroup is the group of Details that a press or a key opens.
var openedGroup = map[string]string{actionTimelineOpen: groupTimeline, actionThreadOpen: groupThread, "f": groupTimeline, "t": groupThread, "shift+2": groupThread}

func (a *app) onCard(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return nil, errCardNotFound
	}
	if do := gateHandlers()[ev.Action]; do != nil {
		return a.gateAct(ctx, ev, id, c, do, mac)
	}
	if isDocAction(ev.Action) {
		return a.docCardAct(ctx, ev, id, c, mac)
	}
	if isTalkAction(ev.Action) {
		return a.discussAct(ctx, ev, id, c, ev.Action, mac)
	}
	if out, handled, err := a.waitAct(ctx, ev, id, c, q, mac); handled {
		return out, err
	}
	if out, handled, err := a.attachAct(ctx, ev, id, c, q, mac); handled {
		return out, err
	}
	fields := fieldsValue(ev.Value)
	switch ev.Action {
	case sdui.OnSelect, actionNoteOnly:
		return nil, nil
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.cardKey(ctx, ev, id, c, q, combo, mac)
	case actionEachBoard:
		return a.openEachBoard(ctx, ws, id, ev.NodeID, c, mac)
	case actionTalkChat:
		return a.openChat(ctx, ev, ev.NodeID[strings.LastIndexByte(ev.NodeID, '/')+1:], mac)
	case actionPartOpen, actionPartAct:
		return a.partsAct(ctx, ev, id, c, q, mac)
	case actionSeatOpen, actionSeatAct:
		return a.opinionsAct(ctx, ev, id, c, mac)
	case actionMoreRows, actionShowThread:
		return a.blocksAct(ctx, ev, id, c, mac)
	case actionVoteDecide, actionToGate:
		a.chooseGate(ws, c)
		return nil, nil
	case actionWithout:
		return nil, a.withoutNow(ctx, ev, id, c)
	case actionTryAgain:
		return nil, a.tryAgain(ctx, ev, c)
	case actByHand, actToAnalyst:
		return nil, a.breakOut(ctx, ev, c, ev.Action)
	case actionLeaveOut:
		return nil, a.closeAfter(ws, id, a.leaveOut(ctx, ev, c))
	case actionEntry:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if isPageEntry(value) {
			return a.show(ctx, ws, value, mac)
		}
		if council, ok := strings.CutPrefix(value, saidPrefix); ok {
			a.toggleSaid(ws, id, council)
			return nil, nil
		}
		if e, ok := a.postOf(ws, c.ID, value); ok && isHuman(e.By) {
			a.toggleEntry(ws, id, value)
			return nil, nil
		}
		return a.openEntry(ctx, ev, c, value, mac)
	case actionPersonBack:
		return nil, a.personBack(ctx, ws, id, ev.NodeID, c)
	case actionPost:
		out, err := a.run(ctx, ev, cmdid.FactoryThreadPost, threadPostArgs{Card: c.ID, Text: fields[id+"/post/text"]})
		return nil, discard(out, err)
	case actionAnswer:
		q, err := a.askedOn(ws, id, ev.NodeID, c)
		if err != nil {
			return nil, err
		}
		form := answerForm(id, q.asked())
		return nil, a.sendAnswer(ctx, ev, answerArgs{Card: c.ID, Asked: q.asked(), Text: fields[answerText(form)], Answers: q.Form.formAnswers(form, ev.Value)})
	case actionAnswerPick:
		q, err := a.askedOn(ws, id, ev.NodeID, c)
		if err != nil {
			return nil, err
		}
		answers, err := q.pickOne(answerForm(id, q.asked()), ev.Value)
		if err != nil {
			return nil, err
		}
		return nil, a.sendAnswer(ctx, ev, answerArgs{Card: c.ID, Asked: q.asked(), Answers: answers})
	case actionAskInDoc:
		return nil, a.askInDoc(ctx, ev, id, c)
	case actionDecide:
		q, err := a.askedOn(ws, id, ev.NodeID, c)
		if err != nil {
			return nil, err
		}
		return a.decideOnPhone(ev, q)
	case actionAgents:
		return a.openCardSession(ctx, ev, c, mac)
	case actionCardSession:
		_, run, _ := strings.Cut(ev.NodeID, runSuffix)
		return a.openAgentRun(ctx, ev, c, run, mac)
	case actionAllTalk:
		r, _ := a.acceptOf(ws, c)
		a.setForm(ws, id+entryKey+actionAllTalk, pageForm{Kind: formPick, Step: r.ID})
		return nil, nil
	case actionReview:
		return nil, a.toggleReview(ctx, ev, id, c, mac)
	case actionReviewPick:
		return nil, a.pickReview(ctx, ev, id, c)
	case actionGateApply:
		return a.gateApply(ctx, ev, c)
	case actionAskAgain, actionAskOther, actionAskRun:
		b, _ := a.store.board(ws, c.Board)
		return a.askAct(ctx, ev, id, b, c, "")
	case actionRevert:
		out, err := a.run(ctx, ev, cmdid.FactoryRevert, revertArgs{Card: c.ID})
		return nil, discard(out, err)
	case actionPRBack, actionPRRetry, actionPRCheck, actionPRClose, actionPRMerge:
		return a.prAct(ctx, ev, c, ev.Action, mac)
	case actionGiveBack:
		return a.takeBack(ctx, ev, c)
	case actionBringBack:
		return nil, a.setWontDo(ctx, ev, c.ID, false)
	case actionWontDo:
		return nil, a.wontDoPressed(ctx, ev, id, c)
	case actionStopClose:
		return nil, a.closeAfter(ws, id, a.setWontDo(ctx, ev, c.ID, true))
	case actionClose, actionKeep:
		return nil, a.answerClosing(ctx, ev)
	case actionMoveOpen:
		return nil, a.openMove(ctx, ws, id, c, mac)
	case actionPriorityOpen:
		return nil, a.openForm(ctx, ws, id, formPriority, mac)
	case actionDetailsOpen, actionTimelineOpen, actionThreadOpen:
		return a.show(ctx, ws, detailsPage(c.ID, openedGroup[ev.Action]), mac)
	case actionEditOpen, actionChooseBranch:
		return nil, a.openEdit(ctx, ws, id, c, ev.Action == actionChooseBranch, mac)
	case actionBranchesOpen:
		return a.showBranches(ctx, ws, c.Board, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
		return nil, nil
	case actionMove:
		return nil, a.closeAfter(ws, id, a.movePicked(ctx, ev, c, fields[id+"/form/why"]))
	case actionSave:
		return nil, a.saveEdit(ctx, ev, id, c, fields)
	case actionPriority:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return nil, a.savePriority(ctx, ev, id, c, value)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) movePicked(ctx context.Context, ev pluginsdk.UIEvent, c Card, why string) error {
	step := fieldsValue(ev.State)[moveStep]
	if step == "" {
		return errNoPlace
	}
	return discard(a.run(ctx, ev, cmdid.FactoryMove, moveArgs{Card: c.ID, Step: step, Why: why}))
}

func (a *app) askedOn(ws, id, node string, c Card) (Request, error) {
	q, _ := a.cardQuestion(ws, c.ID)
	if rest, ok := strings.CutPrefix(node, answerForm(id, "")); ok {
		if asked, _, _ := strings.Cut(rest, "/"); asked != q.asked() {
			return Request{}, errStaleAnswer
		}
	}
	return q, nil
}

func (a *app) decideOnPhone(ev pluginsdk.UIEvent, q Request) (any, error) {
	if ev.Agent || ev.Caller != "" {
		return nil, errUserOnlyOpen
	}
	link, ok := a.exec.TranscriptLink(q.Run)
	if !ok {
		return nil, errUnknownRun
	}
	return map[string]any{"open": map[string]any{"session": link.Session, "decide": map[string]string{"request": q.ID}}}, nil
}

func (a *app) sendAnswer(ctx context.Context, ev pluginsdk.UIEvent, args answerArgs) error {
	return discard(a.run(ctx, ev, cmdid.FactoryAnswer, args))
}

func discard(_ any, err error) error {
	return err
}

func (a *app) closeAfter(ws, id string, err error) error {
	if err == nil {
		a.setForm(ws, id, pageForm{})
	}
	return err
}

func (a *app) cardKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q map[string][]string, combo string, mac bool) (any, error) {
	ws := ev.WorkspaceID

	if handled, err := a.reviewListKey(ctx, ev, id, c, combo, mac); handled {
		return nil, err
	}
	if mac {
		b, _ := a.store.board(ws, c.Board)
		if handled, err := a.pickKey(ctx, ev, id, b, c, combo); handled {
			return nil, err
		}
	}
	if mac && slices.Contains(cardRowKeys, combo) {
		if out, handled, err := a.rowKey(ctx, ev, id, c, q, combo); handled {
			return out, err
		}
	}
	if out, handled, err := a.gateKey(ctx, ev, id, c, combo, mac); handled {
		return out, err
	}
	if out, handled, err := a.opinionsKey(ctx, ev, id, c, combo, mac); handled {
		return out, err
	}
	switch combo {
	case "g":
		return a.takeBack(ctx, ev, c)
	case keyPR:
		if !mac || c.PR == nil {
			return nil, nil
		}
		return nil, openPRLink(ctx, ev, c)
	case "f", "t", "shift+2":
		return a.show(ctx, ws, detailsPage(c.ID, openedGroup[combo]), mac)
	case "d":
		b, _ := a.store.board(ws, c.Board)
		done, ok := doneStep(b)
		if !ok {
			return nil, errors.New("the board has no done step")
		}
		out, err := a.run(ctx, ev, cmdid.FactoryMove, moveArgs{Card: c.ID, Step: done})
		return nil, discard(out, err)
	case "w":
		if c.Part != nil {
			if err := a.mayLeaveOut(ws, c); err != nil {
				return nil, err
			}
			a.setForm(ws, id, pageForm{Kind: formLeaveOut})
			return nil, nil
		}
		return nil, a.wontDoPressed(ctx, ev, id, c)
	case keySendBack:
		switch {
		case backsPR(c):
			return a.prAct(ctx, ev, c, actionPRBack, mac)
		case mayBringBack(c):
			return nil, a.setWontDo(ctx, ev, c.ID, false)
		}
		return nil, nil
	case "s":
		return nil, a.openMove(ctx, ws, id, c, mac)
	case "e":
		return nil, a.openEdit(ctx, ws, id, c, false, mac)
	case "p":
		return nil, a.openForm(ctx, ws, id, formPriority, mac)
	case keyWait:
		if mac {
			return a.openWaitForm(ctx, ws, id, c, mac)
		}
	case keyAttach:
		return a.openAttach(ctx, ws, id, c, mac)
	case reviewKey:
		return nil, a.toggleReview(ctx, ev, id, c, mac)
	case "o":
		return a.openCardSession(ctx, ev, c, mac)
	case gateKey:
		b, _ := a.store.board(ws, c.Board)
		if _, ok := a.stuckReturn(ws, b, c); ok {
			a.chooseGate(ws, c)
		}
		return nil, nil
	case "y":
		return a.gateApply(ctx, ev, c)
	case agentsapi.DiscussKey:
		return a.discussAct(ctx, ev, id, c, actionDiscussOpen, mac)
	case agentsapi.AskKey:
		b, _ := a.store.board(ws, c.Board)
		return a.askKey(ctx, ev, id, b, c, "")
	case "esc", "cmd+[":
		return a.leaveKey(ctx, ws, id, combo == "esc", mac)
	}
	return nil, nil
}

// leaveKey closes what stands over the card first: its form, then the gate that the reader opened, then the page.
func (a *app) leaveKey(ctx context.Context, ws, id string, esc, mac bool) (any, error) {
	kind := a.form(ws, id).Kind
	switch {
	case esc && (kind == formStop || kind == formAskRun || kind == formDiscuss):
		a.setForm(ws, id, pageForm{})
		return nil, nil
	case !mac:
		return nil, nil
	case esc && kind != "":
		a.setForm(ws, id, pageForm{})
		return nil, a.focusKeys(ctx, ws, id)
	case esc && a.visit != nil && a.visit.Decides != "":
		a.visit.Decides = ""
		return nil, nil
	}
	return a.goBack(ctx, ws, id)
}

func (a *app) takeBack(ctx context.Context, ev pluginsdk.UIEvent, c Card) (any, error) {
	if _, ok := a.finalYes(ev.WorkspaceID, c); !ok {
		return nil, nil
	}
	return nil, discard(a.run(ctx, ev, cmdid.FactoryGiveBack, cardArgs{Card: c.ID}))
}

func (a *app) gateApply(ctx context.Context, ev pluginsdk.UIEvent, c Card) (any, error) {
	b, _ := a.store.board(ev.WorkspaceID, c.Board)
	s, ok := a.skippedGate(ev.WorkspaceID, b, c)
	if !ok {
		return nil, nil
	}
	out, err := a.run(ctx, ev, cmdGateApply, gateApplyArgs{Card: c.ID, Step: s.ID})
	return nil, discard(out, err)
}

func (a *app) openCardSession(ctx context.Context, ev pluginsdk.UIEvent, c Card, mac bool) (any, error) {
	b, _ := a.store.board(ev.WorkspaceID, c.Board)
	run := a.menuRun(ev.WorkspaceID, b, c)
	if run == "" {
		return nil, errNoAgentSession
	}
	return a.openChat(ctx, ev, run, mac)
}

func (a *app) openEntry(ctx context.Context, ev pluginsdk.UIEvent, c Card, entry string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == entry })
	if i < 0 || entries[i].Run == "" || entries[i].Kind != entryRetro {
		return nil, nil
	}
	act, gone := a.transcriptActionFor(entries[i].Run, !mac)
	if gone != "" {
		return nil, errors.New(gone)
	}
	raw, _ := json.Marshal(entries[i].Run)
	ev.Action, ev.Value = act.Action, raw
	return a.openSession(ctx, ev, mac)
}

func jsonValue(raw json.RawMessage, out any) error {
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid_params: %w", err)
	}
	return nil
}
