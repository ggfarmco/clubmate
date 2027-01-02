package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
)

const (
	wordReview  = "Review"
	headCheck   = "Check before you merge"
	iconCode    = "chevron.left.forwardslash.chevron.right"
	shotsSuffix = "/shots"
)

// cardAccept is the card while a gate of it waits for an answer: what the gate asks, what the work changed, and the buttons.
type cardAccept struct {
	cardSheet
	r Request
	s Step

	docs     []shownDoc
	papers   cardBlocks
	subject  gateSubject
	revision string

	result StepResult
	said   bool
	diff   DiffStat
	read   bool

	yes     gateYes
	answers error
}

func (s cardSheet) acceptFacts(ctx context.Context, r Request) cardAccept {
	p := cardAccept{cardSheet: s, r: r}
	p.s, _ = stepOf(s.b, r.Step)
	p.docs = s.stepDocs(ctx, s.ws, s.c, r.Step)
	p.papers = s.blocksOf(s.ws, s.id, s.b, s.c, p.docs, false, s.mac)
	p.subject = s.subject(s.ws, s.b, s.c, r, subjectDocs(p.docs))
	p.revision = docsRevision(r, p.docs)
	if isFinal(p.s) {
		p.result, p.said = s.resultOf(ctx, s.c)
	}
	if p.subject.Code && s.seesWork() {
		diff, err := s.exec.Diff(ctx, s.c.ID, diffBase(s.b, s.c))
		p.diff, p.read = diff, err == nil
	}
	p.yes, p.answers = s.gateYes(s.ws, s.b, p.s, s.c, r), s.mayAnswerHere(s.ws, s.b, r)
	return p
}

func (s cardSheet) accept(ctx context.Context, r Request) sdui.Node {
	p := s.acceptFacts(ctx, r)
	body := p.body()
	var form []sdui.Node
	if s.f.Kind != formAskRun {
		form = s.formNodes()
	}
	if !s.mac && len(form) == 0 && p.decides() {
		return p.phone(ctx, body)
	}
	head := p.head()
	page := s.frame(true, p.keys(len(form) > 0), slices.Concat(form, head, body), p.foot(len(form) > 0))
	page.ID += stepDocNode(p.revision, "first")
	return page
}

// decides says that the reader has the buttons of this gate, also when the merge is off for them.
func (p cardAccept) decides() bool { return p.showsAnswer(p.r) }

// phone is the same gate as a decision: the client keeps its buttons above the keyboard and answers it from the list Needs you too.
func (p cardAccept) phone(ctx context.Context, body []sdui.Node) sdui.Node {
	d := p.gateDecision(ctx, p.ws, p.b, p.c, p.r)
	props := sdui.DecisionProps{Title: "#" + cardNo(p.c), Count: p.b.Title, Icon: "checkmark.seal", Tone: p.alert(toneWarning), Key: p.r.ID, Heading: p.subject.Question}
	rows := p.gateButtons(p.ws, p.id, p.b, p.c, p.r, d, &props)
	typing := len(rows) > 0
	if !typing {
		rows = p.buttons()
	}
	content := slices.Concat(p.asked(), body)
	if !typing {
		content = append(content, p.warnings()...)
	}
	older := sdui.VStack(sdui.Scroll(gateInset(false, sectionGap, slices.Concat(p.head(), body)...)), sdui.VStack(append([]sdui.Node{sdui.Divider()}, p.foot(false)...)...))
	older.ID = p.id + "/accept"
	page := pageKeys(p.id, p.keys(false), sdui.VStack(p.cardHeader(), sdui.DecisionPage(older.ID, props, older, sdui.WithGap(sdui.VStack(content...), sectionGap), sdui.HStack(rows...))))
	page.ID += stepDocNode(p.revision, "first")
	return page
}

// head is the question of the gate with who decides and until when.
func (p cardAccept) head() []sdui.Node {
	question := sdui.WithLines(sdui.TitleText(p.subject.Question), headingLines)
	return []sdui.Node{section(append([]sdui.Node{question}, p.asked()...)...)}
}

