package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	badgeOnlyYou = "Only you"
	lineOnlyYou  = "Only you decide. "
	lineNobody   = lineOnlyYou + "The card waits until you answer."

	actionToGate  = "toGate"
	labelTakeBack = "Take it back"
	takeBackKey   = "G take it back"
	decisionLines = 4

	wordsNobodyApproves = "nobody approves"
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
}

func (a *app) waitWords(ws string, b Board, c Card, r Request) waitWords {
	now := a.now()
	past, had := "", r.Past != nil
	if had {
		past = a.shortName(ws, r.Past.By)
	}
	if !isUserAddress(r.To) {
		who := a.shortName(ws, r.To)
		return waitWords{Badge: who + " is deciding", Line: who + " is deciding now."}
	}
	var h hold
	if onFinal(b, c) {
		h = holdOf(b, c)
	}
	switch {
	case h.Kind == holdLabel:
		return waitWords{Badge: onlyYou(strings.Join(markLabels(h.Marks), ", ")), Line: lineOnlyYou + labelWhy(h.Marks, past, r)}
	case r.GivenBack || r.NoFallback == noFallbackTakenBack:
		line := "You took the decision back."
		if had {
			line = fmt.Sprintf("%s %s at %s and you took it back.", past, pastVerb(r.Past.Kind), whenText(r.Past.At, now))
		}
		return waitWords{Badge: onlyYou("taken back"), Line: lineOnlyYou + line}
	case r.NoFallback == noFallbackFailed && had:
		return waitWords{Badge: onlyYou(past + " failed"), Line: lineOnlyYou + past + " could not decide; the thread says why."}
	case h.Kind == holdUnread:
		return waitWords{Badge: onlyYou("files not read"), Line: lineOnlyYou + "Clubmate can't read which files the card changes: " + unreadWhy(c.Risk.Err) + "."}
	case r.Fallback == nil && r.Kind == requestQuestion:
		return waitWords{Badge: asksYou(b, r.Step), Line: lineNobody}
	case r.Fallback == nil:
		return waitWords{Badge: badgeOnlyYou, Line: lineNobody}
	case h.Kind == holdReading:
		return waitWords{Badge: onlyYou("reading files"), Line: "Only you decide until Clubmate has read which files the card changes."}
	}
	who := a.shortName(ws, r.Fallback.To)
	switch {
	case r.Paused:
		left := waitText(r.PausedLeft)
		return waitWords{Badge: "Paused · " + left + " left", Line: who + " waits until your question is answered. Then you have " + left + " left."}
	case r.WaitsForLimit && r.LimitBack == nil:
		return waitWords{Badge: who + " decides after its limit", Line: "If you don't answer, " + who + " decides when its usage limit resets."}
	case r.WaitsForLimit:
		at := whenText(*r.LimitBack, now)
		return waitWords{Badge: who + " decides " + at, Line: "If you don't answer, " + who + " decides after " + at + ", when its usage limit resets."}
	case r.Deadline == nil:
		return waitWords{Badge: badgeOnlyYou, Line: lineNobody}
	}
	at := whenText(*r.Deadline, now)
	line := "If you don't answer by " + at + ", " + who
	if r.Kind == requestQuestion {
		return waitWords{Badge: who + " decides " + at, Line: line + " answers for you."}
	}
	return waitWords{Badge: who + " decides " + at, Line: line + " approves the card or sends it back."}
}

func (a *app) cardWords(ws string, c Card) (waitWords, bool) {
	b, _ := a.store.board(ws, c.Board)
	r, ok := a.waitingRequest(ws, c)
	switch {
	case ok:
		return a.waitWords(ws, b, c, r), true
	case c.State == stateAsksYou:
		return waitWords{Badge: asksYou(b, c.Step)}, false
	}
	return waitWords{Badge: badgeOnlyYou}, false
}

func asksYou(b Board, step string) string {
	s, _ := stepOf(b, step)
	return roleTitle(b, s) + " asks you"
}

func onlyYou(why string) string {
	return badgeOnlyYou + keySeparator + why
}

