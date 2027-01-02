package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
)

const (
	actionAddCard  = "addCard"
	actionJoinCard = "joinCard"

	formAddCard = "add"
	formEndEpic = "end"

	memberNeeds    = "needs"
	memberProgress = "progress"
	memberStuck    = "stuck"
	memberWaiting  = "waiting"
	memberDone     = "done"
	memberSkipped  = "skipped"

	nameCosts     = "Time and cost"
	labelPlanning = "Planning and checks"

	foldDone      = "epicDone"
	foldDocuments = "epicDocuments"
	foldDecisions = "epicDecisions"
	foldCosts     = "epicCosts"
)

// epicEvents are the presses of the page of an epic. Their rights are in plugin.json.
var epicEvents = []string{
	actionKey, actionOpen, actionOpenDoc, actionStepDoc, actionOpenSession, actionRevealSession, actionShowThread, actionMoreRows,
	actionPost, actionAttachPick, actionTryAgain, actionBringBack, actionSave, actionPersonBack, actionAskAgain, actionAskOther, actionAskRun,
	actionAgents, actionAttachOpen, actionAttachSearch, actionCloseForm, actionEditOpen, actionEntry, actionPlaceDetach, actionPlaceOpen, actionTimelineOpen,
}

// memberGroups are the groups of the cards on the page, in order.
var memberGroups = []struct{ Key, Title, Tone string }{
	{memberNeeds, "Needs you", toneWarning},
	{memberProgress, "In progress", ""},
	{memberStuck, wordStuck, toneDanger},
	{memberWaiting, "Waiting", ""},
	{memberDone, "Done", ""},
	{memberSkipped, "Skipped", ""},
}

// epicPage is one page of an epic as a client has it open. Form is the sheet over it.
type epicPage struct {
	epicRow
	ID, Form string
	// Names says that the person may read the names of branches, Session that the epic has a session to open.
	Names, Session bool
	// Ask is the question of the epic itself and Gate the page where it is answered. Line is its state when nothing is asked.
	Ask, Gate, Line string
	Cards           []epicMember
	// Choices are the cards that the form Add card offers.
	Choices []epicChoice
	// Refused is why no card can come into the epic now.
	Refused error
	// Costs is empty for a person without the right to read the work, and while nothing is spent.
	Costs []epicCost
	// Result is what the epic brought. From is Accept and land, the card to open when nothing is said.
	Result string
	From   Card
}

// epicMember is a card of an epic as a row of the page.
type epicMember struct {
	Card                                   Card
	Group, Where, Note, Tone, Page, Opened string
}

// epicCost is the time and the cost of one card of the epic, or of the epic itself.
type epicCost struct {
	ID, Label string
	Time      time.Duration
	Spent     amount
	// Worked says that somebody worked on it, also for less than a minute. Known says that its cost is known, and Closed that no more usage comes.
	Worked, Known, Closed bool
	// Least says that some usage is not recorded.
	Least bool
}

func epicPageID(card string) string { return kindEpic + ":" + card }

// epicPageOf gives the page of an epic for an address of its card, so every link to the card opens it. Other addresses stay.
func (s *store) epicPageOf(ws, page string) string {
	kind, ref := pageOf(page)
	base, q := pageQuery(ref)
	if kind != kindCard {
		return page
	}
	if c, ok := s.card(ws, base); !ok || c.Epic == nil {
		return page
	}
	if form := q.Get(queryForm); form != "" {
		return epicPageID(base) + "?" + url.Values{queryForm: {form}}.Encode()
	}
	return epicPageID(base)
}

// wholeBase is where the code of the card would land without its own branch: for a card in a shared branch the base of its epic.
func (s *store) wholeBase(ws string, b Board, c Card) string {
	if e, ok := s.epicOf(ws, c); ok && c.landsShared() {
		return e.Epic.target()
	}
	return baseOf(b)
}