func (p cardAccept) asked() []sdui.Node {
	words, tone := p.waitWords(p.ws, p.b, p.c, p.r), p.alert(toneWarning)
	who := sdui.WithTone(sdui.Text(words.who()), tone)
	if words.Timed || p.r.Paused {
		who = spaced(sdui.WithTone(sdui.Icon("clock"), tone), who)
	}
	nodes := []sdui.Node{who}
	note := func(text string) {
		if text != "" {
			nodes = append(nodes, sdui.MutedText(text))
		}
	}
	if p.r.discussed() {
		note(p.talkOpenLine(p.r))
	}
	if !isCommittee(p.r.To) {
		note(voteLine(p.b, p.s, p.c))
	}
	note(p.whyOnly(words))
	note(p.substituteLine(p.ws, p.c))
	switch {
	case p.r.NoFallback == noFallbackTakenBack:
		nodes = append(nodes, sdui.Markdown(fmt.Sprintf("**%s took it back at %s.** The merge stopped.", upperFirst(p.whom()), whenText(p.r.Created, p.now()))))
	case p.r.stopped():
		nodes = append(nodes, sdui.Markdown("**The merge stopped.** "+p.stoppedText(p.ws, p.b, p.c, p.r)))
	}
	return nodes
}

func (p cardAccept) body() []sdui.Node {
	var out []sdui.Node
	if note := p.r.talkNote(); note != "" {
		out = append(out, section(agentsapi.NoteBlock("#"+cardNo(p.c), note)...))
	}
	if n, ok := p.changedNode(p.c, p.r.Step); ok {
		out = append(out, n)
	}
	now, later := splitChecks(p.result.Check)
	if !p.watches() {
		title := agentsapi.CheckTitle
		if p.r.merges(p.s) && endsOf(p.b, p.c) != endsPR {
			title = headCheck
		}
		out = append(out, textList(title, now)...)
	}
	out = append(out, sdui.WithLines(sdui.StrongText(p.c.Title), titleLines))
	out = append(out, p.brief(!p.subject.Code)...)
	out = append(out, p.cutNodes()...)
	votes, opinions := p.op.split()
	out = append(out, votes...)
	out = append(out, p.work(len(votes) > 0)...)
	if list, ok := p.reviewShown(p.ws, p.id, p.c); ok && p.mac {
		out = append(out, list.node(p.id))
	}
	out = append(out, textList(headNotDone, p.result.NotDone)...)
	if !p.watches() {
		out = append(out, textList(headAfter, later)...)
	}
	if len(p.result.Shots) > 0 {
		out = append(out, p.result.Shots...)
	}
	out = append(out, p.papers.documents...)
	out = append(out, opinions...)
	if n, ok := p.gateWaits(p.ws, p.id, p.b, p.c, p.mac); ok {
		out = append(out, n)
	}
	if n, ok := p.landsLine(p.ws, p.b, p.c); ok && p.subject.Code {
		out = append(out, n)
	}
	if cards := p.gateCards(p.ws, p.b, p.r.Step); len(cards) > 1 {
		out = append(out, p.queueNode(p.ws, p.id, p.b, cards, cardPage(p.c.ID)))
	}
	return out
}

// work is what the last step did: its own words for the user with the files, or the summary of the step.
func (p cardAccept) work(voted bool) []sdui.Node {
	_, _, opens := p.reviewLabel(p.ws, p.c, p.mac)
	var out []sdui.Node
	if n := p.changed(p.result.Changed, p.diff.List, p.read, opens); n != nil {
		out = append(out, *n)
	}
	if p.said || p.r.Cut == nil && !p.subject.Code && p.subject.Doc >= 0 {
		return out
	}
	if voted {
		if n, ok := p.resultNode(p.ws, p.b, p.c, p.r.Step); ok {
			return append(out, n)
		}
	}
	return append(out, p.gateSummary(p.ws, p.id, p.b, p.c, p.r.Step, p.mac)...)
}

// cutNodes is the list of cards that the user approves here. Who may not answer gets no way to add a card.
func (p cardAccept) cutNodes() []sdui.Node {
	if p.r.Cut == nil {
		return nil
	}
	f := p.cutFacts(p.b, p.c, p.r)
	nodes := []sdui.Node{cutView(f)}
	if p.answers == nil && !p.watches() && f.addsByHand() {
		nodes = append(nodes, f.addRow(p.id))
	}
	return nodes
}

func paperItem(p paper) sdui.Item {
	icon := iconFile
	if p.kind == dossier.KindPlan {
		icon = iconPlan
	}
	return sdui.Item{ID: p.path, Label: p.title, Icon: icon, Activity: p.path}
}

