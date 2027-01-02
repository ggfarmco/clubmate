package main

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
)

const (
	labelWhat = "What"
	labelWhy  = "Why"
	labelHow  = "How"

	headChanged  = "What changed"
	headNotDone  = "Not done"
	headAfter    = "After the merge"
	headDocs     = "Documents"
	labelSession = "Open session"

	stagesSuffix  = "/stages"
	changedSuffix = "/changed"
	runSuffix     = "/run/"

	mostFiles  = 8
	longReason = 120
)

var (
	errNoAgentSession = errors.New("this card has no session on this Mac")
	errNotOfCard      = errors.New("this session is not of this card")
)

// cardSheet is one card as its page reads it. The page, its gate and its Details are drawn from it.
type cardSheet struct {
	*app
	ws, id string
	b      Board
	c      Card
	q      url.Values
	f      pageForm
	mac    bool

	parent     Card
	isPart     bool
	line, asks lineWords
	askWait    string
	op         opinionsView
}

func (a *app) sheetOf(ws, id, ref string, mac bool) (cardSheet, bool) {
	base, q := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	b, found := a.store.board(ws, c.Board)
	if !ok || !found {
		return cardSheet{}, false
	}
	a.dropTalkForm(ws, id, c)
	a.dropReview(ws, id, c)
	s := cardSheet{app: a, ws: ws, id: id, b: b, c: c, q: q, f: a.shownForm(ws, id, c, q, mac), mac: mac}
	s.parent, s.isPart = a.store.parentOf(ws, c)
	s.op = a.opinionsOf(ws, id, b, c, mac)
	in := a.lineOf(ws, b, c)
	in.Narrow = !mac
	s.line, s.asks, s.askWait = firstLine(in), in.asks(), in.Wait
	for _, w := range []*lineWords{&s.line, &s.asks} {
		if w.Tone == toneWarning {
			w.Tone = a.alert(w.Tone)
		}
	}
	return s, true
}

func (a *app) cardView(ctx context.Context, ws, ref string, mac bool) sdui.Node {
	id := cardNodes(ref)
	if _, q := pageQuery(ref); asksTimeline(q) {
		return a.timelineView(ws, id, ref, mac)
	}
	s, ok := a.sheetOf(ws, id, ref, mac)
	if !ok {
		return sdui.Empty(textGone)
	}
	if !mac && isWaitForm(s.f.Kind) && a.mayWait(s.c) {
		return a.waitFormView(ws, id, s.b, s.c, s.f)
	}
	if !mac && s.f.Kind == formAttach && a.mayAttach(s.c) {
		return a.attachFormView(ws, id, s.c, s.f.Attach)
	}
	if r, ok := a.acceptOf(ws, s.c); ok {
		return s.accept(ctx, r)
	}
	if s.f.Kind == formAsk || s.f.Kind == formBack {
		a.setForm(ws, id, pageForm{})
		s.f = pageForm{}
	}
	return s.page(ctx)
}

// page is the card while no gate of it waits for an answer. A done card says what changed in place of what was asked, when its last step told that in words.
func (s cardSheet) page(ctx context.Context) sdui.Node {
	form, state := s.formNodes(), s.state()
	above := slices.Concat(form, state.top)
	body := above
	if s.mac || len(above) > 0 {
		body = append(body, sdui.WithLines(sdui.TitleText(s.c.Title), titleLines))
	}
	var outcome []sdui.Node
	told := false
	if s.c.State == stateDone {
		outcome, told = s.outcome(ctx)
	}
	if !told {
		body = append(body, s.brief(true)...)
	}
	if !closed(s.c.State) {
		if n, ok := s.stages(); ok {
			body = append(body, n)
		}
	}
	if len(state.top) == 0 {
		body = append(body, s.atNow(len(state.mid) > 0)...)
	}
	body = append(body, state.mid...)
	body = append(body, s.people()...)
	body = append(body, state.after...)
	body = append(body, s.panels(s.ws, s.b, s.c, s.op)...)
	body = append(body, outcome...)
	docs, stops := s.papers()
	body = append(body, docs...)
	if list, ok := s.reviewShown(s.ws, s.id, s.c); ok && s.f.Kind == formReview {
		body = append(body, list.node(s.id))
	}
	keyed := s.cardKeyed()
	keyed.StuckAct = state.act
	keyed.Rows, keyed.RowAt = len(stops.stops) > 0, slices.Contains(stops.stops, stops.at)
	return s.frame(len(above) > 0, cardActions(keyed), body, nil)
}