// cardPageView draws the page of a card. An epic has its own page, and only the address of its gate draws the question with the answers.
func (s cardScene) cardPageView(ctx context.Context, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	e, ok := s.store.card(s.ws, base)
	if _, asks := s.acceptOf(s.ws, e); !ok || e.Epic == nil || s.gate && asks {
		return s.cardView(ctx, s.ws, ref, mac)
	}
	b, _ := s.store.board(s.ws, e.Board)
	f := (&app{appState: s.appState, visit: s.visit, me: s.me}).epicFacts(s.ws, e)
	s.loadEpic(ctx, s.ws, e)
	p := s.fillEpic(ctx, s.ws, epicPage{epicRow: epicRow{Board: b, Facts: f, Now: epicState(f)}, ID: cardNodes(ref)})
	return s.epicView(s.ws, p, mac)
}

func (a *app) epicScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	a, p, err := a.openEpic(ctx, r.WorkspaceID, r.Params, r.Person)
	if err != nil {
		return sdui.Screen{}, err
	}
	out := sdui.Screen{Meta: sdui.ScreenMeta{Title: cardTitle(p.Facts.Epic)}}
	a.loadEpic(ctx, r.WorkspaceID, p.Facts.Epic)
	p = a.fillEpic(ctx, r.WorkspaceID, p)
	draw := func(mac bool) sdui.Node {
		return cardNodesFor(a.forReader(r.Route, p.ID, a.epicView(r.WorkspaceID, p, mac)), !mac, "")
	}
	out.Tree = sdui.VStack(forInput(draw(true), "pointer"), forInput(sdui.VStack(draw(false)), "touch"))
	out.State = a.visit.state
	return out, nil
}

// epicFormScreen is the sheet over the page of an epic: Add card or Won't do.
func (a *app) epicFormScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	a, p, err := a.openEpic(ctx, r.WorkspaceID, r.Params, r.Person)
	if err != nil {
		return sdui.Screen{}, err
	}
	out := sdui.Screen{Meta: sdui.ScreenMeta{Title: cardTitle(p.Facts.Epic)}}
	p.Names = a.seesWork()
	switch p.Form {
	case formEndEpic:
	case formAddCard:
		whole := a.store
		if a.me != nil {
			whole = a.me.base.store
		}
		// The minute of a landing does not take the form away from under the typed text: the press says it.
		if err := whole.takesCards(r.WorkspaceID, p.Facts.Epic); !errors.Is(err, errAcceptLands) {
			p.Refused = err
		}
		p.Choices = joinChoices(a.store, whole, r.WorkspaceID, p, func(b Board, c Card) string {
			line, _ := a.at(r.WorkspaceID, c).stateLine(r.WorkspaceID, b, c)
			return line
		})
		out.State = map[string]sdui.StateDef{stateAddMode: {Type: "string", Default: addNew}}
	default:
		return sdui.Screen{}, errNoPage
	}
	out.Tree = a.forReader(r.Route, p.ID, epicForm(p))
	return out, nil
}

// openEpic reads the epic of the address for this person, with the app that has their rights on its board.
func (a *app) openEpic(ctx context.Context, ws string, params sdui.Params, person string) (*app, epicPage, error) {
	if err := a.ensureScreens(ctx, ws); err != nil {
		return nil, epicPage{}, err
	}
	a = a.seenBy(ctx, ws, person)
	e, ok := a.store.card(ws, params[paramCard])
	if !ok || e.Epic == nil {
		return nil, epicPage{}, pluginsdk.ErrGone
	}
	b, ok := a.store.board(ws, e.Board)
	if !ok {
		return nil, epicPage{}, pluginsdk.ErrGone
	}
	p := epicPage{ID: epicPageID(e.ID), Form: params[paramForm]}
	v, err := epicVisit(p.ID, p.Form)
	if err != nil {
		return nil, epicPage{}, err
	}
	a = (&app{appState: a.appState, visit: v, me: a.me}).here(b.ID)
	f := a.epicFacts(ws, e)
	p.epicRow = epicRow{Board: b, Facts: f, Now: epicState(f)}
	return a.at(ws, e), p, nil
}