func labelWhy(marks []RiskMark, past string, r Request) string {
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
		parts = append(parts, fmt.Sprintf("%s approved the card, then a fix changed %s. Your Merge rule “%s” leaves such cards to you.", past, paths[0].Path, paths[0].Label))
	case len(paths) == 1:
		parts = append(parts, fmt.Sprintf("It changes %s, and your Merge rule “%s” leaves such cards to you.", paths[0].Path, paths[0].Label))
	case len(paths) > 1:
		each := make([]string, 0, len(paths))
		for _, m := range paths {
			each = append(each, fmt.Sprintf("%s (rule “%s”)", m.Path, m.Label))
		}
		parts = append(parts, "It changes "+strings.Join(each, " and ")+". Your Merge rules leave such cards to you.")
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
	if s.Gate.Decider == "" {
		return wordsNobodyApproves
	}
	if !isUserAddress(s.Gate.Decider) {
		return a.shortName(ws, s.Gate.Decider)
	}
	if fb := s.Gate.Fallback; fb != nil {
		return a.shortName(ws, fb.To) + " after " + waitText(fb.After)
	}
	return "only you"
}

func (a *app) shortName(ws string, to Address) string {
	return shortWho(to, a.whoName(ws, to))
}

func whenText(at, now time.Time) string {
	layout := clockLayout
	if d := at.Sub(now); d > dateAhead || d < -dateAhead {
		layout = whenLayout
	}
	return at.In(time.Local).Format(layout)
}

func waitText(d time.Duration) string {
	mins := int((d + time.Minute - 1) / time.Minute)
	switch h, m := mins/60, mins%60; {
	case h == 0:
		return strconv.Itoa(m) + " min"
	case m > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case h >= 48 && h%24 == 0:
		return countWord(h/24, "day")
	default:
		return countWord(h, "hour")
	}
}

func (a *app) decidedNode(ws, id string, b Board, c Card) (sdui.Node, bool) {
	open := func() sdui.Node {
		return sdui.HStack(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/toGate", labelApprove, "checkmark.seal"), actionToGate), sdui.VariantPrimary))
	}
	past := func(r Request, icon, then string, button sdui.Node) sdui.Node {
		nodes := []sdui.Node{sdui.Markdown(fmt.Sprintf("**%s approved the merge for you at %s.** %s", a.shortName(ws, r.Verdict.By), whenText(r.Verdict.At, a.now()), then))}
		if r.Verdict.Notes != "" {
			nodes = append(nodes, sdui.WithLines(sdui.MutedText("“"+r.Verdict.Notes+"”"), decisionLines))
		}
		return sdui.Card("", icon, append(nodes, sdui.HStack(button))...)
	}
	if r, ok := a.finalYes(ws, c); ok {
		return past(r, "checkmark.seal", "You can take it back until the card is in "+baseOf(b)+".", takeBackButton(id)), true
	}
	if r, ok := a.landedForYou(ws, b, c); ok {
		return past(r, "arrow.triangle.merge", "The card landed in "+baseOf(b)+" at "+whenText(c.Landing.At, a.now())+".", revertButton(id)), true
	}
	r, ok := a.waitingRequest(ws, c)
	if !ok || r.Kind != requestGate || c.State != stateWaitsForApproval {
		return sdui.Node{}, false
	}
	icon, nodes := "checkmark.seal", []sdui.Node{sdui.Text(a.waitWords(ws, b, c, r).Line)}
	switch {
	case r.NoFallback == noFallbackTakenBack:
		icon, nodes = "arrow.uturn.backward", []sdui.Node{sdui.Markdown(fmt.Sprintf("**You took it back at %s.** The landing stopped. Only you decide now.", whenText(r.Created, a.now())))}
	case r.stopped():
		icon, nodes = "checkmark.shield", []sdui.Node{sdui.Markdown("**The landing stopped.** " + a.stoppedText(ws, b, c, r))}
	}
	return sdui.Card("warning", icon, append(nodes, open())...), true
}

func (a *app) stoppedText(ws string, b Board, c Card, r Request) string {
	h := holdOf(b, c)
	i := slices.IndexFunc(h.Marks, func(m RiskMark) bool { return m.Path != "" })
	if h.Kind != holdLabel || i < 0 {
		return a.waitWords(ws, b, c, r).Line
	}
	m := h.Marks[i]
	return fmt.Sprintf("After %s approved, a fix changed `%s`, and your Merge rule “%s” leaves such cards to you.", a.shortName(ws, r.Past.By), m.Path, m.Label)
}

func takeBackButton(id string) sdui.Node {
	return sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/takeBack", labelTakeBack, "arrow.uturn.backward"), actionGiveBack), sdui.VariantSecondary), "g")
}

func revertButton(id string) sdui.Node {
	return sdui.WithConfirm(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/revert", "Revert…", "arrow.uturn.backward.circle"), actionRevert), sdui.VariantSecondary), "Start a run that reverts this card's commit and lands the revert?")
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
