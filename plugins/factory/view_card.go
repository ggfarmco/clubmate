package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	actionEntry     = "entry"
	actionPost      = "post"
	actionAnswer    = "answer"
	actionAgents    = "agents"
	actionReview    = "review"
	actionPickStep  = "pickStep"
	actionMove      = "move"
	actionSave      = "save"
	actionPriority  = "priority"
	actionCloseForm = "closeForm"
	actionMoveOpen  = "moveOpen"
	actionEditOpen  = "editOpen"
	actionGateApply = "gateApply"
	actionRevert    = "revert"
	actionBringBack = "bringBack"
	actionGiveBack  = "giveBack"
	actionWontDo    = "wontDo"

	formMove     = "move"
	formEdit     = "edit"
	formPriority = "priority"

	entryLayout = "Jan 2 15:04"

	cardTextLines = 6
	repeatedTitle = 80
	postLabel     = "Write to thread"
	postLinesMax  = 12
)

var (
	errUserOnlyAnswerCard = errors.New("only the user answers a card's question")
	errNoCardQuestion     = errors.New("this card asks nothing now")
	errStaleAnswer        = errors.New("stale: this question is answered already or another one is open; the answer was not sent")
	errAnswerText         = fmt.Errorf("invalid_params: text must be 1 to %d characters", maxText)
)

var cardKeys = []string{"g", "f", "t", "shift+2", "d", "e", "s", "p", "r", "o", "y", keyWait, keyAttach, agentsapi.AskKey, keyPR, "cmd+n", "cmd+[", "esc"}

var threadAtKeys = []string{"t", "shift+2", "cmd+[", "esc"}

const (
	cardKeyLine   = "T thread · S move · E edit · Esc back"
	threadKeyLine = "⌘↩ post to thread · Esc close thread"
	gateKey       = "return"
	cardKeyHints  = "T thread · @ mention · ⇧Q ask about your comment · S move to a step · E edit · P priority · D done · W won't do · F moves only · R open review · O open in Agents · Y make this gate apply · H wait for a card · L attach · ⇧L copy link · ⌘N new card or idea · Esc back"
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
	if err := a.still(ctx, ws, c.Board); err != nil {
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
	case pageIdea:
		if b, err := a.ideaBoard(ws, a.form(ws, id).Board); err == nil {
			a.warmBranches(ctx, ws, b.Repo)
		}
		return
	case kindGate:
		a.warmTalk(ctx, ws, id)
		_, _, _, picked, _ := a.gateOf(ws, ref)
		base = cmp.Or(q.Get("card"), picked.ID)
	case pageNeeds:
		base = a.pickedNeedCard(ws)
	case kindJournal:
		a.prepareJournal(ctx, ws, base)
		return
	case kindDoc:
		a.prepareDoc(ctx, ws, id)
		return
	case kindTeam, kindAgent:
		a.warmRuntimes(ctx, ws)
		return
	case kindMove, kindServer:
		a.countPapers(ws, base, false)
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
		if _, shared := a.store.share(ws, c.Board); shared && kind != kindCard {
			a.countPapers(ws, c.Board, false)
		}
	}
}