// epicVisit reads what the client keeps about the page. An address from outside can name one form in place of it.
func epicVisit(id, form string) (*cardVisit, error) {
	v := &cardVisit{}
	switch form {
	case formEdit, formAttach:
		v.Forms = map[string]pageForm{id: {Kind: form}}
	case formAddCard, formEndEpic:
	default:
		if form != "" && json.Unmarshal([]byte(form), v) != nil {
			return nil, errNoPage
		}
	}
	return v.ready(), nil
}

// loadEpic reads the timelines that the thread of the epic and the times of its cards come from.
func (a *app) loadEpic(ctx context.Context, ws string, e Card) {
	ids := []string{e.ID}
	if a.seesWork() {
		for _, c := range a.store.membersOf(ws, e.ID) {
			ids = append(ids, c.ID)
		}
	}
	for _, id := range ids {
		logUI("load the timeline of "+id, a.tl.load(ctx, ws, id))
	}
}

// fillEpic gathers what the page shows, for this person. The nodes come from epicView.
func (a *app) fillEpic(ctx context.Context, ws string, p epicPage) epicPage {
	e, b := p.Facts.Epic, p.Board
	p.Names, p.Session = a.seesWork(), a.menuRun(ws, b, e) != ""
	if p.Facts.Asks[e.ID] {
		n, _ := a.needOf(ws, b, e)
		p.Ask = n.Question
		if page, waits := a.epicGate(ws, e); waits {
			p.Gate = page
		}
	} else if p.Now.Group == groupChecking {
		p.Line, _ = a.stateLine(ws, b, e)
	} else {
		p.Line = a.makingLine(ws, e)
	}
	p.Result, p.From = a.epicWords(ctx, p.Facts)
	for _, c := range p.Facts.Members {
		p.Cards = append(p.Cards, a.epicMember(ws, b, c, p.Facts.Asks[c.ID]))
		if p.Names {
			p.Costs = append(p.Costs, costOf(c, "#"+cardNo(c), a.spendingsOf(ws, b, c)))
		}
	}
	if own := costOf(e, labelPlanning, a.spendingsOf(ws, b, e)); own.counts() {
		p.Costs = append(p.Costs, own)
	}
	if !costTotal(p.Costs).counts() {
		p.Costs = nil
	}
	return p
}

// epicMember says where a card of the epic stands, in the words of the person who reads.
func (a *app) epicMember(ws string, b Board, c Card, asks bool) epicMember {
	a = a.at(ws, c)
	m := epicMember{Card: c, Page: a.cardTarget(ws, c.ID)}
	m.Opened = pageActivity(m.Page)
	m.Group = memberGroup(c, asks, a.atWork(ws, c))
	s, _ := stepOf(b, c.Step)
	label, _ := stepAndRole(b, s)
	line, _ := a.stateLine(ws, b, c)
	switch m.Group {
	case memberNeeds:
		n, _ := a.needOf(ws, b, c)
		m.Note, m.Tone = n.Question, toneWarning
	case memberStuck:
		m.Note, m.Tone = cmp.Or(shownWhy(c.Why), line), toneDanger
	case memberProgress:
		m.Where = label
		if who := a.shownAgent(ws, b, c).Name; who != label {
			m.Where = joinRow(who, label)
		}
	case memberWaiting:
		m.Where = waitingWords(c, c.holding(b), line)
	case memberSkipped:
		m.Where = line
		if c.Ended != nil {
			m.Where = joinRow(line, c.Ended.Reason)
		}
	}
	return m
}

// memberGroup puts a card of the epic into one group. A card out of rounds asks and is stopped: it stands where Needs you has it. Works says that somebody works on it now.
func memberGroup(c Card, asks, works bool) string {
	switch {
	case c.State == stateDone:
		return memberDone
	case c.State == stateWontDo:
		return memberSkipped
	case asks:
		return memberNeeds
	case stopped(c.State):
		return memberStuck
	case works:
		return memberProgress
	}
	return memberWaiting
}

