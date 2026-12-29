package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

var errGateLeft = errors.New("this card left the gate")

const (
	actionApprove  = "approve"
	actionAskOpen  = "askOpen"
	actionBackOpen = "backOpen"
	actionAsk      = "ask"
	actionSendBack = "sendBack"
	actionBackStep = "backStep"
	actionStepDoc  = "stepDoc"
	actionGateCard = "gateCard"

	formAsk    = "ask"
	formBack   = "back"
	holderBack = "What must change?"

	entryKey      = "/entry"
	summarySuffix = "/summary"
	pagesSuffix   = "/pages"

	headSummary    = "Summary"
	labelToApprove = "to approve"
	labelOpenCard  = "Open card"
	buttonGap      = 8
)

var verdictWords = map[string]string{verdictApprove: "Approve", verdictRevise: "Send back", verdictSendBack: "Send back"}

var gateFormKeys = []string{"cmd+[", "esc"}

func (a *app) gateCards(ws string, b Board, step string) []Card {
	var out []Card
	for _, c := range a.store.cards(ws, b.ID) {
		if r, ok := a.openGateOf(ws, c); ok && r.Step == step {
			out = append(out, c)
		}
	}
	since := a.needTimes(ws, out)
	slices.SortStableFunc(out, func(x, y Card) int { return since[x.ID].Compare(since[y.ID]) })
	return out
}

func (a *app) gateOf(ws, ref string) (Board, Step, []Card, Card, bool) {
	base, q := pageQuery(ref)
	board, step, _ := strings.Cut(base, ":")
	b, ok := a.store.board(ws, board)
	if !ok {
		return Board{}, Step{}, nil, Card{}, false
	}
	s, ok := stepOf(b, step)
	if !ok || s.Gate == nil {
		return Board{}, Step{}, nil, Card{}, false
	}
	cards := a.gateCards(ws, b, step)
	var picked Card
	want := cmp.Or(q.Get("card"), a.shownCard(ws, kindGate+":"+ref))
	if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == want }); i >= 0 {
		picked = cards[i]
	} else if len(cards) > 0 {
		picked = cards[0]
	}
	return b, s, cards, picked, true
}

type shownGate struct {
	card    string
	request string
	rev     int
}

func (a *app) noteShown(ws, page string, now shownGate) {
	if a.ui == nil {
		return
	}
	a.ui.mu.Lock()
	s := a.here(ws)
	if s.shown[page].card != now.card {
		delete(s.ends, page)
	}
	s.shown[page] = now
	a.ui.mu.Unlock()
}

func (a *app) openAnew(ws, target string) {
	kind, ref := pageOf(target)
	_, q := pageQuery(ref)
	switch {
	case kind == kindCard && a.ui != nil:
		a.leaveRows(ws, target)
	case kind == kindGate && q.Get("card") == "":
		a.noteShown(ws, target, shownGate{})
	case kind == kindGate:
		a.forgetEnds(ws, target)
	case kind == kindAgent && slices.Contains(profileParts, a.form(ws, target).Kind):
		a.setForm(ws, target, pageForm{})
	case kind == kindTeam && q.Get(queryForm) == formTexts && a.ui != nil:
		a.setForm(ws, target, pageForm{})
	}
}

func (a *app) shownCard(ws, page string) string {
	return a.shownGate(ws, page).card
}