// frame puts the body under the header of the card. The phone draws the title above the body, except when something on the page comes first.
func (s cardSheet) frame(below bool, keys []pageAction, body, foot []sdui.Node) sdui.Node {
	header := s.cardHeader()
	if below && !s.mac {
		header = sdui.WithTitleBelow(header)
	}
	nodes := []sdui.Node{header, sdui.Scroll(gateInset(s.mac, sectionGap, body...))}
	if len(foot) > 0 {
		nodes = append(nodes, sdui.VStack(append([]sdui.Node{sdui.Divider()}, foot...)...))
	}
	return pageKeys(s.id, keys, sdui.VStack(nodes...))
}

// formNodes is the form that the user opened from the menu of the card.
func (s cardSheet) formNodes() []sdui.Node {
	switch kind := s.f.Kind; {
	case kind == formAskRun:
		return []sdui.Node{s.askRunForm(s.ws, s.id, s.b, s.c, s.f.Step, "", s.mac)}
	case isWaitForm(kind):
		return []sdui.Node{s.waitFormNode(s.ws, s.id, s.b, s.c, s.f, s.mac)}
	case kind == formAttach && s.mayAttach(s.c):
		return []sdui.Node{s.attachForm(s.ws, s.id, s.c, s.f.Attach, s.mac)}
	case formOnTop(kind), kind == formWithout:
		return []sdui.Node{s.cardForm(s.ws, s.id, s.b, s.c, s.f, s.mac)}
	}
	return nil
}

// cardState is what the card says of itself: top stands above the title since it asks for something, mid takes the place of the sentence of now.
type cardState struct {
	top   []sdui.Node
	mid   []sdui.Node
	after []sdui.Node
	act   string
}

func (s cardSheet) state() cardState {
	ws, id, b, c, free := s.ws, s.id, s.b, s.c, s.mac && s.f.Kind == ""
	stuck, isStuck := stuckOf(c)
	closing, suggested := s.store.closeAsk(ws, c)
	doc, _, inDoc := s.docOnCard(ws, c)
	acts := s.op.lineActs(id, c, free)
	var out cardState
	prs := s.prNodes(ws, id, b, c)
	if n, ok := s.decidedNode(ws, id, b, c); ok && c.State != stateWaitsForCard {
		out.after = append(out.after, n)
	}
	switch {
	case suggested:
		out.top = []sdui.Node{askCard(id, s.asks, s.mac, s.closeNode(id, c, closing, free))}
	case c.State == stateWontDo && !s.isPart:
		out.mid = []sdui.Node{sdui.Card("", iconClose, s.closedNode(ws, b, c, id+"/bringBack"))}
	case inDoc:
		out.top = []sdui.Node{s.askCard(docBlock(id, doc, s.mac, free))}
	case s.asksNow(ws, c):
		out.top = []sdui.Node{s.askCard(s.questionNode(ws, id, b, c, s.mac, s.f.Kind == ""))}
	case isStuck && !s.isPart:
		card, act := s.stuckBranchNode(id, b, c, stuck, s.f.Kind != "", s.mac)
		out.top, out.act = []sdui.Node{card}, act
	case stuckOnPR(c), c.PR != nil && c.State == statePRClosed:
		out.top, prs = prs, nil
	case c.PR != nil && c.State == statePullRequest:
		out.mid, prs = prs, nil
	case c.State == stateDone && !s.isPart:
		out.mid = []sdui.Node{s.doneNode(b, c)}
	case s.offersWaysOut(c, s.isPart):
		ways := wayOutButtons(id, b, free, s.op.retry || s.line.Primary)
		if free && !s.op.retry && !s.line.Primary {
			out.act = labelAgain
		}
		out.top, acts = []sdui.Node{s.stuckCardNode(append(acts, ways...))}, nil
	}
	if s.line.Primary {
		out.top = append([]sdui.Node{lineNode(id, s.line, s.liveLine(ws, c), s.mac)}, out.top...)
	}
	if len(acts) > 0 {
		out.mid = append([]sdui.Node{sdui.WithGap(sdui.HStack(acts...), buttonGap)}, out.mid...)
	}
	if n, ok := s.returnedGate(); ok {
		out.top = append(out.top, n)
	}
	out.after = append(out.after, prs...)
	return out
}