func (a *app) cardView(ws, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		if b, f, ok := a.joinCardForm(ws, cardPage(ref), base); ok {
			return a.joinCardView(ws, cardPage(ref), b, f, mac)
		}
		if a.people.wasClosed(base) {
			return sdui.Empty(textJoinClosed)
		}
		return sdui.Empty(textGone)
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return sdui.Empty(textGone)
	}
	id := cardNodes(ref)
	a.dropTalkForm(ws, id, c)
	a.dropReview(ws, id, c)
	_, shown := factoryapi.CardOf(cardPage(ref))
	before, _ := strconv.Atoi(q.Get("before"))
	moves := q.Get("moves") != ""
	f := a.waitForm(ws, id, c, q)
	if !mac && f.Kind == formReview {
		f = pageForm{}
	}
	if !mac && isWaitForm(f.Kind) && a.mayWait(c) {
		return a.waitFormView(ws, id, b, c, f)
	}
	if !mac && f.Kind == formAttach && a.mayAttach(c) {
		return a.attachFormView(ws, id, c, f.Attach)
	}
	closing, suggested := a.closingOf(ws, c.ID)
	suggested = suggested && c.State == stateAsksYou
	wait, _, asksInDoc := a.docOnCard(ws, c)
	if from := q.Get(paramAt); from != "" {
		return a.threadView(ws, id, shown, b, c, from, mac)
	}
	op := a.opinionsOf(ws, id, b, c, mac)
	in := a.lineOf(ws, b, c)
	in.Narrow = !mac
	line := firstLine(in)
	body := []sdui.Node{withPhrase(lineNode(id, line, mac, a.showsPast(ws, b, c, shown), op.lineActs(id, c, mac && f.Kind == "")...), a.liveLine(ws, c), mac)}
	if n, ok := a.waitsNode(ws, id, c, q.Get(queryAll) == allBusy, mac); ok {
		body = append(body, n)
	}
	switch {
	case isWaitForm(f.Kind):
		body = append(body, a.waitFormNode(ws, id, b, c, f, mac))
	case f.Kind == formAttach && a.mayAttach(c):
		body = append(body, a.attachForm(ws, id, c, f.Attach, mac))
		fallthrough
	default:
		body = append(body, a.cardWaits(ws, id, b, c, mac)...)
	}
	if n, ok := a.awaitedNode(ws, id, c, q.Get(queryAll) == allWaiters, mac); ok {
		body = append(body, n)
	}
	if n, ok := a.landsLine(b, c); ok {
		body = append(body, n)
	}
	stuck, isStuck := stuckOf(c)
	keys, hints := cardKeysOf(c, suggested), cardHintsOf(c, suggested)
	parent, isPart := a.parentOf(ws, c)

	if isPart {
		keys, hints = a.partPageKeys(ws, parent, c), partKeyHints
	}
	switch {
	case isPart && stuckPart(parent, c):
		body = append(body, a.stuckNode(ws, id, parent, c, mac && f.Kind == ""))
	case suggested:
		body = append(body, a.closeNode(id, c, closing, mac && f.Kind == ""))
	case c.State == stateWontDo && !isPart:
		body = append(body, a.closedNode(ws, b, c, id+"/bringBack"))
	case asksInDoc:
		body = append(body, docBlock(id, wait, mac, mac && f.Kind == ""))
	case a.asksNow(ws, c):
		body = append(body, a.questionNode(ws, id, c, mac, f.Kind == ""))
	case isStuck && !isPart:
		body = append(body, a.stuckBranchNode(id, b, c, stuck, f.Kind != "", mac))
	}
	foot := []sdui.Node{postForm(id, a.postNote(ws, b, c), mac)}
	switch f.Kind {
	case "":
	case formAskRun:
		keys = gateFormKeys
		foot = []sdui.Node{a.askRunForm(ws, id, b, c, f.Step, "", mac)}
	case formDiscuss:
		keys = gateFormKeys
		if r, ok := a.talkGate(ws, c); ok {
			body = append(body, a.discussForm(ws, id, c, r, mac))
		}
	case formWithout:
		foot = append([]sdui.Node{a.cardForm(ws, id, b, c, f)}, foot...)
	case formWait, formWaits, formAttach:
	case formReview:
		if list, ok := a.reviewShown(ws, id, c); ok {
			body = append(body, list.node(id))
		}
	default:
		body = append(body, a.cardForm(ws, id, b, c, f))
	}
	if n, ok := a.decidedNode(ws, id, b, c, mac, f); ok && c.State != stateWaitsForCard {
		body = append(body, n)
	}
	body = append(body, a.prNodes(ws, id, b, c)...)
	body = append(body, a.panels(ws, b, c, op)...)
	if n, ok := a.returnNode(ws, id, b, c, mac); ok {
		body = append(body, n)
	}
	own, ownHints := op.keys(f.Kind), seatHints
	if parts, cut := a.partsNode(ws, id, b, c, q, mac); cut {
		body = append(body, parts.node)
		if len(own) == 0 {
			own, ownHints = parts.keys(f.Kind), partsHints
		}
	}
	rows := a.blocksOf(ws, id, b, c, q.Get(queryAll) == allPlaces, mac)
	if len(rows.stops) > 0 && len(own) == 0 {
		own, ownHints = cardRowKeys, rowsHints
	} else if len(rows.stops) > 0 && !slices.Contains(own, gateKey) {
		own = slices.Concat(own, []string{gateKey})
	}
	if mac && len(own) > 0 && !holdsRows(f.Kind) {
		keys, hints = slices.Concat(own, keys), ownHints+hints
	}
	if f.Kind != formAskRun {
		keys, hints = a.keysForReview(ws, id, c, keys, hints, mac)
	}
	body = slices.Concat(body, rows.documents, rows.decisions, rows.places)
	side, sums := a.sideColumn(ws, id, shown, b, c)
	if mac {
		body = append(body, sdui.AsideFold(id+"/side", "Route, time and spend", sums.Time, sums.Spend))
	} else {
		body = append(body, side...)
	}
	body = append(body, a.textRows(ws, c)...)
	if isPart {
		body = append(body, a.partFacts(ws, parent, c)...)
	}
	body = append(body, a.timelineNode(ws, id, shown, b, c, timelineView{before: before, moves: moves, mac: mac}, op.shown()))
	if mac && (f.Kind == formAskRun || f.Kind == formWithout) {
		foot = append([]sdui.Node{sdui.Divider()}, foot...)
	}
	header := a.cardHeader(ws, id, b, c, suggested, mac)
	inset := func(rows []sdui.Node) sdui.Node {
		return sdui.WithInset(sdui.WithGap(sdui.VStack(rows...), sectionGap), sdui.InsetPage)
	}
	hints = a.cardKeyText(ws, c.ID, hints)
	if r, ok := a.talkGate(ws, c); ok && !f.fills() {
		keys, hints = append(slices.Clone(keys), agentsapi.DiscussKey), talkKeyWord(r)+keySeparator+hints
	}
	if !mac {
		return pageKeys(id, keys, hints, sdui.VStack(header, sdui.Scroll(inset(body)), sdui.VStack(append([]sdui.Node{sdui.Divider()}, foot...)...)))
	}
	if line.Button != "" {
		hints = "⌘B show or hide the session" + keySeparator + hints
	}
	if _, ok := a.waitingGate(ws, c); ok && c.State == stateWaitsForApproval && f.Kind == "" && !slices.Contains(keys, gateKey) {
		keys = append(slices.Clone(keys), gateKey)
	}
	reading := sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetReading)
	main := sdui.VStack(
		sdui.Scroll(sdui.WithInset(sdui.VStack(reading), sdui.InsetPage)),
		sdui.WithInset(sdui.VStack(foot...), sdui.InsetReading),
	)
	return pageKeys(id, keys, hints, sdui.VStack(header, sdui.WithAsideColumn(sdui.Split("horizontal", main, sdui.Scroll(inset(side))))))
}