func (a *app) shownGate(ws, page string) shownGate {
	if a.ui == nil {
		return shownGate{}
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return a.here(ws).shown[page]
}

func (a *app) gateSentence(ws string, b Board, s Step) string {
	g := s.Gate
	if opensPR(b, s) {
		return a.boardWords(ws, b).in(a.voice(textOnlyYours, "Only %s can approve: other people will see the pull request.")) + " This is the final gate."
	}
	if g.Decider == "" {
		return "Nobody has to approve. A card merges when its checks pass."
	}
	who := a.deciderName(ws, b, s)
	line := who + " decides"
	if who == plainYou {
		line = "You decide"
	}
	if len(g.When) > 0 {
		line += " on " + strings.Join(g.When, " or ") + " changes"
	}
	line += "."
	if g.Fallback != nil {
		line += fmt.Sprintf(" If %s for %s, %s decides.", a.noAnswer(), waitText(g.Fallback.After), a.shortName(ws, g.Fallback.To))
	}
	if g.Final {
		line += " This is the final gate."
	}
	return line
}

func (a *app) gateView(ctx context.Context, ws, ref string, mac bool) sdui.Node {
	page := a.gateTree(ctx, ws, ref, mac)
	if mac {
		return page
	}
	return a.gateDecisionPage(ctx, ws, ref, page)
}

func (a *app) gateTree(ctx context.Context, ws, ref string, mac bool) sdui.Node {
	b, s, cards, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return sdui.Empty(textGone)
	}
	id := kindGate + ":" + ref
	props := sdui.HeaderProps{Meta: b.Title, Large: true}
	_, q := pageQuery(ref)
	var decision []sdui.Node
	leftCard := ""
	if want := cmp.Or(q.Get("card"), a.shownCard(ws, id)); want != "" && want != picked.ID {
		leftCard = want
		a.noteShown(ws, id, shownGate{card: want})
		decision = append(decision, a.leftNode(ws, id, b, want))
	}
	if (leftCard != "" || picked.ID == "") && a.form(ws, id).Kind != "" {
		a.setForm(ws, id, pageForm{})
	}
	a.dropTalkForm(ws, id, picked)
	a.dropReview(ws, id, picked)
	keyed := gateKeyFacts{Mac: mac, Form: a.form(ws, id).Kind, Empty: picked.ID == "", Left: leftCard != "", GoesBack: goesBack(b, s)}
	page := func(header sdui.Node, body, foot []sdui.Node) sdui.Node {
		nodes := []sdui.Node{header, sdui.Scroll(gateInset(mac, sectionGap, body...))}
		if len(foot) > 0 {
			nodes = append(nodes, sdui.VStack(append([]sdui.Node{sdui.Divider()}, foot...)...))
		}
		return pageKeys(id, gateActions(keyed), sdui.VStack(nodes...))
	}
	if len(cards) == 0 || leftCard != "" {
		if len(cards) == 0 {
			decision = append(decision, sdui.Text(a.gateSentence(ws, b, s)), sdui.MutedText("No card waits here now"))
		} else {
			decision = append(decision, sdui.MutedText(a.pickWords()), a.queueNode(ws, id, b, s, cards, ""))
		}
		return page(sdui.WithInline(sdui.Header(titleOf(s), props)), decision, nil)
	}
	r, _ := a.openGateOf(ws, picked)
	a.noteShown(ws, id, shownGate{card: picked.ID, request: r.ID, rev: r.noteRev()})
	body, foot := a.gatePicked(ctx, ws, id, b, s, picked, r, mac)
	keyed.Request, keyed.Yes = r.ID, a.gateYes(ws, b, s, picked, r).Button
	keyed.Picks = keyed.Form == formAskRun || keyed.Form == formAsk && len(a.askOf(ws, b, picked, r).Pick) > 0
	keyed.Talk, keyed.Review, keyed.AskPost = a.talkKeyed(ws, picked), a.reviewKeyed(ws, id, picked, mac), a.mayAskPost(ws, id, b, picked)
	keyed.Voters = a.gateVoters(ws, id, b, picked, mac).keyed()
	keyed.Docs = opensDoc(sdui.VStack(body...), id+docsSuffix)
	if len(cards) > 1 {
		body = append(body, a.queueNode(ws, id, b, s, cards, gatePage(b.ID, s.ID, picked.ID)))
	}
	props.Number, props.State = "#"+cardNo(picked), a.headState(ws, b, picked, lineWords{})
	if mac {
		props.Meta = ""
	}
	open := sdui.WithMenu(sdui.WithAction(sdui.Button(id+"/card", labelOpenCard, "rectangle.portrait"), actionGateCard), sdui.MenuWords{Label: labelOpenCard, Group: menuOpen})
	return page(sdui.Header(cardTitle(picked), props, open), body, foot)
}

func gateInset(mac bool, gap int, nodes ...sdui.Node) sdui.Node {
	inner := sdui.WithGap(sdui.VStack(nodes...), gap)
	if mac {
		inner = sdui.VStack(sdui.WithInset(inner, sdui.InsetReading))
	}
	return sdui.WithInset(inner, sdui.InsetPage)
}

