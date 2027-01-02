package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/texts"
)

const (
	maxEpicName  = 60
	maxCutReason = 2 * maxTitle
	// cutTextShown is how much of the text of one card a prompt repeats. The request has the whole.
	cutTextShown = 1200

	cutMoved      = "the cards of this list would now land in %s, not in %s: open the list in Factory and approve it there"
	cutMovedPlain = "the cards of this list would now land in another branch: open the list in Factory and approve it there"

	markCutAsked = "asked to make it an epic with "
	markCutMade  = "made it an epic with "
)

var (
	errCutDraft  = errors.New("this card is still a draft: end the step with next; a later step can make it an epic")
	errCutPart   = errors.New("a part of a card can not become an epic")
	errCutParts  = errors.New("this card was cut into parts once and they exist: it can not become an epic")
	errCutLate   = errors.New("invalid_params: cards are accepted only on a step before the board's first code step: leave cards out")
	errCutWaits  = errors.New("another request of this card waits for an answer: give the list after that, or end the step with next")
	errCutWords  = errors.New("invalid_params: epicName, lands, landsWhy and nextStage go only with cards")
	errCutName   = fmt.Errorf("invalid_params: epicName must be 2 to 4 English words for the branch, %d characters at most", maxEpicName)
	errCutReason = fmt.Errorf("invalid_params: landsWhy must say in 1 to %d characters why the cards land this way", maxCutReason)
	errCutNext   = fmt.Errorf("invalid_params: nextStage is longer than %d characters", maxCutReason)
	errCutAnswer = errors.New("invalid_params: a list of cards takes approve, revise or sendBack")
)

// mayCut says why the card can not become an epic now. The prompt, the list of the agent and the user's Approve all ask it, since the card can change while the list waits.
func (s *store) mayCut(ws string, b Board, c Card) error {
	switch {
	case c.Epic != nil:
		return errors.New("this card is an epic already")
	case c.InEpic != nil:
		e, _ := s.epicOf(ws, c)
		return fmt.Errorf("this card is in epic #%d now: add cards to that epic in place of a list", e.Number)
	case c.Part != nil:
		return errCutPart
	case c.Draft:
		return errCutDraft
	case c.Split != nil && c.Split.Made:
		return errCutParts
	case !beforeCode(b, c.Step):
		return errCutLate
	}
	return nil
}

// cutOf checks the list that ends a step and gives it as the request keeps it. Run is the one that ends the step: its own questions close with it.
func (s *store) cutOf(ws string, b Board, c Card, args stepDoneArgs, run string) (*Cut, error) {
	if err := s.mayCut(ws, b, c); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(s.requestsOf(ws, c.ID), func(r Request) bool {
		return r.Verdict == nil && (r.Kind != requestQuestion || r.Run != run)
	}) {
		return nil, errCutWaits
	}
	cut := Cut{
		Name: strings.TrimSpace(args.EpicName), Lands: args.Lands, LandsWhy: strings.TrimSpace(args.LandsWhy),
		Next: strings.TrimSpace(args.NextStage), Base: landsIn(c, b),
	}
	if err := cut.checkWords(); err != nil {
		return nil, err
	}
	var err error
	if cut.Cards, err = checkEpicCut(*args.Cards, cut.Lands, false); err != nil {
		return nil, err
	}
	if cut.Lands == landsBranch {
		cut.Branch = epicBranch(c.Number, cut.Name, nil)
	}
	return &cut, nil
}

// cutNow gives the request with the branch where its cards land today. The base of the card or of the board can change while the list waits; an answered list and the end of an epic keep theirs.
func (r Request) cutNow(c Card, b Board) Request {
	if r.Cut == nil || r.Cut.End || r.Verdict != nil {
		return r
	}
	cut := *r.Cut
	cut.Base = landsIn(c, b)
	r.Cut = &cut
	return r
}

// targetMark is what an approval sends back to name the branch that the person saw.
func (cut Cut) targetMark() string { return revisionOf(cut.Lands, cut.Branch, cut.Base)[:12] }

// sameTarget refuses an approval of a list whose cards land elsewhere than the person saw. It runs under the lock. Shown is empty for a caller that saw no page: then the list must land where it said.
func (r Request) sameTarget(c Card, b Board, args gateAnswerArgs) error {
	// A page that sent Seen showed the target, and the stamp holds it.
	if r.Cut == nil || args.Verdict != verdictApprove || args.Seen != "" {
		return nil
	}
	now := r.cutNow(c, b).Cut
	switch {
	case args.Shown != "" && args.Shown != now.targetMark():
		return errGateChanged
	case args.Shown == "" && now.Base != r.Cut.Base:
		return elsewhere{text: fmt.Sprintf(cutMoved, now.Base, r.Cut.Base), plain: cutMovedPlain}
	}
	return nil
}