// askCard is a question of an agent. The name and the way to its session stand above the question.
func (s cardSheet) askCard(question sdui.Node) sdui.Node {
	who, asks := s.shownAgent(s.ws, s.b, s.c), s.asks
	if who.Name != "" && strings.HasSuffix(asks.Text, "asks you") {
		asks.Text, asks.Detail = who.Name+" asks", s.askWait
	}
	card := askCard(s.id, asks, s.mac, question)
	if who.Opens {
		card.Children[0] = spaced(card.Children[0], sdui.Spacer(), sdui.WithVariant(s.sessionButton(who, labelSession), sdui.VariantGhost))
	}
	return card
}

func (s cardSheet) sessionButton(who shownAgent, label string) sdui.Node {
	return sdui.WithAction(sdui.Button(s.id+runSuffix+who.Run, label, "arrow.up.right"), actionCardSession)
}

// stuckCardNode is the reason of a stuck card with its ways out.
func (s cardSheet) stuckCardNode(ways []sdui.Node) sdui.Node {
	reason := capital(strings.TrimSpace(s.line.Detail))
	title := sdui.TitleText(reason)
	if s.mac {
		title = sdui.WithLines(title, headingLines)
	}
	head := []sdui.Node{title}
	if reason == "" || len([]rune(reason)) > longReason {
		head = []sdui.Node{sdui.StrongText(s.line.Text), sdui.Text(reason)}
	}
	return sdui.Card(toneDanger, "", append(head, sdui.WithWrap(sdui.WithGap(sdui.HStack(ways...), buttonGap)))...)
}

// returnedGate is the way to the gate that came back to the user while the card is stuck.
func (s cardSheet) returnedGate() (sdui.Node, bool) {
	r, ok := s.stuckReturn(s.ws, s.b, s.c)
	if !ok {
		return sdui.Node{}, false
	}
	decide := sdui.WithAction(sdui.Button(s.id+"/toGate", labelDecide, "checkmark.seal"), actionToGate)
	return sdui.Card(s.alert(toneWarning), "", sdui.WithLines(sdui.TitleText(s.givenBackQuestion(s.b, r)), headingLines), sdui.HStack(sdui.WithVariant(decide, sdui.VariantPrimary))), true
}

// stuckReturn is the gate that came back to the user while the card is stuck. The page shows first why it is stuck.
func (a *app) stuckReturn(ws string, b Board, c Card) (Request, bool) {
	r, ok := a.givenBackGate(ws, c)
	return r, ok && !a.watches() && stopped(c.State) && a.mayAnswerHere(ws, b, r) == nil
}

// chooseGate opens the gate that the page of the card does not ask about by itself.
func (a *app) chooseGate(ws string, c Card) {
	r, ok := a.store.waitingGate(ws, c)
	if !ok {
		r, ok = a.givenBackGate(ws, c)
	}
	if ok && a.visit != nil {
		a.visit.Decides = r.ID
	}
}