func gateFormFoot(form sdui.Node, mac bool) sdui.Node {
	if !mac {
		return form
	}
	return sdui.WithInset(sdui.VStack(form), sdui.InsetReading)
}

func (a *app) queueNode(ws, id string, b Board, s Step, cards []Card, selected string) sdui.Node {
	return section(headingNote(countNoun(len(cards), "card")+oneOrMany(len(cards), " waits", " wait")+" here", "oldest first"), a.gateQueue(ws, id, b, s, cards, selected))
}

func (a *app) gateQueue(ws, id string, b Board, s Step, cards []Card, selected string) sdui.Node {
	rows := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		target := gatePage(b.ID, s.ID, c.ID)
		r, _ := a.openGateOf(ws, c)
		_, reply := a.answeredAt(ws, r)
		words, _ := a.cardWords(ws, c)
		caption, icon := joinRow(upperFirst(reply), words.Badge), "checkmark.shield"
		if r.discussed() {
			caption, icon = a.talkCaption(r), agentsapi.TalkIcon
		}
		rows = append(rows, sdui.Item{ID: target, Label: cardTitle(c), Caption: caption, Icon: icon, Tone: a.alert(toneWarning), Activity: pageActivity(target)})
	}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/cards", rows, selected), actionOpen)).WithMarked(selected)
}

type gateAsk struct {
	Who      string
	Icon     string
	Question string
	Notes    []string
}

func (a *app) gateAsk(ws string, b Board, s Step, c Card, r Request) gateAsk {
	words := a.waitWords(ws, b, c, r)
	question := a.gateQuestion(ws, b, c)
	if r.GivenBack {
		question = a.givenBackQuestion(b, r)
	}
	out := gateAsk{Who: words.who(), Question: question}
	if words.Timed || r.Paused {
		out.Icon = "clock"
	}
	if n, ok := a.needOf(ws, b, c); ok && n.Waits == r.ID {
		out.Question = n.Question
	}
	if r.discussed() {
		out.Notes = append(out.Notes, question, agentsapi.TalkOpen(r.Discuss.At, a.now()))
	}
	if vote := voteLine(b, s, c); vote != "" && !isCommittee(r.To) {
		out.Notes = append(out.Notes, vote)
	}
	if why := a.whyOnly(words); why != "" {
		out.Notes = append(out.Notes, why)
	}
	return out
}

func (g gateAsk) node(title, tone string) sdui.Node {
	who := sdui.WithTone(sdui.WithLines(sdui.StrongText(g.Who), titleLines), tone)
	if g.Icon != "" {
		who = spaced(sdui.WithTone(sdui.Icon(g.Icon), tone), who)
	}
	nodes := []sdui.Node{who, sdui.WithLines(sdui.TitleText(g.Question), headingLines), sdui.WithLines(sdui.Text(title), titleLines)}
	for _, note := range g.Notes {
		nodes = append(nodes, sdui.MutedText(note))
	}
	return section(nodes...)
}