func waitingWords(c Card, held []CardWait, line string) string {
	if c.State != stateWaitsForCard || len(held) == 0 {
		return line
	}
	return "Waits for " + numbersOf(held)
}

func costOf(c Card, label string, s cardSpendings) epicCost {
	works := func(p timePart) bool { return p.Kind == partWork }
	return epicCost{
		ID: c.ID, Label: label, Time: s.times.sums().total(), Spent: s.spend.amount, Closed: closed(c.State), Known: s.spend.Known, Least: s.spend.Known && s.spend.partial(),
		Worked: slices.ContainsFunc(s.times.Visits, func(v timeVisit) bool { return slices.ContainsFunc(v.Parts, works) }),
	}
}

// counts says that the row has something to tell.
func (c epicCost) counts() bool { return c.Worked || c.Known || c.Time >= time.Minute }

// costTotal is the sum of the rows, so it can not differ from them.
func costTotal(rows []epicCost) epicCost {
	out := epicCost{ID: "total", Label: "Total", Closed: true}
	for _, r := range rows {
		out.Time += r.Time
		out.Spent = sumOf([]amount{out.Spent, r.Spent})
		out.Worked, out.Known, out.Closed = out.Worked || r.Worked, out.Known || r.Known, out.Closed && r.Closed
		out.Least = out.Least || r.Least || r.counts() && !r.Known
	}
	return out
}

func (c epicCost) words() (span, cost string) {
	switch {
	case !c.counts():
		return partNotStarted, ""
	case c.Worked || c.Time >= time.Minute:
		span = awayDuration(c.Time)
	}
	switch {
	case !c.Known && c.Closed:
		cost = textNoRecord
	case !c.Known:
		cost = textNoUsage
	case c.Least:
		cost = atLeast + c.Spent.dollars()
	default:
		cost = c.Spent.dollars()
	}
	return span, cost
}

// costRows has one line for a card: a table does not fit the narrowest column at the right. The sums are strong, so they keep their line there and a long label wraps.
// A cost goes below its time when one of them is more than a number, and when no cost is known, it is said once below the rows.
func costRows(costs []epicCost) sdui.Node {
	var rows []sdui.Node
	total := costTotal(costs)
	for _, c := range append(slices.Clone(costs), total) {
		span, cost := c.words()
		below := ""
		switch {
		case span == "":
			span = cost
		case c.Known && !c.Least && c.Time >= time.Minute:
			span = joinRow(span, cost)
		case total.Known:
			below = cost
		}
		row := sdui.HStack(sdui.WithLines(sdui.MutedText(c.Label), wholeTitle), sdui.Spacer(), sdui.StrongText(span))
		if below != "" {
			row = sdui.WithGap(sdui.VStack(row, sdui.HStack(sdui.Spacer(), sdui.MutedText(below))), 2)
		}
		rows = append(rows, row)
	}
	note := "Cost at API rates"
	if !total.Known {
		_, note = total.words()
	}
	return sdui.WithGap(sdui.VStack(append(rows, sdui.MutedText(note))...), formGap)
}

// epicForm is a sheet over the page.
func epicForm(p epicPage) sdui.Node {
	if p.Form == formAddCard {
		return addCardForm(p)
	}
	return endEpicForm(p.ID+"/form", p.Facts.Epic, openOf(p.Facts.Members), p.Names, actionWontDo, sheetCancel(p.ID+"/form/cancel", sdui.VariantGhost))
}

