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
	takeBackKey   = "G take it back"
	decisionLines = 4

	wordsNobodyApproves = "nobody approves"
	wordsExpertsVote    = "experts vote"
	lineLandsItself     = "a card lands when its checks pass"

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
	Badge string
	Line  string
	Page  string
	Timed bool
}

func (w waitWords) onPage() string {
	return cmp.Or(w.Page, w.Badge)
}

func (a *app) waitWords(ws string, b Board, c Card, r Request) waitWords {
	if r.Kind == requestClose {
		return waitWords{Badge: badgeClose, Line: a.lineNobody()}
	}
	now := a.now()
	past, had := "", r.Past != nil
	if had {
		past = a.shortName(ws, r.Past.By)
	}
	if !isHuman(r.To) {
		who := a.shortName(ws, r.To)
		return waitWords{Badge: who + " is deciding", Line: who + " is deciding now.", Timed: true}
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
		line := a.voice("You took the decision back.", "%s took the decision back.")
		if had {
			line = fmt.Sprintf("%s %s at %s and %s took it back.", past, pastVerb(r.Past.Kind), whenText(r.Past.At, now), a.whom())
		}
		return a.only(a.lineOnly()+line, "taken back")
	case r.NoFallback == noFallbackFailed && had:
		return a.only(a.lineOnly()+past+" could not decide; the thread says why.", past+" failed")
	case h.Kind == holdUnread:
		return a.only(a.lineOnly()+"Clubmate can't read which files the card changes: "+unreadWhy(h.Err)+".", "files not read")
	case r.Doc != nil:
		return waitWords{Badge: joinRow(c.expertOf(r.Run), r.Doc.badge()), Line: a.lineNobody()}
	case r.Fallback == nil && r.Kind == requestQuestion:
		return waitWords{Badge: a.asksOwner(b, c, r), Line: a.lineNobody()}
	case r.Fallback == nil:
		words := a.only(a.lineNobody())
		if count := c.voteCount(); count != "" && r.Step == c.Step {
			words.Badge = count
		}
		return words
	case h.Kind == holdReading:
		return a.only(a.onlyDecide()+" until Clubmate has read which files the card changes.", "reading files")
	}
	who := a.shortName(ws, r.Fallback.To)
	switch {
	case r.Paused:
		left := waitText(r.PausedLeft)
		return waitWords{Badge: "Paused · " + left + " left", Page: "Timer paused · " + left + " left, then " + who + " decides", Line: who + a.voice(" waits until your question is answered. Then you have ", " waits until a question of %[1]s is answered. Then %[1]s has ") + left + " left."}
	case r.WaitsForLimit && r.LimitBack == nil:
		return waitWords{Badge: who + " decides after its limit", Line: "If " + a.noAnswer() + ", " + who + " decides when its usage limit resets.", Timed: true}
	case r.WaitsForLimit:
		at := whenText(*r.LimitBack, now)
		return waitWords{Badge: who + " decides " + onTime(*r.LimitBack, now), Line: "If " + a.noAnswer() + ", " + who + " decides after " + at + ", when its usage limit resets.", Timed: true}
	case r.Deadline == nil:
		return a.only(a.lineNobody())
	}
	at := whenText(*r.Deadline, now)
	line := "If " + a.noAnswer() + " by " + at + ", " + who
	badge := who + " decides " + onTime(*r.Deadline, now)
	if r.Kind == requestQuestion {
		return waitWords{Badge: badge, Line: line + " answers for " + a.whom() + ".", Timed: true}
	}
	return waitWords{Badge: badge, Line: line + " approves the card or sends it back.", Timed: true}
}

func (a *app) cardWords(ws string, c Card) (waitWords, bool) {
	b, _ := a.store.board(ws, c.Board)
	r, ok := a.waitingRequest(ws, c)
	switch {
	case ok:
		return a.waitWords(ws, b, c, r), true
	case c.State == stateAsksYou:
		return waitWords{Badge: a.asksOwner(b, c, Request{Step: c.Step})}, false
	}
	return a.only(""), false
}

func (a *app) asksOwner(b Board, c Card, r Request) string {
	return cmp.Or(c.expertOf(r.Run), stepName(b, r.Step)) + " asks " + a.whom()
}

func (a *app) only(line string, why ...string) waitWords {
	say := func(who string) string { return strings.Join(append([]string{who}, why...), keySeparator) }
	return waitWords{Badge: say("Only " + a.whom()), Line: line, Page: say(a.onlyDecide())}
}

func (a *app) onlyDecide() string { return a.voice("Only you decide", "Only %s decides") }

func (a *app) lineOnly() string { return a.onlyDecide() + ". " }