func (a *app) gatePicked(ctx context.Context, ws, id string, b Board, s Step, picked Card, r Request, mac bool) (body, foot []sdui.Node) {
	votes, opinions := a.opinionsOf(ws, id, b, picked, mac).split()
	head := a.gateAsk(ws, b, s, picked, r).node(cardTitle(picked), a.alert(toneWarning))
	if line := a.substituteLine(ws, picked); line != "" {
		head.Children = append(head.Children, sdui.MutedText(line))
	}
	body = []sdui.Node{head}
	if note := r.talkNote(); note != "" {
		body = append(body, section(agentsapi.NoteBlock("#"+cardNo(picked), note)...))
	}
	if n, ok := a.changedNode(picked, s.ID); ok {
		body = append(body, n)
	}
	if n, ok := a.gateTalk(ws, id, b, picked, r, mac); ok {
		body = append(body, n)
	}
	body = append(body, votes...)
	var docs []sdui.Node
	summary := a.gateSummary(ws, id, b, picked, s.ID, mac)
	if shown := a.stepDocs(ctx, ws, picked, s.ID); len(shown) > 0 {
		docs = append(docs, a.boardDocs(ws, id, b.ID, shown))
	}
	if n, ok := a.resultNode(ws, b, picked, s.ID); ok && len(votes) > 0 {
		summary = []sdui.Node{n}
	}
	if result, ok := a.resultNodes(ctx, b, s, picked); ok {
		summary = []sdui.Node{section(result...)}
	}
	body = append(body, gateMaterial(r.merges(s), toApprove(docs), docs, a.reviewNodes(ctx, ws, id, b, picked, mac), summary)...)
	body = append(body, opinions...)
	if n, ok := a.gateWaits(ws, id, b, picked, mac); ok {
		body = append(body, n)
	}
	f := a.form(ws, id)
	button := func(node, label, icon, action, variant string) sdui.Node {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(id+node, label, icon), action), variant)
	}
	dialog := func(kind string, opens sdui.Node) sdui.Node {
		return dialogButton(opens, mac, f.Kind == kind, func() sdui.Node { return a.gateForm(ws, id, b, picked, r, f, mac) })
	}
	body = append(body, a.gatePages(ws, id, b, picked, r, dialog(formAsk, button("/askOpen", agentsapi.LabelAsk, "", actionAskOpen, sdui.VariantGhost)), mac))
	inDialog := mac && (f.Kind == formAsk || f.Kind == formBack && goesBack(b, s))
	switch {
	case f.Kind == formWithout:
		return body, []sdui.Node{gateFormFoot(a.withoutForm(id, b, picked, f.Step), mac)}
	case f.fills() && !inDialog:
		return body, []sdui.Node{sdui.FitScroll(gateFormFoot(a.gateForm(ws, id, b, picked, r, f, mac), mac))}
	}
	yes, mark := a.gateYes(ws, b, s, picked, r), ""
	if r.merges(s) {
		end := a.endOf(ws, b, picked)
		mark = end.mark()
		if text := a.endsNote(ws, id, picked, end); text != "" {
			foot = append(foot, sdui.WithTone(sdui.Text(text), a.alert(toneWarning)))
		}
	}
	foot = append(foot, a.conditionNodes(yes.Lines)...)
	foot = append(foot, yes.then()...)
	approve := button("/approve/"+r.ID, yes.Button, "checkmark", actionApprove+agentsapi.ApproveMark(mark, r.noteRev()), sdui.VariantPrimary)
	buttons := a.approveAndTalk(ws, id, picked, approve, nil)
	if goesBack(b, s) {
		buttons = append(buttons, dialog(formBack, button("/backOpen", agentsapi.SendBack, "", actionBackOpen, sdui.VariantSecondary)))
	}
	return body, []sdui.Node{gateInset(mac, buttonGap, append(foot, gateRow(mac, buttons[0], buttons[1:]))...)}
}

func gateRow(mac bool, main sdui.Node, rest []sdui.Node) sdui.Node {
	switch {
	case !mac:
		return spaced(append([]sdui.Node{main}, rest...)...)
	case len(rest) == 0:
		return sdui.HStack(sdui.Spacer(), main)
	}
	return sdui.WithTwoRows(spaced(spaced(rest...), sdui.HStack(sdui.Spacer(), main)))
}

func (r Request) merges(s Step) bool { return isFinal(s) && !r.GivenBack }

func gateMaterial(merges bool, approve, docs, review, summary []sdui.Node) []sdui.Node {
	if merges {
		return slices.Concat(review, summary, docs)
	}
	return slices.Concat(approve, review, summary)
}

func toApprove(nodes []sdui.Node) []sdui.Node {
	out := slices.Clone(nodes)
	for i, n := range out {
		if items, ok := n.Props["items"].([]sdui.Item); ok {
			items = slices.Clone(items)
			for j := range items {
				if !items[j].Disabled {
					items[j].Detail = labelToApprove
				}
			}
			out[i].Props = maps.Clone(n.Props)
			out[i].Props["items"] = items
		}
		out[i].Children = toApprove(n.Children)
	}
	return out
}

func (a *app) conditionNodes(lines []agentsapi.DecisionLine) []sdui.Node {
	nodes := make([]sdui.Node, 0, len(lines))
	for _, l := range lines {
		if l.Tone == "" {
			nodes = append(nodes, sdui.MutedText(l.Text))
		} else {
			nodes = append(nodes, sdui.WithTone(sdui.Text(l.Text), a.alert(l.Tone)))
		}
	}
	return nodes
}