// epicView is the page of an epic for a pointer or for touch.
func (a *app) epicView(ws string, p epicPage, mac bool) sdui.Node {
	e, b, id := p.Facts.Epic, p.Board, p.ID
	f := a.form(ws, id)
	if f.Kind == formAttach && !a.mayAttach(e) {
		f = pageForm{}
	}
	if f.Kind == formAttach && !mac {
		return a.attachFormView(ws, id, e, f.Attach)
	}
	var body []sdui.Node
	if mac {
		body = append(body, sdui.WithLines(sdui.TitleText(e.Title), wholeTitle))
	}
	body = append(body, epicRequest(id, e, mac)...)
	switch f.Kind {
	case formAttach:
		body = append(body, a.attachForm(ws, id, e, f.Attach, mac))
	case formEdit:
		body = append(body, epicEdit(id, b, e))
	}
	if e.State == stateWontDo {
		body = append(body, sdui.Card("", iconClose, a.closedNode(ws, b, e, id+"/bringBack")))
	} else {
		body = append(body, p.state(mac)...)
	}
	if e.State == stateDone {
		body = append(body, a.epicResultNodes(ws, p, mac)...)
	}
	body = slices.Concat(body, p.count(), p.groups(a.visit, mac))
	facts := a.decidedFacts(ws, b, e)
	blocks := cardBlocks{paths: map[string]string{}}
	path := func(d dossier.Version) string { return a.versionPath(ws, e.ID, d) }
	blocks.documentNodes(id, documentRowsOf(facts), path, mac)
	a.decisionNodes(&blocks, id, decidedRows(facts), path, mac)
	blocks.placeNodes(id, a.placeItems(ws, e, true, mac), mac)
	if len(blocks.documents) > 0 {
		body = append(body, foldNode(a.visit, id, foldDocuments, counted("Documents", blocks.papers), blocks.documents...))
	}
	if len(blocks.decisions) > 0 {
		body = append(body, foldNode(a.visit, id, foldDecisions, counted("Decisions", blocks.decided), blocks.decisions...))
	}
	if len(blocks.places) > 0 {
		body = append(body, section(append([]sdui.Node{sdui.StrongText(namePlaces)}, blocks.places...)...))
	}
	posts, thread := a.threadRows(ws, id, b, e, facts.Entries, nil, mac)
	thread = append([]sdui.Node{sdui.StrongText(counted(nameThread, posts))}, thread...)
	if mac {
		thread = append(thread, pageRows(id+"/thread", sdui.Item{ID: timelinePage(e.ID), Label: "Open timeline", Caption: "moves and posts", Icon: "clock.arrow.circlepath"}))
	}
	body = append(body, section(thread...))
	header := epicHeader(p, a.attachButtons(id, e), mac)
	foot := postForm(id, a.postField(ws, b, e), mac)
	if f.Kind == formAskRun {
		if foot = a.askRunForm(ws, id, b, e, f.Step, "", mac); mac {
			foot = sdui.VStack(sdui.Divider(), foot)
		}
	}
	return p.layout(header, body, foot, epicKeys(f.Kind, mac), a.visit, mac)
}

// epicResultNodes are the words of what the epic brought, or Accept and land to open when it has none.
func (a *app) epicResultNodes(ws string, p epicPage, mac bool) []sdui.Node {
	var words sdui.Node
	switch {
	case p.Result != "":
		words = a.prose(ws, p.Facts.Epic, p.Result)
	case p.From.ID != "":
		i := slices.IndexFunc(p.Cards, func(m epicMember) bool { return m.Card.ID == p.From.ID })
		if i < 0 {
			return nil
		}
		words = pageRows(p.ID+"/result", p.Cards[i].item(mac))
	default:
		return nil
	}
	return []sdui.Node{section(sdui.StrongText("Result"), words)}
}

// epicRequest is what the user asked for: its first lines, and the whole text one press away.
func epicRequest(id string, e Card, mac bool) []sdui.Node {
	if !mac {
		return leadRow(id, e)
	}
	var out []sdui.Node
	if lead := e.leadText(); lead != "" {
		out = append(out, sdui.WithLines(sdui.MutedText(lead), leadLines))
	}
	if row, ok := descriptionRow(e); ok {
		out = append(out, pageRows(id+"/lead", row))
	}
	return out
}