// buttons are Discuss, Review and the answer, in the order of the page. A reader who may not answer has none of them.
func (p cardAccept) buttons() []sdui.Node {
	if !p.decides() {
		return nil
	}
	yes := sdui.WithSending(sdui.WithVariant(sdui.WithAction(sdui.Button(p.id+"/approve/"+p.r.ID, p.yes.Button, "checkmark"), actionApprove), sdui.VariantPrimary), "Approving")
	var talks []sdui.Node
	if talk, ok := p.talkButton(p.ws, p.id, p.c); ok {
		if p.r.discussed() {
			yes = sdui.WithVariant(yes, sdui.VariantSecondary)
		}
		talks = []sdui.Node{talk}
	}
	answer := []sdui.Node{yes}
	if p.r.Cut.closes() {
		end := sdui.WithVariant(sdui.WithAction(sdui.Button(p.id+"/close/"+p.r.ID, labelCloseEpic, ""), actionCloseEpic), sdui.VariantSecondary)
		answer = []sdui.Node{sdui.WithSending(end, "Closing"), yes}
	}
	if p.answers != nil {
		talks, answer = disabled(talks), disabled(answer)
	}
	var reads []sdui.Node
	if n, ok := p.review(); ok {
		reads = []sdui.Node{sdui.WithVariant(n, sdui.VariantSecondary)}
	}
	return slices.Concat(talks, reads, answer)
}

// review opens what the gate asks about: the code, or its document. A gate with neither has no such button.
func (p cardAccept) review() (sdui.Node, bool) {
	if p.subject.Code {
		_, hint, ok := p.reviewLabel(p.ws, p.c, p.mac)
		if !ok {
			return sdui.Node{}, false
		}
		n := p.reviewButton(p.id, wordReview, hint, p.mac && p.f.Kind == formReview)
		n.Props["icon"] = iconCode
		return n, true
	}
	if p.subject.Doc < 0 {
		return sdui.Node{}, false
	}
	return sdui.WithAction(sdui.Button(p.id+stepDocNode(p.revision, strconv.Itoa(p.subject.Doc)), wordReview, iconFile), actionStepDoc), true
}

// warnings are what the user must know before the press, right above the buttons.
func (p cardAccept) warnings() []sdui.Node {
	if !p.decides() {
		return nil
	}
	lines := p.yes.Lines
	if p.r.merges(p.s) {
		if text := endsNote(p.r, p.endOf(p.ws, p.b, p.c)); text != "" {
			lines = append([]agentsapi.DecisionLine{{Text: text, Tone: toneWarning}}, lines...)
		}
	}
	if errors.Is(p.answers, errNeedsMerge) {
		lines = append([]agentsapi.DecisionLine{{Text: errNeedsMerge.Error()}}, lines...)
	}
	return append(p.conditionNodes(lines), p.yes.then()...)
}

// foot are the buttons, or the form that one of them opened. busy says that a form of the card is open above, so the answer waits.
func (p cardAccept) foot(busy bool) []sdui.Node {
	switch {
	case busy || p.watches():
		return nil
	case p.f.fills():
		return []sdui.Node{sdui.FitScroll(gateFormFoot(p.gateForm(p.ws, p.id, p.b, p.c, p.r, p.f, p.mac), p.mac))}
	}
	buttons := p.buttons()
	if len(buttons) == 0 {
		return nil
	}
	row := spaced(buttons...)
	if p.mac {
		last := len(buttons) - 1
		row = sdui.WithTwoRows(spaced(spaced(buttons[:last]...), sdui.HStack(sdui.Spacer(), buttons[last])))
	}
	return []sdui.Node{gateInset(p.mac, buttonGap, append(p.warnings(), row)...)}
}

func (p cardAccept) keys(busy bool) []pageAction {
	keyed := p.cardKeyed()
	docs := len(p.docs) > 0
	keyed.Rows, keyed.RowAt = len(p.papers.stops) > 0, slices.Contains(p.papers.stops, p.papers.at)
	keyed.Gate = &gateKeyFacts{
		Request: p.r.ID, Form: p.f.Kind, Busy: busy, Docs: docs,
		Picks: p.f.Kind == formAskRun || p.f.Kind == formAsk && len(p.askOf(p.ws, p.b, p.c, p.r).Pick) > 0,
	}
	if p.answers == nil && !p.watches() {
		keyed.Gate.Yes, keyed.Gate.GoesBack = p.yes.Button, p.r.goesBack(p.b, p.s)
	}
	if !p.subject.Code && p.subject.Doc >= 0 {
		keyed.Gate.Review = stepDocNode(p.revision, strconv.Itoa(p.subject.Doc))
	}
	if !p.decides() {
		keyed.Talk = talkKeyFacts{}
	}
	return cardActions(keyed)
}
