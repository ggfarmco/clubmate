package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	mayLandShared = "Card #%s lands the whole epic in %s, not in its shared branch %s. Nothing was committed. Call git_land with into %s."
	mayLandOpen   = "Card #%s can not land yet: %v. Nothing was committed. Do not call git_land again: end your turn."

	acceptUnmerged = "Your branch does not have all of %s, where the cards of this epic landed. Nothing was committed or pushed: merge %s into your branch first, run git_test, then call the same tool again in this turn."
	acceptUnread   = "Clubmate could not check that your branch has all of %s, so nothing was committed or pushed. Call the same tool again in this turn; if it says this again, end your turn and say so."
	acceptNoEpic   = "Clubmate could not find the epic of this card, so nothing was committed or pushed. End your turn and say so."

	acceptFirst = "This card lands all of epic #%d. First run git merge %s in this worktree, also when you think that it is merged: git says so if it is. Solve conflicts. The cards of the epic landed in that branch, and a branch without them lands nothing and the card stops."

	// letLimit is the time limit of git.land: no commit follows a yes that is older.
	letLimit = 5 * time.Minute
)

// acceptLines tells Accept and land to merge the shared branch, check the whole and land it as one commit.
func acceptLines(b Board, e, c Card, members []Card) string {
	var p strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&p, format+"\n", args...) }
	shared, base, end := e.Epic.Branch, prBase(b, c), "one commit"
	fresh := base
	if endsOf(b, c) == endsPR {
		fresh, end = "origin/"+base+" (run git fetch origin before)", "one pull request"
	}
	line("## This card accepts and lands epic #%d: %s", e.Number, e.Title)
	line("The cards of the epic landed in the shared branch %s. That is their right place: this card brings all of it into %s as %s. Do not wait for them and do not land them again.", shared, base, end)
	for _, m := range members {
		if m.ID != c.ID {
			line("- #%s %s: %s", cardNo(m), m.Title, memberEnd(m, b))
		}
	}
	line("On a step that writes code, also each time the card comes back to it:")
	line("1. Merge %s into your branch, then merge %s. Clubmate refuses the landing while your branch does not have all of %s.", shared, fresh, shared)
	line("2. Check the whole against what the user asked for: read the epic with factory_card {card: %q}. Try what the cards do together, not each one again.", e.ID)
	line("3. Run all tests of the repo.")
	line("4. Write only what joins the cards. When a piece of work is missing, do not build it here: add a card with factory_card_add {epic: %q, title, text, why}. This card then waits for it.", e.ID)
	line("On a step that checks, judge the whole epic: the changes of this card are those of all its cards.")
	if e.AcceptWhen != "" {
		line("The epic is accepted when: %s", e.AcceptWhen)
	}
	return p.String()
}

// landFacts is what the request to land or to open a pull request adds about other cards. The request can reach a session that never read acceptLines.
func (s *store) landFacts(ws string, c Card, b Board) string {
	first := ""
	if e, ok := s.epicOf(ws, c); ok && c.accepts() {
		first = fmt.Sprintf(acceptFirst, e.Number, e.Epic.Branch)
	}
	return sections(first, s.waitFacts(ws, c, b, ""))
}

// mergedFirst refuses to land Accept and land when its branch has not the whole shared branch. It asks git, so it runs outside the lock.
func (a *app) mergedFirst(ctx context.Context, ws string, c Card) error {
	if !c.accepts() {
		return nil
	}
	e, ok := a.store.epicOf(ws, c)
	if !ok {
		return errors.New(acceptNoEpic)
	}
	merged, err := a.exec.Merged(ctx, ws, c.ID, e.Epic.Branch)
	switch {
	case err != nil:
		fmt.Fprintf(os.Stderr, "factory: check that card #%s has all of %s: %v\n", cardNo(c), e.Epic.Branch, err)
		return fmt.Errorf(acceptUnread, e.Epic.Branch)
	case !merged:
		return fmt.Errorf(acceptUnmerged, e.Epic.Branch, e.Epic.Branch)
	}
	return nil
}

// acceptOpen refuses Accept and land while another card of its epic is open.
func (s *store) acceptOpen(ws string, c Card) error {
	if !c.accepts() {
		return nil
	}
	return membersOpen(s.membersOf(ws, c.InEpic.ID))
}

// acceptRefusal says why Accept and land may not land now. The caller holds the lock of the workspace, so no card joins between this check and the mark of letLand.
func (s *store) acceptRefusal(ws string, c Card, b Board, into string) string {
	if e, ok := s.epicOf(ws, c); ok && c.accepts() && into == e.Epic.Branch {
		return fmt.Sprintf(mayLandShared, cardNo(c), landsIn(c, b), into, landsIn(c, b))
	}
	if err := s.acceptOpen(ws, c); err != nil {
		return fmt.Sprintf(mayLandOpen, cardNo(c), err)
	}
	return ""
}

// letLand marks that the commit of Accept and land follows at once, or takes the mark off. It says if the card changed.
func (c *Card) letLand(yes bool, now time.Time) bool {
	if c.Landing == nil || !c.accepts() || !yes && c.Landing.Let.IsZero() {
		return false
	}
	if c.Landing.Let = now; !yes {
		c.Landing.Let = time.Time{}
	}
	return true
}

// endLets takes off the marks of letLand that no commit followed: git or the Factory stopped in between.
func (s *store) endLets(ctx context.Context, ws string) error {
	old := func(c Card) bool {
		return c.Landing != nil && !c.Landing.Let.IsZero() && s.now().Sub(c.Landing.Let) >= letLimit
	}
	var errs []error
	for _, c := range s.cardsWhere(ws, old) {
		_, err := s.mutateCard(ctx, ws, c.ID, func(c *Card) error {
			if !old(*c) {
				return errNoChange
			}
			c.Landing.Let = time.Time{}
			return nil
		})
		errs = append(errs, ignoreNoChange(err))
	}
	return errors.Join(errs...)
}

// labelsTo gives the card that answers for what an agent said about this one, and the conditions that it then has.
func (s *store) labelsTo(ws string, c Card) (string, func(Card) []string) {
	if !c.landsShared() {
		return "", nil
	}
	b, _ := s.board(ws, c.Board)
	accept, ok := acceptOf(s.membersOf(ws, c.InEpic.ID))
	if !ok {
		return "", nil
	}
	return accept.ID, func(to Card) []string { return keepLabels(b.Risk, c.Conditions, to.Conditions) }
}