// state is the card with what the epic itself needs: the reason of git, its question, or how it ended.
func (p epicPage) state(mac bool) []sdui.Node {
	e := p.Facts.Epic
	button := func(node, label, action string) sdui.Node {
		n := sdui.WithVariant(sdui.WithAction(sdui.Button(p.ID+"/"+node, label, ""), action), sdui.VariantPrimary)
		if mac {
			n = sdui.HStack(n)
		}
		return n
	}
	switch {
	case stopped(e.State):
		return []sdui.Node{sdui.Card(toneDanger, "exclamationmark.triangle", sdui.WithLines(sdui.StrongText(capital(cmp.Or(shownWhy(e.Why), "no reason given"))), wholeTitle), button("stuck/again", labelAgain, actionTryAgain))}
	case e.State == stateDone:
		return []sdui.Node{sdui.Card("success", "checkmark", sdui.StrongText("Done"))}
	case p.Ask != "":
		nodes := []sdui.Node{sdui.WithLines(sdui.StrongText(p.Ask), wholeTitle)}
		switch {
		case p.Gate != "":
			nodes = append(nodes, pageRows(p.ID+"/ask", sdui.Item{ID: p.Gate, Label: labelDecide, Icon: "checkmark.seal"}))
		case p.Session:
			nodes = append(nodes, button("ask/agents", "Open in Agents", actionAgents))
		}
		return []sdui.Node{sdui.Card(toneWarning, "", nodes...)}
	case p.Line != "":
		return []sdui.Node{sdui.MutedText(p.Line)}
	}
	return nil
}

// count is how far the epic is, with Add card, and where its work lands.
func (p epicPage) count() []sdui.Node {
	e := p.Facts.Epic
	lands := sdui.WithLines(sdui.MutedText(epicLands(e.Epic.Lands, e.Epic.Branch, e.Epic.target(), p.Names)), wholeTitle)
	if p.Now.Count.Total == 0 {
		return []sdui.Node{lands}
	}
	words := p.Now.Count.String()
	if n := p.Now.Count.Left; n > 0 {
		words = joinRow(words, strconv.Itoa(n)+" skipped")
	}
	row := []sdui.Node{sdui.StrongText(words)}
	if epicTakes(e) == nil {
		row = append(row, sdui.Spacer(), epicSheet(sdui.Button(p.ID+"/add", labelAddCard, "plus"), e, formAddCard))
	}
	return []sdui.Node{sdui.Card("", "", spaced(row...), lands)}
}

// epicPlace is the page of an epic, or the sheet over it for a form that has one.
func epicPlace(epic, form string) place {
	at := place{screenEpic, sdui.Params{paramCard: epic, paramForm: form}}
	if form == formAddCard || form == formEndEpic {
		at.Route = screenEpicForm
	}
	return at
}

// epicSheet makes the button open a form over the page. Only a person who may act on the board gets it.
func epicSheet(button sdui.Node, e Card, form string) sdui.Node {
	n := onTap(button, epicPlace(e.ID, form).act(sdui.DoPresent))
	n.Right = contract.RightBoardAct
	return n
}

// endEpicEntry is Won't do in the menu of an epic and of its Accept and land: both open one sheet.
func endEpicEntry(id string, e Card) sdui.Node {
	return sdui.WithMenu(epicSheet(sdui.WithVariant(sdui.Button(id+"/wontDo", "Won't do", iconClose), sdui.VariantDanger), e, formEndEpic), sdui.MenuWords{Label: "Won't do", Group: menuClose})
}

