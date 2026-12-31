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

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionApprove  = "approve"
	actionAskOpen  = "askOpen"
	actionBackOpen = "backOpen"
	actionAsk      = "ask"
	actionSendBack = "sendBack"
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
	want := q.Get("card")
	if i := slices.IndexFunc(cards, func(c Card) bool { return c.ID == want }); i >= 0 {
		picked = cards[i]
	} else if len(cards) > 0 {
		picked = cards[0]
	}
	return b, s, cards, picked, true
}

func (a *app) openAnew(ws, target string) {
	kind, ref := pageOf(target)
	_, q := pageQuery(ref)
	switch {
	case kind == kindCard && a.ui != nil:
		a.leaveRows(ws, target)
	case kind == kindAgent && slices.Contains(profileParts, a.form(ws, target).Kind):
		a.setForm(ws, target, pageForm{})
	case kind == kindTeam && q.Get(queryForm) == formTexts && a.ui != nil:
		a.setForm(ws, target, pageForm{})
	}
}

func (a *app) gateSentence(ws string, b Board, s Step) string {
	g := s.Gate
	if opensPR(b, s) {
		return a.boardWords(ws, b).in(a.voice(textOnlyYours, "Only %s can approve: other people will see the pull request.")) + " This is the final gate."
	}
	if g.Decider == "" {
		return "Nobody has to approve. A card merges when its checks pass."
	}
	a = a.forGate(ws, b, s)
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
	if want := q.Get("card"); want != "" && want != picked.ID {
		leftCard = want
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
		page := pageKeys(id, gateActions(keyed), sdui.VStack(nodes...))
		if keyed.Docs && a.visit != nil {
			page.ID += stepDocNode(a.visit.docRevision, "first")
		}
		return page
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
	body, foot := a.gatePicked(ctx, ws, id, b, s, picked, r, mac)
	keyed.Request, keyed.Yes = r.ID, a.gateYes(ws, b, s, picked, r).Button
	keyed.Picks = keyed.Form == formAskRun || keyed.Form == formAsk && len(a.askOf(ws, b, picked, r).Pick) > 0
	keyed.Talk, keyed.Review, keyed.AskPost = a.talkKeyed(ws, picked), a.reviewKeyed(ws, id, picked, mac), a.mayAskPost(ws, id, b, picked)
	keyed.Voters = a.gateVoters(ws, id, b, picked, mac).keyed()
	keyed.Docs = opensDoc(sdui.VStack(body...), id+docsSuffix)
	if keyed.Docs && a.visit != nil {
		bindStepRows(body, id+docsSuffix, a.visit.docRevision)
	}
	if a.mayAnswerHere(ws, b, r) != nil {
		keyed.Yes, keyed.GoesBack, keyed.Talk = "", false, talkKeyFacts{}
	}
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

func disabled(buttons []sdui.Node) []sdui.Node {
	for i := range buttons {
		buttons[i] = sdui.WithDisabled(buttons[i])
	}
	return buttons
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
		rows = append(rows, sdui.Item{ID: target, Label: cardTitle(c), Caption: caption, Icon: icon, Tone: a.alert(toneWarning), Activity: a.pageActivity(ws, target)})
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
		docList := docsNode(id, shown)
		if a.visit != nil {
			a.visit.docRevision = revisionOf(picked.ID, s.ID, decisionDocs(shown))
		}
		docs = append(docs, docList)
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
	yes, answers := a.gateYes(ws, b, s, picked, r), a.mayAnswerHere(ws, b, r)
	switch {
	case errors.Is(answers, errNeedsMerge):
		foot = append(foot, sdui.Text(errNeedsMerge.Error()))
	case answers != nil:
		return body, nil
	}
	if r.merges(s) {
		end := a.endOf(ws, b, picked)

		if text := a.endsNote(ws, id, picked, end); text != "" {
			foot = append(foot, sdui.WithTone(sdui.Text(text), a.alert(toneWarning)))
		}
	}
	foot = append(foot, a.conditionNodes(yes.Lines)...)
	foot = append(foot, yes.then()...)
	approve := button("/approve/"+r.ID, yes.Button, "checkmark", actionApprove, sdui.VariantPrimary)
	buttons := a.approveAndTalk(ws, id, picked, approve, nil)
	if goesBack(b, s) {
		buttons = append(buttons, dialog(formBack, button("/backOpen", agentsapi.SendBack, "", actionBackOpen, sdui.VariantSecondary)))
	}
	if answers != nil {
		buttons = disabled(buttons)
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
		open := a.unfolded(summaryFold(id, row, mac))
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
	if a.watches() {
		result = withoutCheck(result)
	}
	return []sdui.Node{sdui.MutedText(title), result}, true
}

// withoutCheck takes the list For you to check out of a result: a person who only looks checks nothing. The node is shared by all pages, so it is copied.
func withoutCheck(n sdui.Node) sdui.Node {
	kept := make([]sdui.Node, 0, len(n.Children))
	for _, c := range n.Children {
		if len(c.Children) > 0 && c.Children[0].Props["text"] == agentsapi.CheckTitle {
			continue
		}
		kept = append(kept, withoutCheck(c))
	}
	n.Children = kept
	return n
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
	row := sdui.Item{ID: target, Label: line, Caption: "Open " + cardTitle(c), Icon: "arrow.right.circle", Activity: a.pageActivity(ws, target)}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/left", []sdui.Item{row}, ""), actionOpen))
}

func (a *app) deciderName(ws string, b Board, s Step) string {
	if isHuman(s.Gate.Decider) && s.Gate.Committee == nil {
		return a.forGate(ws, b, s).whom()
	}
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
	a = a.forGate(ws, b, s)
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
