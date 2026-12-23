package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	approveShown   = actionApprove + "."
	actionAskOpen  = "askOpen"
	actionBackOpen = "backOpen"
	actionRevise   = "revise"
	actionAsk      = "ask"
	actionSendBack = "sendBack"
	actionBackStep = "backStep"
	actionStepDoc  = "stepDoc"
	actionGateCard = "gateCard"

	formAsk  = "ask"
	formBack = "back"

	entryKey    = "/entry"
	foldedLines = 4

	threadTailLines = 10
	buttonGap       = 8
)

const (
	gateKeyLine  = "A approve · Q ask or revise · B send back · Esc back"
	gateKeyHints = gateKeyLine + " · V open the first document · R open review · ⌘N new card or idea"
)

var verdictWords = map[string]string{verdictApprove: "Approve", verdictRevise: "Revise", verdictSendBack: "Send back"}

var gateKeys = []string{"a", "q", "b", keyOpenDoc, "r", "cmd+n", "cmd+[", "esc"}

func (a *app) gateCards(ws string, b Board, step string) []Card {
	var out []Card
	for _, c := range a.store.cards(ws, b.ID) {
		if r, ok := a.openGateOf(ws, c); ok && r.Step == step {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(x, y Card) int { return a.needSince(ws, x).Compare(a.needSince(ws, y)) })
	return out
}

func (a *app) gateHints(b Board, s Step) string {
	if len(backSteps(b, s.ID)) == 0 {
		return strings.Replace(gateKeyHints, " · B send back", "", 1)
	}
	return gateKeyHints
}

func (a *app) gateLine(ws, ref string) string {
	id := kindGate + ":" + ref
	b, s, _, picked, ok := a.gateOf(ws, ref)
	_, q := pageQuery(ref)
	want := cmp.Or(q.Get("card"), a.shownCard(ws, id))
	switch {
	case picked.ID == "":
		return "Esc back"
	case want != "" && want != picked.ID:
		return "↩ open a card of the queue · Esc back"
	}
	switch a.form(ws, id).Kind {
	case formAsk:
		return "⌘↩ revise · ⌥↩ ask in the thread · Esc cancel"
	case formBack:
		return "⌘↩ send back · Esc cancel"
	case formWithout:
		return withoutLine
	}
	line := gateKeyLine
	if ok && len(backSteps(b, s.ID)) == 0 {
		line = strings.Replace(line, " · B send back", "", 1)
	}
	if v := a.gateVoters(ws, id, b, picked, true); len(v.picks) > 0 {
		return "j k voter · ↩ open · " + line
	}
	return line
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
}

func (a *app) noteShown(ws, page, card, request string) {
	if a.ui == nil {
		return
	}
	a.ui.mu.Lock()
	p := a.ui.pages(ws)
	if p.shown[page].card != card {
		delete(p.ends, page)
	}
	p.shown[page] = shownGate{card: card, request: request}
	a.ui.mu.Unlock()
}

func (a *app) openAnew(ws, target string) {
	kind, ref := pageOf(target)
	_, q := pageQuery(ref)
	switch {
	case kind == kindGate && q.Get("card") == "":
		a.noteShown(ws, target, "", "")
	case kind == kindGate:
		a.forgetEnds(ws, target)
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
	return a.ui.pages(ws).shown[page]
}

func (a *app) gateSentence(ws string, b Board, s Step) string {
	g := s.Gate
	if isFinal(s) && b.Ends == endsPR {
		return a.boardWords(ws, b).in(a.voice(textOnlyYours, "Only %s can approve: other people will see the pull request.")) + " This is the final gate."
	}
	if g.Decider == "" {
		return "Nobody has to approve. A card lands when its checks pass."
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
	meta := b.Title
	if words := gateCount(cards); words != "" {
		meta += keySeparator + words
	}
	header := sdui.WithInline(sdui.Header(roleTitle(b, s)+" gate", sdui.HeaderProps{Meta: meta, Large: true}))
	_, q := pageQuery(ref)
	var decision []sdui.Node
	leftCard := ""
	if want := cmp.Or(q.Get("card"), a.shownCard(ws, id)); want != "" && want != picked.ID {
		leftCard = want
		a.noteShown(ws, id, want, "")
		decision = append(decision, a.leftNode(ws, id, b, want))
	}
	keys, hints := gateKeys, a.gateHints(b, s)
	page := func(nodes ...sdui.Node) sdui.Node {
		return pageKeys(id, keys, hints, sdui.VStack(append([]sdui.Node{header}, nodes...)...))
	}
	if len(cards) == 0 {
		rule := sdui.WithInset(sdui.VStack(sdui.Text(a.gateSentence(ws, b, s))), sdui.InsetPage)
		return page(sdui.VStack(append(append([]sdui.Node{rule, sdui.Divider()}, decision...), sdui.Empty("No card waits at this gate"))...))
	}
	selected := gatePage(b.ID, s.ID, picked.ID)
	var actions []sdui.Node
	if leftCard != "" {
		selected = ""
		decision = append(decision, sdui.MutedText(a.pickWords()))
	} else {
		r, _ := a.openGateOf(ws, picked)
		a.noteShown(ws, id, picked.ID, r.ID)
		if own := a.gateVoters(ws, id, b, picked, mac).keys(a.form(ws, id).Kind); mac && len(own) > 0 {
			own = slices.DeleteFunc(own, func(combo string) bool { return combo == keyOpenDoc })
			keys, hints = append(own, gateKeys...), voterHint+hints
		}
		content, bar := a.gatePicked(ctx, ws, id, b, s, picked, r, mac)
		decision, actions = append(decision, content...), []sdui.Node{bar}
	}
	body := sdui.WithInset(sdui.WithGap(sdui.VStack(decision...), sectionGap), sdui.InsetPage)
	if len(cards) == 1 && leftCard == "" {
		return page(append([]sdui.Node{sdui.Scroll(body)}, actions...)...)
	}
	queue := sdui.WithInset(section(sdui.StrongText(fmt.Sprintf("%d at this gate", len(cards))), sdui.MutedText("oldest first"), a.gateQueue(ws, id, b, s, cards, selected)), sdui.InsetPage)
	if !mac {
		return page(append([]sdui.Node{sdui.Scroll(sdui.VStack(body, queue))}, actions...)...)
	}
	left := sdui.VStack(append([]sdui.Node{sdui.Scroll(body)}, actions...)...)
	return page(sdui.WithAside(sdui.Split("horizontal", left, sdui.Scroll(queue))))
}

func (a *app) gateQueue(ws, id string, b Board, s Step, cards []Card, selected string) sdui.Node {
	rows := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		target := gatePage(b.ID, s.ID, c.ID)
		words, _ := a.cardWords(ws, c)
		rows = append(rows, sdui.Item{ID: target, Label: cardTitle(c), Caption: words.Badge, Icon: "checkmark.shield", Tone: a.alert(toneWarning), Activity: pageActivity(target)})
	}
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/cards", rows, selected), actionOpen)).WithMarked(selected)
}

func (a *app) gatePicked(ctx context.Context, ws, id string, b Board, s Step, picked Card, r Request, mac bool) ([]sdui.Node, sdui.Node) {
	words, _ := a.cardWords(ws, picked)
	lines := []sdui.Node{sdui.Text(words.Line)}
	if vote := voteLine(b, s, picked); vote != "" {
		lines = []sdui.Node{sdui.Text(vote)}
		if s.Gate.Fallback != nil {
			lines = append(lines, sdui.MutedText(words.Line))
		}
	}
	head := append([]sdui.Node{sdui.WithLines(sdui.TitleText(cardTitle(picked)), 3)}, lines...)
	if line := a.substituteLine(ws, picked); line != "" {
		head = append(head, sdui.MutedText(line))
	}
	if picked.Text != "" {
		head = append(head, foldedText(picked))
	}
	votes, opinions := a.opinionsOf(ws, id, b, picked, mac).split()
	body := append([]sdui.Node{section(head...)}, votes...)
	summary, ok := a.resultNodes(ctx, b, s, picked)
	if !ok {
		summary = a.summaryNodes(ws, b, picked, s.ID)
		if n, ok := a.resultNode(ws, b, picked, s.ID); ok && len(votes) > 0 {
			body, summary = append(body, n), nil
		}
		if !a.watches() && (len(votes) == 0 || a.hasWorktree(picked.ID)) {
			summary = append(summary, sdui.MutedText("Diff · "+a.diffLine(ctx, b, picked)))
		}
	}
	if len(summary) > 0 {
		body = append(body, sdui.Card("", "", summary...))
	}
	body = append(body, opinions...)
	if docs := a.stepDocs(ctx, ws, picked, s.ID); len(docs) > 0 {
		body = append(body, a.boardDocs(ws, id, b.ID, docs))
	}
	body = append(body, a.threadTail(ws, id, b, picked, sdui.StrongText("Thread")))
	approve, foot := a.gateFoot(ws, b, s, picked)
	yes := actionApprove
	if isFinal(s) {
		end := a.endOf(ws, b, picked)
		yes = approveShown + end.mark()
		if text := a.endsNote(ws, id, picked, end); text != "" {
			foot = append([]sdui.Node{sdui.WithTone(sdui.Text(text), a.alert(toneWarning))}, foot...)
		}
	}
	primary := sdui.WithGap(sdui.HStack(
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/approve/"+r.ID, approve, "checkmark"), yes), sdui.VariantPrimary),
		sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/askOpen", "Ask or revise…", ""), actionAskOpen), sdui.VariantSecondary),
	), buttonGap)
	var more []sdui.Node
	if len(backSteps(b, s.ID)) > 0 {
		more = append(more, sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/backOpen", "Send back to…", ""), actionBackOpen), sdui.VariantSecondary))
	}
	if a.hasWorktree(picked.ID) {
		more = append(more, sdui.WithAction(sdui.Button(id+"/review", "Open review", "doc.text.magnifyingglass"), actionReview))
	}
	row := primary
	if len(more) > 0 {
		row = sdui.WithTwoRows(sdui.WithGap(sdui.HStack(primary, sdui.WithGap(sdui.HStack(more...), buttonGap)), buttonGap))
	}
	if f := a.form(ws, id); f.Kind == formWithout {
		return body, sdui.VStack(sdui.Divider(), a.withoutForm(id, b, picked, f.Step))
	} else if f.Kind != "" {
		return body, sdui.VStack(sdui.Divider(), sdui.FitScroll(a.gateForm(id, b, s, picked, r, f)))
	}
	if len(votes) > 0 && !isFinal(s) {
		foot = append(foot, sdui.MutedText("Approving takes the result as it is. The card goes to "+nextName(b, s)+"."))
	}
	return body, sdui.VStack(sdui.Divider(), sdui.WithInset(sdui.WithGap(sdui.VStack(append(foot, row)...), buttonGap), sdui.InsetPage))
}

func gateCount(cards []Card) string {
	voting := 0
	for _, c := range cards {
		if c.ballot != nil && c.live(c.ballot) {
			voting++
		}
	}
	var out []string
	switch n := len(cards) - voting; n {
	case 0:
	case 1:
		out = append(out, "1 waits")
	default:
		out = append(out, fmt.Sprintf("%d wait", n))
	}
	if voting > 0 {
		out = append(out, fmt.Sprintf("%d in a vote", voting))
	}
	return strings.Join(out, keySeparator)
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

func foldedText(c Card) sdui.Node {
	return sdui.WithLines(sdui.Text(c.Text), foldedLines)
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
	if developer, ok := developerStep(b); ok {
		title += " · " + roleTitle(b, developer)
	}
	return []sdui.Node{sdui.MutedText(title), result}, true
}

func (a *app) summaryNodes(ws string, b Board, c Card, step string) []sdui.Node {
	note, ok := a.stepSummary(ws, c, step)
	if !ok {
		return nil
	}
	title := "Summary"
	if s, found := stepOf(b, note.From); found && note.From != "" {
		title += " · " + roleTitle(b, s)
	}
	return []sdui.Node{sdui.MutedText(title), sdui.Markdown(note.Text)}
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
	if isFinal(s) && b.Ends == endsPR {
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
		return "no branch yet"
	case err != nil:
		return "not read yet"
	}
	return diffWords(d)
}

func diffWords(d DiffStat) string {
	return fmt.Sprintf("%s · +%d −%d", countNoun(d.Files, "file"), d.Added, d.Removed)
}

func (a *app) threadTail(ws, id string, b Board, c Card, heading sdui.Node) sdui.Node {
	entries := slices.DeleteFunc(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), quietEntry)
	entries = entries[max(len(entries)-threadTailLines, 0):]
	if len(entries) == 0 {
		return section(heading, sdui.MutedText("Nothing in the thread yet"))
	}
	opened := a.form(ws, id+entryKey).Step
	items := make([]sdui.Item, 0, len(entries))
	day := ""
	for _, e := range entries {
		if s := a.daySection(e); s.Label != day {
			day = s.Label
			items = append(items, s)
		}
		row := a.eventRow(ws, b, e)
		switch {
		case e.Kind == entryPost && e.ID == opened:
			row = wholePost(row, e.Text)
		case e.Kind != entryPost && (e.Kind != entryRetro || e.Run == ""):
			row.Disabled = true
		}
		items = append(items, row)
	}
	return section(heading, sdui.WithAction(sdui.List(id+"/thread", items, ""), actionEntry))
}

func (a *app) gateForm(id string, b Board, s Step, c Card, r Request, f pageForm) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	notes := sdui.WithLines(sdui.TextField(id+gateNotes, "", "Notes"), 4)
	if f.Kind == formAsk {
		revise := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/revise/"+r.ID, "Revise", ""), actionRevise), sdui.VariantPrimary), "cmd+return"))
		ask := sdui.WithForm(sdui.WithShortcut(sdui.WithAction(sdui.Button(id+"/form/ask/"+r.ID, "Ask in the thread", ""), actionAsk), "opt+return"))
		return sdui.Form(id+"/form", sdui.StrongText("Ask or revise"), sdui.MutedText(strings.TrimSpace("Revise: the "+roleTitle(b, s)+" reworks with your notes. Ask: the time stops while your question is open. "+voteAsk(b, s, c))), notes, sdui.HStack(revise, ask, cancel))
	}
	var items []sdui.Item
	for _, st := range backSteps(b, s.ID) {
		items = append(items, sdui.Item{ID: st.ID, Label: st.Title})
	}
	pick := cmp.Or(f.Step, firstID(items))
	list := sdui.WithAction(sdui.List(id+gateSteps, items, "").WithFocus(pick), actionBackStep)
	send := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/send/"+r.ID, "Send back", ""), actionSendBack), sdui.VariantPrimary), "cmd+return"))
	return sdui.WithAction(sdui.Form(id+"/form/"+r.ID, sdui.StrongText("Send back to…"), list, notes, sdui.HStack(send, cancel)), actionSendBack)
}

func (a *app) gateAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, s, _, picked, ok := a.gateOf(ws, ref)
	if !ok {
		return nil, errNoOpenGate
	}
	_, q := pageQuery(ref)
	shown := a.shownGate(ws, id)
	want, request := cmp.Or(shown.card, q.Get("card")), shown.request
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
	mark, marked := strings.CutPrefix(action, approveShown)
	if marked {
		action = actionApprove
	} else {
		mark = ""
	}
	if action == actionKey {
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "a":
			action = actionApprove
		case "q":
			action = actionAskOpen
		case "b":
			action = actionBackOpen
		case "r":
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
	fields := fieldsValue(ev.Value)
	notes := fields[id+gateNotes]
	answer := func(verdict, step string) (any, error) {
		if left {
			return nil, errGateLeft
		}
		if picked.ID == "" {
			return nil, errNoOpenGate
		}
		args := gateAnswerArgs{Card: picked.ID, Request: request, Verdict: verdict, Step: step, Notes: notes}
		if verdict == verdictApprove {
			args.Shown = cmp.Or(mark, a.seenEnds(ws, id, picked))
		}
		_, err := a.run(ctx, ev, cmdid.FactoryGateAnswer, args)
		if errors.Is(err, errRequestDecided) {
			err = a.decidedWords(ws, picked.ID, request)
		}
		if err = a.closeAfter(ws, id, err); err != nil || mac || request == "" {
			return nil, err
		}
		return gateAnswered(request, verdict, titleOfStep(b, step)), nil
	}
	switch action {
	case actionApprove:
		return answer(verdictApprove, "")
	case actionRevise:
		return answer(verdictRevise, "")
	case actionAsk:
		return answer(answerAsk, "")
	case actionSendBack:
		step := cmp.Or(fields[id+gateSteps], a.form(ws, id).Step)
		if step == "" {
			if back := backSteps(b, s.ID); len(back) > 0 {
				step = back[0].ID
			}
		}
		return answer(verdictSendBack, step)
	case actionAskOpen:
		a.setForm(ws, id, pageForm{Kind: formAsk})
	case actionBackOpen:
		if len(backSteps(b, s.ID)) == 0 {
			return nil, nil
		}
		a.setForm(ws, id, pageForm{Kind: formBack})
	case actionBackStep:
		step, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		a.setForm(ws, id, pageForm{Kind: formBack, Step: step})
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
		_, err := a.run(ctx, ev, cmdid.FactoryReviewOpen, cardArgs{Card: picked.ID})
		return nil, err
	default:
		return nil, errors.New("unknown action " + action)
	}
	return nil, nil
}

func gateAnswered(request, verdict, back string) any {
	word := ""
	switch verdict {
	case verdictApprove:
		word = "Approved"
	case verdictRevise:
		word = "Sent for a new round"
	case verdictSendBack:
		word = "Sent back to " + back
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
		next := entry
		if a.form(ws, id+entryKey).Step == entry {
			next = ""
		}
		a.setForm(ws, id+entryKey, pageForm{Kind: formPick, Step: next})
	case e.Kind == entryRetro && e.Run != "":
		return a.openEntry(ctx, ev, c, entry, mac)
	}
	return nil, nil
}