func (cut Cut) checkWords() error {
	switch {
	case len([]rune(cut.Name)) > maxEpicName || len(slugWords(cut.Name)) == 0:
		return errCutName
	case cut.LandsWhy == "" || len([]rune(cut.LandsWhy)) > maxCutReason:
		return errCutReason
	case len([]rune(cut.Next)) > maxCutReason:
		return errCutNext
	}
	return nil
}

// proposeCut asks the user about the list of cards that the agent gives. The card stays on its step. leave ends the run and gives its entries, under the same lock.
func (a *app) proposeCut(ctx context.Context, ws string, c Card, args stepDoneArgs, leave func(*Card) ([]Entry, error)) (Card, []Entry, error) {
	var entries []Entry
	var asked Request
	c, _, err := a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		cl, _ := a.store.claim(ws, c.ID)
		cut, err := a.store.cutOf(ws, b, *c, args, cl.Run)
		if err != nil {
			return err
		}
		left, err := leave(c)
		if err != nil {
			return err
		}
		// The gate of the step decides about its result, not about this list: no fallback and no time limit come from it.
		r := openGate(*c, Gate{Decider: humanDecider(b, *c, c.Step)}, cl.Agent, a.now())
		r.Cut = cut
		asked = put(r)
		c.State, c.Ask, c.Why, c.LimitBack = gateState(asked.To), "", "", nil
		c.noWait()
		entries = append(left, Entry{Kind: entryMark, By: cl.Agent, Step: c.Step, Text: markCutAsked + countNoun(len(cut.Cards), "card"), Why: cut.LandsWhy, Run: cl.Run})
		return nil
	})
	if err != nil {
		return Card{}, nil, err
	}
	stored, err := a.record(ctx, ws, c, entries)
	a.emitGateWaits(ctx, ws, asked)
	return c, stored, err
}

// cutAnswered applies the user's answer to a list of cards. It runs under the lock of the workspace.
func (s *store) cutAnswered(ws string, c *Card, b Board, r *Request, v Verdict) ([]Entry, error) {
	v = v.ownStep(b, r.Step)
	// The answered request keeps where the work lands at the answer.
	*r = r.cutNow(*c, b)
	if r.Cut.End {
		return s.endCutAnswered(ws, c, b, r, v)
	}
	if c.Step != r.Step {
		return nil, errNoOpenGate
	}
	entries := []Entry{verdictEntry(*r, v)}
	switch v.Kind {
	case verdictApprove:
		if err := s.makeEpic(ws, c, b, r.Cut); err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Kind: entryMark, By: v.By, Step: r.Step, Text: markCutMade + countNoun(len(r.Cut.Cards), "card")})
	case verdictRevise:
		entries = append(entries, backTo(c, b, r.Step, v.By)...)
	case verdictSendBack:
		if !mayReturn(b, r.Step, v.To, true, nil) {
			return nil, errNoReturn(r.Step, v.To)
		}
		entries = append(entries, returnCard(c, b, v.To, v.By)...)
	default:
		return nil, errCutAnswer
	}
	r.Verdict = &v
	return entries, nil
}

// makeEpic turns the card into the approved epic. Its branch and its cards are made later, from what is stored here.
func (s *store) makeEpic(ws string, c *Card, b Board, cut *Cut) error {
	if err := s.mayCut(ws, b, *c); err != nil {
		return err
	}
	cards, err := checkEpicCut(cut.Cards, cut.Lands, false)
	if err != nil {
		return err
	}
	e := Epic{Name: cut.Name, Lands: cut.Lands, Base: startBase(*c, b), Next: cut.Next}
	addLines(&e, cards)
	c.Epic, c.Split = &e, nil
	backToEpic(c)
	return nil
}

// cutQuestion is what the user is asked about a list of cards.
func cutQuestion(c Card, cut Cut) string {
	cards := countNoun(len(cut.Cards), "card")
	switch {
	case !cut.End:
		return fmt.Sprintf("Make #%s an epic with %s?", cardNo(c), cards)
	case len(cut.Cards) > 0:
		return fmt.Sprintf("Add %s to epic #%s?", cards, cardNo(c))
	}
	return fmt.Sprintf("Close epic #%s as it is?", cardNo(c))
}

