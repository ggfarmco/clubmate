package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	actionToGate  = "toGate"
	labelTakeBack = "Take it back"
	decisionLines = 4

	wordsNobodyApproves = "nobody approves"
	wordsExpertsVote    = "experts vote"
	lineLandsItself     = "a card merges when its checks pass"

	dateAhead  = 24 * time.Hour
	whenLayout = "Jan 2, " + clockLayout
)

type PastDecision struct {
	By   Address   `json:"by"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind,omitempty"`
}

func (r Request) decided() *PastDecision {
	return &PastDecision{By: r.Verdict.By, At: r.Verdict.At, Kind: r.Verdict.Kind}
}

type waitWords struct {
	Badge   string
	Who     string
	Line    string
	Page    string
	OnlyYou bool
	Timed   bool
}

func (w waitWords) onPage() string {
	return cmp.Or(w.Page, w.Badge)
}

func (w waitWords) who() string {
	return cmp.Or(w.Who, w.onPage())
}

func (a *app) whyOnly(w waitWords) string {
	if !w.OnlyYou || w.Line == w.who() {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(w.Line, a.lineNobody()))
}

func (w waitWords) stands() string {
	if w.OnlyYou {
		return ""
	}
	return w.Badge
}

func (a *app) waitWords(ws string, b Board, c Card, r Request) waitWords {
	if r.Kind == requestClose {
		return a.only(a.lineNobody())
	}
	now := a.now()
	past, had := "", r.Past != nil
	if had {
		past = a.shortName(ws, r.Past.By)
	}
	if r.Kind == requestGate && isHuman(r.To) {
		a = a.asFor(ws, a.gateHuman(ws, b, r))
	}
	if !isHuman(r.To) {
		name := a.shortName(ws, r.To)
		words := name + " is deciding"
		if isCommittee(r.To) {
			words = name + " are deciding"
			s, _ := stepOf(b, r.Step)
			return waitWords{Badge: words, Who: cmp.Or(voteLine(b, s, c), upperFirst(words)+".") + mergesIf(b, c, r, name+" approve"), Line: words + ".", Timed: true}
		}
		return waitWords{Badge: words, Who: words + "." + mergesIf(b, c, r, name+" approves"), Line: words + ".", Timed: true}
	}
	var h hold
	if onFinal(b, c) {
		h = holdOf(b, c)
	}
	switch {
	case h.Kind == holdLabel:
		return a.only(a.lineOnly()+a.labelWhy(h.Marks, past, r), strings.Join(markLabels(h.Marks), ", "))
	case onFinal(b, c) && r.Kind == requestGate && endsOf(b, c) == endsPR:
		return a.only(a.boardWords(ws, b).in(a.voice(textOnlyYours, "Only %s can approve: other people will see the pull request.")))
	case r.GivenBack || r.NoFallback == noFallbackTakenBack:
		line := a.voice("You took the decision back", "%s took the decision back")
		if had {
			line += " from " + past
		}
		return a.only(a.lineOnly()+line+".", "taken back")
	case r.NoFallback == noFallbackFailed && had:
		return a.only(a.lineOnly()+past+" could not decide; the thread says why.", past+" failed")
	case h.Kind == holdUnread:
		return a.only(a.lineOnly()+"Clubmate can't read which files the card changes: "+unreadWhy(h.Err)+".", "files not read")
	case r.Doc != nil:
		words := a.only(a.lineNobody())
		words.Badge = joinRow(c.expertOf(r.Run), r.Doc.badge())
		return words
	case r.Fallback == nil && r.Kind == requestQuestion:
		words := a.only(a.lineNobody())
		words.Badge = c.expertOf(r.Run)
		return words
	case r.Fallback == nil:
		words := a.only(a.lineNobody())
		if count := c.voteCount(); count != "" && r.Step == c.Step {
			words.Badge = count
		}
		return words
	case h.Kind == holdReading:
		words := a.only(a.onlyDecide()+" until Clubmate has read which files the card changes.", "reading files")
		words.Who = words.Line
		return words
	}
	who, you := a.shortName(ws, r.Fallback.To), a.voice("You decide. ", "%s decides. ")
	tell := func(words waitWords, rest string) waitWords {
		words.Line, words.Who = you+rest, upperFirst(rest)+mergesIf(b, c, r, who+" approves")
		return words
	}
	if r.Paused {
		left := waitText(r.PausedLeft)
		page := "Timer paused · " + left + " left, then " + who + " decides"
		words := waitWords{Badge: page, Page: page}
		switch {
		case r.discussed():
			return tell(words, who+a.voice(" waits until the discussion ends, then you have ", " waits until the discussion ends, then %s has ")+left+" left.")
		case len(r.WaitsOn) == 0:
			return tell(words, "The timer is paused with "+left+" left, then "+who+" decides.")
		}
		words.Badge = a.voice("Waits for the agent to answer you", "Waits for the agent to answer %s")
		return tell(words, who+a.voice(" waits until your question is answered, then you have ", " waits until a question of %[1]s is answered, then %[1]s has ")+left+" left.")
	}
	at, limit := r.decidesAt()
	switch {
	case at == nil && !limit:
		return a.only(a.lineNobody())
	case at == nil:
		words := who + " decides after its usage limit"
		return tell(waitWords{Badge: words, Timed: true}, "If "+a.noAnswer()+", "+words+".")
	}
	by := " by " + whenText(*at, now)
	if limit {
		by += ", when its usage limit is back"
	}
	return tell(waitWords{Badge: who + " decides " + onTime(*at, now), Timed: true}, "If "+a.noAnswer()+by+", "+who+" decides.")
}

