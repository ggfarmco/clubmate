package main

import (
	"cmp"
	"fmt"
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

// answerWord is the label of the button that gave the verdict.
func (r Request) answerWord() string {
	if r.Cut != nil {
		if label, _ := r.Cut.answered(r.Verdict.Kind); label != "" {
			return label
		}
	}
	return verdictWords[r.Verdict.Kind]
}

// goesBack says that the card can go back from this request. The end check of an epic has no step to go back to.
func (r Request) goesBack(b Board, s Step) bool {
	return (r.Cut == nil || !r.Cut.End) && goesBack(b, s)
}

func (a *app) gateCards(ws string, b Board, step string) []Card {
	var out []Card
	for _, c := range a.store.cardsAll(ws, b.ID) {
		if r, ok := a.store.openGateOf(ws, c); ok && r.Step == step {
			out = append(out, c)
		}
	}
	since := a.needTimes(ws, out)
	slices.SortStableFunc(out, func(x, y Card) int { return since[x.ID].Compare(since[y.ID]) })
	return out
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

func disabled(buttons []sdui.Node) []sdui.Node {
	for i := range buttons {
		buttons[i] = sdui.WithDisabled(buttons[i])
	}
	return buttons
}

func gateInset(mac bool, gap int, nodes ...sdui.Node) sdui.Node {
	inner := sdui.WithGap(sdui.VStack(nodes...), gap)
	if mac {
		inner = sdui.VStack(sdui.WithInset(inner, sdui.InsetSheet))
	}
	return sdui.WithInset(inner, sdui.InsetPage)
}

func gateFormFoot(form sdui.Node, mac bool) sdui.Node {
	if !mac {
		return form
	}
	return sdui.WithInset(sdui.VStack(form), sdui.InsetSheet)
}

func (a *app) queueNode(ws, id string, b Board, cards []Card, selected string) sdui.Node {
	return section(headingNote(countNoun(len(cards), "card")+oneOrMany(len(cards), " waits", " wait")+" here", "oldest first"), a.gateQueue(ws, id, b, cards, selected))
}

func (a *app) gateQueue(ws, id string, b Board, cards []Card, selected string) sdui.Node {
	rows := make([]sdui.Item, 0, len(cards))
	for _, c := range cards {
		target := cardPage(c.ID)
		r, _ := a.store.openGateOf(ws, c)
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

func (r Request) merges(s Step) bool { return r.Cut == nil && isFinal(s) && !r.GivenBack }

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

func nextName(b Board, s Step) string {
	to, _ := mainNext(b, s.ID)
	next, _ := stepOf(b, to)
	return cmp.Or(next.Title, roleTitle(b, next))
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

func (a *app) deciderName(ws string, b Board, s Step) string {
	if s.Gate == nil {
		return a.whom()
	}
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

func diffWords(d DiffStat) string {
	return fmt.Sprintf("%s · +%d −%d", countNoun(d.Files, "file"), d.Added, d.Removed)
}
