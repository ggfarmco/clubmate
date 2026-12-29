package main

import (
	"cmp"
	"context"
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
)

const (
	actionOpenCard   = "openCard"
	actionAutomation = "automation"
	actionNewCard    = "newCard"
	maxColumnCards   = 100
	clockLayout      = "15:04"
	newBoardPage     = kindHowto + ":new"
	pageStuck        = pageNeeds + "?" + atParam + "=" + columnBlocked

	formPick = "pick"
	atParam  = "at"

	labelAnswer  = "Answer"
	labelApprove = "Open to approve"
	labelOpen    = "Open"
	nameNewCard  = "New card"
	titleNoCards = "No cards yet"
	badgeWatched = "You watch this board"
	wordWorking  = "working"
	iconNeeds    = "tray"
	iconStuck    = "exclamationmark.triangle"
)

var errUserOnlyOpen = errors.New("only the user opens a session from the Factory")

func (a *app) homeTree(ws string) sdui.Node {
	needs, stuck := a.needList(ws), a.stuckCards(ws)
	var items []sdui.Item
	if len(a.store.boards(ws)) > 0 {
		items = append(items, sdui.Item{ID: pageIdea, Label: nameNewCard, Icon: "plus", Activity: pageActivity(pageIdea), PhoneOnly: true})
	}
	items = append(items, sdui.Item{ID: pageNeeds, Label: nameNeeds, Detail: countText(len(needs)), Icon: iconNeeds, Tone: needsTone(len(needs)), Activity: pageActivity(pageNeeds)})
	if len(stuck) > 0 {
		items = append(items, sdui.Item{ID: pageStuck, Label: wordStuck, Detail: countText(len(stuck)), Icon: iconStuck, Tone: toneDanger, Activity: pageActivity(pageStuck)})
	}
	if row, ok := a.dayRow(ws); ok {
		items = append(items, row)
	}
	items = append(items, a.boardRows(ws)...)
	list := sdui.WithPickLocal(sdui.List("pages", items, "").WithFilter("Filter cards", 0))
	list = list.WithMarked(a.sidebarMark(ws)).WithPhoneItems(a.phoneRows(ws, items))
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routePage, map[string]any{pageParam: sdui.X("item.id")}, nil)}
	return list
}

func (a *app) phoneRows(ws string, items []sdui.Item) []sdui.PhoneItem {
	if len(a.store.boards(ws)) == 0 {
		return nil
	}
	var out, boards, more []sdui.PhoneItem
	for _, it := range items {
		row := sdui.PhoneItem{ID: it.ID, Label: it.Label, Detail: it.Detail, Icon: it.Icon, Faint: it.Faint}
		kind, ref := pageOf(it.ID)
		switch {
		case it.ID == newBoardPage || kind == pageLink:
			more = append(more, row)
		case kind == kindBoard:
			row.Detail = cmp.Or(it.Caption, a.workingText(ws, ref))
			boards = append(boards, row)
		case kind == pageNeeds || kind == kindDay:
			out = append(out, row)
		}
	}
	out = append(out, sdui.PhoneItem{ID: "phone/boards", Label: "Boards", Section: true})
	return slices.Concat(out, boards, more)
}

func (a *app) workingText(ws, board string) string {
	n := 0
	for _, c := range a.withParts(ws, a.store.cards(ws, board), nil) {
		if a.atWork(ws, c) {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + " working"
}

type stuckOne struct {
	Board    Board
	Card, On Card
	Since    time.Time
}

func (a *app) stuckCards(ws string) []stuckOne {
	var out []stuckOne
	for _, b := range a.runningBoards(ws) {
		for _, c := range a.store.cards(ws, b.ID) {
			if !a.stuckCard(ws, b, c) {
				continue
			}
			_, on := a.stuckOn(ws, b, c)
			out = append(out, stuckOne{Board: b, Card: c, On: on, Since: on.Stopped})
		}
	}
	slices.SortStableFunc(out, func(x, y stuckOne) int {
		return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.Card.Number, y.Card.Number))
	})
	return out
}