// brief is What, Why and How. A card that has none shows the start of its text, and the row opens all of it.
func (s cardSheet) brief(all bool) []sdui.Node {
	if s.c.Brief == nil {
		return leadRow(s.id, s.c)
	}
	var rows []sdui.Node
	add := func(label, text string) {
		if text != "" {
			rows = append(rows, sdui.WithLabelled(sdui.WithGap(sdui.HStack(sdui.MutedText(label), sdui.Text(text)), labelGap)))
		}
	}
	if all {
		add(labelWhat, s.c.Brief.What)
	}
	add(labelWhy, s.c.Brief.Why)
	if all {
		add(labelHow, s.c.Brief.How)
	}
	if len(rows) == 0 {
		return leadRow(s.id, s.c)
	}
	out := []sdui.Node{sdui.WithGap(sdui.VStack(rows...), headingGap)}
	if all && s.c.Brief.What == "" {
		out = append(leadRow(s.id, s.c), out...)
	}
	return out
}

// entries is the timeline as this person may read it.
func (s cardSheet) entries() []Entry {
	return s.readable(s.tl.list(s.ws, s.c.ID, 0, s.tl.count(s.ws, s.c.ID))...)
}

func (s cardSheet) stages() (sdui.Node, bool) {
	items := stagesOf(s.b, s.c, s.timesOf(s.ws, s.b, s.c).Visits, s.entries())
	if len(items) == 0 {
		return sdui.Node{}, false
	}
	now := ""
	for _, st := range items {
		if st.State == sdui.StageNow {
			now = st.Title
		}
	}
	return sdui.Stages(s.id+stagesSuffix, items, sdui.MutedText(now)), true
}

// atNow is the sentence of now and the agent that works on the card.
func (s cardSheet) atNow(said bool) []sdui.Node {
	var rows []sdui.Node
	if text := s.nowText(); text != "" && !said {
		n := sdui.Text(text)
		if s.line.Tone != "" && s.halted() {
			n = sdui.WithTone(n, s.line.Tone)
		}
		rows = append(rows, n)
	}
	who := s.shownAgent(s.ws, s.b, s.c)
	switch {
	case who.Name == "":
	case who.Opens:
		rows = append(rows, sdui.WithDetail(sdui.WithFill(sdui.WithAction(sdui.Button(s.id+runSuffix+who.Run, who.Name, "text.bubble"), actionCardSession)), labelSession))
	default:
		rows = append(rows, sdui.MutedText(who.Name))
	}
	if len(rows) == 0 {
		return nil
	}
	return []sdui.Node{sdui.WithGap(sdui.VStack(rows...), answerGap)}
}

// halted says that the card waits for something that no agent moves on.
func (s cardSheet) halted() bool {
	waits := []string{stateWaitsForCard, statePullRequest, statePRClosed, stateWaitsForLimit, stateCouncil}
	return s.line.Tone != "" || s.line.People || slices.Contains(waits, s.c.State)
}

func (s cardSheet) nowText() string {
	f := nowFacts{Line: joinRow(s.line.Text, s.line.Detail), Halted: s.halted(), Live: s.liveLine(s.ws, s.c)}
	if s.c.Now != nil {
		f.Now = s.c.Now.Text
	}
	if back, ok := returnOf(s.entries(), s.c.Step); ok && f.Now == "" {
		f.Back = leadOf(back.Note, "")
		if g := s.c.YesGone; g != nil && g.To == s.c.Step && back.From == g.From && slices.Contains(back.Entry.Cards, g.Card) {
			f.Back = g.Why
		}
		if f.Back == "" {
			f.Back = s.entryWho(s.ws, back.Entry) + " sent it back from " + placeName(s.b, back.From)
		}
		f.Back = clip(f.Back, clippedPostChars)
	}
	return nowLine(f)
}

// people are the persons, the cards and the branch that this card waits for or works with.
func (s cardSheet) people() []sdui.Node {
	out := s.askRows(s.ws, s.id, s.c)
	if n, ok := s.waitsNode(s.ws, s.id, s.c, s.q.Get(queryAll) == allBusy, s.mac); ok {
		out = append(out, n)
	}
	if !isWaitForm(s.f.Kind) {
		out = append(out, s.cardWaits(s.ws, s.id, s.b, s.c, s.mac)...)
	}
	if n, ok := s.awaitedNode(s.ws, s.id, s.c, s.q.Get(queryAll) == allWaiters, s.mac); ok {
		out = append(out, n)
	}
	out = append(out, s.addedLine()...)
	if n, ok := s.landsLine(s.ws, s.b, s.c); ok && s.c.State != stateDone {
		out = append(out, n)
	}
	return out
}