func (a *app) threadView(ws, id, shown string, b Board, c Card, from string, mac bool) sdui.Node {
	header := a.cardHeader(ws, id, b, c, false, mac)
	body := sdui.WithGap(sdui.VStack(a.timelineNode(ws, id, shown, b, c, timelineView{from: from, mac: mac}, nil)), sectionGap)
	foot := postForm(id, a.postNote(ws, b, c), mac)
	hints := threadAtLine
	if !mac {
		return pageKeys(id, threadAtKeys, hints, sdui.VStack(header, sdui.Scroll(sdui.WithInset(body, sdui.InsetPage)), sdui.VStack(sdui.Divider(), foot)))
	}
	return pageKeys(id, threadAtKeys, hints, sdui.VStack(header, sdui.VStack(
		sdui.Scroll(sdui.WithInset(sdui.VStack(sdui.WithInset(body, sdui.InsetReading)), sdui.InsetPage)),
		sdui.WithInset(sdui.VStack(foot), sdui.InsetReading),
	)))
}

func (a *app) cardHeader(ws, id string, b Board, c Card, suggested, mac bool) sdui.Node {
	var actions []sdui.Node
	parent, isPart := a.parentOf(ws, c)
	meta, own := b.Title, ""
	if isPart {
		meta = "Part of #" + cardNo(parent)
		own = meta
	}
	if label, ok := a.reviewLabel(ws, c, "Review", mac); ok {
		actions = append(actions, reviewButton(id, label, mac && a.form(ws, id).Kind == formReview))
	}
	if !isPart {
		actions = append(actions, sdui.WithAction(sdui.Button(id+"/moveOpen", "Move", "arrow.right"), actionMoveOpen))
	}
	if !isPart && !suggested && !closed(c.State) {
		actions = append(actions, sdui.WithAction(sdui.Button(id+"/wontDo", "Won't do", iconClose), actionWontDo))
	}
	actions = append(actions, sdui.WithAction(sdui.Button(id+"/editOpen", "Edit", "pencil"), actionEditOpen))
	if a.mayWait(c) {
		actions = append(actions, sdui.WithOverflow(sdui.WithHint(sdui.WithAction(sdui.Button(id+"/waitOpen", labelWait, "clock"), actionWaitOpen), keyWait)))
	}
	actions = append(actions, a.attachButtons(id, c)...)
	_, forYou := a.landedForYou(ws, b, c)
	if !isPart && checkRevertable(c) == nil && !forYou {
		actions = append(actions, a.revertButton(ws, id, b, c))
	}
	if mac {
		return sdui.Header(cardTitle(c), sdui.HeaderProps{Meta: own, Large: true, TitleLines: 2, KeysIn: &sdui.HeaderKeysIn{Form: id + "/post", Keys: threadKeyLine + keysSuffix}}, actions...)
	}
	for i := range actions {
		actions[i] = sdui.WithOverflow(actions[i])
	}
	return sdui.WithInline(sdui.Header(cardTitle(c), sdui.HeaderProps{Meta: meta, Large: true}, actions...))
}

