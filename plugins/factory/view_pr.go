package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionPRBack  = "prBack"
	actionPRRetry = "prRetry"
	actionPRCheck = "prCheck"
	actionPRClose = "prClose"
	actionPRMerge = "prMerge"

	iconPR        = "arrow.triangle.pull"
	iconRevert    = "arrow.uturn.backward"
	keyPR         = "v"
	keySendBack   = "b"
	openURLLimit  = 5 * time.Second
	maxChecksSeen = 3
	maxSaidSeen   = 2
	saidLines     = 6
)

var (
	errNoPRLink = errors.New("this card has no pull request")
	stuckOrder  = []string{stuckConflict, stuckChecks, stuckChanges}
)

func (a *app) lookAtPage(ws, page string) {
	kind, ref := pageOf(page)
	base, _ := pageQuery(ref)
	switch kind {
	case kindCard:
		if c, ok := a.store.card(ws, base); ok {
			a.lookAtPR(ws, c)
			if _, run, asks := a.askWaitOf(ws, c); asks {
				a.exec.Look(run)
			}
			if b, ok := a.store.board(ws, c.Board); ok && undoable(c) && checkRevertable(c) == nil {
				a.lookAtRepo(ws, b, nil)
			}
		}
	case kindHowto:
		_, q := pageQuery(ref)
		if b, ok := a.store.board(ws, base); ok && (b.Ends == endsPR || q.Get(queryForm) == formMerge) {
			a.lookAtRepo(ws, b, nil)
		}
	case kindGate:
		b, s, _, picked, ok := a.gateOf(ws, ref)
		if ok && picked.ID != "" && isFinal(s) && endsOf(b, picked) == endsPR {
			a.lookAtRepo(ws, b, &picked)
		}
	}
}

func (a *app) prWords(b Board, c Card) (stateWords, bool) {
	s, _ := stepOf(b, c.Step)
	switch {
	case c.State == statePullRequest && c.PR == nil:
		return stateWords{Reason: "Pull request open"}, true
	case c.State == statePullRequest:
		words := stateWords{Reason: prName(*c.PR) + keySeparator + c.PR.status()}
		if c.PR.broken() {
			words.Tone = toneDanger
		}
		return words, true
	case c.State == statePRClosed && c.PR == nil:
		return stateWords{Reason: "Pull request closed, not merged", Tone: a.alert(toneWarning)}, true
	case c.State == statePRClosed:
		return stateWords{Reason: prName(*c.PR) + " closed, not merged", Tone: a.alert(toneWarning)}, true
	case stuckOnPR(c):
		return stateWords{Reason: stuckWords(notOpenWhy(c)), Short: stuckWords(tileReason(notOpenWhy(c))), Stuck: tileReason(notOpenWhy(c)), Tone: toneDanger}, true
	case c.Landing.asksPR() && (c.State == stateQueued || c.State == stateWorking):
		doing := "opening the pull request"
		if prIsOpen(c.PR) {
			doing = "updating " + prName(*c.PR)
		}
		if c.Landing.Waits != "" {
			doing += keySeparator + c.Landing.Waits
		}
		return stateWords{Who: cmp.Or(s.Title, roleTitle(b, s)), Doing: doing}, true
	case c.State == stateWontDo && prIsOpen(c.PR):
		return stateWords{Plain: "Won't do" + keySeparator + prName(*c.PR) + " is still open"}, true
	}
	return stateWords{}, false
}

func mergeColumn(in []Card) ([]sdui.BoardGroup, []Card) {
	n := len(slices.DeleteFunc(slices.Clone(in), func(c Card) bool { return mergeGroup(c) != groupStuck }))
	if n == 0 {
		return nil, in
	}
	sorted := slices.Clone(in)
	slices.SortStableFunc(sorted, func(x, y Card) int { return cmp.Compare(stuckRank(x), stuckRank(y)) })
	groups := []sdui.BoardGroup{{ID: groupStuck, Title: "Stuck", Count: n}}
	if rest := len(in) - n; rest > 0 {
		groups = append(groups, sdui.BoardGroup{ID: groupOnTheWay, Title: "On the way", Count: rest})
	}
	return groups, sorted
}

func mergeGroup(c Card) string {
	if stuckRank(c) < len(stuckOrder) {
		return groupStuck
	}
	return groupOnTheWay
}

