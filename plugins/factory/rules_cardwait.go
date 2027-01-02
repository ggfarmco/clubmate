package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/texts"
)

const (
	waitDone   = "done"
	waitClosed = "closed"
	waitGone   = "gone"
	waitUser   = "user"
	waitAgent  = "agent"
	toldAtGate = "gate"

	maxCardWaits  = 10
	maxKeptWaits  = 20
	maxWaitReason = 300

	spotNeedsYou = "needs you"
	spotStuck    = "stuck"

	leadWaitsCard = "Waits for "
	leadApproved  = "Approved" + keySeparator + leadWaitsFor
	anotherCard   = "another card"
	goesOnAfter   = "Goes on when %s ends its turn"

	waitRuleText    = "If this work needs a card that is not in %s yet, do not ask the user and do not wait in your turn: call factory_card_wait {card: %q, on: [\"<the number of that card>\"], step: %q, why: \"<what you need from it>\"}, then end your turn."
	waitRuleCode    = " When only the code must wait, leave step out and go on."
	waitRuleAnalyst = "If the text says that the card goes after another card, record it with factory_card_wait. Set step to the first step that must wait: the plan step when the plan also waits. Leave step out when only the code waits."
	factsHead       = "Cards you waited for: %s"
	factsBring      = " Bring it into your branch, check your plan against it, go on."
	factsBad        = " Check if this work still holds. If you can not decide that, ask the user."
)

type waitSpot struct {
	Card    string
	No      int
	On      string
	State   string
	Step    string
	Role    string
	Asks    string
	Off     bool
	Draft   bool
	Landing bool
	After   []int
	Back    *time.Time
	// Epic says that Accept and land waits for this card of its epic.
	Epic bool
}

func approved(b Board, c Card) bool {
	return c.Landing != nil && c.Landing.Go && onFinal(b, c)
}

func waitRefusal(c Card) error {
	switch {
	case c.Epic != nil:
		return errWaitIsEpic
	case closed(c.State):
		return errWaitClosed
	case c.State == statePullRequest || c.State == statePRClosed:
		return errWaitPR
	}
	return nil
}

func waitReason(why string, user bool) error {
	switch {
	case why == "" && !user:
		return errWaitWhy
	case utf8.RuneCountInString(why) > maxWaitReason:
		return errWaitWhyLong
	}
	return nil
}

func (c Card) restsOnNothing(turnOpen bool) bool {
	return len(c.openWaits()) == 0 && !turnOpen && c.State != stateWaitsForCard
}

func (w CardWait) open() bool { return w.End == "" }

func (c Card) openWaits() []CardWait {
	return slices.DeleteFunc(slices.Clone(c.After), func(w CardWait) bool { return !w.open() })
}

// handWaits are the open waits that somebody recorded. Those of Accept and land for its epic are not in it: Factory keeps them.
func (c Card) handWaits() []CardWait {
	return slices.DeleteFunc(c.openWaits(), func(w CardWait) bool { return w.Epic })
}

// keepAcceptWaits is the one place that writes the waits of Accept and land for the cards of its epic. It tells whether something changed. An end is written when the card ends, as for each other wait. An open wait for a card that is not in the epic goes off: the write of that card failed after the wait was stored.
func (c *Card) keepAcceptWaits(members []Card, now time.Time) bool {
	kept := slices.DeleteFunc(slices.Clone(c.After), func(w CardWait) bool {
		return w.Epic && w.open() && !slices.ContainsFunc(members, func(m Card) bool { return m.ID == w.Card })
	})
	changed := len(kept) != len(c.After)
	c.After = kept
	for _, w := range acceptWaits(members, now) {
		if old, had := c.waitOn(w.Card); had && old.open() {
			continue
		}
		c.After = append(slices.DeleteFunc(c.After, func(old CardWait) bool { return old.Card == w.Card }), w)
		changed = true
	}
	return changed
}

func (c Card) waitOn(card string) (CardWait, bool) {
	if i := slices.IndexFunc(c.After, func(w CardWait) bool { return w.Card == card }); i >= 0 {
		return c.After[i], true
	}
	return CardWait{}, false
}

func (c Card) lostWaits(b Board) []CardWait {
	return slices.DeleteFunc(slices.Clone(c.After), func(w CardWait) bool { return !w.lost(b, c.Step) })
}

func (w CardWait) lost(b Board, step string) bool {
	return !w.Epic && (w.End == waitClosed || w.End == waitGone) && w.Told == "" && holds(b, w, step)
}