func (a *app) gateSummary(ws, id string, b Board, c Card, step string, mac bool) []sdui.Node {
	text, by := a.summaryOf(ws, b, c, step)
	if text == "" {
		return nil
	}
	lead, parts := headedParts(text)
	head := sdui.StrongText(headSummary)
	if by != "" {
		head = headingNote(headSummary, by)
	}
	nodes := []sdui.Node{head, sdui.Markdown(lead)}
	for i, p := range parts {
		row := c.ID + "/" + strconv.Itoa(i)
		open := a.unfolded(ws, summaryFold(id, row, mac))
		icon := "chevron.right"
		if open {
			icon = "chevron.down"
		}
		nodes = append(nodes, sdui.WithAction(sdui.List(id+summarySuffix+"/"+strconv.Itoa(i), []sdui.Item{{ID: row, Label: p.Title, Icon: icon}}, ""), actionMoreRows))
		if open && p.Text != "" {
			nodes = append(nodes, sdui.Markdown(p.Text))
		}
	}
	return []sdui.Node{section(nodes...)}
}

func summaryFold(id, row string, mac bool) string {
	return foldPage(id+summarySuffix+"/"+row, mac)
}

func (a *app) gatePages(ws, id string, b Board, c Card, r Request, ask sdui.Node, mac bool) sdui.Node {
	rows := a.entryRows(ws, id, b, c, mac)
	posts := 0
	told := a.decisionTalk(ws, b, c, r)
	for _, e := range a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)) {
		if e.Kind != entryPost || quietEntry(e) {
			continue
		}
		posts++
		t, _ := rows.posts.of(e)
		if rows.posts.waits(e, t) && !slices.ContainsFunc(told, func(d agentsapi.DecisionTalk) bool { return d.Post == e.ID }) {
			rows.add(e)
		}
	}
	rows.flush()
	items := []sdui.Item{{ID: timelinePage(c.ID), Label: "Thread", Caption: countNoun(posts, "post"), Icon: "text.bubble"}}
	if about, ok := descriptionRow(c); ok {
		items = append(items, about)
	}
	return section(append(rows.nodes, pageRows(id+pagesSuffix, items...), sdui.HStack(ask))...)
}

func nextName(b Board, s Step) string {
	to, _ := mainNext(b, s.ID)
	next, _ := stepOf(b, to)
	return cmp.Or(next.Title, roleTitle(b, next))
}

func (a *app) gateVoters(ws, id string, b Board, picked Card, mac bool) opinionsView {
	v := a.opinionsOf(ws, id, b, picked, mac)
	if v.k == nil || v.k.Kind != councilVotes {
		return opinionsView{}
	}
	return v
}

func (a *app) resultNodes(ctx context.Context, b Board, s Step, c Card) ([]sdui.Node, bool) {
	if !s.Gate.Final || c.ResultRun == "" {
		return nil, false
	}
	result, err := a.exec.Result(ctx, c.ResultRun)
	if err != nil {
		return nil, false
	}
	title := "Result"
	if developer, ok := lastCodeStep(b); ok {
		title += " · " + roleTitle(b, developer)
	}
	return []sdui.Node{sdui.MutedText(title), result}, true
}

func (a *app) summaryOf(ws string, b Board, c Card, step string) (text, by string) {
	note, ok := a.stepSummary(ws, c, step)
	if s, found := stepOf(b, note.From); ok && found && note.From != "" {
		by = roleTitle(b, s)
	}
	return note.Text, by
}

func (a *app) summaryNodes(ws string, b Board, c Card, step string) []sdui.Node {
	text, by := a.summaryOf(ws, b, c, step)
	if text == "" {
		return nil
	}
	return []sdui.Node{sdui.MutedText(joinRow(headSummary, by)), sdui.Markdown(text)}
}

func (a *app) leftNode(ws, id string, b Board, card string) sdui.Node {
	c, ok := a.store.card(ws, card)
	if !ok {
		return sdui.MutedText("This card is gone")
	}
	where := "now at " + c.Step
	if s, ok := stepOf(b, c.Step); ok {
		where = "now at " + s.Title
	}
	line := fmt.Sprintf("#%d left this gate · %s", c.Number, where)
	target := a.cardTarget(ws, c.ID)
	row := sdui.Item{ID: target, Label: line, Caption: "Open " + cardTitle(c), Icon: "arrow.right.circle", Activity: pageActivity(target)}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/left", []sdui.Item{row}, ""), actionOpen))
}