// returnedCut gives the list that the user sent back, while no other gate came after it. End picks the list of an end check.
func (s *store) returnedCut(ws string, c Card, end bool) *Request {
	for _, r := range slices.Backward(s.requestsOf(ws, c.ID)) {
		if r.Kind != requestGate {
			continue
		}
		if r.Cut != nil && r.Cut.End == end && r.Verdict != nil && slices.Contains([]string{verdictRevise, verdictSendBack}, r.Verdict.Kind) {
			return &r
		}
		return nil
	}
	return nil
}

// cutLines tells an agent before the code when to cut a card and how. Returned is its last list, when the user sent it back.
func cutLines(b Board, c Card, returned *Request) string {
	limit := texts.Thousands(maxCardLines)
	var p strings.Builder
	fmt.Fprintf(&p, `## A card that is too big for one change
Make the card an epic when you expect more than about %[1]s lines of code; tests, docs, data and generated files do not count. Do not cut a smaller card. An epic has no code of its own: its work is ordinary cards, each with its own number, steps, QA and landing.
End your step with factory_step_done {card: %[2]q, cards: [{key, title, text, acceptWhen, files, lines, after, why}], epicName, lands, landsWhy, nextStage, notes} in place of next. The user reads the whole list and approves it, discusses it or sends it back. Nothing is made before the approval. A bad list is refused with all its faults and your step stays open.
- %[3]d to %[4]d cards. Bigger work goes in stages: list only the first stage and say in nextStage what comes after it. Leave nextStage out when the epic is the whole work.
- title, text, acceptWhen: in the language of this card. The agents of a card read that card, not this session: say what it builds, what it must keep, how to prove it, and the full path of the plan.
- files: each file or folder the card changes, relative to the repo. A folder claims all below it. Two cards that can run at the same time must not claim one file.
- after: the keys of the cards that must land first. Short chains make the epic fast. Put what all cards share (lists, manifests, shared types, stored fields) into the first card.
- lines: your estimate of its code lines, %[1]s at most. Over that, say in why it can not be smaller; else leave why out.
- lands "each", the normal way: each card lands in %[5]s by itself. Take it when %[5]s works after each card, also when the next one is late.
- lands "branch": the cards land in one shared branch and ask nobody. Take it only when half of the work must not be in %[5]s, such as when one card removes what a later card replaces. Then add one more card with last: true, Accept and land: it has no files and no after, waits for all others, checks the whole and lands it as one commit.
- landsWhy: the reason for this way in one sentence, for the user, in the language of this card.
- epicName: 2 to 4 English words, for the name of the branch.
`, limit, c.ID, minCut, maxCut, landsIn(c, b))
	if c.Branch != "" {
		fmt.Fprintf(&p, "This card has the branch %s already. When it has work to keep, name that branch in the text of the card that goes on with it.\n", c.Branch)
	}
	if returned != nil {
		p.WriteString("\n## The list that the user sent back\n")
		if notes := returned.Verdict.Notes; notes != "" {
			fmt.Fprintf(&p, "The user's words: %s\n", notes)
		}
		p.WriteString("Change the list as the user says and give the whole list again, or end the step with next when the card stays one card.\n")
		p.WriteString(listLines(c, *returned.Cut))
	}
	return p.String()
}

// listLines is a list of cards for a prompt.
func listLines(c Card, cut Cut) string {
	var p strings.Builder
	way := "each card by itself in " + cut.Base
	if cut.Lands == landsBranch {
		way = cut.Branch + ", then as one commit in " + cut.Base
	}
	fmt.Fprintf(&p, "%s · %s · lands: %s · because: %s\n", cut.Name, countNoun(len(cut.Cards), "card"), way, cut.LandsWhy)
	if cut.Next != "" {
		fmt.Fprintf(&p, "The next stage: %s\n", cut.Next)
	}
	clipped := false
	for _, l := range cut.Cards {
		order := "starts at once"
		switch {
		case l.Last:
			order = "goes last, after all others"
		case len(l.After) > 0:
			order = "after " + texts.And(l.After)
		}
		fmt.Fprintf(&p, "- %s: %s · %s", l.Key, l.Title, order)
		if !l.Last {
			fmt.Fprintf(&p, " · %s lines · files: %s", texts.Thousands(l.Lines), strings.Join(l.Files, ", "))
		}
		if l.Why != "" {
			p.WriteString(" · why: " + l.Why)
		}
		text := clip(l.Text, cutTextShown)
		clipped = clipped || text != l.Text
		p.WriteString("\n  " + text + "\n")
		if l.AcceptWhen != "" {
			p.WriteString("  Accept when: " + l.AcceptWhen + "\n")
		}
	}
	if clipped {
		fmt.Fprintf(&p, "Some texts are cut here. factory_card {card: %q} has them in full, in requests.\n", c.ID)
	}
	return p.String()
}