// outcome is what a done card changed.
func (s cardSheet) outcome(ctx context.Context) ([]sdui.Node, bool) {
	said, told := s.resultOf(ctx, s.c)
	_, later := splitChecks(said.Check)
	var out []sdui.Node
	files, ok := s.landedFiles(s.ws, s.c)
	if changed := s.changed(said.Changed, files, ok && s.seesWork(), false); changed != nil {
		out = append(out, *changed)
	}
	out = append(out, textList(headNotDone, said.NotDone)...)
	if !s.watches() {
		out = append(out, textList(headAfter, later)...)
	}
	return out, told
}

func (a *app) resultOf(ctx context.Context, c Card) (StepResult, bool) {
	if c.ResultRun == "" {
		return StepResult{}, false
	}
	said, err := a.exec.Result(ctx, c.ResultRun)
	if !a.seesWork() {
		said.Changed, said.Check, said.NotDone = withoutPlaces(said.Changed), eachWithoutPlaces(said.Check), eachWithoutPlaces(said.NotDone)
	}
	return said, err == nil && said.Changed != ""
}

// changed is the text of what changed with the list of files behind its count.
func (s cardSheet) changed(text string, files dossier.FileList, ready, opens bool) *sdui.Node {
	var nodes []sdui.Node
	switch {
	case ready && files.Files > 0:
		nodes = append(nodes, s.fileList(files, opens))
	case text == "":
		return nil
	default:
		nodes = append(nodes, sdui.StrongText(headChanged))
	}
	if text != "" {
		nodes = append(nodes, sdui.Markdown(text))
	}
	n := section(nodes...)
	return &n
}

func (s cardSheet) fileList(l dossier.FileList, opens bool) sdui.Node {
	p := sdui.FileListProps{Title: headChanged, Files: l.Files, Added: l.Added, Removed: l.Removed, Rest: l.Rest}
	rows := l.Rows
	if left := len(rows) - mostFiles; left > 0 && !s.unfolded(s.id+changedSuffix) {
		rows, p.More, p.MoreAction = rows[:mostFiles], left, actionMoreRows
	}
	if opens {
		p.Action = actionReviewFile
	}
	for _, f := range rows {
		p.Rows = append(p.Rows, fileRow(f))
	}
	older := headingNote(headChanged, diffWords(DiffStat{Files: l.Files, Added: l.Added, Removed: l.Removed}))
	return sdui.FileList(s.id+changedSuffix, p, older)
}

func fileRow(f dossier.FileRow) sdui.FileRow {
	out := sdui.FileRow{ID: f.Path, Name: path.Base(f.Path), Added: f.Added, Removed: f.Removed}
	if dir := path.Dir(f.Path); dir != "." {
		out.Folder = dir
	}
	switch f.Status {
	case dossier.FileNew:
		out.Status = "New"
	case dossier.FileDeleted:
		out.Status = "Deleted"
	case dossier.FileRenamed:
		out.Status, out.Help = "Renamed", "Was "+f.Old
	}
	return out
}

// textList is a heading with its sentences. One sentence needs no mark of a list.
func textList(title string, lines []string) []sdui.Node {
	switch len(lines) {
	case 0:
		return nil
	case 1:
		return []sdui.Node{section(sdui.StrongText(title), sdui.Markdown(lines[0]))}
	}
	return []sdui.Node{section(sdui.StrongText(title), sdui.Markdown("- "+strings.Join(lines, "\n- ")))}
}

// papers are the newest design and the newest plan. Details has all the files and versions.
func (s cardSheet) papers() ([]sdui.Node, cardBlocks) {
	v := s.blocksOf(s.ws, s.id, s.b, s.c, nil, false, s.mac)
	return v.documents, v
}