func stuckRank(c Card) int {
	if c.State != statePullRequest || c.PR == nil {
		return len(stuckOrder)
	}
	kinds := c.PR.stuck()
	if i := slices.IndexFunc(stuckOrder, func(k string) bool { return slices.Contains(kinds, k) }); i >= 0 {
		return i
	}
	return len(stuckOrder)
}

func holdsPR(c Card) bool {
	return c.PR != nil && !closed(c.State) || c.Landing.asksPR()
}

func (a *app) unreadLine(cards []Card) (text, tone string) {
	var first *PullRequest
	for _, c := range cards {
		for _, p := range []*PullRequest{c.PR, c.RevertPR} {
			if p == nil || p.Unread == nil || !prIsOpen(p) {
				continue
			}
			if first == nil || mustAct(p.Unread.Kind) && !mustAct(first.Unread.Kind) || mustAct(p.Unread.Kind) == mustAct(first.Unread.Kind) && p.Unread.Since.Before(first.Unread.Since) {
				first = p
			}
		}
	}
	if first == nil {
		return "", ""
	}
	text = first.words().Host + " not read since " + whenText(first.Unread.Since, a.now())
	if first.Unread.Why != "" {
		text += ": " + first.Unread.Why
	}
	if mustAct(first.Unread.Kind) {
		tone = a.alert(toneWarning)
	}
	return text, tone
}

func (a *app) unreadRow(id string, cards []Card) []sdui.Node {
	text, tone := a.unreadLine(cards)
	switch {
	case text == "":
		return nil
	case tone == "":
		return []sdui.Node{sdui.MutedText(text)}
	}
	return []sdui.Node{prButtons(sdui.HStack(sdui.WithTone(sdui.Icon("exclamationmark.circle"), tone), sdui.WithTone(sdui.Text(text), tone)), checkPRButton(id))}
}

func notOpenWhy(c Card) string {
	return cmp.Or(strings.TrimPrefix(strings.TrimPrefix(c.Why, whyPRTwice), whyPRNotOpen), "the pull request is not open")
}

func (a *app) prNodes(ws, id string, b Board, c Card) []sdui.Node {
	var out []sdui.Node
	if n, ok := a.prNode(ws, id, b, c); ok {
		out = append(out, n)
	}
	if n, ok := a.undoNode(id, b, c); ok {
		out = append(out, n)
	}
	return out
}

func (a *app) prNode(ws, id string, b Board, c Card) (sdui.Node, bool) {
	switch {
	case stuckOnPR(c):
		return a.notOpenNode(ws, id, b, c), true
	case c.PR == nil:
		return sdui.Node{}, false
	case c.State == statePRClosed:
		return a.closedPRNode(id, b, c), true
	case c.State == statePullRequest:
		return a.openPRNode(id, b, c), true
	case closed(c.State):
		return a.endedPRNode(b, c), true
	case prIsOpen(c.PR) && !c.Landing.asksPR():
		text := strings.Replace(textPRStays, "The PR", prName(*c.PR), 1)
		return sdui.Card("", iconPR, sdui.Text(a.prText(*c.PR, text)), sdui.HStack(openLink(*c.PR))), true
	}
	return sdui.Node{}, false
}

func (a *app) openPRNode(id string, b Board, c Card) sdui.Node {
	p := *c.PR
	tone := ""
	if p.broken() {
		tone = toneDanger
	}
	nodes := []sdui.Node{a.prHead(p.headline(), a.prSince(p))}
	nodes = append(nodes, a.prProblems(p)...)
	remarks := len(p.remarks()) > 0
	if remarks {
		nodes = append(nodes, a.saidNodes(p)...)
	}
	if text := p.facts(); text != "" {
		nodes = append(nodes, sdui.Text(text))
	}
	if text := p.aside(); text != "" {
		nodes = append(nodes, sdui.MutedText(text))
	}
	nodes = append(nodes, a.unreadPRNodes(id, p)...)
	if p.Ready {
		nodes = append(nodes, sdui.MutedText(p.words().in("The card is Done when someone merges it on GitHub.")))
	}
	if len(p.stuck()) == 0 && !remarks || a.watches() {
		return sdui.Card(tone, iconPR, append(nodes, sdui.HStack(openLink(p)))...)
	}
	nodes = append(nodes, sdui.MutedText(a.prText(p, textPRStays)), prButtons(backPRButton(id, b, len(p.stuck()) > 0), openLink(p)))
	return sdui.Card(tone, iconPR, nodes...)
}

