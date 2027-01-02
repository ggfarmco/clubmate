package main

import (
	"cmp"
	"context"
	"errors"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

var errUserOnlyDecision = errors.New("only the user reads a decision here")

type decisionArgs struct {
	Card    string `json:"card"`
	Request string `json:"request"`
}

func decisionCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args decisionArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyDecision
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return nil, err
	}
	r, ok := a.store.request(ws, args.Request)
	switch {
	case !ok && c.CapID == args.Request && c.State == stateCapReached:
		return a.capDecision(ctx, ws, b, c), nil
	case !ok:
		return agentsapi.Decision{Kind: agentsapi.DecideCap, Decided: true}, nil
	case r.Card != c.ID || r.Kind != requestGate:
		return nil, errNoOpenGate
	case r.Verdict != nil:
		return a.decidedGate(ws, r), nil
	case !r.GivenBack && r.Step != c.Step:
		return agentsapi.Decision{Kind: agentsapi.DecideGate, Decided: true}, nil
	}
	return a.gateDecision(ctx, ws, b, c, r), nil
}

func (a *app) gateDecision(ctx context.Context, ws string, b Board, c Card, r Request) agentsapi.Decision {
	s, _ := stepOf(b, r.Step)
	d := a.stepContent(ctx, ws, b, c, r.Step)
	d.Kind = agentsapi.DecideGate
	words := a.waitWords(ws, b, c, r)
	d.Timed = words.Timed
	if r.Cut != nil {
		return a.cutDecision(ws, b, c, r, d)
	}
	if !d.Timed && words.Line != a.lineNobody() {
		d.Why = words.Line
	}
	if k := c.ballot; k != nil && k.Request == r.ID {
		d.Why = strings.TrimSpace(k.markText(false) + " " + d.Why)
	}
	if r.GivenBack {
		at, _ := stepOf(b, c.Step)
		d.Kind, d.Next = agentsapi.DecideGivenBack, cmp.Or(at.Title, c.Step)
	} else if next, ok := mainNext(b, r.Step); ok {
		n, _ := stepOf(b, next)
		d.Next = cmp.Or(n.Title, next)
	}
	if s.Gate != nil && s.Gate.Final && !r.GivenBack {
		d.Into, d.End = a.branchSeen(landsIn(c, b)), a.decisionEnd(ws, b, c)
	}
	d.Waits = a.decisionWaits(ws, b, c)
	if g := c.YesGone; g != nil && g.From == r.Step {
		d.Note = strings.TrimSpace(d.Note + "\n\n" + a.sinceYes(*g) + ": " + g.Why)
	}
	places := a.returnsOf(ws, b, c, r.Step, true)
	d.BackSteps, d.Earlier = places.Main, places.Earlier
	d.Paused, d.Talk, d.Ask, d.AskRuns = r.Paused && r.Fallback != nil, a.decisionTalk(ws, b, c, r), a.askOf(ws, b, c, r), a.askRuns(ws, b, c)
	d.Discuss = a.decisionDiscuss(c, r)
	if d.Paused {
		d.Why = ""
	}
	return d
}

// cutDecision asks about the list of cards. It names no next step: an approval makes an epic and moves no card.
func (a *app) cutDecision(ws string, b Board, c Card, r Request, d agentsapi.Decision) agentsapi.Decision {
	d.End = a.cutFacts(b, c, r).decision()
	if !r.Cut.End {
		places := a.returnsOf(ws, b, c, r.Step, true)
		d.BackSteps, d.Earlier = places.Main, places.Earlier
	}
	d.Waits = a.decisionWaits(ws, b, c)
	d.Talk, d.Ask, d.AskRuns, d.Discuss = a.decisionTalk(ws, b, c, r), a.askOf(ws, b, c, r), a.askRuns(ws, b, c), a.decisionDiscuss(c, r)
	return d
}

func (a *app) decisionEnd(ws string, b Board, c Card) *agentsapi.DecisionEnd {
	end := a.endOf(ws, b, c)
	out := &agentsapi.DecisionEnd{Shown: end.mark(), Approve: a.endYes(ws, b, c).Button}
	if end.Ends != endsPR {
		if len(c.holding(b))+len(a.lostWaits(b, c))+len(a.awaitedBy(ws, c)) > 0 {
			out.Approve, out.Lines = a.endLines(ws, b, c)
		}
		return out
	}
	a.lookAtRepo(ws, b, &c)
	_, seen := a.prs.repo(boardRef(ws, b.ID))
	_, held := a.prs.heldBy(c.ID)
	out.Reading = !seen || !held
	out.Approve, out.Lines = a.endLines(ws, b, c)
	out.Heading = a.endHeading(ws, b, c)
	return out
}

func (a *app) endHeading(ws string, b Board, c Card) string {
	switch {
	case endsOf(b, c) != endsPR:
		return ""
	case prIsOpen(c.PR):
		return "Update " + prName(*c.PR) + "?"
	}
	return a.intoSeen(a.boardWords(ws, b).in("Open a pull request"), prBase(b, c)) + "?"
}

func (a *app) capDecision(ctx context.Context, ws string, b Board, c Card) agentsapi.Decision {
	d := a.stepContent(ctx, ws, b, c, c.Step)
	d.Kind, d.Rounds = agentsapi.DecideCap, reviseCap
	for _, m := range b.Moves {
		if n := c.Loops[m.From+">"+m.To]; m.Back && m.From == c.Step && n >= m.Cap {
			d.Rounds = n
			break
		}
	}
	for _, act := range []string{actMoreRounds, actByHand, actToAnalyst, actWontDo} {
		if _, ok := backToAnalyst(b); act == actToAnalyst && !ok || act == actWontDo && c.endsEpic() {
			continue
		}
		d.Choices = append(d.Choices, act)
	}
	if c.endsEpic() {
		d.Note = strings.TrimSpace(d.Note + "\n\nTo stop the epic, open it in Factory.")
	}
	return d
}

func (a *app) stepContent(ctx context.Context, ws string, b Board, c Card, step string) agentsapi.Decision {
	s, _ := stepOf(b, step)
	d := agentsapi.Decision{Who: holderTitle(b, s), Step: cmp.Or(s.Title, step), Note: a.substituteLine(ws, c), Review: a.reviewable(ws, c), Reviews: a.reviewListOf(ws, c)}
	d.Epic, _ = a.store.epicTile(ws, c)
	if note, ok := a.stepSummary(ws, c, step); ok {
		d.Summary, d.SummaryBy = note.Text, d.Who
		if from, ok := stepOf(b, note.From); ok && note.From != "" {
			d.SummaryBy = roleTitle(b, from)
		}
	}
	d.Docs = decisionDocs(a.stepDocs(ctx, ws, c, step))
	if !d.Review {
		return d
	}
	stat, err := a.exec.Diff(ctx, c.ID, diffBase(b, c))
	if err != nil {
		d.DiffPending = errors.Is(err, ErrNotReady)
		return d
	}
	d.Diff = diffWords(stat)
	return d
}

func (a *app) decidedGate(ws string, r Request) agentsapi.Decision {
	d := agentsapi.Decision{Kind: agentsapi.DecideGate, Decided: true}
	if r.Verdict.Kind == verdictDropped {
		return d
	}
	d.Verdict = r.answerWord()
	if r.Verdict.By != userLocal {
		d.DecidedBy = a.whoName(ws, r.Verdict.By)
	}
	return d
}
