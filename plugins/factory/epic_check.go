package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	// maxGaps is the gap that the user decides about: the cards of the gaps before it are made with no question.
	maxGaps = 3

	markCheckAdds = "checked the epic and added "
	markCheckAsks = "checked the epic and asks to add "
	markCheckLost = "the board changed and the step of this check is gone, so the check starts again"
	markEndAsked  = "the cards of the epic are closed: a person decides how it ends"
)

var (
	errCheckNext  = errors.New("an epic has no next step: give notes alone when its request is met, or notes with cards for what is missing")
	errCheckWords = errors.New("invalid_params: the end check of an epic takes notes and cards: leave epicName, lands, landsWhy and nextStage out")
	errCheckNotes = errors.New("invalid_params: notes are required: say what the epic gives now and what is missing")
	errCheckBase  = errors.New("the base of an epic can not change: its cards landed there")
	errEndAnswer  = errors.New("invalid_params: the end of an epic takes approve, and close when the request lists cards")
)

// startEndCheck sends an epic to the Analyst when all its cards are closed. The queue takes it as any card of that step.
func (s *store) startEndCheck(ctx context.Context, ws string, e Card) error {
	_, err := s.mutateCard(ctx, ws, e.ID, func(c *Card) error {
		b, ok := s.board(ws, c.Board)
		if !ok || len(b.Steps) == 0 || !makesCards(*c) {
			return errNoChange
		}
		if cards, _ := s.epicCards(ws, *c); epicNext(cards) != epicChecks {
			return errNoChange
		}
		enter(c, b, analystStep(b).ID)
		return nil
	})
	return ignoreNoChange(err)
}

// gap checks what the Analyst gives at the end of its check. No cards mean that the request is met.
func (args stepDoneArgs) gap(e Epic) ([]CutCard, error) {
	switch {
	case strings.TrimSpace(args.Next) != "":
		return nil, errCheckNext
	case args.EpicName+args.Lands+args.LandsWhy+args.NextStage != "":
		return nil, errCheckWords
	case strings.TrimSpace(args.Notes) == "":
		return nil, errCheckNotes
	case args.Cards == nil || len(*args.Cards) == 0:
		return nil, nil
	}
	return checkEpicCut(*args.Cards, e.Lands, true)
}

// endRequest asks how an epic ends: with the cards that a check found, or as it is when the list is empty.
func (s *store) endRequest(c Card, who, by Address, cards []CutCard) Request {
	r := openGate(c, Gate{Decider: who}, by, s.now())
	r.Cut = &Cut{Name: c.Epic.Name, Lands: c.Epic.Lands, Branch: c.Epic.Branch, Base: c.Epic.target(), Cards: cards, End: true}
	return r
}

// epicStepDone ends the Analyst's check of an epic: no cards close it, a list adds what is missing. leave ends the run and gives its entries, under the same lock.
func (a *app) epicStepDone(ctx context.Context, ws string, c Card, args stepDoneArgs, leave func(*Card) ([]Entry, error)) (Card, []Entry, error) {
	lines, err := args.gap(*c.Epic)
	if err != nil {
		return Card{}, nil, err
	}
	var entries []Entry
	var asked *Request
	c, _, err = a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		cards, _ := a.store.epicCards(ws, *c)
		// leave writes, so what refuses the end comes before it.
		if open := membersOpen(cards); len(lines) == 0 && open != nil {
			return open
		}
		cl, _ := a.store.claim(ws, c.ID)
		if entries, err = leave(c); err != nil {
			return err
		}
		mark := Entry{Kind: entryMark, By: cl.Agent, Step: c.Step, Run: cl.Run}
		c.Epic.Result = ""
		if len(lines) == 0 {
			c.Epic.Result = strings.TrimSpace(args.Notes)
			return finishEpic(c, b, cards, Ended{Why: backlogapi.WhyDone, By: cl.Agent, At: a.now()})
		}
		c.Epic.Checks++
		if c.Epic.Checks < maxGaps {
			addLines(c.Epic, lines)
			backToEpic(c)
			mark.Text = markCheckAdds + countNoun(len(lines), "card")
		} else {
			// The user can close the epic as it is, and then these words are its result.
			c.Epic.Result = strings.TrimSpace(args.Notes)
			r := put(a.store.endRequest(*c, humanDecider(b, *c, c.Step), cl.Agent, lines))
			asked = &r
			waitsForEnd(c, r)
			mark.Text = markCheckAsks + countNoun(len(lines), "card")
		}
		entries = append(entries, mark)
		return nil
	})
	if err != nil {
		return Card{}, nil, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if asked != nil {
		a.emitGateWaits(ctx, ws, *asked)
	}
	return c, stored, err
}

func waitsForEnd(c *Card, r Request) {
	c.State, c.Ask, c.Why, c.LimitBack = gateState(r.To), "", "", nil
	c.noWait()
}

// askEpicEnd asks the person who has the Analyst's role to close the epic or to add a card. No agent checks such an epic.
func (a *app) askEpicEnd(ctx context.Context, ws, id string, step Step, who Address) error {
	var asked Request
	c, _, err := a.store.mutateGate(ctx, ws, id, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok || c.Epic == nil || !a.stillFills(ws, c.Board, step.ID, who) || !a.store.standsFree(ws, b, *c, step) {
			return errNoChange
		}
		c.Epic.Result = ""
		asked = put(a.store.endRequest(*c, who, userLocal, nil))
		waitsForEnd(c, asked)
		return nil
	})
	if err != nil {
		return ignoreNoChange(err)
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: markEndAsked}})
	a.emitGateWaits(ctx, ws, asked)
	return err
}

