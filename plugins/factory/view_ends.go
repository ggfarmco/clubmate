package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	choiceEndsPrefix = "ends:"
	endsNode         = "form/ends"

	wordApprove = "Approve"
	wordMerge   = "Start merge"

	headingEnds     = "How a card ends"
	textDropSuggest = "This drops the suggestion."
	textEndsChanged = "Merge settings changed: approving no longer merges the card."
	textEndsLands   = "Merge settings changed: approving merges the card now."
)

type gateSeen struct {
	Card  string
	First string
	Mark  string
}

func (a *app) boardWords(ws string, b Board) prWords {
	st, _ := a.prs.repo(boardRef(ws, b.ID))
	return wordsOf(st.access.Kind)
}

func (a *app) mergeEnds(ws, id string, b Board, m mergeAt, d mergeDraft, mac bool) []sdui.Node {
	w := a.boardWords(ws, b)
	title := headingEnds
	if m.Yours || d.Now.Ends == endsPR {
		title = "After you approve at " + m.Name
	}
	items := []sdui.Item{
		choiceRow(choiceEndsPrefix+endsLand, labelLandIn+baseOf(b), aboutLand, d.Now.Ends == "", false),
		choiceRow(choiceEndsPrefix+endsPR, w.in(labelOpenPR), w.in(aboutPR), d.Now.Ends == endsPR, false),
	}
	first := []sdui.Node{sdui.StrongText(title), choiceList(id+"/"+endsNode, items)}
	if d.Now.Ends != endsPR {
		return []sdui.Node{section(first...)}
	}
	st, _ := a.prs.repo(boardRef(ws, b.ID))
	if st.fail != nil {
		first = append(first, accessNode(*st.fail, mac))
	}
	if st.ahead > 0 {
		first = append(first, sdui.MutedText(fmt.Sprintf("%s has %s that %s not on %s. New cards will not have them until you push.", baseOf(b), countNoun(st.ahead, "commit"), oneOrMany(st.ahead, "is", "are"), w.Host)))
	}
	where := ""
	if st.access.Path != "" {
		where = " in " + st.access.Path
	}
	if st.access.Account != "" && st.fail == nil {
		where += " as " + st.access.Account
	}
	yes := w.in("Clubmate pushes the branch and opens a pull request") + where + ", with " + w.Tool + w.in(". Land gates and your repo's own pull request script don't run.")
	return []sdui.Node{
		section(first...),
		section(sdui.StrongText(headOnlyYou), sdui.MutedText(w.in(a.onlyYouText(ws, m, d)))),
		section(sdui.StrongText(headApprove), sdui.MutedText(yes)),
	}
}

func (a *app) onlyYouText(ws string, m mergeAt, d mergeDraft) string {
	nobody := "Nobody approves for you"
	switch {
	case m.free():
	case !m.Yours:
		nobody = a.shortName(ws, m.Step.Gate.Decider) + " won't approve"
	case d.Base.To != "":
		nobody = a.shortName(ws, d.Base.To) + " won't approve after " + secondsText(d.Base.After)
	}
	return nobody + ": other people see a pull request. At night the card waits."
}

func accessNode(fail forgeError, mac bool) sdui.Node {
	then := "Until then, an approved card gets stuck. Nothing is lost."
	if fail.Kind == failSignedOut {
		then = "Until you sign in, an approved card gets stuck. Nothing is lost."
	}
	fix := fixCommand(fail.Kind, fail.Tool, fail.Host)
	switch {
	case !mustAct(fail.Kind) && fail.Kind != failOtherHost:
		then = "Clubmate tries again by itself."
	case fail.Kind == failOtherHost:
		then = "Clubmate opens pull requests only on GitHub and GitLab. An approved card gets stuck."
	case fix != "" && !mac:
		then += " On the Mac:\n\n`" + fix + "`"
	case fix != "":
		then += " In a terminal:\n\n`" + fix + "`"
	}
	return sdui.WithGap(sdui.VStack(sdui.WithTone(sdui.Text(upperFirstWord(fail)+"."), toneWarning), sdui.Markdown(then)), 2)
}

func upperFirstWord(fail forgeError) string {
	text := fail.Error()
	if fail.Tool != "" && strings.HasPrefix(text, fail.Tool) || fail.Host != "" && strings.HasPrefix(text, fail.Host) {
		return text
	}
	return upperFirst(text)
}

func (a *app) endsSentence(ws string, b Board, m mergeAt) (line, more string) {
	line = fmt.Sprintf("At %s, only %s can approve. Clubmate then opens a pull request into %s.", m.Name, a.whom(), baseOf(b))
	w := a.boardWords(ws, b)
	return w.in(line), w.in(stripDonePR)
}