func mergesIf(b Board, c Card, r Request, yes string) string {
	if r.Kind != requestGate || r.GivenBack || !onFinal(b, c) || endsOf(b, c) == endsPR {
		return ""
	}
	if once := onceDone(b, c); once != "" {
		return " If " + yes + ", the card merges" + once + "."
	}
	return " If " + yes + ", the merge starts automatically."
}

func (r Request) decidesAt() (at *time.Time, limit bool) {
	if r.WaitsForLimit || r.Deadline != nil && r.LimitBack != nil && r.LimitBack.After(*r.Deadline) {
		return r.LimitBack, true
	}
	return r.Deadline, false
}

func (a *app) cardWords(ws string, c Card) (waitWords, bool) {
	if r, ok := a.waitingRequest(ws, c); ok {
		b, _ := a.store.board(ws, c.Board)
		return a.waitWords(ws, b, c, r), true
	}
	return a.only(""), false
}

func (a *app) only(line string, why ...string) waitWords {
	return waitWords{Line: line, Page: strings.Join(append([]string{a.onlyDecide()}, why...), keySeparator), OnlyYou: true}
}

func (a *app) onlyDecide() string { return a.voice("Only you decide", "Only %s decides") }

func (a *app) lineOnly() string { return a.onlyDecide() + ". " }

func (a *app) lineNobody() string {
	return a.onlyDecide() + "."
}

func (a *app) leavesTo(label string) string {
	return a.whose() + " Merge rule “" + label + "” leaves such cards to " + a.whom() + "."
}

func (a *app) labelWhy(marks []RiskMark, past string, r Request) string {
	var paths []RiskMark
	var agents []string
	for _, m := range marks {
		if m.Path == "" {
			agents = append(agents, "“"+m.Label+"”")
		} else {
			paths = append(paths, m)
		}
	}
	var parts []string
	switch {
	case len(paths) > 0 && r.stopped():
		parts = append(parts, fmt.Sprintf("%s approved the card, then a fix changed %s. %s", past, a.fileWord(paths[0].Path), upperFirst(a.leavesTo(paths[0].Label))))
	case len(paths) == 1:
		parts = append(parts, fmt.Sprintf("It changes %s, and %s", a.fileWord(paths[0].Path), a.leavesTo(paths[0].Label)))
	case len(paths) > 1:
		each := make([]string, 0, len(paths))
		for _, m := range paths {
			each = append(each, fmt.Sprintf("%s (rule “%s”)", a.fileWord(m.Path), m.Label))
		}
		parts = append(parts, "It changes "+strings.Join(each, " and ")+". "+upperFirst(a.whose())+" Merge rules leave such cards to "+a.whom()+".")
	}
	if len(agents) > 0 {
		parts = append(parts, "An agent marked it "+strings.Join(agents, ", ")+".")
	}
	return strings.Join(parts, " ")
}

