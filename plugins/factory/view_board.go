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
)

const (
	actionOpenCard   = "openCard"
	actionAutomation = "automation"
	actionHowto      = "howto"
	actionTeam       = "team"
	actionJournal    = "journal"
	maxColumnCards   = 100
	clockLayout      = "15:04"
	newBoardPage     = kindHowto + ":new"
)

var errUserOnlyOpen = errors.New("only the user opens a session from the Factory")

const (
	needsKeyHints = "↩ open · ⌘N new card or idea · ⇧A I'm away"
	boardKeyLine  = "j k h l move · ↩ open · ⌘N new idea · I needs you"
	boardKeyHints = "j/k card · h/l column · ↩ open · ⌘N new card or idea · I Needs you · [ previous board · ] next board · ⇧H how it works · ⇧T team · ⇧J journal · ⇧A I'm away"
)

var boardKeys = []string{"[", "]", "i", "shift+h", "shift+t", "shift+j", "shift+a", "cmd+n"}

func (a *app) homeTree(ws string) sdui.Node {
	needs := a.needList(ws)
	items := []sdui.Item{
		{ID: pageIdea, Label: "New card or idea…", Icon: "plus", Activity: pageActivity(pageIdea)},
		{ID: pageNeeds, Label: "Needs you · all boards", Detail: countText(len(needs)), Icon: "tray", Tone: needsTone(len(needs)), Activity: pageActivity(pageNeeds)},
	}
	items = append(items, a.needRows(ws, needs)...)
	items = append(items, a.morningSideRows(ws)...)
	items = append(items, sdui.Item{ID: pageMine, Label: "My ideas", Detail: countText(len(a.myIdeas(ws))), Icon: "lightbulb", Activity: pageActivity(pageMine)})
	items = append(items, sdui.Item{ID: "boards", Label: "Boards", Section: true})
	cards := a.store.cards(ws, "")
	for _, b := range a.store.boards(ws) {
		n := boardNeeds(cards, b.ID)
		items = append(items, sdui.Item{ID: boardPage(b.ID), Label: b.Title, Detail: countText(n), Icon: "square.grid.3x2", Tone: needsTone(n), Activity: pageActivity(boardPage(b.ID))})
	}
	items = append(items, sdui.Item{ID: newBoardPage, Label: "New board… (talk it through)", Icon: "plus.bubble", Activity: pageActivity(newBoardPage)})
	items = append(items, a.awayRow(ws))
	list := sdui.WithPickLocal(sdui.List("pages", items, "").WithFilter("Filter cards", 0))
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routePage, map[string]any{pageParam: sdui.X("item.id")}, nil)}
	return list
}

func (a *app) needRows(ws string, needs []Need) []sdui.Item {
	rows := make([]sdui.Item, 0, len(needs))
	for _, n := range needs {
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			continue
		}
		target := a.cardTarget(ws, c.ID)
		rows = append(rows, sdui.Item{ID: target, Label: n.Title, Detail: n.Label, Caption: a.needCaption(ws, c), Icon: "exclamationmark.circle", Tone: "warning", Activity: pageActivity(target)})
	}
	return rows
}

func (a *app) needCaption(ws string, c Card) string {
	b, _ := a.store.board(ws, c.Board)
	text, _ := a.stateLine(b, c)
	if clock := clockLine(a.fallbackOf(ws, c)); clock != "" {
		text += " · " + clock
	}
	return text
}