func (c *Card) settleLost(b Board) {
	for i, w := range c.After {
		if w.lost(b, c.Step) {
			c.After[i].Told = toldAtGate
		}
	}
}

func (c *Card) tellAt(b Board, step string) {
	for i, w := range c.After {
		if w.news(b, c.Step, "") {
			c.After[i].Step = step
		}
	}
}

func (c Card) holding(b Board) []CardWait {
	return slices.DeleteFunc(c.openWaits(), func(w CardWait) bool { return !holds(b, w, c.Step) })
}

func (c Card) laterWaits(b Board) []CardWait {
	return slices.DeleteFunc(c.openWaits(), func(w CardWait) bool { return holds(b, w, c.Step) })
}

func holds(b Board, w CardWait, step string) bool {
	return !hasStep(b, w.Step) || reaches(b, w.Step, step)
}

func reaches(b Board, from, to string) bool {
	seen, line := map[string]bool{from: true}, []string{from}
	for len(line) > 0 {
		at := line[0]
		line = line[1:]
		if at == to {
			return true
		}
		for _, m := range b.Moves {
			if m.From == at && !m.Back && !seen[m.To] {
				seen[m.To] = true
				line = append(line, m.To)
			}
		}
	}
	return false
}

func waitState(b Board, c Card, turnOpen, claimed bool) string {
	held := !c.Draft && (turnOpen || len(c.holding(b)) > 0)
	switch {
	case held && c.State == stateQueued,
		held && c.State == stateWaitsForLimit && !claimed && (c.Landing == nil || !c.Landing.Asked):
		return stateWaitsForCard
	case !held && c.State == stateWaitsForCard:
		return stateQueued
	}
	return c.State
}

func mayHold(b Board, step string) bool {
	s, ok := stepOf(b, step)
	return ok && columnKind(b, s.Column) != columnDone
}

func waitStep(b Board, c Card, asked string) string {
	step := asked
	if step == "" {
		if code, ok := developerStep(b); ok {
			step = code.ID
		} else {
			step, _ = mainNext(b, c.Step)
		}
	}
	if step == "" || !reaches(b, c.Step, step) || !mayHold(b, step) {
		return c.Step
	}
	return step
}

func (w CardWait) asked(b Board, who waitCaller, step, why string) (CardWait, bool) {
	was := w
	switch {
	case who.User:
		w.By, w.Step, w.Why = who.By, step, cmp.Or(why, w.Why)
	case hasStep(b, w.Step) && reaches(b, step, w.Step):
		w.Step = step
	}
	return w, w != was
}

// ringOf gives the circle that a wait of from for to would close. An epic waits for its open cards, so a card that waits for the epic waits for each of them.
func ringOf(cards []Card, from, to string) []string {
	next := map[string][]string{}
	for _, c := range cards {
		if c.InEpic != nil && !closed(c.State) {
			next[c.InEpic.ID] = append(next[c.InEpic.ID], c.ID)
		}
		for _, w := range c.openWaits() {
			next[c.ID] = append(next[c.ID], w.Card)
		}
	}
	seen := map[string]bool{}
	var walk func(at string, path []string) []string
	walk = func(at string, path []string) []string {
		path = append(slices.Clone(path), at)
		if at == from {
			return path
		}
		if seen[at] {
			return nil
		}
		seen[at] = true
		for _, id := range next[at] {
			if ring := walk(id, path); ring != nil {
				return ring
			}
		}
		return nil
	}
	return walk(to, []string{from})
}

func endOf(a Card, ok bool) string {
	switch {
	case !ok:
		return waitGone
	case a.State == stateDone:
		return waitDone
	case a.State == stateWontDo:
		return waitClosed
	}
	return ""
}

type waitFact struct {
	Text string
	No   string
	Bad  bool
	Code bool
	User bool
}

type waitPlace struct {
	Repo string
	Into string
	// From is where a shared branch started. Code that lands there later is one merge away.
	From string
	// As names the commits when there are more than one.
	As string
	// Later says how the code comes out of a shared branch.
	Later string
}