// fileWord keeps the name of a changed file from a person who may not read the code.
func (a *app) fileWord(path string) string {
	if !a.seesWork() {
		return "a file"
	}
	return path
}

func (a *app) fileCode(path string) string {
	if !a.seesWork() {
		return a.fileWord(path)
	}
	return "`" + path + "`"
}

func (r Request) stopped() bool {
	return r.Past != nil && r.Past.Kind == verdictApprove && !r.GivenBack && r.NoFallback == ""
}

func markLabels(marks []RiskMark) []string {
	out := make([]string, 0, len(marks))
	for _, m := range marks {
		out = append(out, m.Label)
	}
	return out
}

func unreadWhy(code string) string {
	switch code {
	case unreadGone:
		return "its worktree is gone"
	case unreadSlow:
		return "reading them took too long"
	case unreadMany:
		return "there are too many"
	}
	return "git gave an error"
}

func (a *app) gateWords(ws string, b Board, s Step) string {
	a = a.forGate(ws, b, s)
	if opensPR(b, s) {
		return "only " + a.whom() + a.boardWords(ws, b).in(", then a pull request")
	}
	if s.Gate.Decider == "" {
		return wordsNobodyApproves
	}
	if s.Gate.Committee != nil {
		return wordsExpertsVote
	}
	if !isHuman(s.Gate.Decider) {
		return a.shortName(ws, s.Gate.Decider)
	}
	if fb := s.Gate.Fallback; fb != nil {
		return a.shortName(ws, fb.To) + " after " + waitText(fb.After)
	}
	return "only " + a.whom()
}

func (a *app) shortName(ws string, to Address) string {
	return shortWho(to, a.whoName(ws, to))
}

func whenText(at, now time.Time) string {
	return whenWords(at, anotherDay(at, now))
}

func whenWords(at time.Time, dated bool) string {
	layout := clockLayout
	if dated {
		layout = whenLayout
	}
	return at.In(time.Local).Format(layout)
}

func onTime(at, now time.Time) string {
	return onWords(at, anotherDay(at, now))
}

func onWords(at time.Time, dated bool) string {
	layout := "at " + clockLayout
	if dated {
		layout = "on Jan 2 at " + clockLayout
	}
	return at.In(time.Local).Format(layout)
}

func anotherDay(at, now time.Time) bool {
	return at.Sub(now).Abs() > dateAhead
}

func waitText(d time.Duration) string {
	mins := int((d + time.Minute - 1) / time.Minute)
	switch h, m := mins/60, mins%60; {
	case h == 0:
		return strconv.Itoa(m) + " min"
	case m > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case h >= 48 && h%24 == 0:
		return countNoun(h/24, "day")
	default:
		return countNoun(h, "hour")
	}
}

func awayDuration(d time.Duration) string {
	minutes := int(d.Minutes())
	h, m := minutes/60, minutes%60
	switch {
	case h == 0 && m == 0:
		return "less than 1 min"
	case h == 0:
		return strconv.Itoa(m) + " min"
	case m == 0:
		return strconv.Itoa(h) + " h"
	}
	return strconv.Itoa(h) + " h " + strconv.Itoa(m) + " min"
}