// shownAgent is the one that the page and the tile of a card name. Run is its session, when this Mac has one that the reader may open.
type shownAgent struct {
	Name  string
	Run   string
	Opens bool
}

func (a *app) shownAgent(ws string, b Board, c Card) shownAgent {
	if closed(c.State) || c.State == stateDraft {
		return shownAgent{}
	}
	var out shownAgent
	if q, ok := a.expertAsks(ws, c); ok {
		out = shownAgent{Name: c.expertOf(q.Run), Run: q.Run}
	} else if cl, ok := a.store.claim(ws, c.ID); ok {
		out = shownAgent{Name: a.whoName(ws, cl.Agent), Run: cl.Run}
	} else if q, ok := a.cardQuestion(ws, c.ID); ok && c.State == stateAsksYou && q.Run != "" {
		past, _ := a.store.pastRun(ws, c.ID, q.Run)
		out = shownAgent{Name: a.whoName(ws, cmp.Or(past.Agent, q.From)), Run: q.Run}
	} else if c.lands() {
		if past, ok := a.store.pastRun(ws, c.ID, c.lander()); ok {
			out = shownAgent{Name: a.whoName(ws, past.Agent), Run: past.Run}
		}
	} else if run, ok := endedRun(c, a.askable(ws, c)); ok && run.Step == c.Step {
		out = shownAgent{Name: a.whoName(ws, run.Agent), Run: run.Run}
	} else if s, _ := stepOf(b, c.Step); !personEnds(b, s) {
		out.Name = roleTitle(b, s)
	}
	if c.Where == "" || c.Where == whereLocal {
		out.Opens = a.opensRun(out.Run)
	}
	return out
}

// opensRun says that this Mac has the session of a run and the reader may open it.
func (a *app) opensRun(run string) bool {
	if run == "" || !a.seesWork() {
		return false
	}
	_, ok := a.exec.TranscriptLink(run)
	return ok
}

// endedRun is the run that ended the last step of a card.
func endedRun(c Card, runs []pastRun) (pastRun, bool) {
	i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == c.StepEndedRun })
	if c.StepEndedRun == "" || i < 0 {
		return pastRun{}, false
	}
	return runs[i], true
}

// menuRun is the session that Open session in the menu opens: the one that the Mac shows beside the card, else the one of the agent.
func (a *app) menuRun(ws string, b Board, c Card) string {
	if s, ok := a.exec.CardSession(c.ID); ok && a.opensRun(s.Run) {
		return s.Run
	}
	if who := a.shownAgent(ws, b, c); who.Opens {
		return who.Run
	}
	return ""
}

// ofCard says that a run worked on the card. A press names a run, and only such a run opens.
func (a *app) ofCard(ws string, c Card, run string) bool {
	if cl, ok := a.store.claim(ws, c.ID); ok && cl.Run == run {
		return true
	}
	if _, ok := a.store.pastRun(ws, c.ID, run); ok || c.expertOf(run) != "" {
		return true
	}
	return slices.ContainsFunc(a.store.requestsOf(ws, c.ID), func(r Request) bool { return r.Run == run })
}

// openAgentRun opens the session that the pressed name stands for. It never opens another one in its place.
func (a *app) openAgentRun(ctx context.Context, ev pluginsdk.UIEvent, c Card, run string, mac bool) (any, error) {
	if _, err := a.runOfCard(ev.WorkspaceID, c, run); err != nil {
		return nil, err
	}
	return a.openChat(ctx, ev, run, mac)
}

// runOfCard is the session that the pressed name stands for, checked again at the press.
func (a *app) runOfCard(ws string, c Card, run string) (Link, error) {
	link, ok := a.exec.TranscriptLink(run)
	switch {
	case run == "" || !ok || !a.seesWork():
		return Link{}, errNoAgentSession
	case !a.ofCard(ws, c, run):
		return Link{}, errNotOfCard
	}
	return link, nil
}