func (a *app) currentRun(ws string, c Card) (string, bool) {
	if c.Where != "" && c.Where != whereLocal {
		return "", false
	}
	cl, ok := a.store.claim(ws, c.ID)
	if !ok || cl.Run == "" {
		return "", false
	}
	_, linked := a.exec.TranscriptLink(cl.Run)
	return cl.Run, linked
}

func (a *app) opens(ws string, b Board, c Card, session string) bool {
	return session != "" && slices.ContainsFunc(a.spendSessions(ws, b, c), func(s spendSession) bool { return s.Session == session && !s.Gone })
}

func (a *app) showsPast(ws string, b Board, c Card, session string) bool {
	now, ok := a.exec.CardSession(c.ID)
	return a.opens(ws, b, c, session) && !(ok && now.Session == session)
}

func (a *app) hasWorktree(card string) bool {
	if a.reviewTree == nil {
		return false
	}
	_, ok := a.reviewTree(card)
	return ok
}

func (a *app) questionNode(ws, id string, c Card, mac, free bool) sdui.Node {
	q, ok := a.cardQuestion(ws, c.ID)
	if a.watches() {
		return a.askedNode(c, q)
	}
	if !ok {
		move := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/answer/move", "Move", "arrow.right"), actionMoveOpen), sdui.VariantPrimary)
		return sdui.WithGap(sdui.VStack(sdui.Markdown(cmp.Or(c.Ask, "This step waits for you")), sdui.HStack(move)), answerGap)
	}
	_, linked := a.exec.TranscriptLink(q.Run)
	return questionView{id: answerForm(id, q.asked()), rows: q.rowPrefix(), ask: cmp.Or(q.Ask, c.Ask), form: q.Form, linked: linked, doc: linked && q.asksInDoc(), mac: mac, keys: mac && free && (q.ExecRequest == "" || q.onCard())}.node()
}