func oneOrMany(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (a *app) decidedNode(ws, id string, b Board, c Card, mac bool, f pageForm) (sdui.Node, bool) {
	open := func(r Request) sdui.Node {
		if a.mayAnswerHere(ws, b, r) != nil {
			if talk, ok := a.talkButton(ws, id, c); ok {
				return sdui.HStack(talk)
			}
			return sdui.VStack()
		}
		gate := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/toGate", labelApprove, "checkmark.seal"), actionToGate), sdui.VariantPrimary)
		if row := a.approveAndTalk(ws, id, c, gate, nil); len(row) > 1 {
			return sideBySide(mac, row...)
		}
		return sdui.HStack(gate)
	}
	past := func(r Request, icon, then string, button sdui.Node) sdui.Node {
		nodes := []sdui.Node{sdui.Markdown(fmt.Sprintf("**%s approved the merge for %s at %s.** %s", a.shortName(ws, r.Verdict.By), a.whom(), whenText(r.Verdict.At, a.now()), then))}
		if r.Verdict.Notes != "" {
			nodes = append(nodes, sdui.WithLines(sdui.MutedText("“"+r.Verdict.Notes+"”"), decisionLines))
		}
		return sdui.Card("", icon, append(nodes, sdui.HStack(button))...)
	}
	if r, ok := a.finalYes(ws, c); ok {
		return past(r, "checkmark.seal", upperFirst(a.whom())+" can take it back until the card "+a.landsWords(b, c, "is in", "merges")+".", takeBackButton(id)), true
	}
	if r, ok := a.landedForYou(ws, b, c); ok {
		return past(r, "arrow.triangle.merge", "The card "+a.landsWords(b, c, "merged into", "merged")+" at "+whenText(c.Landing.At, a.now())+".", a.revertButton(ws, id, b, c)), true
	}
	r, ok := a.waitingRequest(ws, c)
	if !ok || r.Kind != requestGate || c.State != stateWaitsForApproval {
		return sdui.Node{}, false
	}
	var nodes []sdui.Node
	switch n, _ := a.needOf(ws, b, c); {
	case a.watches():
		nodes = append(nodes, sdui.Text(a.waitWords(ws, b, c, r).Line))
	case !r.discussed():
		nodes = append(nodes, sdui.WithLines(sdui.TitleText(n.Question), headingLines))
	}
	if r.discussed() && !a.watches() && mac {
		nodes = append(nodes, sdui.WithGap(sdui.HStack(sdui.Icon("clock"), sdui.MutedText(a.waitWords(ws, b, c, r).onPage())), buttonGap))
	}
	switch {
	case r.NoFallback == noFallbackTakenBack:
		nodes = append(nodes, sdui.Markdown(fmt.Sprintf("**%s took it back at %s.** The merge stopped. %s now.", upperFirst(a.whom()), whenText(r.Created, a.now()), a.onlyDecide())))
	case r.stopped():
		nodes = append(nodes, sdui.Markdown("**The merge stopped.** "+a.stoppedText(ws, b, c, r)))
	}
	return sdui.WithGap(sdui.VStack(append(nodes, open(r))...), answerGap), true
}

func (a *app) landsWords(b Board, c Card, verb, alone string) string {
	if a.watches() {
		return alone
	}
	return verb + " " + landsIn(c, b)
}

func (a *app) stoppedText(ws string, b Board, c Card, r Request) string {
	h := holdOf(b, c)
	i := slices.IndexFunc(h.Marks, func(m RiskMark) bool { return m.Path != "" })
	if h.Kind != holdLabel || i < 0 {
		return a.waitWords(ws, b, c, r).Line
	}
	m := h.Marks[i]
	return fmt.Sprintf("After %s approved, a fix changed %s, and %s", a.shortName(ws, r.Past.By), a.fileCode(m.Path), a.leavesTo(m.Label))
}

func takeBackButton(id string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/takeBack", labelTakeBack, "arrow.uturn.backward"), actionGiveBack), sdui.VariantSecondary)
}

func (a *app) revertButton(ws, id string, b Board, c Card) sdui.Node {
	button := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/revert", "Revert…", "arrow.uturn.backward.circle"), actionRevert), sdui.VariantSecondary)
	if !undoable(c) {
		return sdui.WithConfirm(button, "Start a run that reverts this card's commit and lands the revert?")
	}
	name, base, as := prName(*c.PR), c.PR.Base, ""
	if st, _ := a.prs.repo(boardRef(ws, b.ID)); st.access.Account != "" && st.access.repo() == c.PR.Repo {
		as = ", as " + st.access.Account
	}
	text := c.PR.words().in("Clubmate pushes a new branch and opens a pull request into ") + base + " that undoes all of " + name + as + ". The change stays in " + base + " until your team merges it."
	return sdui.WithConfirmMessage(button, "Revert "+name+"?", text)
}

func (a *app) landedForYou(ws string, b Board, c Card) (Request, bool) {
	if checkRevertable(c) != nil || c.Landing.ByUser {
		return Request{}, false
	}
	return a.lastByFallback(ws, c.ID, func(r Request) bool {
		s, ok := stepOf(b, r.Step)
		return ok && isFinal(s) && r.Verdict.Kind == verdictApprove && !r.GivenBack
	})
}
