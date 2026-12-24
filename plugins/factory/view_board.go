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
	maxColumnCards   = 100
	clockLayout      = "15:04"
	newBoardPage     = kindHowto + ":new"
	phoneNeeds       = 3

	formPick = "pick"
	atParam  = "at"

	labelAnswer       = "Answer"
	labelApprove      = "Open to approve"
	labelApproveShort = "Approve"
	labelOpen         = "Open"
	titleBroken       = "Stuck"
)

var errUserOnlyOpen = errors.New("only the user opens a session from the Factory")

const (
	needsKeyHints = "↩ pick · Tab preview · ⌘N new card or idea"
	boardKeyLine  = "j k h l move · ↩ open · ⌘N new idea · I needs you"
	boardKeyHints = "j/k card · h/l column · ↩ open · ⌘N new card or idea · I Needs you · [ previous board · ] next board · ⇧W workflow · ⇧T team · ⇧J journal"
)

var boardKeys = []string{"[", "]", "i", "shift+w", "shift+t", "shift+j", "cmd+n"}

func (a *app) homeTree(ws string) sdui.Node {
	needs := a.needList(ws)
	items := []sdui.Item{
		{ID: pageIdea, Label: "New card or idea…", Icon: "plus", Activity: pageActivity(pageIdea)},
		{ID: pageNeeds, Label: "Needs you · all boards", Detail: countText(len(needs)), Icon: "tray", Tone: needsTone(len(needs)), Activity: pageActivity(pageNeeds)},
	}
	for _, row := range a.needRows(ws, needs) {
		row.HiddenOn = pageActivity(pageNeeds)
		items = append(items, row)
	}
	items = append(items, a.blockedRows(ws)...)
	if row, ok := a.dayRow(ws); ok {
		items = append(items, row)
	}
	items = append(items, a.boardRows(ws)...)
	list := sdui.WithPickLocal(sdui.List("pages", items, "").WithFilter("Filter cards", 0))
	list = list.WithMarked(a.sidebarMark(ws)).WithPhoneItems(a.phoneRows(ws, needs, items))
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routePage, map[string]any{pageParam: sdui.X("item.id")}, nil)}
	return list
}

func (a *app) phoneRows(ws string, needs []Need, items []sdui.Item) []sdui.PhoneItem {
	if len(a.store.boards(ws)) == 0 {
		return nil
	}
	var boards []sdui.PhoneItem
	rows := make(map[string]sdui.PhoneItem, len(items))
	for _, it := range items {
		rows[it.ID] = sdui.PhoneItem{ID: it.ID, Label: it.Label, Detail: it.Detail, Icon: it.Icon, Faint: it.Faint}
		if kind, ref, _ := strings.Cut(it.ID, ":"); kind == kindBoard && !strings.Contains(ref, "?") {
			boards = append(boards, sdui.PhoneItem{ID: it.ID, Label: it.Label, Detail: it.Caption, Icon: it.Icon})
		}
	}
	var out []sdui.PhoneItem
	if len(needs) > 0 {
		out = append(out, sdui.PhoneItem{ID: "phone/needs", Label: "Needs you", Detail: countText(len(needs)), Section: true})
	}
	for _, n := range needs[:min(len(needs), phoneNeeds)] {
		out = append(out, phoneNeed(n))
	}
	if len(needs) > phoneNeeds {
		out = append(out, sdui.PhoneItem{ID: pageNeeds, Label: "All " + strconv.Itoa(len(needs)), Icon: "ellipsis"})
	}
	out = append(out, sdui.PhoneItem{ID: "phone/boards", Label: "Boards", Section: true})
	out = append(out, boards...)
	add := rows[newBoardPage]
	add.Icon = "plus"
	out = append(out, add)
	stuck, day := a.blockedRows(ws), rows[kindDay]
	if len(stuck) > 0 || day.ID != "" {
		out = append(out, sdui.PhoneItem{ID: "phone/more", Section: true})
	}
	for _, it := range stuck {
		row := rows[it.ID]
		row.Label = strings.Join(slices.DeleteFunc([]string{it.Label, it.Caption}, func(s string) bool { return s == "" }), keySeparator)
		out = append(out, row)
	}
	if day.ID != "" {
		out = append(out, day)
	}
	return out
}