func (a *app) askedNode(c Card, q Request) sdui.Node {
	ask := a.askWords(cmp.Or(q.Ask, c.Ask))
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

func postForm(id, note string, mac bool) sdui.Node {
	field := sdui.WithLines(sdui.TextField(id+"/post/text", "", postLabel+"…"), 2)
	send := sdui.WithForm(sdui.WithAction(sdui.Button(id+"/post/send", "Post to thread", ""), actionPost))
	if !mac {
		return sdui.WithAction(sdui.Form(id+"/post", sdui.MutedText(note), field, send), actionPost)
	}
	send = sdui.WithShortcut(sdui.WithVariant(send, sdui.VariantPrimary), sendKey)
	return sdui.WithFolded(sdui.WithAction(sdui.Form(id+"/post", field, sdui.HStack(send)), actionPost), sdui.FormFold{Label: postLabel, Key: "t", Title: "Thread", Note: note, Close: "Close"})
}

type sideSums struct {
	Time  string
	Spend string
}

func (a *app) sideColumn(ws, id, shown string, b Board, c Card) ([]sdui.Node, sideSums) {
	tm := a.timesOf(ws, b, c)
	spend := a.spendOf(ws, b, c, tm)
	route := []sdui.Node{sdui.WithStepOpen(sdui.WithStepTimes(sdui.RouteTable(id+routeSuffix, "Route", spend.columns(), a.routeSteps(ws, shown, b, c, tm, spend)), actionStepTimes), actionStepOpen)}
	if _, ok := a.skippedGate(ws, b, c); ok {
		route = append(route, sdui.WithAction(sdui.Button(id+"/gateApply", "Make this gate apply", "checkmark.seal"), actionGateApply))
	}
	if note := a.cardNote(ws, c); note != "" {
		route = append(route, sdui.MutedText(note))
	}
	rows, sums := []sdui.Node{section(route...)}, sideSums{}
	if n, ok := a.waiter().timeBar(id, tm); ok {
		rows, sums.Time = append(rows, n), totalWords(tm)
	}
	if !a.watches() && (len(tm.Visits) > 0 || len(spend.Steps) > 0) {
		rows = append(rows, spendBar(id, b, c, spend))
	}
	if spend.Known {
		sums.Spend = spend.cost() + atRates
	}
	return rows, sums
}

func (a *app) textRows(ws string, c Card) []sdui.Node {
	var rows []sdui.Node
	if text := strings.TrimSpace(c.Text); text != "" && (text != strings.TrimSpace(c.Title) || len([]rune(text)) > repeatedTitle) {
		rows = append(rows, section(sdui.StrongText("Card"), sdui.WithLines(a.prose(ws, c, c.Text), cardTextLines)))
	}
	if c.AcceptWhen != "" {
		rows = append(rows, section(sdui.StrongText("Accept when"), sdui.WithLines(a.prose(ws, c, c.AcceptWhen), cardTextLines)))
	}
	return rows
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

type timelineView struct {
	before int
	moves  bool
	from   string
	mac    bool
}

func (a *app) entriesShown(ws string, c Card, v timelineView) (entries []Entry, start int, more bool) {
	total := a.tl.count(ws, c.ID)
	if v.from == "" {
		entries = a.tl.list(ws, c.ID, v.before, timelineChunk)
		if v.before > 0 {
			total = min(v.before, total)
		}
		return entries, total - len(entries), false
	}
	all := a.tl.list(ws, c.ID, 0, total)
	asked, isQuestion := a.store.request(ws, v.from)
	isQuestion = isQuestion && asked.Card == c.ID && asked.Kind == requestQuestion
	start = slices.IndexFunc(all, func(e Entry) bool {
		return e.ID == v.from || isQuestion && !e.At.Before(asked.Created)
	})
	if start < 0 {
		start = len(all)
	}
	for start > 0 && start < len(all) && !isQuestion && quietEntry(all[start]) {
		start--
	}
	entries = all[start:min(start+timelineChunk, len(all))]
	more = start+len(entries) < len(all)
	if isQuestion {
		entries = append([]Entry{{ID: asked.ID, At: asked.Created, By: asked.From, Kind: entryQuestion, Step: asked.Step, Text: asked.Ask}}, entries...)
	}
	return entries, start, more
}

func (a *app) timelineNode(ws, id, shown string, b Board, c Card, v timelineView, councils []string) sdui.Node {
	entries, start, more := a.entriesShown(ws, c, v)
	moves := v.moves
	title := "Timeline"
	if moves {
		title = "Timeline · moves only"
	}
	nodes := []sdui.Node{sdui.StrongText(title)}
	var items []sdui.Item
	lists := 0
	picked := ""
	if v.mac && v.from != "" && len(entries) > 0 {
		picked = entries[0].ID
	}
	flush := func() {
		if len(items) == 0 {
			return
		}
		list := sdui.WithAction(sdui.List(listOf(id+"/timeline", lists), items, ""), actionEntry)
		if picked != "" {
			list = list.WithKeyCursor()
			if slices.ContainsFunc(items, func(it sdui.Item) bool { return it.ID == picked }) {
				list = list.WithFocus(picked)
			}
		}
		nodes = append(nodes, list)
		lists++
		items = nil
	}
	if start > 0 {
		earlier := factoryapi.WithSession(cardPage(c.ID)+"?before="+strconv.Itoa(start), shown)
		items = append(items, sdui.Item{ID: earlier, Label: "Show earlier", Icon: "arrow.up", Activity: pageActivity(earlier)})
	}
	day, lines := "", a.postLines(ws, id, b, c)
	for i, e := range entries {
		if moves && e.Kind != entryMove || quietEntry(e) || !moves && i > 0 && returnPair(entries[i-1], e) {
			continue
		}
		if s := a.daySection(e); s.Label != day {
			day = s.Label
			items = append(items, s)
		}
		if councilMark(e) {
			items = append(items, a.councilRows(ws, id, b, c, e, councils)...)
			continue
		}
		row := a.eventRow(ws, b, e)
		if e.Kind == entryQuestion {
			row.Tone = ""
		}
		if e.Kind != entryPost {
			items = append(items, row)
			if chat, ok := a.chatButton(id, e.Run, v.mac); ok && talkEnded(e) {
				flush()
				nodes = append(nodes, sdui.WithInset(sdui.HStack(chat), sdui.InsetEvent))
			}
			continue
		}
		long := false
		if len([]rune(e.Text)) <= timelinePostLen && !blockMark.MatchString(e.Text) && len(a.numbersIn(ws, c, e.Text)) == 0 {
			row = wholePost(row, e.Text)
		} else {
			long = true
			row = wholePost(row, "")
		}
		line, told := lines.of(e)
		if told {
			row = line.under(row)
		}
		items = append(items, row)
		if long {
			flush()
			nodes = append(nodes, sdui.WithLines(a.prose(ws, c, e.Text), postLinesMax))
		}
		if n, ok := lines.buttons(id, e, line); ok {
			flush()
			nodes = append(nodes, n)
		}
	}
	if more {
		later := factoryapi.WithSession(cardPage(c.ID)+"?"+paramAt+"="+entries[len(entries)-1].ID, shown)
		items = append(items, sdui.Item{ID: later, Label: "Show later", Icon: "arrow.down", Activity: pageActivity(later)})
	}
	flush()
	if len(nodes) == 1 {
		nodes = append(nodes, sdui.MutedText("Nothing in the thread yet"))
	}
	return section(nodes...)
}

func (a *app) cardForm(ws, id string, b Board, c Card, f pageForm) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	switch f.Kind {
	case formMove:
		var items []sdui.Item
		for _, stepID := range routeOrder(b) {
			if stepID == c.Step {
				continue
			}
			s, _ := stepOf(b, stepID)
			items = append(items, sdui.Item{ID: stepID, Label: roleTitle(b, s)})
		}
		pick := cmp.Or(f.Step, firstID(items))
		list := sdui.WithAction(sdui.List(id+"/form/steps", items, "").WithFocus(pick), actionPickStep)
		why := sdui.TextField(id+"/form/why", "", "Why (optional)")
		move := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/move", "Move", ""), actionMove), sdui.VariantPrimary), "cmd+return"))
		rows := []sdui.Node{sdui.StrongText("Move to a step"), sdui.MutedText("A move past a gate is recorded as skipped by hand."), list}
		if warn, ok := a.stopWarning(ws, b, c, pick); ok {
			rows = append(rows, warn)
		}
		return sdui.WithAction(sdui.Form(id+"/form", append(rows, why, sdui.WithGap(sdui.HStack(move, cancel), buttonGap))...), actionMove)
	case formStop:
		stop := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/stop", "Stop and close", ""), actionStopClose), sdui.VariantPrimary)
		return sdui.Form(id+"/form", sdui.StrongText("Stop work on #"+cardNo(c)+"?"), sdui.WithGap(sdui.HStack(sdui.WithVariant(cancel, sdui.VariantGhost), stop), buttonGap))
	case formLeaveOut:
		parent, _ := a.parentOf(ws, c)
		return leaveForm(id, parent, c)
	case formEdit:
		title := sdui.TextField(id+"/form/title", c.Title, "Title")
		text := sdui.WithLines(sdui.TextField(id+"/form/text", c.Text, "Text"), 6)
		save := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary), "cmd+return"))
		rows := append([]sdui.Node{title, text}, a.editRows(ws, id, b, c, f.Branch)...)
		if f.BranchFirst {
			rows = append(a.editRows(ws, id, b, c, f.Branch), title, text)
		}
		return sdui.WithAction(sdui.Form(id+"/form", append(rows, sdui.WithGap(sdui.HStack(save, cancel), buttonGap))...), actionSave)
	case formWithout:
		return a.withoutForm(id, b, c, f.Step)
	case formPriority:
		items := []sdui.Item{{ID: "0", Label: "No priority"}, {ID: "1", Label: "Low"}, {ID: "2", Label: "Normal"}, {ID: "3", Label: "High"}}
		list := sdui.WithAction(sdui.List(id+"/form/priority", items, "").WithFocus(strconv.Itoa(c.Priority)), actionPriority)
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
	ws := ev.WorkspaceID
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return nil, errCardNotFound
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
	case sdui.OnSelect:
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
	case actionDecided, actionMoreRows, actionShowThread:
		return a.blocksAct(ctx, ev, id, c, mac)
	case actionVoteDecide:
		return a.show(ctx, ws, gatePage(c.Board, c.Step, c.ID), mac)
	case actionWithout:
		return nil, a.withoutNow(ctx, ev, id, c)
	case actionTryAgain:
		return nil, a.tryAgain(ctx, ev, c)
	case actionLeaveOut:
		return nil, a.closeAfter(ws, id, a.leaveOut(ctx, ev, c))
	case actionEntry:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(value, kindCard+":") {
			return a.show(ctx, ws, value, mac)
		}
		if council, ok := strings.CutPrefix(value, saidPrefix); ok {
			a.toggleSaid(ws, id, council)
			return nil, nil
		}
		if e, ok := a.postOf(ws, c.ID, value); ok && isUserAddress(e.By) {
			a.toggleEntry(ws, id, value)
			return nil, nil
		}
		return a.openEntry(ctx, ev, c, value, mac)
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
	case actionToGate:
		return a.show(ctx, ws, a.cardTarget(ws, c.ID), mac)
	case actionBringBack:
		return nil, a.setWontDo(ctx, ev, c.ID, false)
	case actionWontDo:
		return nil, a.wontDoPressed(ctx, ev, id, c)
	case actionStopClose:
		return nil, a.closeAfter(ws, id, a.setWontDo(ctx, ev, c.ID, true))
	case actionClose, actionKeep:
		return nil, a.answerClosing(ctx, ev)
	case actionNoteOnly:
		return nil, nil
	case actionMoveOpen:
		a.setForm(ws, id, pageForm{Kind: formMove})
		return nil, nil
	case actionEditOpen, actionChooseBranch:
		return nil, a.openEdit(ctx, ws, id, c, ev.Action == actionChooseBranch, mac)
	case actionBranch:
		value, err := choiceValue(ev.Value)
		f := a.form(ws, id)
		b, ok := a.store.board(ws, c.Board)
		if err != nil || !ok || f.Kind != formEdit {
			return nil, err
		}
		field, _ := a.cardField(ws, id, b)
		return nil, a.pickBranch(ctx, ws, id, f, field, value, mac)
	case actionBranchesOpen:
		return a.showBranches(ctx, ws, c.Board, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
		return nil, nil
	case actionPickStep:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formMove, Step: step})
		return nil, nil
	case actionMove:
		b, _ := a.store.board(ws, c.Board)
		step := cmp.Or(a.form(ws, id).Step, firstOther(routeOrder(b), c.Step))
		_, err := a.run(ctx, ev, cmdid.FactoryMove, moveArgs{Card: c.ID, Step: step, Why: fields[id+"/form/why"]})
		return nil, a.closeAfter(ws, id, err)
	case actionSave:
		return nil, a.saveEdit(ctx, ev, id, c, fields, mac)
	case actionPriority:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		p, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("invalid_params: priority %q", value)
		}
		_, err = a.run(ctx, ev, cmdid.FactoryCardSet, cardSetArgs{Card: c.ID, Priority: &p})
		return nil, a.closeAfter(ws, id, err)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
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