// endCutAnswered applies the user's answer about the end of an epic. It runs under the lock of the workspace.
func (s *store) endCutAnswered(ws string, c *Card, b Board, r *Request, v Verdict) ([]Entry, error) {
	if c.Epic == nil || c.Step != r.Step || c.State != stateWaitsForApproval {
		return nil, errNoOpenGate
	}
	entries := []Entry{verdictEntry(*r, v)}
	switch adds := len(r.Cut.Cards) > 0; {
	case v.Kind == verdictApprove && adds:
		c.Epic.Result = ""
		addLines(c.Epic, r.Cut.Cards)
		backToEpic(c)
		entries = append(entries, Entry{Kind: entryMark, By: v.By, Step: r.Step, Text: "added " + countNoun(len(r.Cut.Cards), "card")})
	case v.Kind == verdictApprove, v.Kind == verdictClose && adds:
		cards, _ := s.epicCards(ws, *c)
		if err := finishEpic(c, b, cards, Ended{Why: backlogapi.WhyDone, By: v.By, At: v.At}); err != nil {
			return nil, err
		}
		c.Epic.Result = cmp.Or(c.Epic.Result, strings.TrimSpace(v.Notes))
	case v.Kind == verdictRevise:
		c.Epic.Result = ""
		entries = append(entries, backTo(c, b, r.Step, v.By)...)
	default:
		return nil, errEndAnswer
	}
	r.Verdict = &v
	return entries, nil
}

// backAt says that the card may go back to this step from the request. The end of an epic goes back only to a new check.
func (r Request) backAt(step string) bool {
	return r.Cut == nil || !r.Cut.End || step == r.Step
}

func (r Request) backPlaces(p returnPlan) returnPlan {
	gone := func(s agentsapi.DecisionStep) bool { return !r.backAt(s.ID) }
	return returnPlan{Main: slices.DeleteFunc(p.Main, gone), Earlier: slices.DeleteFunc(p.Earlier, gone)}
}

// checkLines tells the Analyst how to check the work of an epic. Returned is its last list, when the user wants a new check.
func checkLines(b Board, c Card, members []Card, returned *Request) string {
	var p strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&p, format+"\n", args...) }
	line("## The end check of this epic")
	where, ref := c.Epic.target(), mergedRef(members, b)
	line("This card is an epic: it has no code of its own, and all its cards are closed. Compare what they built with the request above. Read the code in %s and the cards (factory_card), and change no file.", cmp.Or(ref, where))
	if ref != "" {
		line("Cards of this epic landed by pull requests, and the local branch %s may not have them. Run git fetch origin first, then read %s with git show and git grep, not in a folder.", where, ref)
	}
	for _, m := range members {
		line("- #%s %s (%s): %s", cardNo(m), m.Title, m.ID, memberEnd(m, b))
	}
	if c.Epic.Next != "" {
		line("The next stage is not a part of this epic, so its work is not missing here: %s", c.Epic.Next)
	}
	line(`- Something is missing when the request or its "accepted when" asks for it and the result does not give it. Better code, tests and small faults are not: name them in the notes.`)
	line("- A card that was left out is a decision of the user. Do not add it again.")
	line("- Nothing is missing: end the step with notes alone. That closes the epic, and the notes are its result: say what works now.")
	after := "Clubmate makes these cards at once, and you check the epic again when they are closed."
	if c.Epic.Checks+1 >= maxGaps {
		after = fmt.Sprintf("This epic was not complete in %s before, so now the user decides: add these cards or close the epic as it is.", countNoun(c.Epic.Checks, "check"))
	}
	line("- Something is missing: end the step with notes and cards: [{key, title, text, acceptWhen, files, lines, after, why}], 1 to %d cards, as few as you can. %s", maxCut, after)
	line("- text is for an agent that reads only its card: what it builds, what it must keep, how to prove it. files: what it changes, relative to the repo; two cards that can run at the same time must not claim one file. after: keys of this list only. lines: your estimate of its code lines, %s at most, or say in why it can not be smaller. why: what the epic misses without the card, in one sentence for the user.", texts.Thousands(maxCardLines))
	line("- notes, title, text, acceptWhen and why: in the language of this card.")
	if returned != nil {
		line("\n## The user wants a new check")
		if notes := returned.Verdict.Notes; notes != "" {
			line("The user's words: %s", notes)
		}
		line("Your last list was:")
		p.WriteString(listLines(c, *returned.Cut))
	}
	return p.String()
}

// mergedRef gives the branch on origin that has the cards merged by pull requests, or nothing. A merge there does not move the local branch.
func mergedRef(members []Card, b Board) string {
	for _, m := range members {
		if byPR(m) {
			return mergedInto(m, b)
		}
	}
	return ""
}

func mergedInto(c Card, b Board) string {
	return originRef(cmp.Or(c.PR.Base, landsIn(c, b)))
}

func byPR(c Card) bool {
	return c.PR != nil && c.PR.State == prMerged
}

// memberEnd says how a closed card of the epic ended.
func memberEnd(c Card, b Board) string {
	switch l := c.Landing; {
	case c.State == stateWontDo && c.Ended != nil && c.Ended.Reason != "":
		return "left out: " + c.Ended.Reason
	case c.State == stateWontDo:
		return "left out"
	case !closed(c.State):
		return "open"
	case l == nil || l.Commit == "":
		return "done, no commit"
	case l.Reverted:
		return "landed and was reverted"
	case byPR(c):
		return "landed in " + mergedInto(c, b) + " as " + short(l.Commit)
	default:
		return "landed in " + landsIn(c, b) + " as " + short(l.Commit)
	}
}