func (a *app) lineNobody() string {
	return a.lineOnly() + a.voice("The card waits until you answer.", "The card waits until %s answers.")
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
		parts = append(parts, fmt.Sprintf("%s approved the card, then a fix changed %s. %s", past, paths[0].Path, upperFirst(a.leavesTo(paths[0].Label))))
	case len(paths) == 1:
		parts = append(parts, fmt.Sprintf("It changes %s, and %s", paths[0].Path, a.leavesTo(paths[0].Label)))
	case len(paths) > 1:
		each := make([]string, 0, len(paths))
		for _, m := range paths {
			each = append(each, fmt.Sprintf("%s (rule “%s”)", m.Path, m.Label))
		}
		parts = append(parts, "It changes "+strings.Join(each, " and ")+". "+upperFirst(a.whose())+" Merge rules leave such cards to "+a.whom()+".")
	}
	if len(agents) > 0 {
		parts = append(parts, "An agent marked it "+strings.Join(agents, ", ")+".")
	}
	return strings.Join(parts, " ")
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

func pastVerb(kind string) string {
	switch kind {
	case verdictRevise:
		return "asked for changes"
	case verdictSendBack:
		return "sent the card back"
	}
	return "approved the card"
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
	if isFinal(s) && b.Ends == endsPR {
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
	layout := clockLayout
	if anotherDay(at, now) {
		layout = whenLayout
	}
	return at.In(time.Local).Format(layout)
}

func onTime(at, now time.Time) string {
	layout := "at " + clockLayout
	if anotherDay(at, now) {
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

func (a *app) decidedNode(ws, id string, b Board, c Card) (sdui.Node, bool) {
	open := func() sdui.Node {
		return sdui.HStack(sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/toGate", labelApprove, "checkmark.seal"), actionToGate), sdui.VariantPrimary), gateKey))
	}
	past := func(r Request, icon, then string, button sdui.Node) sdui.Node {
		nodes := []sdui.Node{sdui.Markdown(fmt.Sprintf("**%s approved the merge for %s at %s.** %s", a.shortName(ws, r.Verdict.By), a.whom(), whenText(r.Verdict.At, a.now()), then))}
		if r.Verdict.Notes != "" {
			nodes = append(nodes, sdui.WithLines(sdui.MutedText("“"+r.Verdict.Notes+"”"), decisionLines))
		}
		return sdui.Card("", icon, append(nodes, sdui.HStack(button))...)
	}
	if r, ok := a.finalYes(ws, c); ok {
		return past(r, "checkmark.seal", upperFirst(a.whom())+" can take it back until the card "+a.landsWords(b, c, "is", "lands")+".", takeBackButton(id)), true
	}
	if r, ok := a.landedForYou(ws, b, c); ok {
		return past(r, "arrow.triangle.merge", "The card "+a.landsWords(b, c, "landed", "landed")+" at "+whenText(c.Landing.At, a.now())+".", a.revertButton(ws, id, b, c)), true
	}
	r, ok := a.waitingRequest(ws, c)
	if !ok || r.Kind != requestGate || c.State != stateWaitsForApproval {
		return sdui.Node{}, false
	}
	nodes := []sdui.Node{sdui.TitleText(gateHeading(b, c))}
	if a.watches() {
		nodes = []sdui.Node{sdui.Text(a.waitWords(ws, b, c, r).Line)}
	}
	switch {
	case r.NoFallback == noFallbackTakenBack:
		nodes = append(nodes, sdui.Markdown(fmt.Sprintf("**%s took it back at %s.** The landing stopped. %s now.", upperFirst(a.whom()), whenText(r.Created, a.now()), a.onlyDecide())))
	case r.stopped():
		nodes = append(nodes, sdui.Markdown("**The landing stopped.** "+a.stoppedText(ws, b, c, r)))
	}
	return sdui.WithGap(sdui.VStack(append(nodes, open())...), answerGap), true
}

func (a *app) landsWords(b Board, c Card, verb, alone string) string {
	if a.watches() {
		return alone
	}
	return verb + " in " + landsIn(c, b)
}

func (a *app) stoppedText(ws string, b Board, c Card, r Request) string {
	h := holdOf(b, c)
	i := slices.IndexFunc(h.Marks, func(m RiskMark) bool { return m.Path != "" })
	if h.Kind != holdLabel || i < 0 {
		return a.waitWords(ws, b, c, r).Line
	}
	m := h.Marks[i]
	return fmt.Sprintf("After %s approved, a fix changed `%s`, and %s", a.shortName(ws, r.Past.By), m.Path, a.leavesTo(m.Label))
}

func takeBackButton(id string) sdui.Node {
	return sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/takeBack", labelTakeBack, "arrow.uturn.backward"), actionGiveBack), sdui.VariantSecondary), "g")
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