func firstOther(order []string, step string) string {
	for _, s := range order {
		if s != step {
			return s
		}
	}
	return ""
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
	page, _ := eventPage(ev)
	if handled, err := a.reviewListKey(ctx, ev, id, c, combo, mac); handled {
		return nil, err
	}
	if mac && slices.Contains(cardRowKeys, combo) {
		if out, handled, err := a.rowKey(ctx, ev, id, c, q, combo); handled {
			return out, err
		}
	}
	if out, handled, err := a.opinionsKey(ctx, ev, id, c, combo, mac); handled {
		return out, err
	}
	if out, handled, err := a.partsKey(ctx, ev, id, c, q, combo, mac); handled {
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
	case "f":
		target := cardPage(c.ID)
		if len(q["moves"]) == 0 {
			target += "?moves=1"
		}
		_, shown := factoryapi.CardOf(page)
		return a.show(ctx, ws, factoryapi.WithSession(target, shown), mac)
	case "t", "shift+2":
		if mac && a.uiHost != nil {
			return nil, a.uiHost.FocusNode(ctx, ws, factorySection, viewSlot(page), id+"/post/text")
		}
		return nil, nil
	case "d":
		b, _ := a.store.board(ws, c.Board)
		done := ""
		for _, s := range b.Steps {
			if s.Column == columnOf(b, columnDone) {
				done = s.ID
			}
		}
		if done == "" {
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
		a.setForm(ws, id, pageForm{Kind: formMove})
	case "e":
		return nil, a.openEdit(ctx, ws, id, c, false, mac)
	case "p":
		a.setForm(ws, id, pageForm{Kind: formPriority})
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
		if c.State != stateWaitsForApproval {
			return nil, nil
		}
		return a.show(ctx, ws, a.cardTarget(ws, c.ID), mac)
	case "y":
		return a.gateApply(ctx, ev, c)
	case agentsapi.DiscussKey:
		return a.discussAct(ctx, ev, id, c, actionDiscussOpen, mac)
	case agentsapi.AskKey:
		b, _ := a.store.board(ws, c.Board)
		return a.askKey(ctx, ev, id, b, c, "")
	case "cmd+n":
		return a.show(ctx, ws, pageIdea, mac)
	case "esc", "cmd+[":
		if kind := a.form(ws, id).Kind; combo == "esc" && (kind == formStop || kind == formAskRun || kind == formDiscuss) {
			a.setForm(ws, id, pageForm{})
			return nil, nil
		}
		if !mac {
			return nil, nil
		}
		if combo == "esc" && a.form(ws, id).Kind != "" {
			a.setForm(ws, id, pageForm{})
			return nil, a.focusKeys(ctx, ws, id)
		}
		return a.goBack(ctx, ws, id)
	}
	return nil, nil
}

func (a *app) takeBack(ctx context.Context, ev pluginsdk.UIEvent, c Card) (any, error) {
	if _, ok := a.finalYes(ev.WorkspaceID, c); !ok {
		return nil, nil
	}
	return nil, discard(a.run(ctx, ev, cmdid.FactoryGiveBack, cardArgs{Card: c.ID}))
}

func (a *app) cardKeyText(ws, card, line string) string {
	c, ok := a.store.card(ws, card)
	if !ok {
		return line
	}
	if c.PR != nil && (c.ballot == nil || !c.live(c.ballot)) {
		line = "V open on " + c.PR.words().Host + keySeparator + line
	}
	if backsPR(c) {
		line = "B send back" + keySeparator + line
	}
	if _, ok := a.finalYes(ws, c); ok {
		line = takeBackKey + keySeparator + line
	}
	return line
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
	run, ok := a.sessionRun(ev.WorkspaceID, c)
	if s, shown := a.exec.CardSession(c.ID); shown && s.Run != "" {
		run, ok = s.Run, true
	}
	if !ok {
		return nil, errors.New("this card has no session on this Mac")
	}
	raw, _ := json.Marshal(run)
	ev.Action, ev.Value = actionRevealSession, raw
	return a.openSession(ctx, ev, mac)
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