func boardNeeds(cards []Card, board string) int {
	n := 0
	for _, c := range cards {
		if c.Board == board && needsYou(c.State) {
			n++
		}
	}
	return n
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

func (a *app) needsView(ws string) sdui.Node {
	needs := a.needList(ws)
	header := sdui.Header("Needs you · all boards", sdui.HeaderProps{Icon: "tray", Meta: countText(len(needs))})
	var body sdui.Node
	if len(needs) == 0 {
		body = sdui.Empty("Nothing waits for you")
	} else {
		body = sdui.WithPickLocal(sdui.WithAction(sdui.List(pageNeeds+"/cards", a.needRows(ws, needs), ""), actionOpen))
	}
	return pageKeys(pageNeeds, []string{"cmd+n", "shift+a"}, needsKeyHints, sdui.VStack(header, body))
}

func (a *app) needsAct(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	if ev.Action == actionKey {
		switch combo, _ := stringValue(ev.Value); combo {
		case "cmd+n":
			return a.show(ctx, ev.WorkspaceID, pageIdea, mac)
		case "shift+a":
			return nil, a.toggleAway(ctx, ev)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) cardTarget(ws, card string) string {
	c, ok := a.store.card(ws, card)
	if ok && c.State == stateWaitsForApproval {
		return gatePage(c.Board, c.Step, c.ID)
	}
	return cardPage(card)
}

func (a *app) boardView(ws, ref string) sdui.Node {
	b, ok := a.store.board(ws, ref)
	if !ok {
		return sdui.Empty(textGone)
	}
	cards := a.store.cards(ws, b.ID)
	id := boardPage(b.ID)
	header := sdui.Header(b.Title, sdui.HeaderProps{Icon: "square.grid.3x2", Meta: a.boardMeta(ws, b, cards)},
		sdui.WithAction(sdui.Button(id+"/howto", "How this board works", "questionmark.circle"), actionHowto),
		sdui.WithAction(sdui.Button(id+"/team", "Team", "person.2"), actionTeam),
		sdui.WithAction(sdui.Button(id+"/journal", "Journal", "book"), actionJournal),
	)
	toggle := sdui.WithAction(sdui.Toggle(id+"/automation", b.Automation.On), actionAutomation)
	row := sdui.HStack(sdui.Text("Accepts cards from automation"), sdui.Spacer(), toggle)
	return pageKeys(id, boardKeys, boardKeyHints, sdui.VStack(header, row, a.boardNode(ws, b, cards)))
}

func (a *app) boardMeta(ws string, b Board, cards []Card) string {
	return strings.Join(slices.DeleteFunc([]string{a.teamLine(ws, b, cards), a.automationLine(ws, b)}, func(s string) bool { return s == "" }), " · ")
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
	var parts []string
	for _, r := range b.Roles {
		steps := 0
		var working, queued, asks, waits int
		for _, s := range b.Steps {
			if s.Role != r.ID {
				continue
			}
			steps++
			for _, c := range cards {
				if c.Step != s.ID {
					continue
				}
				switch c.State {
				case stateWorking:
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
			if fills(ag, b, r) {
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
			state = append(state, "asks you")
		case waits > 0:
			state = append(state, "waits for your approval")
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
	for _, col := range b.Columns {
		if col.Kind == columnArchive {
			continue
		}
		var in []Card
		for _, c := range cards {
			if cardColumn(c, b) == col.ID {
				in = append(in, c)
			}
		}
		if col.Kind == columnNeedsYou {
			slices.SortStableFunc(in, func(x, y Card) int {
				return cmp.Or(a.needSince(ws, x).Compare(a.needSince(ws, y)), cmp.Compare(x.Number, y.Number))
			})
		}
		bc := sdui.BoardColumn{ID: col.ID, Title: col.Title, Kind: columnNodeKind(col.Kind), Count: len(in)}
		switch col.Kind {
		case columnBlocked, columnMerge, columnDone:
			bc.Rail = true
		case columnProgress:
			bc.Groups = stepGroups(b, col.ID, in)
		}
		for i, c := range in {
			if i == maxColumnCards {
				bc.More = len(in) - maxColumnCards
				break
			}
			bc.Cards = append(bc.Cards, a.boardCard(ws, b, c, col.Kind == columnProgress))
		}
		columns = append(columns, bc)
	}
	n := sdui.Board(b.ID+"/board", columns)
	n.Props = map[string]any{"action": actionOpenCard}
	return n
}

func (a *app) needSince(ws string, c Card) time.Time {
	if r, ok := a.waitingRequest(ws, c); ok {
		return r.Created
	}
	return c.Updated
}

func stepGroups(b Board, column string, cards []Card) []sdui.BoardGroup {
	var groups []sdui.BoardGroup
	for _, s := range b.Steps {
		if s.Column != column {
			continue
		}
		g := sdui.BoardGroup{ID: s.ID, Title: roleTitle(b, s)}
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
	text, tone := a.stateLine(b, c)
	bc := sdui.BoardCard{
		ID:       c.ID,
		Number:   c.Number,
		Title:    c.Title,
		State:    text,
		Tone:     tone,
		Marks:    cardMarks(c),
		Dots:     routeDots(b, c),
		Activity: pageActivity(a.cardTarget(ws, c.ID)),
		Note:     a.cardNote(ws, c),
	}
	if needsYou(c.State) {
		bc.Fallback = a.fallbackOf(ws, c)
	}
	if grouped {
		bc.Group = c.Step
	}
	return bc
}

func (a *app) stateLine(b Board, c Card) (string, string) {
	s, _ := stepOf(b, c.Step)
	role := roleTitle(b, s)
	switch c.State {
	case stateQueued:
		return role + " · queued", ""
	case stateWorking:
		return role + " · working", ""
	case stateAsksYou:
		return role + " · asks you", "warning"
	case stateWaitsForApproval:
		return role + " · waits for your approval", "warning"
	case stateWaitsForLimit:
		if c.LimitBack != nil {
			return role + " · waits for the limit · back " + c.LimitBack.In(time.Local).Format(clockLayout), ""
		}
		return role + " · waits for the limit", ""
	case stateBlocked:
		return "Blocked · " + cmp.Or(c.Why, "no reason given"), "danger"
	case stateCapReached:
		return cmp.Or(c.Why, role+" went past its round cap"), "danger"
	case stateDone:
		return "Done", ""
	case stateWontDo:
		return "Won't do", ""
	}
	return role + " · " + c.State, ""
}

func cardMarks(c Card) []string {
	var marks []string
	if c.Marks.DecidedForYou {
		marks = append(marks, "decided for you")
	}
	if c.Marks.SkippedByHand != nil {
		marks = append(marks, markSkippedByHand)
	}
	if c.Draft {
		marks = append(marks, "draft")
	}
	return marks
}

func routeDots(b Board, c Card) []string {
	order := routeOrder(b)
	here := slices.Index(order, c.Step)
	dots := make([]string, 0, len(order))
	for i, step := range order {
		switch {
		case c.State == stateDone || (here >= 0 && i < here):
			if c.Marks.SkippedByHand != nil && c.Marks.SkippedByHand.Gate == step {
				dots = append(dots, "skipped")
			} else {
				dots = append(dots, "done")
			}
		case i == here:
			dots = append(dots, "here")
		default:
			dots = append(dots, "ahead")
		}
	}
	return dots
}

func (a *app) cardNote(ws string, c Card) string {
	if c.Where != "" && c.Where != whereLocal {
		return "runs on " + c.Where
	}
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
		return "you"
	case addrAgent:
		if ag, ok := a.store.agent(ws, ref); ok {
			return ag.Name
		}
		return "an agent"
	case addrModel:
		_, model := modelOf(addr)
		if model == "" {
			return "a model"
		}
		return strings.ToUpper(model[:1]) + model[1:] + " (model)"
	case addrSession:
		return "an agent session"
	case addrCron:
		return "cron"
	case addrTrigger:
		return "a trigger"
	}
	return string(addr)
}

func (a *app) waitingRequest(ws string, c Card) (Request, bool) {
	reqs := a.store.requestsOf(ws, c.ID)
	switch c.State {
	case stateAsksYou:
		return openQuestion(reqs, "")
	case stateWaitsForApproval:
		return a.openGateOf(ws, c)
	}
	return givenBack(reqs)
}

func (a *app) fallbackOf(ws string, c Card) *sdui.BoardFallback {
	r, ok := a.waitingRequest(ws, c)
	switch {
	case ok && r.GivenBack:
		return &sdui.BoardFallback{Who: "given back · no fallback · waits for you"}
	case !ok || r.Fallback == nil:
		return &sdui.BoardFallback{Who: "no fallback"}
	}
	fb := &sdui.BoardFallback{Who: a.whoName(ws, r.Fallback.To)}
	switch {
	case r.Paused:
		fb.Paused, fb.Left = true, int(r.PausedLeft.Seconds())
	case r.Deadline != nil:
		fb.Deadline = *r.Deadline
		if r.WaitsForLimit {
			fb.WaitsForLimit = *r.Deadline
		}
	}
	return fb
}

func clockLine(fb *sdui.BoardFallback) string {
	switch {
	case fb == nil:
		return ""
	case fb.Paused:
		return fmt.Sprintf("paused · %d min left", (fb.Left+59)/60)
	case !fb.WaitsForLimit.IsZero():
		return "fallback waits for the limit · from " + fb.WaitsForLimit.In(time.Local).Format(clockLayout)
	case !fb.Deadline.IsZero():
		return "→ " + fb.Who + " at " + fb.Deadline.In(time.Local).Format(clockLayout)
	}
	return fb.Who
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
	case actionHowto:
		return a.show(ctx, ws, kindHowto+":"+board, mac)
	case actionTeam:
		return a.show(ctx, ws, kindTeam+":"+board, mac)
	case actionJournal:
		return a.show(ctx, ws, kindJournal+":"+board, mac)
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
		case "shift+h":
			target = kindHowto + ":" + board
		case "shift+t":
			target = kindTeam + ":" + board
		case "shift+j":
			target = kindJournal + ":" + board
		case "cmd+n":
			target = pageIdea
		case "shift+a":
			return nil, a.toggleAway(ctx, ev)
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