func (a *app) blockedRows(ws string) []sdui.Item {
	count := map[string]int{}
	for _, b := range a.runningBoards(ws) {
		for _, c := range a.store.cards(ws, b.ID) {
			if a.stuckCard(ws, b, c) {
				count[b.ID]++
			}
		}
	}
	var rows []sdui.Item
	for _, b := range a.runningBoards(ws) {
		if n := count[b.ID]; n > 0 {
			rows = append(rows, sdui.Item{ID: blockedPage(b.ID), Label: titleBroken, Detail: countText(n), Icon: "exclamationmark.triangle", Tone: "danger", Activity: pageActivity(blockedPage(b.ID))})
		}
	}
	if len(rows) > 1 {
		for i, b := range slices.DeleteFunc(a.runningBoards(ws), func(b Board) bool { return count[b.ID] == 0 }) {
			rows[i].Caption = b.Title
		}
	}
	return rows
}

func phoneNeed(n Need) sdui.PhoneItem {
	row := sdui.PhoneItem{ID: n.Page, Label: n.Question, Detail: n.Title, Icon: needIcon(n.Kind), Since: &n.Since}
	if agentsapi.NeedTitleFirst(n.Kind) {
		row.Label, row.Detail = n.Title, agentsapi.WithReply(n.Reply, n.Question)
	}
	if n.Deadline != nil {
		row.Deadline = &sdui.PhoneDeadline{At: *n.Deadline, By: n.DeadlineBy}
	}
	if n.Talk != nil {
		row.Label, row.Detail, row.Icon, row.Since = n.Title, n.Question, agentsapi.TalkIcon, &n.Talk.Since
	}
	return row
}

func needIcon(kind string) string {
	switch kind {
	case agentsapi.DecideQuestion, agentsapi.DecideYours:
		return "questionmark.bubble"
	case agentsapi.DecideGate:
		return "checkmark.seal"
	}
	return "exclamationmark.circle"
}

func (a *app) needRows(ws string, needs []Need) []sdui.Item {
	rows := make([]sdui.Item, 0, len(needs))
	for _, n := range needs {
		target := a.cardTarget(ws, n.ID)
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			if _, j, ok := a.joinByNeed(ws, n.ID); ok {
				rows = append(rows, sdui.Item{ID: target, Label: n.Title, Detail: labelCheck, Caption: accessWord(j.Level) + keySeparator + n.Label, Icon: iconJoin, Avatar: avatarOf(j.Name, ""), Tone: toneWarning, Activity: pageActivity(target)})
			}
			continue
		}
		word, icon := a.needAction(ws, c)
		if word == labelApprove {
			word = labelApproveShort
		}
		rows = append(rows, sdui.Item{ID: target, Label: n.Title, Detail: word, Caption: a.needCaption(ws, c, n, a.boardLabel(ws, n)), Icon: icon, Tone: "warning", Activity: pageActivity(target)})
	}
	return rows
}

func (a *app) needAction(ws string, c Card) (word, icon string) {
	q, expert := a.expertAsks(ws, c)
	switch {
	case expert, c.State == stateAsksYou:
		if _, closing := a.closingOf(ws, c.ID); closing {
			return labelDecide, iconClose
		}
		if !expert {
			q, _ = a.cardQuestion(ws, c.ID)
		}
		if q.Doc != nil && q.Doc.State != agentsapi.AskWaitWaits {
			return labelOpen, "questionmark.bubble"
		}
		return labelAnswer, "questionmark.bubble"
	case c.State == stateWaitsForApproval:
		if _, ok := a.openTalkOf(ws, c); ok {
			return agentsapi.TalkRowWord, agentsapi.TalkIcon
		}
		return labelApprove, "checkmark.seal"
	case c.State == statePRClosed:
		return labelOpen, iconPR
	}
	return labelOpen, "exclamationmark.circle"
}