func (a *app) closedPRNode(id string, b Board, c Card) sdui.Node {
	p := *c.PR
	nodes := []sdui.Node{a.prHead(prName(p)+" was closed without a merge", a.prSince(p))}
	nodes = append(nodes, a.saidNodes(p)...)
	if !a.watches() {
		shut := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/pr/close", labelClosePR, ""), actionPRClose), sdui.VariantSecondary)
		nodes = append(nodes, sdui.MutedText(a.prText(p, textNewAfter)))
		nodes = append(nodes, prButtons(backPRButton(id, b, false), shut))
	}
	return sdui.Card(a.alert(toneWarning), "exclamationmark.circle", append(nodes, sdui.HStack(openLink(p)))...)
}

func (a *app) whoApproved(ws string, c Card) string {
	for _, r := range slices.Backward(a.store.requestsOf(ws, c.ID)) {
		if v := r.Verdict; r.Kind == requestGate && r.Step == c.Step && v != nil && v.Kind == verdictApprove && isHuman(v.By) {
			return a.whoDid(ws, v.By)
		}
	}
	return a.whoDid(ws, userLocal)
}

func prButtons(first, rest sdui.Node) sdui.Node {
	return sdui.WithTwoRows(sdui.WithGap(sdui.HStack(first, rest), buttonGap))
}