func factOf(w CardWait, a Card, ok bool, at, own waitPlace) waitFact {
	no := fmt.Sprintf("#%d", w.No)
	as := at.As
	if as == "" && a.Landing != nil {
		as = short(a.Landing.Commit)
	}
	switch {
	case w.End == waitUser:
		return waitFact{Text: "The user started this card without " + no + ". Go on without it.", User: true}
	case !ok:
		return waitFact{Text: no + " was deleted."}
	case a.State == stateWontDo:
		return waitFact{Text: wontDoFact(a), Bad: true}
	case a.State != stateDone:
		return waitFact{Text: no + " was done, but it is open again.", Bad: true}
	case a.Landing == nil || a.Landing.Commit == "":
		return waitFact{Text: no + " is done. It has no commit."}
	case a.Landing.Reverted:
		return waitFact{Text: fmt.Sprintf("%s was merged into %s as %s, and then the user took it back.", no, at.Into, as), Bad: true}
	case at.Repo == own.Repo && at.Into != own.Into && at.Into == own.From:
		return waitFact{Text: fmt.Sprintf("%s is in %s as %s. Merge %s into your branch: %s may not have it.", no, at.Into, as, at.Into, own.Into), No: no, Code: true}
	case at.Repo == own.Repo && at.Into != own.Into:
		return waitFact{Text: fmt.Sprintf("%s is in %s as %s, not in %s, where this card merges.%s", no, at.Into, as, own.Into, at.Later), Bad: true}
	}
	return waitFact{Text: fmt.Sprintf("%s is in %s as %s.", no, at.Into, as), No: no, Code: true}
}

// epicFact is what a card gets from an epic that it waited for: the commit of Accept and land, or those of each card that landed by itself.
func epicFact(w CardWait, epic Card, members []Card, at, own waitPlace) waitFact {
	out := epicOutcome(epic, members)
	at.Into = out.Into
	names := make([]string, len(out.Commits))
	for i, commit := range out.Commits {
		names[i] = short(commit)
	}
	at.As = texts.And(names)
	epic.Landing = nil
	for _, c := range members {
		if l := c.Landing; c.State == stateDone && !c.landsShared() && l != nil && l.Commit != "" && (epic.Landing == nil || !l.Reverted) {
			epic.Landing = l
		}
	}
	return factOf(w, epic, true, at, own)
}

// outOfEpic gives a card of a shared branch as a card outside the epic has to read it: its code comes with Accept and land.
func outOfEpic(c, epic Card, members []Card, at waitPlace) (Card, waitPlace) {
	accept, ok := acceptOf(members)
	if !ok {
		return c, at
	}
	base := epic.Epic.target()
	if c.State == stateDone && accept.State == stateDone && accept.Landing != nil && accept.Landing.Commit != "" && c.Landing != nil && !c.Landing.Reverted {
		c.Landing, at.Into = accept.Landing, base
		return c, at
	}
	if !closed(accept.State) {
		at.Later = fmt.Sprintf(" It reaches %s with #%d.", base, accept.Number)
	}
	return c, at
}

// acceptFact says in one line what Accept and land waited for, as an epic can have twenty cards.
func acceptFact(into string, cards []Card) waitFact {
	landed, bare, left := 0, 0, 0
	for _, c := range cards {
		switch {
		case c.State != stateDone || c.Landing != nil && c.Landing.Reverted:
			left++
		case c.Landing == nil || c.Landing.Commit == "":
			bare++
		default:
			landed++
		}
	}
	var said []string
	if landed > 0 {
		said = append(said, fmt.Sprintf("%s landed in %s", countNoun(landed, "card"), into))
	}
	if bare > 0 {
		said = append(said, fmt.Sprintf("%d %s done with no commit", bare, oneOrMany(bare, "is", "are")))
	}
	if left > 0 {
		said = append(said, fmt.Sprintf("%d %s left out", left, oneOrMany(left, "was", "were")))
	}
	return waitFact{Text: strings.Join(said, ", ") + ".", Code: landed > 0}
}

func factsPrompt(facts []waitFact) string {
	var head, tail string
	var said []string
	for _, f := range facts {
		if f.User {
			head += f.Text + " "
			continue
		}
		said = append(said, f.Text)
		switch {
		case f.Bad:
			tail = factsBad
		case f.Code && tail == "":
			tail = factsBring
		}
	}
	if len(said) == 0 {
		return strings.TrimSpace(head)
	}
	return head + fmt.Sprintf(factsHead, strings.Join(said, " ")) + tail
}

func waitRule(b Board, c Card, step Step) string {
	text := fmt.Sprintf(waitRuleText, landsIn(c, b), c.ID, step.ID)
	if code, ok := developerStep(b); ok && code.ID != step.ID && !reaches(b, code.ID, step.ID) {
		text += waitRuleCode
	}
	return text
}