func (a *app) needCaption(ws string, c Card, n Need, board string) string {
	if _, closing := a.closingOf(ws, c.ID); closing && c.State == stateAsksYou {
		return joinRow(badgeClose, board)
	}
	if r, ok := a.openTalkOf(ws, c); ok {
		return joinRow(a.talkCaption(r), board)
	}
	words, _ := a.cardWords(ws, c)
	return joinRow(agentsapi.WithReply(n.Reply, n.Question), words.Badge, board)
}

func (a *app) boardLabel(ws string, n Need) string {
	if len(a.store.boards(ws)) < 2 {
		return ""
	}
	return n.Label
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

func (a *app) needsView(ctx context.Context, ws string, mac bool) sdui.Node {
	needs := a.needList(ws)
	header := sdui.Header("Needs you · all boards", sdui.HeaderProps{Icon: "tray", Meta: countText(len(needs)), Large: true})
	var body sdui.Node
	if len(needs) == 0 && (!mac || len(a.answeredNeeds(ws)) == 0) {
		body = sdui.Empty("Nothing waits for you")
	} else {
		body = a.needsBody(ctx, ws, needs, mac)
	}
	return pageKeys(pageNeeds, []string{"cmd+n", sdui.KeyTab}, needsKeyHints, sdui.VStack(header, body))
}

func (a *app) needsAct(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if isDocAction(ev.Action) {
		return a.docInNeeds(ctx, ev, mac)
	}
	switch ev.Action {
	case actionPickNeed:
		return nil, a.needsPick(ev.WorkspaceID, ev)
	case actionOpenNeed:
		return a.needsOpen(ctx, ev, mac)
	case actionClose, actionKeep:
		return nil, a.answerInNeeds(ctx, ev)
	case actionBringBack:
		return nil, a.bringBackInNeeds(ctx, ev)
	case actionNoteOnly:
		return nil, nil
	}
	if ev.Action == actionKey {
		switch combo, _ := stringValue(ev.Value); combo {
		case sdui.KeyTab:
			return nil, a.needsTab(ctx, ev.WorkspaceID)
		case "cmd+n":
			return a.show(ctx, ev.WorkspaceID, pageIdea, mac)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) cardTarget(ws, card string) string {
	if _, v := a.watchedCard(ws, card); v != nil {
		return v.cardTarget(ws, card)
	}
	c, ok := a.store.card(ws, card)
	if ok && c.State == stateWaitsForApproval {
		return gatePage(c.Board, c.Step, c.ID)
	}
	if !ok {
		if board, _, ok := a.joinByNeed(ws, card); ok {
			return joinPage(board, card)
		}
	}
	return cardPage(card)
}

func (a *app) boardView(ws, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	cards := a.store.cards(ws, b.ID)
	id := boardPage(b.ID)
	header := boardHeader(b, a.boardMeta(ws, b, cards), a.serverLink(ws, b.ID)...)
	if a.watches() || a.stoppedHere(ws, b.ID) {
		top := []sdui.Node{header, boardViews(b, id)}
		if row := a.unreadRow(id, cards); len(row) > 0 && a.watches() {
			top = append(top, sdui.WithInset(sdui.VStack(row...), sdui.InsetPage))
		}
		return pageKeys(id, boardKeys, boardKeyHints, sdui.VStack(append(top, a.boardNode(ws, b, cards))...))
	}
	toggle := sdui.WithAction(sdui.Toggle(id+"/automation", b.Automation.On), actionAutomation)
	row := sdui.HStack(sdui.Text("Accepts cards from automation"), sdui.MutedText(a.automationLimit(ws, b)), sdui.Spacer(), toggle)
	if limit := a.automationLimit(ws, b); !mac && limit != "" {
		row = sdui.HStack(sdui.WithGap(sdui.VStack(sdui.Text("Accepts cards from automation"), sdui.MutedText(limit)), 2), sdui.Spacer(), toggle)
	}
	return pageKeys(id, boardKeys, boardKeyHints, sdui.VStack(header, boardViews(b, id), sdui.WithInset(sdui.WithGap(sdui.VStack(append(a.unreadRow(id, cards), row)...), buttonGap), sdui.InsetPage), startAt(a.boardNode(ws, b, cards), b, q.Get(atParam))))
}

func startAt(n sdui.Node, b Board, at string) sdui.Node {
	i := slices.IndexFunc(b.Columns, func(c Column) bool { return at == columnBlocked && c.Kind == columnBlocked })
	if i < 0 {
		return n
	}
	n.ID += "/" + at
	return sdui.WithBoardStart(n, "", b.Columns[i].ID)
}

func (a *app) boardMeta(ws string, b Board, cards []Card) string {
	line := a.teamLine(ws, b, a.withParts(ws, cards, nil))
	if !a.watches() {
		return line
	}
	return strings.TrimSuffix(a.guest.owner.Name+"’s board · you watch · "+line, keySeparator)
}

func (a *app) automationLimit(ws string, b Board) string {
	if !b.Automation.On {
		return ""
	}
	if n, ok := a.store.autoSeen(ws, b.ID, a.now().Format(time.DateOnly)); ok {
		return fmt.Sprintf("%d of %d today", n, b.Automation.PerDay)
	}
	return fmt.Sprintf("up to %d a day", b.Automation.PerDay)
}

func (a *app) automationLine(ws string, b Board) string {
	if !b.Automation.On {
		return "does not accept cards from automation"
	}
	if n, ok := a.store.autoSeen(ws, b.ID, a.now().Format(time.DateOnly)); ok {
		return fmt.Sprintf("accepts cards from automation · %d of %d today", n, b.Automation.PerDay)
	}
	return fmt.Sprintf("accepts cards from automation · up to %d a day", b.Automation.PerDay)
}

func (a *app) teamLine(ws string, b Board, cards []Card) string {
	parts := a.councilTeam(ws, cards)
	for _, r := range b.Roles {
		steps := 0
		var working, queued, asks, waits int
		for _, s := range b.Steps {
			if s.Role != r.ID {
				continue
			}
			steps++
			for _, c := range cards {
				if c.Step != s.ID || c.atWork() != nil {
					continue
				}
				switch c.State {
				case stateWorking, stateCouncil:
					working++
				case stateQueued:
					queued++
				case stateAsksYou:
					asks++
				case stateWaitsForApproval:
					waits++
				}
			}
		}
		if steps == 0 {
			continue
		}
		name := r.Title
		fillers := 0
		runtime := ""
		for _, ag := range a.store.agents(ws) {
			if fills(ag, r) {
				fillers++
				if ag.Runtime != "" && ag.Runtime != defaultRuntime {
					runtime = ag.Runtime
				}
			}
		}
		if runtime != "" {
			name += " · " + strings.ToUpper(runtime[:1]) + runtime[1:]
		}
		if fillers > 1 {
			name += " ×" + strconv.Itoa(fillers)
		}
		var state []string
		switch {
		case asks > 0:
			state = append(state, a.voice("asks you", "asks %s"))
		case waits > 0:
			state = append(state, a.voice("needs you", "waits for %s"))
		}
		if working > 0 {
			state = append(state, strconv.Itoa(working)+" working")
		}
		if queued > 0 {
			state = append(state, strconv.Itoa(queued)+" queued")
		}
		if len(state) == 0 {
			continue
		}
		parts = append(parts, name+" "+strings.Join(state, ", "))
	}
	return strings.Join(parts, " · ")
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

func (a *app) boardNode(ws string, b Board, cards []Card) sdui.Node {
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
			slices.SortStableFunc(in, func(x, y Card) int {
				return cmp.Or(a.needSince(ws, x).Compare(a.needSince(ws, y)), cmp.Compare(x.Number, y.Number))
			})
		}
		bc := sdui.BoardColumn{ID: col.ID, Title: columnTitle(col), Kind: columnNodeKind(col.Kind), Count: len(in)}
		switch col.Kind {
		case columnMerge:
			bc.Rail = !slices.ContainsFunc(in, holdsPR)
			bc.Groups, in = mergeColumn(in)
			bc.Note, bc.NoteTone = a.unreadLine(in)
		case columnDone:
			bc.Rail = true
		case columnBlocked:
			bc.Rail = len(in) == 0
			bc.Groups, in = a.blockedColumn(ws, b, in)
		case columnBacklog:
			bc.Rail = len(in) == 0
		case columnProgress:
			bc.Groups = stepGroups(b, col.ID, in)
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
	n := sdui.Board(b.ID+"/board", columns)
	n.Props = map[string]any{"action": actionOpenCard}
	return n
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

func stepGroups(b Board, column string, cards []Card) []sdui.BoardGroup {
	var groups []sdui.BoardGroup
	names := groupNames(b, column)
	for _, s := range b.Steps {
		if s.Column != column {
			continue
		}
		g := sdui.BoardGroup{ID: s.ID, Title: names[s.ID]}
		for _, c := range cards {
			if c.Step != s.ID {
				continue
			}
			if c.State == stateQueued {
				g.Queued++
			} else {
				g.Count++
			}
		}
		groups = append(groups, g)
	}
	return groups
}

func roleTitle(b Board, s Step) string {
	if r, ok := roleOf(b, s.Role); ok {
		return r.Title
	}
	return cmp.Or(s.Title, s.ID)
}

func (a *app) boardCard(ws string, b Board, c Card, grouped bool) sdui.BoardCard {
	words := a.stateWords(ws, b, c)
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
		Help:     tileHelp(c.Title, words.line(), phrase, stepLine(b, c), strings.Join(marks, keySeparator), lands, where, source),
	}
	bc.Marks, bc.Note, bc.Live = tileExtra(words.Reason, phrase, marks, lands, where, source)
	if words.Reason == "" {
		bc.Dots, bc.Place = tilePlace(b, c)
	}
	if a.cardNeedsYou(ws, c) {
		bc.Fallback = a.fallbackOf(ws, c)
	}
	if grouped {
		bc.Group = c.Step
	}
	return bc
}

type stateWords struct{ Who, Doing, Reason, Short, Plain, Whole, Tone string }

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
		return stateWords{Reason: stuckWords(why), Short: stuckWords(tileReason(why)), Tone: tone}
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
		return stateWords{Who: role, Doing: cmp.Or(c.voteReturn(), "working")}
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
		return stateWords{Plain: a.needQuestion(ws, b, c, nil, agentsapi.DecideGate, ""), Tone: a.alert(toneWarning)}
	case stateWaitsForLimit:
		if c.LimitBack != nil {
			return stateWords{Who: role, Doing: "waits for the limit · back " + c.LimitBack.In(time.Local).Format(clockLayout)}
		}
		return stateWords{Who: role, Doing: "waits for the limit"}
	case stateWaitsForCard:
		return stateWords{Reason: a.waitTileOf(ws, b, c)}
	case stateBlocked:
		return stuck(cmp.Or(c.Why, "no reason given"), toneDanger)
	case stateCapReached:
		return stuck(cmp.Or(c.Why, role+" "+whyOutOfRounds), a.alert(toneDanger))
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
	return givenBack(reqs)
}

func (a *app) fallbackOf(ws string, c Card) *sdui.BoardFallback {
	if asks, ok := a.askingPart(ws, c); ok {
		c = asks
	}
	words, _ := a.cardWords(ws, c)
	if words.stands() == "" {
		return nil
	}
	return &sdui.BoardFallback{Who: words.stands()}
}

func (a *app) boardAct(ctx context.Context, ev pluginsdk.UIEvent, board string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionAutomation:
		var on bool
		if err := jsonValue(ev.Value, &on); err != nil {
			return nil, err
		}
		return a.run(ctx, ev, cmdid.FactoryAutomation, automationArgs{Board: board, On: &on})
	case actionPRCheck:
		return a.run(ctx, ev, cmdid.FactoryPRCheck, prCheckArgs{Board: board})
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
			target = pageIdea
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
