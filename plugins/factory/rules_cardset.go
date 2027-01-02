package main

import (
	"fmt"
	"time"

	"clubmate/plugins/internal/backlogapi"
)

// cardEdit is a checked call of card-set. WontDo ends the card and Back brings an ended one back; a call has at most one of them.
type cardEdit struct {
	Seen         string
	Title, Text  *string
	Priority     *int
	Base         *string
	WontDo, Back bool
}

func cardEditOf(args cardSetArgs) (cardEdit, error) {
	e := cardEdit{Seen: args.Seen, Title: trimmed(args.Title), Text: args.Text, Priority: args.Priority, Base: trimmed(args.Base)}
	if args.WontDo != nil {
		e.WontDo, e.Back = *args.WontDo, !*args.WontDo
	}
	switch {
	case e.Title != nil && *e.Title == "":
		return cardEdit{}, errTitleNeeded
	case e.Title != nil && len([]rune(*e.Title)) > maxTitle:
		return cardEdit{}, errTitleLong
	case e.Text != nil && len([]rune(*e.Text)) > maxText:
		return cardEdit{}, errTextLong
	case e.Priority != nil && (*e.Priority < 0 || *e.Priority > maxPriority):
		return cardEdit{}, fmt.Errorf("invalid_params: priority must be from 0 to %d", maxPriority)
	}
	return e, nil
}

// cardEditFacts are read while the card is locked. Enter is the refusal of a step that this person may not start.
type cardEditFacts struct {
	Board   Board
	OnBoard bool
	Enter   error
}

// cardEdited is what the timeline tells of an edit.
type cardEdited struct {
	Branch string
	Back   bool
}

// why tells the epic of the card that it is open again, when it is.
func (d cardEdited) why(c Card) string {
	if !d.Back {
		return ""
	}
	return fmt.Sprintf(whyOpenAgain, cardNo(c))
}

func (d cardEdited) marks() []string {
	var out []string
	if d.Branch != "" {
		out = append(out, d.Branch)
	}
	if d.Back {
		out = append(out, markBroughtBack)
	}
	return out
}

func (e cardEdit) apply(c *Card, f cardEditFacts, now time.Time) (cardEdited, error) {
	var done cardEdited
	if e.Seen != "" && (!f.OnBoard || e.Seen != editRevision(*c, f.Board)) {
		return done, errFormChanged
	}
	var err error
	if done.Branch, err = e.rebase(c, f); err != nil {
		return done, err
	}
	if e.WontDo && c.State == stateDone {
		return done, errCardDone
	}
	if e.Back && c.State == stateWontDo {
		if err := bringBack(c, f, now); err != nil {
			return done, err
		}
		done.Back = true
	}
	e.write(c)
	return done, nil
}

func (e cardEdit) rebase(c *Card, f cardEditFacts) (string, error) {
	switch {
	case e.Base == nil:
		return "", nil
	case !f.OnBoard:
		return "", errBoardNotFound
	}
	return setBase(c, f.Board, *e.Base)
}

func (e cardEdit) write(c *Card) {
	if e.Title != nil {
		c.Title = *e.Title
	}
	if e.Text != nil {
		c.Text = *e.Text
	}
	if e.Priority != nil {
		c.Priority = *e.Priority
	}
}

func bringBack(c *Card, f cardEditFacts, now time.Time) error {
	switch {
	case endedWhy(*c) == backlogapi.WhyDeleted:
		return errTaskDeleted
	case !f.OnBoard || !hasStep(f.Board, c.Step):
		return errStepGone
	case f.Enter != nil:
		return f.Enter
	}
	c.State = stateQueued
	if onFinal(f.Board, *c) && prIsOpen(c.PR) {
		c.State = statePullRequest
	}
	reopened(c, now)
	return nil
}