func (a *app) deciderName(ws string, b Board, s Step) string {
	if s.Gate.Committee != nil {
		return a.whoName(ws, committeeOf(s.ID))
	}
	if s.Gate.Decider != "" {
		return a.whoName(ws, s.Gate.Decider)
	}
	if r, ok := roleOf(b, s.Role); ok {
		if names, _ := a.fillerNames(ws, b, r); len(names) > 0 {
			return strings.Join(names, ", ")
		}
	}
	return "the requester"
}

func (a *app) ruleLine(ws string, b Board, s Step) string {
	g := s.Gate
	if opensPR(b, s) {
		return "decides: " + a.whom() + a.boardWords(ws, b).in(" · then Clubmate opens a pull request")
	}
	if g.Decider == "" {
		return wordsNobodyApproves + ": " + lineLandsItself
	}
	parts := []string{"decides: " + a.deciderName(ws, b, s)}
	if g.Committee != nil {
		parts[0] += " by vote, " + ruleWords[g.Committee.Rule] + keySeparator + a.voice("you decide when the vote does not", "%s decides when the vote does not")
	}
	if len(g.When) > 0 {
		parts = append(parts, "applies when the card changes the "+strings.Join(g.When, " or "))
	}
	if g.Fallback != nil {
		parts = append(parts, fmt.Sprintf("if %s for %s: %s", a.noAnswer(), waitText(g.Fallback.After), a.shortName(ws, g.Fallback.To)))
	} else {
		parts = append(parts, "nobody else decides")
	}
	return strings.Join(parts, " · ")
}

func (a *app) stepSummary(ws string, c Card, step string) (stepNote, bool) {
	return stepNoteOf(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), step)
}

func (a *app) diffLine(ctx context.Context, b Board, c Card) string {
	d, err := a.exec.Diff(ctx, c.ID, diffBase(b, c))
	switch {
	case err != nil && !a.hasWorktree(c.ID):
		return noBranchYet
	case err != nil:
		return "not read yet"
	}
	return diffWords(d)
}

func diffWords(d DiffStat) string {
	return fmt.Sprintf("%s · +%d −%d", countNoun(d.Files, "file"), d.Added, d.Removed)
}

func (a *app) focusNotes(ctx context.Context, ws, id string, mac bool) error {
	if !mac {
		return nil
	}
	return a.focusNode(ctx, ws, id, strings.TrimPrefix(notesNode, "/"))
}

func (a *app) closeGateForm(ctx context.Context, ws, id string, mac bool) error {
	open := a.form(ws, id).Kind != ""
	a.setForm(ws, id, pageForm{})
	if !mac || !open {
		return nil
	}
	return a.focusKeys(ctx, ws, id)
}