func (a *app) stuckReason(ws string, b Board, c Card) string {
	on, stuck := a.stuckOn(ws, b, c)
	words := a.stateWords(ws, on, stuck)
	reason := capital(cmp.Or(words.Stuck, words.line()))
	if stuck.ID != c.ID {
		return cardNo(stuck) + keySeparator + reason
	}
	return reason
}

func (a *app) stuckOn(ws string, b Board, c Card) (Board, Card) {
	if c.State == stateParts {
		if bad := a.swarmOf(ws, b, c).Bad; bad != nil {
			return partBoard(b, c), *bad
		}
	}
	return b, c
}

func (a *app) needAction(ws string, c Card) (word, icon string) {
	q, expert := a.expertAsks(ws, c)
	switch {
	case expert, c.State == stateAsksYou:
		if _, closing := a.closingOf(ws, c.ID); closing {
			return labelDecide, iconClose
		}
		if asked, ok := a.cardQuestion(ws, c.ID); !expert && !ok {
			return labelOpen, "arrow.right"
		} else if !expert {
			q = asked
		}
		if q.Doc != nil && q.Doc.State != agentsapi.AskWaitWaits {
			return labelOpen, "questionmark.bubble"
		}
		return labelAnswer, "questionmark.bubble"
	case c.State == stateWaitsForApproval:
		if _, ok := a.openTalkOf(ws, c); ok {
			return agentsapi.TalkRowWord, agentsapi.TalkIcon
		}
		if _, ok := a.cardGate(ws, c); !ok {
			return labelOpen, "arrow.right"
		}
		return labelDecide, "checkmark.seal"
	case c.State == statePRClosed:
		return labelOpen, iconPR
	}
	if _, ok := a.givenBackGate(ws, c); ok {
		return labelDecide, "checkmark.seal"
	}
	return labelOpen, "exclamationmark.circle"
}

func (a *app) boardNeedCount(ws string, cards []Card, board string) int {
	return a.boardNeeds(ws, cards, board) + len(a.waitingJoins(ws, board))
}