func (p epicPage) groups(v *cardVisit, mac bool) []sdui.Node {
	var out []sdui.Node
	for _, g := range memberGroups {
		var rows []sdui.Item
		for _, m := range p.Cards {
			if m.Group == g.Key {
				rows = append(rows, m.item(mac))
			}
		}
		if len(rows) == 0 {
			continue
		}
		title, list := counted(g.Title, len(rows)), pageRows(p.ID+"/cards/"+g.Key, rows...)
		if g.Key == memberDone {
			out = append(out, foldNode(v, p.ID, foldDone, title, list))
			continue
		}
		out = append(out, section(sdui.WithTone(sdui.StrongText(title), g.Tone), list))
	}
	return out
}

func (m epicMember) item(mac bool) sdui.Item {
	it := sdui.Item{ID: m.Page, Lead: "#" + cardNo(m.Card), Label: m.Card.Title, Strong: true, Detail: m.Where, Excerpt: m.Note, ExcerptTone: m.Tone}
	if !mac {
		it.Activity = m.Opened
	}
	return it
}

// foldNode is a row that shows and hides its nodes. Only the client keeps if it is open.
func foldNode(v *cardVisit, id, state, label string, nodes ...sdui.Node) sdui.Node {
	if v.state == nil {
		v.state = map[string]sdui.StateDef{}
	}
	v.state[state] = sdui.StateDef{Type: "bool", Default: false, Scope: sdui.ScopeKept}
	return foldRows(id, state, label, nodes...)
}

// foldRows is the same for a page that declares the state by itself.
func foldRows(id, state, label string, nodes ...sdui.Node) sdui.Node {
	row := func(node, icon string) sdui.Node {
		list := sdui.List(id+"/fold/"+state+node, []sdui.Item{{ID: state, Label: label, Icon: icon}}, "")
		return sdui.WithOn(list, sdui.OnSelect, sdui.Action{Do: sdui.DoToggle, State: state})
	}
	closed, open := row("", "chevron.right"), section(append([]sdui.Node{row("/open", "chevron.down")}, nodes...)...)
	closed.ShowIf, open.ShowIf = sdui.Expr("!"+state), sdui.Expr(state)
	return sdui.VStack(closed, open)
}

func counted(name string, n int) string {
	if n == 0 {
		return name
	}
	return name + keySeparator + strconv.Itoa(n)
}

func epicEdit(id string, b Board, e Card) sdui.Node {
	seen := editRevision(e, b)
	save := sdui.WithForm(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/save", "Save", ""), actionSave), sdui.VariantPrimary))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	form := sdui.Form(id+"/form", sdui.TextField(id+"/form/title", e.Title, "Title"), sdui.WithLines(sdui.TextField(id+"/form/text", e.Text, "Text"), 6),
		spaced(withSeen(save, actionSave, seen), cancel))
	return withSeen(sdui.WithAction(form, actionSave), actionSave, seen)
}

// epicHeader has the menu of a card without what needs a step or code of its own.
func epicHeader(p epicPage, attach []sdui.Node, mac bool) sdui.Node {
	e := p.Facts.Epic
	var actions []sdui.Node
	entry := func(node, label, icon, action, group string) {
		actions = append(actions, sdui.WithMenu(sdui.WithAction(sdui.Button(p.ID+node, label, icon), action), sdui.MenuWords{Label: label, Group: group}))
	}
	if p.Session {
		entry("/agentsOpen", "Open in Agents", "bubble.left", actionAgents, menuOpen)
	}
	entry("/timelineOpen", nameTimeline, "clock.arrow.circlepath", actionTimelineOpen, menuOpen)
	entry("/editOpen", "Edit", "pencil", actionEditOpen, menuCard)
	actions = append(actions, attach...)
	if !closed(e.State) {
		actions = append(actions, endEpicEntry(p.ID, e))
	}
	tones := map[string]string{groupNeeds: toneWarning, groupDone: "success"}
	state := &sdui.HeaderState{Place: p.Now.Word, Tone: tones[p.Now.Group]}
	switch {
	case e.State == stateWontDo:
		state.Tone = ""
	case stopped(e.State):
		state.Tone = toneDanger
	}
	return sdui.Header(cardTitle(e), sdui.HeaderProps{Number: "#" + cardNo(e), Meta: joinRow("Epic", p.Board.Title), State: state, Large: true}, actions...)
}