func (a *app) notOpenNode(ws, id string, b Board, c Card) sdui.Node {
	nodes := []sdui.Node{boldText("The pull request is not open: " + notOpenWhy(c))}
	if a.watches() {
		return sdui.Card(toneDanger, "exclamationmark.triangle", nodes...)
	}
	var row []sdui.Node
	fail := c.Landing.Fail
	same := a.sameCause(ws, c)
	retry := sdui.WithAction(sdui.Button(id+"/pr/retry", tryAgainLabel(len(same)+1), "arrow.clockwise"), actionPRRetry)
	switch {
	case fail != nil && fail.Kind == failOtherHost:
		nodes = append(nodes, sdui.MutedText("Clubmate opens pull requests only on GitHub and GitLab. To merge the card into "+landsIn(c, b)+" instead, change the merge settings and approve it again."))
		row = append(row, sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/pr/merge", mergeLabel, mergeIcon), actionPRMerge), sdui.VariantPrimary), retry)
	case fail != nil && mustAct(fail.Kind):
		text := a.whoApproved(ws, c) + " approved it, and that still counts."
		if fix := fixCommand(fail.Kind, fail.Tool, fail.Host); fix != "" {
			text += " In a terminal on the Mac: `" + fix + "`"
		}
		nodes = append(nodes, sdui.Markdown(text))
		if len(same) > 0 {
			nodes = append(nodes, sdui.MutedText(cardNumbers(same)+oneOrMany(len(same), " is", " are")+" stuck on the same thing."))
		}
		row = append(row, sdui.WithVariant(retry, sdui.VariantPrimary))
	case fail != nil && fail.Kind == failUnseen:
		nodes = append(nodes, sdui.MutedText("Try again opens the pull request there."))
		row = append(row, sdui.WithVariant(retry, sdui.VariantPrimary), backPRButton(id, b, false))
	default:
		nodes = append(nodes, sdui.MutedText(a.whoApproved(ws, c)+" approved it, and that still counts for Try again. After a send back "+a.voice("you approve", "%s approves")+" again."))
		row = append(row, backPRButton(id, b, true), retry)
	}
	buttons := sdui.HStack(row...)
	if len(row) == 2 {
		buttons = prButtons(row[0], row[1])
	}
	return sdui.Card(toneDanger, "exclamationmark.triangle", append(nodes, buttons)...)
}

func (a *app) endedPRNode(b Board, c Card) sdui.Node {
	p := *c.PR
	name := prName(p)
	var nodes []sdui.Node
	switch p.State {
	case prMerged:
		text := name + " merged into " + p.Base
		if p.Base != landsIn(c, b) {
			text += ", not " + landsIn(c, b)
		}
		nodes = append(nodes, a.prHead(text, joinWords(short(p.Commit), whenText(p.EndedAt, a.now()))))
	case prOpen:
		nodes = append(nodes, sdui.Text(name+p.words().in(textStillOpen)))
	default:
		nodes = append(nodes, a.prHead(name+" was closed without a merge", whenText(p.EndedAt, a.now())))
	}
	if left := p.Left; left != nil && p.State == prMerged {
		text := "Uncommitted changes are not in it. They stay on this Mac: "
		if left.Commits > 0 {
			text = countNoun(left.Commits, "newer commit") + oneOrMany(left.Commits, " is", " are") + " not in it. " + oneOrMany(left.Commits, "It is", "They are") + " on this Mac: "
		}
		nodes = append(nodes, sdui.Text(text+left.Path))
	}
	return sdui.Card("", iconPR, append(nodes, sdui.HStack(openLink(p)))...)
}

func (a *app) undoNode(id string, b Board, c Card) (sdui.Node, bool) {
	if !undoable(c) || c.Landing == nil {
		return sdui.Node{}, false
	}
	p := c.RevertPR
	stay := "The change stays in " + c.PR.Base
	switch {
	case p == nil && c.Landing.Reverted:
		return sdui.Card("", iconRevert, sdui.Text("Revert"+keySeparator+c.PR.words().in("opening the pull request")), sdui.MutedText(stay+" until your team merges it.")), true
	case p == nil:
		return sdui.Node{}, false
	}
	link := sdui.HStack(sdui.Markdown(p.link("Open " + prName(*p))))
	switch p.State {
	case prMerged:
		return sdui.Card("", iconRevert, a.prHead("Reverted"+keySeparator+prName(*p)+" merged into "+p.Base, joinWords(short(p.Commit), whenText(p.EndedAt, a.now()))), sdui.MutedText("It undid "+prName(*c.PR)+"."), link), true
	case prClosed:
		return sdui.Card("", iconRevert, sdui.Text("Its revert, "+prName(*p)+", was closed. "+stay+"."), link), true
	}
	nodes := []sdui.Node{a.prHead("Revert"+keySeparator+p.headline(), a.prSince(*p))}
	tone := ""
	if p.broken() {
		tone = toneDanger
	}
	nodes = append(nodes, a.prProblems(*p)...)
	if len(p.stuck()) > 0 {
		nodes = append(nodes, sdui.Text(p.words().in("Fix it on GitHub. Or close the PR there, then press Revert… again.")))
	}
	nodes = append(nodes, sdui.MutedText(stay+p.words().in(" until your team merges this PR.")))
	nodes = append(nodes, a.unreadPRNodes(id+"/undo", *p)...)
	return sdui.Card(tone, iconRevert, append(nodes, link)...), true
}

func (a *app) prHead(text, tail string) sdui.Node {
	if tail == "" {
		return boldText(text)
	}
	return sdui.WithGap(sdui.VStack(boldText(text), sdui.MutedText(tail)), 2)
}

func boldText(text string) sdui.Node {
	return sdui.Markdown("**" + mdPlain.ReplaceAllString(text, `\$0`) + "**")
}

func (a *app) prText(p PullRequest, text string) string {
	if a.watches() {
		text = strings.Replace(text, "you approve", a.whom()+" approves", 1)
	}
	return p.words().in(text)
}

func (a *app) prSince(p PullRequest) string {
	at, now := p.OpenedAt, a.now()
	switch {
	case p.Unread != nil && !p.ReadAt.IsZero():
		return "as it was at " + whenText(p.ReadAt, now)
	case p.State != prOpen:
		at = p.EndedAt
	case len(p.stuck()) > 0 || p.Ready || p.Draft:
		return ""
	}
	if at.IsZero() {
		return ""
	}
	return "since " + whenText(at, now)
}

func (a *app) prProblems(p PullRequest) []sdui.Node {
	var out []sdui.Node
	kinds := p.stuck()
	if slices.Contains(kinds, stuckChecks) {
		for i, check := range p.Failed {
			if i == maxChecksSeen {
				out = append(out, sdui.MutedText(strconv.Itoa(len(p.Failed)-maxChecksSeen)+" more failed"))
				break
			}
			if check.Name != "" {
				out = append(out, sdui.WithLines(sdui.Markdown(mdLink(check.Name, check.URL)), 1))
			}
		}
	}
	if slices.Contains(kinds, stuckChanges) {
		out = append(out, a.saidNodes(p)...)
	}
	return out
}

func (a *app) saidNodes(p PullRequest) []sdui.Node {
	said := p.Said
	if n := len(said); n > maxSaidSeen {
		said = said[n-maxSaidSeen:]
	}
	var out []sdui.Node
	for _, s := range said {
		out = append(out, sdui.WithGap(sdui.VStack(sdui.MutedText(joinWords(s.By, whenText(s.At, a.now()))), sdui.WithLines(sdui.Text(s.Text), saidLines)), 2))
	}
	return out
}

func (a *app) unreadPRNodes(id string, p PullRequest) []sdui.Node {
	if p.Unread == nil {
		return nil
	}
	text := p.words().Host + " not read since " + whenText(p.Unread.Since, a.now())
	if p.Unread.Why != "" {
		text += ": " + p.Unread.Why
	}
	text += "."
	if !mustAct(p.Unread.Kind) {
		return []sdui.Node{sdui.MutedText(text + " Clubmate reads it again by itself.")}
	}
	if a.watches() {
		return []sdui.Node{sdui.MutedText(text)}
	}
	if fix := fixCommand(p.Unread.Kind, p.words().Tool, p.Host); fix != "" {
		text += " In a terminal on the Mac: `" + fix + "`"
	}
	return []sdui.Node{sdui.Markdown(text), sdui.HStack(checkPRButton(id))}
}

func openLink(p PullRequest) sdui.Node {
	return sdui.Markdown(p.link("Open on " + p.words().Host))
}

func checkPRButton(id string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/pr/check", labelCheckPR, ""), actionPRCheck), sdui.VariantSecondary)
}

func backPRButton(id string, b Board, primary bool) sdui.Node {
	to, _ := lastCodeStep(b)
	variant := sdui.VariantSecondary
	if primary {
		variant = sdui.VariantPrimary
	}
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/pr/back", "Send back to "+roleTitle(b, to), "arrow.uturn.backward"), actionPRBack), variant)
}

func (a *app) prAct(ctx context.Context, ev pluginsdk.UIEvent, c Card, action string, mac bool) (any, error) {
	switch action {
	case actionPRBack:
		out, err := a.run(ctx, ev, cmdid.FactoryPRAct, prActArgs{Card: c.ID, Do: prActBack})
		return nil, discard(out, err)
	case actionPRRetry:
		out, err := a.run(ctx, ev, cmdid.FactoryPRAct, prActArgs{Card: c.ID, Do: prActRetry, All: true})
		return nil, discard(out, err)
	case actionPRCheck:
		out, err := a.run(ctx, ev, cmdid.FactoryPRCheck, prCheckArgs{Board: c.Board})
		return nil, discard(out, err)
	case actionPRClose:
		out, err := a.run(ctx, ev, cmdid.FactoryCardSet, cardSetArgs{Card: c.ID, WontDo: new(true)})
		return nil, discard(out, err)
	case actionPRMerge:
		b, ok := a.store.board(ev.WorkspaceID, c.Board)
		if !ok {
			return nil, errBoardNotFound
		}
		target := howtoPage(b.ID)
		if _, err := a.openMerge(ctx, ev.WorkspaceID, target, b, mac); err != nil {
			return nil, err
		}
		if !mac {
			target = mergeFormPage(b.ID)
		}
		return a.show(ctx, ev.WorkspaceID, target, mac)
	}
	return nil, fmt.Errorf("unknown action %q", action)
}

func backsPR(c Card) bool {
	return c.PR != nil && (c.State == statePRClosed || c.State == statePullRequest && len(c.PR.stuck())+len(c.PR.remarks()) > 0) || stuckOnPR(c) && !mustAct(failKind(c))
}

func failKind(c Card) string {
	if c.Landing.Fail == nil {
		return ""
	}
	return c.Landing.Fail.Kind
}

func openPRLink(ctx context.Context, ev pluginsdk.UIEvent, c Card) error {
	if ev.Agent || ev.Caller != "" {
		return errUserOnlyPR
	}
	p := c.PR
	if p == nil {
		return errNoPRLink
	}
	target := safeURL(p.URL)
	if target == "" {
		return errNoPRLink
	}
	ctx, cancel := context.WithTimeout(ctx, openURLLimit)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", target).Run()
}

func joinWords(words ...string) string {
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return w == "" }), keySeparator)
}
