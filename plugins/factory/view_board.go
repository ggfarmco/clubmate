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
	labelOpen    = "Open"
	nameNewCard  = "New card"
	titleNoCards = "No cards yet"
	wordWorking  = "working"
	iconNeeds    = "tray"
	iconStuck    = "exclamationmark.triangle"
)

var errUserOnlyOpen = errors.New("only the user opens a session from the Factory")

const newCardNode = "new/pointer"

func (a *app) homeTree(ws string) sdui.Node {
	needs, stuck, boards := a.needList(ws), a.stuckForMe(ws), a.store.boards(ws)
	var out []sdui.Node
	if a.me != nil {
		boards = a.offeredBoards(ws)
	}
	if len(boards) > 0 {
		draw := func(id string) sdui.Node {
			return onTap(sdui.Button(id, nameNewCard, "plus"), a.ideaPlace(boards).act(sdui.DoPresent))
		}
		// The Mac has its own + and presses the hidden one on a page with no board.
		out = append(out, forInput(draw("new"), "touch"), forInput(sdui.WithHiddenButton(draw(newCardNode)), "pointer"))
	}
	out = append(out, homeRows("needs", goes(sdui.DoPush, screenNeeds, nil), sdui.Item{ID: pageNeeds, Label: nameNeeds, Detail: countText(len(needs)), Icon: iconNeeds, Tone: needsTone(len(needs)), Activity: pageActivity(pageNeeds)}))
	if len(stuck) > 0 {
		row := sdui.Item{ID: "stuck", Label: wordStuck, Detail: countText(len(stuck)), Icon: iconStuck, Tone: toneDanger, Activity: pageActivity(pageStuck)}
		out = append(out, forInput(homeRows("stuck", goes(sdui.DoPush, screenNeeds, map[string]any{atParam: columnBlocked}), row), "pointer"))
	}
	if row, ok := a.dayRow(ws); ok {
		out = append(out, homeRows("day", goes(sdui.DoPush, screenDay, nil), row))
	}
	if len(a.store.boards(ws)) > 0 {
		out = append(out, homeRows(pageEpics, goes(sdui.DoPush, screenEpics, nil), epicsEntry(a.store.activeEpics(ws))))
	}
	return sdui.Scroll(sdui.VStack(append(out, a.boardLists(ws)...)...))
}

// homeRows is one piece of the list of pages. Rows that open different routes stand in different pieces, so each opens its page also without a line to this Mac.
func homeRows(id string, act sdui.Action, rows ...sdui.Item) sdui.Node {
	n := sdui.WithPickLocal(sdui.List(id, rows, ""))
	n.On = map[string]sdui.Action{sdui.OnSelect: act}
	return n
}

func (a *app) boardLists(ws string) []sdui.Node {
	own := []sdui.Item{{ID: "boards", Label: "Boards", Section: true}}
	for _, b := range a.store.boards(ws) {
		own = append(own, sdui.Item{ID: b.ID, Label: b.Title, Icon: "square.grid.3x2", Activity: pageActivity(boardPage(b.ID))})
	}
	out := bothInputs("boards", func(id string, touch bool) sdui.Node {
		rows := slices.Clone(own)
		for i := range rows {
			if touch && !rows[i].Section {
				rows[i].Detail = a.workingText(ws, rows[i].ID)
			}
		}
		return homeRows(id, goes(sdui.DoPush, screenBoard, map[string]any{paramBoard: sdui.X("item.id")}), rows...).WithFilter("Filter boards", 0)
	})
	if !a.makesBoards() {
		return out
	}
	return append(out, homeRows("newBoard", goes(sdui.DoPresent, screenHowTo, nil), sdui.Item{ID: boardNew, Label: nameNewBoard, Icon: "plus", Activity: pageActivity(newBoardPage)}))
}