func (a *app) endsEffect(ws string, b Board, m mergeAt, d mergeDraft) []string {
	next := d.next(m)
	w := a.boardWords(ws, b)
	var out []string
	add := func(cards []Card, one, many string) {
		if len(cards) > 0 {
			out = append(out, cardsAnd(cards)+oneOrMany(len(cards), one, many))
		}
	}
	var wait, passed, back, open, stuck, still []Card
	for _, c := range a.store.cards(ws, b.ID) {
		l := c.Landing
		asked := l != nil && l.Go && (c.State == stateQueued || c.State == stateWorking || c.State == stateWaitsForCard)
		switch {
		case closed(c.State):
		case prIsOpen(c.PR):
			open = append(open, c)
		case c.Step == m.Step.ID && c.State == stateWaitsForApproval:
			wait = append(wait, c)
		case stuckOnPR(c):
			stuck = append(stuck, c)
		case asked && l.Ends == endsPR:
			still = append(still, c)
		case asked && (l.ByUser || l.Asked):
			passed = append(passed, c)
		case asked:
			back = append(back, c)
		}
	}
	if next.Ends == endsPR {
		add(wait, " waits at "+m.Name+w.in(": approving it will open a pull request."), " wait at "+m.Name+w.in(": approving them will open a pull request."))
		add(back, w.in(" waits for you again: only your approval opens a pull request."), w.in(" wait for you again: only your approval opens a pull request."))
		if len(passed) > 0 {
			who := "You approved " + cardsAnd(passed) + " before"
			if slices.ContainsFunc(passed, func(c Card) bool { return !c.Landing.ByUser }) {
				who = cardsAnd(passed) + oneOrMany(len(passed), " has", " have") + " its approval already"
			}
			out = append(out, who+oneOrMany(len(passed), ", so it still merges.", ", so they still merge."))
		}
		return out
	}
	add(open, w.in(" has an open pull request and still ends with it."), w.in(" have an open pull request and still end with it."))
	add(still, w.in(" is opening its pull request and still ends with it."), w.in(" are opening their pull requests and still end with them."))
	add(stuck, " needs your approval again to merge.", " need your approval again to merge.")
	now := d.Base
	now.To, now.After = "", 0
	if line := a.waitingSentence(ws, b, m, now, next, "; ", "you apply"); line != "" {
		return append(out, line)
	}
	add(wait, " waits at "+m.Name+": approving it will merge it.", " wait at "+m.Name+": approving them will merge them.")
	return out
}

func cardsAnd(cards []Card) string {
	if len(cards) > numbersInLine {
		return cardNumbers(cards)
	}
	numbers := make([]string, 0, len(cards))
	for _, c := range cards {
		numbers = append(numbers, "#"+strconv.Itoa(c.Number))
	}
	return texts.And(numbers)
}

func (a *app) suggestNode(ws, id string, b Board) (sdui.Node, bool) {
	p := suggested(b)
	if p == nil {
		return sdui.Node{}, false
	}
	word := func(ends string) string { return a.endsLabel(ws, b, ends) }
	nodes := []sdui.Node{
		sdui.Markdown(a.voice(textWaitsOn, "**This change waits until %s switches it on**")),
		nowThen(headingEnds, word(b.Ends), word(p.Ends)),
		sdui.MutedText(a.suggestFrom(ws, *p)),
	}
	if !a.watches() {
		look := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/suggest", "Look at it…", ""), actionMergeOpen), sdui.VariantPrimary)
		nodes = append(nodes, sdui.HStack(look))
	}
	return sdui.Card(a.alert(toneWarning), "", nodes...), true
}

func (a *app) endsLabel(ws string, b Board, ends string) string {
	if ends == endsPR {
		return a.boardWords(ws, b).in(labelOpenPR)
	}
	return labelLandIn + baseOf(b)
}

func (a *app) suggestFrom(ws string, p EndsProposal) string {
	kind, _, _ := ParseAddress(string(p.By))
	who := cmp.Or(a.whoName(ws, p.By), "an agent")
	switch {
	case isUserAddress(p.By):
		who = "a board file"
	case kind == addrSession && p.From != "":
		who = p.From
	}
	return "From " + who + ", " + whenText(p.At, a.now())
}

type gateYes struct {
	Button string
	Icon   string
	Then   string
	Lines  []agentsapi.DecisionLine
}

func (a *app) gateYes(ws string, b Board, s Step, c Card, r Request) gateYes {
	if r.GivenBack {
		return gateYes{Button: wordApprove, Icon: "checkmark", Then: "The card stays at " + titleOfStep(b, c.Step)}
	}
	if isFinal(s) {
		out := a.endYes(ws, b, c)
		if a.watches() {
			out.Then = ""
		}
		return out
	}
	out := gateYes{Button: wordApprove, Icon: "arrow.right"}
	if name := nextName(b, s); name != "" {
		out.Then = "Next: " + name
	}
	if !a.watches() && c.ballot != nil && c.ballot.Step == s.ID {
		out.Then = strings.TrimSpace("Approving takes the result as it is. " + out.Then)
	}
	return out
}