func countText(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func needsTone(n int) string {
	if n == 0 {
		return ""
	}
	return "warning"
}

func (a *app) cardTarget(ws, card string) string {
	if _, v := a.watchedCard(ws, card); v != nil {
		return v.cardTarget(ws, card)
	}
	c, ok := a.store.card(ws, card)
	if ok {
		b, _ := a.store.board(ws, c.Board)
		if page, waits := a.cardGate(ws, c); waits && !a.stuckCard(ws, b, c) {
			return page
		}
	}
	if !ok {
		if board, _, ok := a.joinByNeed(ws, card); ok {
			return joinPage(board, card)
		}
	}
	return cardPage(card)
}

func (a *app) cardGate(ws string, c Card) (string, bool) {
	if c.State == stateWaitsForApproval {
		b, _ := a.store.board(ws, c.Board)
		return gatePage(c.Board, c.Step, c.ID), hasGate(b, c.Step)
	}
	r, ok := a.givenBackGate(ws, c)
	return gatePage(c.Board, r.Step, c.ID), ok
}

func (a *app) boardView(ws, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	cards := a.store.cards(ws, b.ID)
	id := boardPage(b.ID)
	keys := boardActions(boardKeyFacts{Board: b.ID, Neighbors: len(a.store.boards(ws)) > 1})
	stopped := a.stoppedHere(ws, b.ID)
	reads := stopped || a.watches()
	var props sdui.HeaderProps
	if a.watches() {
		props.Badges = []sdui.HeaderBadge{{Text: badgeWatched}}
	}
	actions := a.serverLink(ws, b.ID)
	if !mac && !reads {
		add := sdui.WithAction(sdui.Button(id+"/new", nameNewCard, "plus"), actionNewCard)
		actions = append([]sdui.Node{sdui.WithIconOnly(add)}, actions...)
	}
	top := a.boardHeader(ws, id, b, props, actions...)
	if row := a.unreadRow(id, cards); len(row) > 0 && !stopped {
		top = append(top, sdui.WithInset(sdui.VStack(row...), sdui.InsetPage))
	}
	columns := a.boardColumns(ws, b, cards)
	if !slices.ContainsFunc(columns, func(c sdui.BoardColumn) bool { return c.Count > 0 }) {
		return pageKeys(id, keys, sdui.VStack(append(top, emptyBoard(id, reads))...))
	}
	board := boardNode(b, columns)
	if !reads {
		board = startAt(board, b, q.Get(atParam))
	}
	return pageKeys(id, keys, sdui.VStack(append(top, board)...))
}

func emptyBoard(id string, reads bool) sdui.Node {
	if reads {
		return sdui.EmptyState("The cards of this board show here.", sdui.EmptyProps{Title: titleNoCards, Center: true})
	}
	add := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/first", nameNewCard, "plus"), actionNewCard), sdui.VariantPrimary)
	return sdui.EmptyState("Write an idea or a task. The Analyst reads it and picks the steps it needs.", sdui.EmptyProps{Title: titleNoCards, Action: &add, Center: true})
}

func startAt(n sdui.Node, b Board, at string) sdui.Node {
	i := slices.IndexFunc(b.Columns, func(c Column) bool { return at == columnBlocked && c.Kind == columnBlocked })
	if i < 0 {
		return n
	}
	n.ID += "/" + at
	return sdui.WithBoardStart(n, "", b.Columns[i].ID)
}

func (a *app) automationLimit(ws string, b Board) string {
	if n, ok := a.store.autoSeen(ws, b.ID, a.now().Format(time.DateOnly)); ok && b.Automation.On {
		return fmt.Sprintf("%d of %d today", n, b.Automation.PerDay)
	}
	return fmt.Sprintf("up to %d a day", b.Automation.PerDay)
}

func (a *app) automationLine(ws string, b Board) string {
	if !b.Automation.On {
		return "does not accept cards from automation"
	}
	return "accepts cards from automation · " + a.automationLimit(ws, b)
}

func columnNodeKind(kind string) string {
	switch kind {
	case columnProgress:
		return "inProgress"
	case columnMerge:
		return "waiting"
	}
	return kind
}

func (a *app) boardColumns(ws string, b Board, cards []Card) []sdui.BoardColumn {
	var columns []sdui.BoardColumn
	byColumn := map[string][]Card{}
	for _, c := range cards {
		column := a.columnFor(ws, c, b)
		byColumn[column] = append(byColumn[column], c)
	}
	for _, col := range b.Columns {
		if col.Kind == columnArchive {
			continue
		}
		in := byColumn[col.ID]
		if col.Kind == columnNeedsYou && a.watches() && len(in) == 0 {
			continue
		}
		if col.Kind == columnNeedsYou {
			since := a.needTimes(ws, in)
			slices.SortStableFunc(in, func(x, y Card) int {
				return cmp.Or(since[x.ID].Compare(since[y.ID]), cmp.Compare(x.Number, y.Number))
			})
		}
		bc := sdui.BoardColumn{ID: col.ID, Title: columnTitle(col), Kind: columnNodeKind(col.Kind), Count: len(in), Rail: len(in) == 0}
		switch col.Kind {
		case columnMerge:
			bc.Rail = !slices.ContainsFunc(in, holdsPR)
			bc.Groups, in = mergeColumn(in)
			bc.Note, bc.NoteTone = a.unreadLine(in)
		case columnDone:
			bc.Rail = true
		case columnBlocked:
			bc.Groups, in = a.blockedColumn(ws, b, in)
		}
		for i, c := range in {
			if i == maxColumnCards {
				bc.More = len(in) - maxColumnCards
				break
			}
			card := a.boardCard(ws, b, c, col.Kind == columnProgress)
			if col.Kind == columnMerge && len(bc.Groups) > 0 {
				card.Group = mergeGroup(c)
			}
			if col.Kind == columnBlocked && len(bc.Groups) > 0 {
				card.Group = a.blockedGroup(ws, b, c)
			}
			bc.Cards = append(bc.Cards, card)
		}
		columns = append(columns, bc)
	}
	return columns
}

func boardNode(b Board, columns []sdui.BoardColumn) sdui.Node {
	n := sdui.Board(b.ID+"/board", columns)
	n.Props = map[string]any{"action": actionOpenCard}
	return n
}

func (a *app) needTimes(ws string, cards []Card) map[string]time.Time {
	since := make(map[string]time.Time, len(cards))
	for _, c := range cards {
		since[c.ID] = a.needSince(ws, c)
	}
	return since
}

func (a *app) needSince(ws string, c Card) time.Time {
	if asks, ok := a.askingPart(ws, c); ok {
		c = asks
	}
	if r, ok := a.waitingRequest(ws, c); ok {
		return r.Created
	}
	return c.Updated
}

func roleTitle(b Board, s Step) string {
	if r, ok := roleOf(b, s.Role); ok {
		return r.Title
	}
	return cmp.Or(s.Title, s.ID)
}

func (a *app) boardCard(ws string, b Board, c Card, inProgress bool) sdui.BoardCard {
	state := a.stateWords(ws, b, c)
	words := state
	if inProgress {
		words = a.stepWords(ws, b, c, state)
	}
	phrase, marks, lands, where, source := a.liveLine(ws, c), a.cardMarks(c), a.landNote(b, c), cardPlace(c), a.cardSource(ws, c)
	bc := sdui.BoardCard{
		ID:       c.ID,
		Number:   c.Number,
		Title:    c.Title,
		State:    words.tile(),
		Tone:     words.Tone,
		Who:      words.Who,
		Doing:    words.Doing,
		Activity: pageActivity(a.cardTarget(ws, c.ID)),
	}
	bc.Marks, bc.Note, bc.Live = tileExtra(words.Reason, phrase, marks, lands, where)
	if words.Reason == "" {
		bc.Dots, bc.Place = tilePlace(b, c)
	}
	n, asks, needs := a.tileNeed(ws, b, c)
	switch {
	case needs:
		bc.Ask, bc.Fallback = n.Question, a.fallbackOf(ws, asks)
		bc.By, bc.Rule = a.needWords(ws, asks, n)
		bc.Tone = cmp.Or(bc.Tone, a.alert(toneWarning))
		if !a.watches() {
			bc.Act, _ = a.needAction(ws, asks)
		}
	case a.stuckCard(ws, b, c):
		bc.Stuck = a.stuckReason(ws, b, c)
	}
	said := tileSays(bc, words.line())
	bc.Help = tileHelp(slices.Concat(said, []string{phrase, placeLine(b, c, said[1:]), strings.Join(marks, keySeparator), lands, where, source, bc.Act})...)
	return bc
}

func (a *app) tileNeed(ws string, b Board, c Card) (n Need, asks Card, ok bool) {
	if part, ok := a.askingPart(ws, c); ok {
		b, c = partBoard(b, c), part
	}
	n, ok = a.needOf(ws, b, c)
	return n, c, ok && !n.Held
}

func (a *app) needWords(ws string, c Card, n Need) (by, rule string) {
	words, _ := a.cardWords(ws, c)
	rule = cmp.Or(n.Wait, words.stands())
	if rule == "" && a.watches() {
		rule = a.onlyDecide()
	}
	if _, closing := a.closeAsk(ws, c); closing {
		return a.asker(ws, c) + " suggests closing", rule
	}
	if n.Kind == agentsapi.DecideQuestion {
		by = a.asker(ws, c) + " asks"
	}
	return by, rule
}

func (a *app) asker(ws string, c Card) string {
	q, ok := a.cardQuestion(ws, c.ID)
	if who := c.expertOf(q.Run); ok && who != "" {
		return who
	}
	b, _ := a.store.board(ws, c.Board)
	s, _ := stepOf(b, a.stepOfRun(ws, c, q.Run))
	return roleTitle(b, s)
}

func (a *app) stepWords(ws string, b Board, c Card, words stateWords) stateWords {
	step := stepNames(b, routeOrder(b))[c.Step]
	s, _ := stepOf(b, c.Step)
	switch {
	case step == "" || words.Tone != "" || words.Reason != "" || words.Whole != "":
	case words.Plain != "" && (c.State == stateParts || c.assembled(b)):
		words.Who, words.Doing, words.Plain = step, words.Plain, ""
	case words.Who == roleTitle(b, s):
		words.Who = step
		if cl, ok := a.store.claim(ws, c.ID); ok && c.State == stateWorking && words.Doing == wordWorking {
			words.Doing = a.whoName(ws, cl.Agent)
		}
	}
	return words
}

type stateWords struct{ Who, Doing, Reason, Short, Stuck, Plain, Whole, Tone string }

func (w stateWords) line() string {
	if w.Whole != "" {
		return w.Whole
	}
	if w.Who != "" {
		return w.Who + keySeparator + w.Doing
	}
	return cmp.Or(w.Doing, w.Reason, w.Plain)
}

func (w stateWords) tile() string { return cmp.Or(w.Short, w.line()) }

func (a *app) stateLine(ws string, b Board, c Card) (string, string) {
	words := a.stateWords(ws, b, c)
	return words.line(), words.Tone
}

func (a *app) stateWords(ws string, b Board, c Card) stateWords {
	if words, ok := a.prWords(b, c); ok {
		return words
	}
	if c.Part == nil {
		if words := a.partsWords(ws, b, c); words != nil {
			return *words
		}
	}
	s, _ := stepOf(b, c.Step)
	role := roleTitle(b, s)
	if w, run, ok := a.docOnCard(ws, c); ok && (c.State == stateWorking || c.State == stateAsksYou || c.State == stateCouncil) {
		tone := ""
		if a.asksNow(ws, c) {
			tone = toneWarning
		}
		return stateWords{Who: cmp.Or(c.expertOf(run), role), Doing: docDoing(w), Tone: tone}
	}
	if line := a.councilLine(ws, c); line != "" {
		if a.asksNow(ws, c) {
			return expertWords(line+" "+a.whom(), a.alert(toneWarning))
		}
		return expertWords(line, "")
	}
	stuck := func(why, tone string) stateWords {
		return stateWords{Reason: stuckWords(why), Short: stuckWords(tileReason(why)), Stuck: tileReason(why), Tone: tone}
	}
	switch c.State {
	case stateCouncil:
		return expertWords(cmp.Or(c.Waits, "Experts at work"), "")
	case stateQueued:
		if c.Waits != "" {
			return stateWords{Reason: queueWords(c.Waits)}
		}
		return stateWords{Who: role, Doing: "queued"}
	case stateWorking:
		return stateWords{Who: role, Doing: cmp.Or(c.voteReturn(), wordWorking)}
	case stateAsksYou:
		if _, closing := a.closingOf(ws, c.ID); closing {
			return stateWords{Who: role, Doing: "suggests closing", Tone: a.alert(toneWarning)}
		}
		return stateWords{Who: role, Doing: a.voice("asks you", "asks %s"), Tone: a.alert(toneWarning)}
	case stateWaitsForApproval:
		if line := c.voteLine(); line != "" {
			return expertWords(line, a.alert(toneWarning))
		}
		if who := a.approver(c); who != "" {
			return stateWords{Who: role, Doing: "waits for " + who}
		}
		n, _ := a.needOf(ws, b, c)
		return stateWords{Plain: n.Question, Tone: a.alert(toneWarning)}
	case stateWaitsForLimit:
		if c.LimitBack != nil {
			return stateWords{Who: role, Doing: "waits for the limit · back " + c.LimitBack.In(time.Local).Format(clockLayout)}
		}
		return stateWords{Who: role, Doing: "waits for the limit"}
	case stateWaitsForCard:
		return stateWords{Reason: a.waitTileOf(ws, b, c)}
	case stateBlocked:
		return stuck(cmp.Or(shownWhy(c.Why), "no reason given"), toneDanger)
	case stateCapReached:
		return stuck(cmp.Or(shownWhy(c.Why), role+" "+whyOutOfRounds), a.alert(toneDanger))
	case stateDone:
		return stateWords{Plain: "Done"}
	case stateWontDo:
		return stateWords{Plain: cmp.Or(endStates[endedWhy(c)], "Won't do")}
	}
	return stateWords{Who: role, Doing: c.State}
}

func (a *app) approver(c Card) string {
	if a.watches() {
		if r, ok := a.waitingGate(a.guest.ws, c); ok && !isHuman(r.To) {
			return a.whoName(a.guest.ws, r.To)
		}
	}
	return a.voice("", "%s")
}

func (a *app) cardColumn(c Card, b Board) string {
	if !a.watches() || !needsYou(c.State) {
		return cardColumn(c, b)
	}
	if s, ok := stepOf(b, c.Step); ok {
		return s.Column
	}
	return columnOf(b, columnBlocked)
}

func (a *app) cardMarks(c Card) []string {
	var marks []string
	if c.Marks.DecidedForYou {
		marks = append(marks, a.decidedBadge())
	}
	if c.Marks.SkippedByHand != nil {
		marks = append(marks, markSkippedByHand)
	}
	if c.Draft {
		marks = append(marks, "draft")
	}
	return marks
}

func routeDots(b Board, c Card) []string { return dotsOf(routeOrder(b), c) }

func (a *app) cardNote(ws string, c Card) string { return cmp.Or(cardPlace(c), a.cardSource(ws, c)) }

func cardPlace(c Card) string {
	if prIsOpen(c.PR) && c.State != statePullRequest && !closed(c.State) && !c.Landing.asksPR() {
		return prName(*c.PR) + " stays open"
	}
	return cardWhere(c)
}

func cardWhere(c Card) string {
	if c.Where == "" || c.Where == whereLocal {
		return ""
	}
	return "runs on " + c.Where
}

func (a *app) cardSource(ws string, c Card) string {
	if c.BroughtBy == "" || a.isOwner(c.BroughtBy) {
		return ""
	}
	note := "brought by " + a.whoName(ws, c.BroughtBy)
	if c.From != "" {
		note += " · from " + c.From
	}
	return note
}

func (a *app) whoName(ws string, addr Address) string {
	kind, ref, err := ParseAddress(string(addr))
	if err != nil {
		return string(addr)
	}
	switch kind {
	case addrUser:
		return "you"
	case addrCommittee:
		return "the experts"
	case addrAgent:
		if ag, ok := a.store.agent(ws, ref); ok {
			return ag.Name
		}
		return "a deleted agent"
	case addrModel:
		return modelName(addr)
	case addrSession:
		return "an agent session"
	case addrCron:
		return "cron"
	case addrTrigger:
		return "a trigger"
	case addrPerson:
		return a.personName(ws, ref)
	}
	return string(addr)
}

func (a *app) waitingRequest(ws string, c Card) (Request, bool) {
	reqs := a.store.requestsOf(ws, c.ID)
	if q, ok := a.expertAsks(ws, c); ok {
		return q, true
	}
	switch c.State {
	case stateAsksYou:
		if r, ok := openClose(reqs); ok {
			return r, true
		}
		return a.cardQuestion(ws, c.ID)
	case stateWaitsForApproval:
		return a.openGateOf(ws, c)
	}
	b, _ := a.store.board(ws, c.Board)
	return givenBack(b, reqs)
}

func (a *app) fallbackOf(ws string, c Card) *sdui.BoardFallback {
	words, _ := a.cardWords(ws, c)
	if words.stands() == "" {
		return nil
	}
	return &sdui.BoardFallback{Who: words.stands()}
}

func (a *app) boardAct(ctx context.Context, ev pluginsdk.UIEvent, board string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionPRCheck:
		return a.run(ctx, ev, cmdid.FactoryPRCheck, prCheckArgs{Board: board})
	case actionNewCard:
		return a.show(ctx, ws, pageIdea, mac)
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		target := ""
		switch combo {
		case "[", "]":
			target = a.nextBoard(ws, board, combo == "]")
		case "i":
			target = pageNeeds
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		}
		if target == "" {
			return nil, nil
		}
		return a.show(ctx, ws, target, mac)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) nextBoard(ws, board string, forward bool) string {
	boards := a.store.boards(ws)
	i := slices.IndexFunc(boards, func(b Board) bool { return b.ID == board })
	if i < 0 || len(boards) < 2 {
		return ""
	}
	step := 1
	if !forward {
		step = len(boards) - 1
	}
	return boardPage(boards[(i+step)%len(boards)].ID)
}