func landWaitRule(b Board, c Card) string {
	return waitRule(b, c, Step{ID: c.Step})
}

func wontDoFact(a Card) string {
	text := fmt.Sprintf("#%d was closed as Won't do", a.Number)
	if a.Ended != nil && a.Ended.Reason != "" {
		return text + ": " + strings.TrimRight(a.Ended.Reason, ".") + "."
	}
	return text + "."
}

func keepWaits(list []CardWait) []CardWait {
	epic := len(list) - len(slices.DeleteFunc(slices.Clone(list), func(w CardWait) bool { return w.Epic }))
	for len(list)-epic > maxKeptWaits {
		i := slices.IndexFunc(list, func(w CardWait) bool { return !w.Epic && !w.open() && w.Told != "" })
		if i < 0 {
			i = slices.IndexFunc(list, func(w CardWait) bool { return !w.Epic && !w.open() })
		}
		if i < 0 {
			return list
		}
		list = slices.Delete(list, i, i+1)
	}
	return list
}

func (s waitSpot) loud() string {
	switch {
	case needsYou(s.State):
		return spotNeedsYou
	case s.State == stateBlocked:
		return spotStuck
	}
	return ""
}

func (s waitSpot) at(brief bool) string {
	switch {
	case s.loud() == spotNeedsYou && s.Asks != "":
		return s.Asks
	case s.loud() != "":
		return s.loud()
	case s.Off:
		return "board is off"
	case s.Draft:
		return "draft"
	case s.State == stateWaitsForCard && len(s.After) == 1:
		return fmt.Sprintf("%s#%d", leadWaitsFor, s.After[0])
	case s.State == stateWaitsForCard && len(s.After) > 1:
		return fmt.Sprintf("%s%d cards", leadWaitsFor, len(s.After))
	case s.State == stateWaitsForLimit && s.Back != nil:
		return "limit, back " + s.Back.In(time.Local).Format(clockLayout)
	case s.State == stateWaitsForLimit:
		return "at usage limit"
	case s.State == statePullRequest:
		return "pull request open"
	case s.Landing:
		return "merging"
	case brief:
		return cmp.Or(s.Role, s.Step)
	}
	return s.Step
}

func spotOrder(list []waitSpot) []waitSpot {
	rank := map[string]int{spotNeedsYou: 0, spotStuck: 1, "": 2}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(x, y waitSpot) int { return cmp.Compare(rank[x.loud()], rank[y.loud()]) })
	return out
}

func waitTile(list []waitSpot, approved bool, parts int) string {
	lead, tail := leadWaitsCard, ""
	if approved {
		lead = leadApproved
	}
	switch {
	case parts == 1:
		tail = keySeparator + "1 part goes on"
	case parts > 1:
		tail = fmt.Sprintf("%s%d parts go on", keySeparator, parts)
	}
	list = spotOrder(list)
	switch {
	case len(list) == 0:
		return ""
	case len(list) > 1 && list[0].loud() != "":
		return fmt.Sprintf("%s%d cards%s#%d %s%s", lead, len(list), keySeparator, list[0].No, list[0].at(false), tail)
	case len(list) == 2:
		return fmt.Sprintf("%s#%d and #%d%s", lead, list[0].No, list[1].No, tail)
	case len(list) > 2 && list[0].Epic:
		return fmt.Sprintf("%s%d cards%s", lead, len(list), tail)
	case len(list) > 2:
		return fmt.Sprintf("%s#%d, #%d and %d more%s", lead, list[0].No, list[1].No, len(list)-2, tail)
	}
	full := fmt.Sprintf("%s#%d%s%s%s", lead, list[0].No, keySeparator, list[0].at(false), tail)
	if utf8.RuneCountInString(full) <= maxTileReason {
		return full
	}
	return fmt.Sprintf("%s#%d%s%s%s", lead, list[0].No, keySeparator, list[0].at(true), tail)
}

func waitNames(list []CardWait) string {
	if len(list) > 2 {
		return fmt.Sprintf("%d cards", len(list))
	}
	return numbersOf(list)
}

func numbersOf(list []CardWait) string {
	names := make([]string, len(list))
	for i, w := range list {
		names[i] = fmt.Sprintf("#%d", w.No)
	}
	return texts.And(names)
}