func (a *app) endYes(ws string, b Board, c Card) gateYes {
	once := onceDone(b, c)
	line := func(text string) []agentsapi.DecisionLine {
		return a.waitLines(ws, b, c, []agentsapi.DecisionLine{{Text: text}})
	}
	if endsOf(b, c) != endsPR {
		out := gateYes{Button: wordMerge, Icon: mergeIcon, Then: "This is the last confirmation before merging into " + mergeTarget(b, c) + ".", Lines: a.waitLines(ws, b, c, nil)}
		if once != "" {
			out.Button, out.Then = wordApprove, approveText(b, c)
		}
		return out
	}
	w := a.boardWords(ws, b)
	if prIsOpen(c.PR) {
		name := prName(*c.PR)
		out := gateYes{Button: "Approve and update " + name, Icon: iconPR, Then: "This is the last confirmation before the new commits go to " + name + "."}
		if once != "" {
			out.Then = "The new commits go to " + name + once + "."
		}
		out.Lines = append(line("Approving pushes the new commits to "+name+once+c.PR.words().in(". No second pull request opens.")), a.heldLines(b, c, w)...)
		return out
	}
	out := gateYes{Button: "Approve and open " + w.Short, Icon: iconPR, Then: w.in("This is the last confirmation before the pull request opens.")}
	if once != "" {
		out.Then = w.in("The pull request opens") + once + "."
	}
	text := "Approving pushes " + a.pushText(ws, b, c) + once + "."
	if by := a.landBy(ws, c, b); !isUserAddress(by) {
		text += " " + upperFirst(a.shortName(ws, by)) + " writes its title and text."
	}
	out.Lines = line(text)
	st, _ := a.prs.repo(boardRef(ws, b.ID))
	if st.fail != nil && (mustAct(st.fail.Kind) || st.fail.Kind == failOtherHost) {
		out.Lines = append([]agentsapi.DecisionLine{{Text: upperFirstWord(*st.fail) + ". An approved card gets stuck until you fix it.", Tone: toneWarning}}, out.Lines...)
	}
	out.Lines = append(out.Lines, a.heldLines(b, c, w)...)
	return out
}

func (y gateYes) then() []sdui.Node {
	if y.Then == "" {
		return nil
	}
	return []sdui.Node{spaced(sdui.Icon(y.Icon), sdui.MutedText(y.Then))}
}

func (a *app) endLines(ws string, b Board, c Card) (approve string, lines []agentsapi.DecisionLine) {
	yes := a.endYes(ws, b, c)
	if endsOf(b, c) != endsPR {
		return yes.Button, append(yes.Lines, agentsapi.DecisionLine{Text: yes.Then})
	}
	return yes.Button, yes.Lines
}

func (a *app) pushText(ws string, b Board, c Card) string {
	st, _ := a.prs.repo(boardRef(ws, b.ID))
	w := a.boardWords(ws, b)
	text := cmp.Or(c.Branch, "the branch") + " to " + cmp.Or(st.access.Path, w.Host) + w.in(" and opens a pull request into ") + prBase(b, c)
	if st.access.Account != "" {
		text += " as " + st.access.Account
	}
	return text
}

func (a *app) heldLines(b Board, c Card, w prWords) []agentsapi.DecisionLine {
	n, ok := a.prs.heldBy(c.ID)
	if !ok || n == 0 {
		return nil
	}
	return []agentsapi.DecisionLine{{Text: fmt.Sprintf("%s %s of %s that %s not on %s.", w.in("This pull request also holds"), countNoun(n, "commit"), prBase(b, c), oneOrMany(n, "is", "are"), w.Host), Tone: toneWarning}}
}

func (a *app) endsNote(ws, page string, c Card, end cardEnd) string {
	switch {
	case !a.seeEnds(ws, page, c, end):
		return ""
	case end.Ends != endsPR:
		return textEndsLands
	}
	return textEndsChanged
}

func (a *app) seeEnds(ws, page string, c Card, end cardEnd) (changed bool) {
	if a.ui == nil {
		return false
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	seen := a.ui.pages(ws).ends
	was, ok := seen[page]
	if !ok || was.Card != c.ID {
		was = gateSeen{Card: c.ID, First: end.Ends}
	}
	was.Mark = end.mark()
	seen[page] = was
	return was.First != end.Ends
}

func (a *app) seenEnds(ws, page string, c Card) string {
	if a.ui == nil {
		return ""
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	seen, ok := a.ui.pages(ws).ends[page]
	if !ok || seen.Card != c.ID {
		return ""
	}
	return seen.Mark
}

func (a *app) forgetEnds(ws, page string) {
	if a.ui == nil {
		return
	}
	a.ui.mu.Lock()
	delete(a.ui.pages(ws).ends, page)
	a.ui.mu.Unlock()
}

func suggested(b Board) *EndsProposal {
	if p := b.EndsProposed; p != nil && p.Ends != b.Ends {
		return p
	}
	return nil
}