func (a *app) workingText(ws, board string) string {
	n := 0
	for _, c := range a.store.cards(ws, board) {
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
	Board Board
	Card  Card
	Since time.Time
}

func (a *app) stuckCards(ws string) []stuckOne {
	var out []stuckOne
	for _, b := range a.store.boards(ws) {
		for _, c := range a.store.cardsAll(ws, b.ID) {
			if stopped(c.State) {
				out = append(out, stuckOne{Board: b, Card: c, Since: c.Stopped})
			}
		}
	}
	slices.SortStableFunc(out, func(x, y stuckOne) int {
		return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.Card.Number, y.Card.Number))
	})
	return out
}

// stuckForMe leaves out the stuck cards that the reader can do nothing with: on a board where they only look, the column Blocked shows them.
func (a *app) stuckForMe(ws string) []stuckOne {
	return slices.DeleteFunc(a.stuckCards(ws), func(s stuckOne) bool { return a.here(s.Board.ID).watches() })
}

func (a *app) stuckReason(ws string, b Board, c Card) string {
	words := a.stateWords(ws, b, c)
	return capital(cmp.Or(words.Stuck, words.line()))
}

func (a *app) needAction(ws string, c Card) (word, icon string) {
	q, expert := a.expertAsks(ws, c)
	switch {
	case expert, c.State == stateAsksYou:
		if _, closing := a.store.closingOf(ws, c.ID); closing {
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
		if _, ok := a.acceptOf(ws, c); !ok {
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

// cardTarget is the page that a link to the card opens. An epic with an open question opens the page that answers it.
func (a *app) cardTarget(ws, card string) string {
	if c, ok := a.store.card(ws, card); ok && c.Epic != nil {
		if page, asks := a.epicGate(ws, c); asks && !stopped(c.State) {
			return page
		}
	}
	return a.store.epicPageOf(ws, cardPage(card))
}

// epicGate is the page that answers the open question of an epic. An ordinary card answers on its own page.
func (a *app) epicGate(ws string, c Card) (string, bool) {
	r, ok := a.acceptOf(ws, c)
	return gatePage(c.Board, r.Step, c.ID), ok
}

func (s scene) boardView(context.Context) sdui.Node {
	b, id := s.b, s.id
	cards := s.store.cards(s.ws, b.ID)
	keys := boardActions(boardKeyFacts{Board: b.ID, Neighbors: len(s.store.boards(s.ws)) > 1})
	reads := s.watches()
	var actions []sdui.Node
	if !reads {
		add := sdui.WithIconOnly(sdui.WithAction(sdui.Button(id+"/new", nameNewCard, "plus"), actionNewCard))
		actions = append(actions, forInput(add, "touch"))
	}
	top := append(s.pageHeader(sdui.HeaderProps{}, actions...), s.said()...)
	if row := s.unreadRow(id, cards); len(row) > 0 {
		top = append(top, sdui.WithInset(sdui.VStack(row...), sdui.InsetPage))
	}
	columns := s.boardColumns(s.ws, b, cards)
	if !slices.ContainsFunc(columns, func(c sdui.BoardColumn) bool { return c.Count > 0 }) {
		return pageKeys(id, keys, sdui.VStack(append(top, emptyBoard(id, reads))...))
	}
	board := boardNode(b, columns)
	if !reads {
		board = startAt(board, b, s.params[atParam])
	}
	return pageKeys(id, keys, sdui.VStack(append(top, board)...))
}

// pageHeader is the title of the board with its menu and its views: in one line with a pointer, the views under the title with touch.
func (s scene) pageHeader(props sdui.HeaderProps, actions ...sdui.Node) []sdui.Node {
	nodes := s.boardHeader(s.ws, s.id, s.b, props, actions...)
	header, views := nodes[0], nodes[1]
	own := views
	own.ID += "/touch"
	header.Children = append(slices.Clone(header.Children), forInput(views, "pointer"))
	return []sdui.Node{header, forInput(own, "touch")}
}

func emptyBoard(id string, reads bool) sdui.Node {
	if reads {
		return sdui.EmptyState("The cards of this board show here.", sdui.EmptyProps{Title: titleNoCards, Center: true})
	}
	add := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/first", nameNewCard, "plus"), actionNewCard), sdui.VariantPrimary)
	first := sdui.EmptyState("Write an idea or a task. The Analyst reads it and picks the steps it needs.", sdui.EmptyProps{Title: titleNoCards, Center: true})
	first.Children = []sdui.Node{add}
	return first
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
		column := a.cardColumn(ws, c, b)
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
			card := a.at(ws, c).boardCard(ws, b, c, col.Kind)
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
	n.Props = map[string]any{"action": actionOpenCard, "agentAction": actionCardSession}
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

// personEnds says that a person holds the last step. No agent of that role works there, so the card names the step and not the role.
func personEnds(b Board, s Step) bool { return isFinal(s) && !agentLeads(b, s) }

// holderTitle is who has the card on a step, in the line of its state.
func holderTitle(b Board, s Step) string {
	if personEnds(b, s) {
		return titleOf(s)
	}
	return roleTitle(b, s)
}

func (a *app) boardCard(ws string, b Board, c Card, kind string) sdui.BoardCard {
	state := a.stateWords(ws, b, c)
	words := state
	if kind == columnProgress {
		words = a.stepWords(ws, b, c, state)
	}
	marks, lands, where, source := a.cardMarks(c), a.landNote(b, c), cardPlace(c), a.cardSource(ws, c)
	bc := sdui.BoardCard{
		ID:       c.ID,
		Number:   c.Number,
		Title:    c.Title,
		State:    words.tile(),
		Tone:     words.Tone,
		Who:      words.Who,
		Doing:    words.Doing,
		Activity: pageActivity(cardPage(c.ID)),
	}
	if epic, into := a.store.epicTile(ws, c); epic != nil {
		bc.Epic = epic
		if kind == columnProgress && a.seesWork() {
			bc.Into = into
		}
		if into != "" {
			// The line of the epic says it whole.
			lands = ""
		}
	}
	n, needs := a.ownNeed(ws, b, c)
	stuck := !needs && stopped(c.State)
	switch {
	case needs:
		bc.Ask, bc.Fallback = a.at(ws, c).askWords(ws, c, n.Question), a.fallbackOf(ws, c)
		bc.By, bc.Rule = a.needWords(ws, c, n)
		bc.Tone = cmp.Or(bc.Tone, a.alert(toneWarning))
	case stuck:
		bc.Stuck = a.stuckReason(ws, b, c)
	default:
		bc.Waits = state.waits(c)
	}
	if kind == columnNeedsYou || kind == columnBlocked {
		bc.Stage = stageTitle(b, c.Step)
	} else if who := a.shownAgent(ws, b, c); who.Opens {
		bc.Agent = &sdui.BoardAgent{Name: who.Name, Opens: true, Run: who.Run}
	} else if who.Name != "" && bc.Waits == "" {
		bc.Agent = &sdui.BoardAgent{Name: who.Name}
	}
	said := tileSays(bc, words.line())
	into := ""
	if bc.Into != "" {
		into = "Into " + bc.Into
	}
	bc.Help = tileHelp(slices.Concat(said, []string{placeLine(b, c, said[1:]), strings.Join(marks, keySeparator), lands, into, where, source})...)
	return bc
}

func (a *app) cardNeedsYou(ws string, c Card) bool {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return false
	}
	_, needs := a.ownNeed(ws, b, c)
	return needs
}

func (a *app) needWords(ws string, c Card, n Need) (by, rule string) {
	a = a.at(ws, c)
	words, _ := a.cardWords(ws, c)
	rule = cmp.Or(n.Wait, words.stands())
	if rule == "" && (a.watches() || a.forOther()) {
		rule = a.onlyDecide()
	}
	if _, closing := a.store.closeAsk(ws, c); closing {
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
	case words.Who == holderTitle(b, s):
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
	s, _ := stepOf(b, c.Step)
	role := holderTitle(b, s)
	if w, run, ok := a.docOnCard(ws, c); ok && (c.State == stateWorking || c.State == stateAsksYou || c.State == stateCouncil) {
		tone := ""
		if a.asksNow(ws, c) {
			tone = toneWarning
		}
		return stateWords{Who: cmp.Or(c.expertOf(run), role), Doing: docDoing(w), Tone: tone}
	}
	if words := peopleWords(a.waitedPeople(ws, c)); words != "" {
		return stateWords{Reason: words}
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
		if _, closing := a.store.closingOf(ws, c.ID); closing {
			return stateWords{Who: role, Doing: "suggests closing", Tone: a.alert(toneWarning)}
		}
		return stateWords{Who: role, Doing: a.voice("asks you", "asks %s"), Tone: a.alert(toneWarning)}
	case stateWaitsForApproval:
		if line := c.voteLine(); line != "" {
			return expertWords(line, a.alert(toneWarning))
		}
		if who := a.voice("", "%s"); who != "" {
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
	case stateEpic:
		return stateWords{Plain: epicCount(a.store.membersOf(ws, c.ID)).String()}
	case stateDone:
		return stateWords{Plain: "Done"}
	case stateWontDo:
		return stateWords{Plain: cmp.Or(endStates[endedWhy(c)], "Won't do")}
	}
	return stateWords{Who: role, Doing: c.State}
}

func (a *app) cardColumn(ws string, c Card, b Board) string {
	if c.Epic != nil {
		// An epic stands on no board.
		return ""
	}
	if _, asks := a.expertAsks(ws, c); asks {
		c.State = stateAsksYou
	}
	if !needsYou(c.State) || !a.watches() && a.waitsForMe(ws, c) {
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
	if c.BroughtBy == "" || c.BroughtBy == userLocal {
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
		if a.me != nil {
			return theOwner
		}
		return plainYou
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
		if a.me != nil && addr == a.me.address() {
			return plainYou
		}
		return a.humanName(ws, addr)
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
		return a.store.openGateOf(ws, c)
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

var boardPageActs = map[string]sceneAct{
	actionOpenCard:    scene.openCard,
	actionCardSession: scene.openCardSession,
	actionPRCheck: func(s scene, ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
		_, err := s.run(ctx, ev, cmdid.FactoryPRCheck, prCheckArgs{Board: s.b.ID})
		return nil, err
	},
	actionKey: scene.boardKey,
}

func (s scene) openCard(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	card, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	if c, ok := s.store.card(s.ws, card); !ok || c.Board != s.b.ID {
		return nil, pluginsdk.ErrGone
	}
	return s.goTo(s.cardTarget(s.ws, card))
}

// openCardSession opens the session of the agent that the tile names. The tile can be older than the board, so the press is checked again.
func (s scene) openCardSession(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	var at struct{ Card, Run string }
	if ev.Agent || ev.Caller != "" {
		return nil, errUserOnlyOpen
	}
	if err := json.Unmarshal(ev.Value, &at); err != nil {
		return nil, fmt.Errorf("read the card and its session: %w", err)
	}
	c, ok := s.store.card(s.ws, at.Card)
	if !ok || c.Board != s.b.ID {
		return nil, pluginsdk.ErrGone
	}
	link, err := s.runOfCard(s.ws, c, at.Run)
	if err != nil {
		return nil, err
	}
	return navTo(place{screenSession, sdui.Params{"session": link.Session}}), nil
}

func (s scene) boardKey(_ context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	combo, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	switch combo {
	case "[", "]":
		if next := s.nextBoard(combo == "]"); next != "" {
			return navInstead(place{screenBoard, sdui.Params{paramBoard: next}}), nil
		}
	case "i":
		return navTo(place{Route: screenNeeds}), nil
	}
	return s.viewKey(combo)
}

// viewKey answers the keys that each page of a board has.
func (s scene) viewKey(combo string) (*sdui.Nav, error) {
	if page := viewKeyTarget(combo, s.b.ID); page != "" {
		return s.viewNav(page)
	}
	return nil, nil
}

func (s scene) nextBoard(forward bool) string {
	boards := s.store.boards(s.ws)
	i := boardIndex(boards, s.b.ID)
	if i < 0 || len(boards) < 2 {
		return ""
	}
	step := 1
	if !forward {
		step = len(boards) - 1
	}
	return boards[(i+step)%len(boards)].ID
}