func epicKeys(form string, mac bool) []pageAction {
	if form == formAskRun {
		return joinActions(gateFormActions(form, true), subpageLeave(form, mac))
	}
	return joinActions(threadActions(mac), subpageLeave("", mac))
}

// layout puts Time and cost in the right column on the Mac and in a fold where there is no room for it.
func (p epicPage) layout(header sdui.Node, body []sdui.Node, foot sdui.Node, keys []pageAction, v *cardVisit, mac bool) sdui.Node {
	costs := costRows(p.Costs)
	span, cost := costTotal(p.Costs).words()
	if !mac {
		if len(p.Costs) > 0 {
			body = append(body, foldNode(v, p.ID, foldCosts, joinRow(nameCosts, span, cost), sdui.Card("", "", costs)))
		}
		page := sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetPage)
		return pageKeys(p.ID, keys, touchPage(header, page, foot))
	}
	if len(p.Costs) > 0 {
		body = append(body, sdui.AsideFold(p.ID+"/side", nameCosts, span, cost))
	}
	reading := sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetReading)
	main := sdui.VStack(sdui.Scroll(sdui.WithInset(sdui.VStack(reading), sdui.InsetPage)), sdui.WithInset(sdui.VStack(foot), sdui.InsetReading))
	if len(p.Costs) == 0 {
		return pageKeys(p.ID, keys, sdui.VStack(header, main))
	}
	side := sdui.Scroll(sdui.WithInset(sdui.VStack(section(sdui.StrongText(nameCosts), costs)), sdui.InsetPage))
	return pageKeys(p.ID, keys, sdui.VStack(header, sdui.WithAsideColumn(sdui.Split("horizontal", main, side))))
}

// epicLink is the epic in the header of one of its cards.
func (s cardSheet) epicLink() *sdui.EpicLink {
	link, _ := s.store.epicTile(s.ws, s.c)
	return link
}

// addedLine says who added the card to its epic and why.
func (s cardSheet) addedLine() []sdui.Node {
	in := s.c.InEpic
	if in == nil || in.FromCut || in.By == "" {
		return nil
	}
	return []sdui.Node{sdui.WithLines(sdui.MutedText(joinRow("Added by "+s.whoName(s.ws, in.By), in.Why)), wholeTitle)}
}

func (a *app) onEpic(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	a, p, err := a.openEpic(ctx, ev.WorkspaceID, ev.Params, "")
	if err != nil {
		return sdui.Result{}, err
	}
	touch := cleanTouch(&ev)
	if err := a.mayKey(kindEpic, ev); err != nil {
		return sdui.Result{}, err
	}
	before, e := a.visit.encoded(), p.Facts.Epic
	var out any
	switch ev.Action {
	case actionKey:
		if a.form(ev.WorkspaceID, p.ID).Kind != "" {
			a.setForm(ev.WorkspaceID, p.ID, pageForm{})
			break
		}
		out, err = a.subpageAct(ctx, ev, p.ID, !touch)
	case actionOpen, actionOpenDoc, actionOpenSession, actionRevealSession:
		out, err = a.act(ctx, ev, p.ID, !touch)
	default:
		out, err = a.onCard(ctx, ev, p.ID, e.ID, !touch)
	}
	if err != nil {
		return sdui.Result{}, err
	}
	return a.visit.reply(ctx, a, ev, before, out)
}

func (a *app) onEpicForm(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	a, p, err := a.openEpic(ctx, ev.WorkspaceID, ev.Params, "")
	if err != nil {
		return sdui.Result{}, err
	}
	if ev.Action != actionWontDo {
		return a.addCardAct(ctx, p, ev)
	}
	if err := a.setWontDo(ctx, ev, p.Facts.Epic.ID, true); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}