func (a *app) gateAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, s, _, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return nil, errNoOpenGate
	}
	_, q := pageQuery(ref)
	shown := a.shownGate(ws, id)
	want, request, rev := cmp.Or(shown.card, q.Get("card")), shown.request, shown.rev
	left := false
	if r, ok := a.requestOfNode(ws, ev.NodeID); ok {
		picked, _ = a.store.card(ws, r.Card)
		want, request = "", r.ID
	}
	if want != "" {
		cards := a.gateCards(ws, b, s.ID)
		if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == want }); i >= 0 {
			picked = cards[i]
		} else {
			left = true
		}
	}
	action := ev.Action
	mark := ""
	if tail, ok := strings.CutPrefix(action, actionApprove); ok {
		mark, rev = agentsapi.CutApproveMark(tail)
		action = actionApprove
	}
	seen, drawn := 0, ""
	if tail, ok := strings.CutPrefix(action, actionSendBack+"."); ok {
		drawn, seen = agentsapi.CutApproveMark(tail)
		action = actionSendBack
	}
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if a.form(ws, id).fills() && !slices.Contains(gateFormKeys, combo) {
			return nil, nil
		}
		if handled, err := a.reviewListKey(ctx, ev, id, picked, combo, mac); handled {
			return nil, err
		}
		switch combo {
		case "a":
			action = actionApprove
		case "q":
			action = actionAskOpen
		case agentsapi.DiscussKey:
			action = actionDiscussOpen
		case "b":
			action = actionBackOpen
		case reviewKey:
			action = actionReview
		case keyOpenDoc:
			if left {
				return nil, errGateLeft
			}
			docs := a.stepDocs(ctx, ws, picked, s.ID)
			i := slices.IndexFunc(docs, func(d shownDoc) bool { return !d.Closed })
			if i < 0 {
				return nil, nil
			}
			return nil, a.openDoc(ctx, ev, docs[i].Path, mac)
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		case agentsapi.AskKey:
			if left || picked.ID == "" {
				return nil, nil
			}
			return a.askKey(ctx, ev, id, b, picked, request)
		case "esc", "cmd+[":
			if !mac {
				return nil, nil
			}
			if combo == "esc" && a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, nil
			}
			return a.goBack(ctx, ws, id)
		default:
			if left || a.gateVoters(ws, id, b, picked, mac).k == nil {
				return nil, nil
			}
			out, _, err := a.opinionsKey(ctx, ev, id, picked, combo, mac)
			return out, err
		}
	}
	if isTalkAction(action) {
		if left {
			return nil, errGateLeft
		}
		return a.discussAct(ctx, ev, id, picked, action, mac)
	}
	fields := fieldsValue(ev.Value)
	answer := func(verdict, step string) (any, error) {
		if left {
			return nil, errGateLeft
		}
		if picked.ID == "" {
			return nil, errNoOpenGate
		}
		args := gateAnswerArgs{Card: picked.ID, Request: request, Verdict: verdict, Step: step, Notes: fields[id+notesNode]}
		if verdict != answerAsk {
			args.NoteRev = rev
		}
		if verdict == verdictApprove && isFinal(s) {
			args.Shown = cmp.Or(mark, a.seenEnds(ws, id, picked))
		}
		if verdict == answerAsk {
			args.Run = fields[id+runsNode]
		}
		_, err := a.run(ctx, ev, cmdid.FactoryGateAnswer, args)
		if errors.Is(err, errRequestDecided) {
			err = a.decidedWords(ws, picked.ID, request)
		}
		if err == nil {
			switch verdict {
			case answerAsk:
				err = a.endDialog(ctx, ws, id, formAsk, mac)
			case verdictSendBack:
				err = a.endDialog(ctx, ws, id, formBack, mac)
			default:
				err = a.closeGateForm(ctx, ws, id, mac)
			}
		}
		if err != nil || mac || request == "" {
			return nil, err
		}
		return gateAnswered(request, Verdict{Kind: verdict, To: step}.ownStep(b, s.ID), b), nil
	}
	switch action {
	case actionApprove:
		return answer(verdictApprove, "")
	case actionAsk:
		return answer(answerAsk, "")
	case actionSendBack:
		if left {
			return nil, errGateLeft
		}
		list := a.returnList(ws, id, b, picked, s.ID)
		r, _ := a.store.request(ws, request)
		if level, err := strconv.Atoi(drawn); err == nil {
			list.Level = level
		} else if r.Verdict != nil {
			list.Level = agentsapi.ReturnAll
		}
		if rev = r.noteRev(); a.staleNote(ws, id, rev, seen) {
			return nil, r.Discuss.moved()
		}
		to, ok := list.Of(anyValues(ev.Value))
		if !ok {
			return nil, errNoPlace
		}
		return answer(verdictSendBack, to.ID)
	case actionAskAgain, actionAskOther, actionAskRun:
		if left || picked.ID == "" {
			return nil, errGateLeft
		}
		if r, _ := a.store.request(ws, request); r.Verdict != nil {
			return nil, a.decidedWords(ws, picked.ID, request)
		}
		return a.askAct(ctx, ev, id, b, picked, request)
	case actionAllTalk:
		if r, ok := a.openGateOf(ws, picked); ok {
			a.setForm(ws, id+entryKey+actionAllTalk, pageForm{Kind: formPick, Step: r.ID})
		}
	case actionAskOpen:
		if shutsDialog(ev) {
			return nil, a.endDialog(ctx, ws, id, formAsk, mac)
		}
		if left || picked.ID == "" {
			return nil, nil
		}
		a.setForm(ws, id, pageForm{Kind: formAsk})
		return nil, a.focusNotes(ctx, ws, id, mac)
	case actionBackOpen:
		if shutsDialog(ev) {
			return nil, a.endDialog(ctx, ws, id, formBack, mac)
		}
		if left || picked.ID == "" || !goesBack(b, s) {
			return nil, nil
		}
		a.setForm(ws, id, a.backForm(ws, b, picked, request))
		return nil, a.focusNotes(ctx, ws, id, mac)
	case actionBackStep:
		values, list, f := anyValues(ev.Value), a.returnList(ws, id, b, picked, s.ID), a.form(ws, id)
		if to, ok := list.Of(values); ok {
			f.Step = to.ID
		} else if list.More(values) {
			f.Level++
		}
		if f.Kind == formBack {
			a.setForm(ws, id, f)
			return nil, a.focusNotes(ctx, ws, id, mac)
		}
	case actionMoreRows:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if card, _, ok := strings.Cut(row, "/"); !ok || card != cmp.Or(want, picked.ID) {
			return nil, nil
		}
		a.fold(ws, summaryFold(id, row, mac))
	case actionPickRun:
		return nil, a.focusNotes(ctx, ws, id, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionEntry:
		value, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if left || picked.ID == "" {
			return nil, nil
		}
		return a.gateEntry(ctx, ev, id, picked, value, mac)
	case actionGateCard:
		if left {
			return a.show(ctx, ws, a.cardTarget(ws, want), mac)
		}
		return a.show(ctx, ws, cardPage(picked.ID), mac)
	case actionStepDoc:
		docs := a.stepDocs(ctx, ws, picked, s.ID)
		i, err := strconv.Atoi(ev.NodeID[strings.LastIndexByte(ev.NodeID, '/')+1:])
		if left || err != nil || i < 0 || i >= len(docs) {
			return nil, errNoDoc
		}
		return map[string]any{"open": map[string]string{"doc": docs[i].Path}}, nil
	case actionSeatOpen, actionSeatAct:
		if left {
			return nil, errGateLeft
		}
		return a.opinionsAct(ctx, ev, id, picked, mac)
	case actionWithout:
		if left {
			return nil, errGateLeft
		}
		return nil, a.withoutNow(ctx, ev, id, picked)
	case actionReview:
		if left {
			return nil, errGateLeft
		}
		if picked.ID == "" {
			return nil, errNoOpenGate
		}
		return nil, a.toggleReview(ctx, ev, id, picked, mac)
	case actionReviewPick:
		if left {
			return nil, errGateLeft
		}
		return nil, a.pickReview(ctx, ev, id, picked)
	default:
		return nil, errors.New("unknown action " + action)
	}
	return nil, nil
}

func gateAnswered(request string, v Verdict, b Board) any {
	word := ""
	switch v.Kind {
	case verdictApprove:
		word = "Approved"
	case verdictRevise:
		word = "Sent for another pass"
	case verdictSendBack:
		word = "Sent back to " + titleOfStep(b, v.To)
	default:
		return nil
	}
	return map[string]any{"answered": map[string]string{"key": agentsapi.CardNeedKey(request), "word": word}}
}

func titleOfStep(b Board, step string) string {
	s, _ := stepOf(b, step)
	return cmp.Or(s.Title, step)
}

func (a *app) requestOfNode(ws, node string) (Request, bool) {
	r, ok := a.store.request(ws, node[strings.LastIndexByte(node, '/')+1:])
	return r, ok && r.Kind == requestGate
}

func (a *app) decidedWords(ws, card, request string) error {
	r, _ := a.store.request(ws, request)
	c, ok := a.store.card(ws, card)
	if !ok || r.Verdict == nil || verdictWords[r.Verdict.Kind] == "" {
		return errRequestDecided
	}
	who := "you"
	if !isUserAddress(r.Verdict.By) {
		who = a.whoName(ws, r.Verdict.By)
	}
	return fmt.Errorf("#%d is already decided: %s chose %s", c.Number, who, verdictWords[r.Verdict.Kind])
}

func (a *app) gateEntry(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, entry string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == entry })
	if i < 0 {
		return nil, nil
	}
	switch e := entries[i]; {
	case e.Kind == entryPost:
		a.toggleEntry(ws, id, entry)
	case e.Kind == entryRetro && e.Run != "":
		return a.openEntry(ctx, ev, c, entry, mac)
	}
	return nil, nil
}
