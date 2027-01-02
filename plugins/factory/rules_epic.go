package main

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/texts"
)

const (
	landsEach   = "each"
	landsBranch = "branch"

	minCut       = 2
	maxCut       = 20
	maxCutText   = 6000
	maxCutAccept = 2000

	maxCardLines = 3000
	maxCardKey   = 40
	maxCardFiles = 100

	groupNeeds    = "needs"
	groupProgress = "progress"
	groupChecking = "checking"
	groupDone     = "done"
)

var (
	errCutLands   = errors.New(`invalid_params: lands must be "each" (every card lands by itself) or "branch" (one shared branch)`)
	errEndsEpic   = errors.New("this closes the whole epic with its other cards: the user does it on the page of the epic")
	errJoinWhy    = errors.New("invalid_params: why is required: say why this epic needs the card")
	errJoinDraft  = errors.New("the Analyst still works on this draft: add it when it is a card")
	errJoinList   = errors.New("its own list of cards waits for your answer")
	errJoinClosed = errors.New("this card is closed")
	errJoinBranch = errors.New("its branch is not made yet")
	errJoinBoard  = errors.New("it is on another board")
	errJoinEpic   = errors.New("it is an epic, and an epic does not join another one")
	errJoinPart   = errors.New("a part of a card does not join an epic")

	errAcceptLands = errors.New("Accept and land is landing now; try again in a minute")
	errEpicClosed  = errors.New("this epic is closed")
)

// landsShared says that the card is an ordinary one of an epic with a shared branch: it lands there and asks nobody.
func (c Card) landsShared() bool { return c.InEpic != nil && c.InEpic.Shared && !c.accepts() }

// accepts says that the card is Accept and land: it goes last and lands all of its epic.
func (c Card) accepts() bool { return c.InEpic != nil && c.InEpic.Last }

// acceptOf finds Accept and land among the cards of an epic. An epic whose cards land by themselves has none.
func acceptOf(members []Card) (Card, bool) {
	i := slices.IndexFunc(members, Card.accepts)
	if i < 0 {
		return Card{}, false
	}
	return members[i], true
}

// target is the branch where the whole epic lands.
func (e Epic) target() string { return cmp.Or(e.Base, defaultBase) }

// endsEpic says that Won't do of this card ends a whole epic: it is the epic or its Accept and land. Who refuses it says errEndsEpic.
func (c Card) endsEpic() bool { return c.Epic != nil || c.accepts() }

// enterEpic makes the card c a card of the epic e. Where its code starts and lands does not change after that.
func enterEpic(c *Card, e Card, in InEpic) {
	in.ID, in.Shared = e.ID, e.Epic.Lands == landsBranch
	c.InEpic = &in
	c.Base, c.BaseFixed = e.Epic.Base, true
	if c.landsShared() {
		c.Base = e.Epic.Branch
	}
}

// addLines adds a checked list to the epic. A later list can use a key again, so such a key gets a number.
func addLines(e *Epic, lines []CutCard) {
	taken := map[string]bool{}
	for _, l := range e.Cards {
		taken[l.Key] = true
	}
	names := map[string]string{}
	for _, l := range lines {
		name := l.Key
		for n := 2; taken[name]; n++ {
			name = l.Key + "-" + strconv.Itoa(n)
		}
		taken[name], names[l.Key] = true, name
	}
	for _, l := range cloneCut(lines) {
		l.Key = names[l.Key]
		for i, key := range l.After {
			l.After[i] = names[key]
		}
		e.Cards = append(e.Cards, l)
	}
}

// backToEpic lets the cards of the epic go on: nobody works on the epic itself and it waits for nobody.
func backToEpic(c *Card) {
	c.State, c.Why, c.Ask, c.LimitBack = stateEpic, "", "", nil
	c.noWait()
}

func openOf(members []Card) []Card {
	return slices.DeleteFunc(slices.Clone(members), func(c Card) bool { return closed(c.State) })
}

// membersOpen refuses what has to wait for the cards of an epic. Accept and land is left out: it is the one that waits.
func membersOpen(members []Card) error {
	return stillOpen(slices.DeleteFunc(openOf(members), Card.accepts))
}

// stillOpen names the open cards that stop an act on their epic.
func stillOpen(cards []Card) error {
	open := make([]string, len(cards))
	for i, c := range cards {
		open[i] = "#" + cardNo(c)
	}
	switch len(open) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("card %s of this epic is still open", open[0])
	}
	return fmt.Errorf("cards %s of this epic are still open", texts.And(open))
}

// epicID is the id of the card of a line. It comes from the epic and the line, so a second try makes the same card.
func epicID(epic string, line int) string {
	return hashID(cardIDPrefix, "epic", epic, strconv.Itoa(line))
}

func epicBranch(number int, name string, taken []string) string {
	return freeName("epic/"+strconv.Itoa(number)+"-"+slugOf(name), taken)
}

// lineCheck collects what is wrong with the lines of a list, so the agent reads all faults at once.
type lineCheck struct {
	keys   map[string]int
	faults []string
}

func (k *lineCheck) fault(key, format string, args ...any) {
	k.faults = append(k.faults, fmt.Sprintf("card %q: ", key)+fmt.Sprintf(format, args...))
}

func (k *lineCheck) err(what string) error {
	if len(k.faults) == 0 {
		return nil
	}
	return errors.New("invalid_params: " + what + " is refused, nothing is stored: " + strings.Join(k.faults, "; "))
}

func (k *lineCheck) named(i int, l CutCard) CutCard {
	l.Key = strings.TrimSpace(l.Key)
	if l.Key == "" {
		l.Key = "number " + strconv.Itoa(i+1)
		k.fault(l.Key, "key is required")
	}
	k.keys[l.Key]++
	if k.keys[l.Key] == 2 {
		k.fault(l.Key, "two cards have this key")
	}
	if len([]rune(l.Key)) > maxCardKey {
		k.fault(l.Key, "key is longer than %d characters", maxCardKey)
	}
	return l
}

func (k *lineCheck) words(l CutCard) CutCard {
	l.Title, l.Text, l.AcceptWhen, l.Why = strings.TrimSpace(l.Title), strings.TrimSpace(l.Text), strings.TrimSpace(l.AcceptWhen), strings.TrimSpace(l.Why)
	if n := len([]rune(l.Title)); n == 0 || n > maxTitle {
		k.fault(l.Key, "title must have 1 to %d characters", maxTitle)
	}
	if n := len([]rune(l.Text)); n == 0 || n > maxCutText {
		k.fault(l.Key, "text must have 1 to %d characters", maxCutText)
	}
	if len([]rune(l.AcceptWhen)) > maxCutAccept {
		k.fault(l.Key, "acceptWhen is longer than %d characters", maxCutAccept)
	}
	if len([]rune(l.Why)) > maxTitle*2 {
		k.fault(l.Key, "why is longer than %d characters", maxTitle*2)
	}
	return l
}

func (k *lineCheck) line(l CutCard) CutCard {
	l = k.words(l)
	switch {
	case l.Lines <= 0:
		k.fault(l.Key, "lines must be your estimate of its code lines, more than 0")
	case l.Lines > maxCardLines && l.Why == "":
		k.fault(l.Key, "%s lines are over the limit of %s: cut it smaller or say why it is larger with why", texts.Thousands(l.Lines), texts.Thousands(maxCardLines))
	}
	if len(l.Files) == 0 || len(l.Files) > maxCardFiles {
		k.fault(l.Key, "files must name 1 to %d files or folders it changes", maxCardFiles)
	}
	files := make([]string, 0, len(l.Files))
	for _, f := range l.Files {
		clean := path.Clean(strings.TrimSpace(f))
		switch {
		case clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsAny(clean, "*?"):
			k.fault(l.Key, "%q is not a file or a folder of the repo by its relative path", f)
		case !slices.Contains(files, clean):
			files = append(files, clean)
		}
	}
	l.Files, l.After = files, slices.Clone(l.After)
	for j := range l.After {
		l.After[j] = strings.TrimSpace(l.After[j])
	}
	return l
}

func (k *lineCheck) order(lines []CutCard) {
	for _, l := range lines {
		for _, key := range l.After {
			if k.keys[key] == 0 {
				k.fault(l.Key, "after names %q, which is no card", key)
			}
		}
	}
	above := partsAbove(lines)
	for i, l := range lines {
		if above[i][i] {
			k.fault(l.Key, "it waits for itself through after")
		}
	}
	for i, l := range lines {
		for j := i + 1; j < len(lines); j++ {
			if above[i][j] || above[j][i] {
				continue
			}
			if both := bothClaim(l.Files, lines[j].Files); both != "" {
				k.fault(l.Key, "it can run together with card %q and both claim %s: put one after the other or move the file", lines[j].Key, both)
				break
			}
		}
	}
}

// checkEpicCut checks the list of cards that an agent gives for an epic. End says that the list comes from a later check, which may add one card only.
func checkEpicCut(in []CutCard, lands string, end bool) ([]CutCard, error) {
	if lands != landsEach && lands != landsBranch {
		return nil, errCutLands
	}
	least := minCut
	if end {
		least = 1
	}
	if len(in) < least || len(in) > maxCut {
		return nil, fmt.Errorf("invalid_params: the list of an epic has %d to %d cards, this one has %d; a larger work goes in stages: name the next one with nextStage", least, maxCut, len(in))
	}
	check := lineCheck{keys: map[string]int{}}
	out := make([]CutCard, len(in))
	for i, l := range in {
		l.ID, l.Number = "", 0
		l = check.named(i, l)
		if l.Last {
			out[i] = check.acceptLine(l)
			continue
		}
		out[i] = check.line(l)
		if end && out[i].Why == "" {
			check.fault(l.Key, "why is required: say what the epic misses without this card")
		}
	}
	check.accept(out, lands == landsBranch && !end)
	check.order(out)
	if err := check.err("the list"); err != nil {
		return nil, err
	}
	return out, nil
}

func (k *lineCheck) acceptLine(l CutCard) CutCard {
	l = k.words(l)
	if len(l.Files) > 0 || len(l.After) > 0 {
		k.fault(l.Key, "the last card has no files and no after: it waits for all other cards")
	}
	l.Files, l.After = nil, nil
	return l
}

// accept checks that a shared branch has one Accept and land, and that no other list has one.
func (k *lineCheck) accept(lines []CutCard, wanted bool) {
	var last []string
	for _, l := range lines {
		if l.Last {
			last = append(last, l.Key)
		}
	}
	switch {
	case !wanted:
		for _, key := range last {
			k.fault(key, `last is only for the first list with lands "branch"`)
		}
	case len(last) != 1:
		k.faults = append(k.faults, fmt.Sprintf(`lands "branch" needs one card with last: true, which accepts and lands the whole; this list has %d`, len(last)))
	}
	for _, l := range lines {
		for _, key := range l.After {
			if slices.Contains(last, key) {
				k.fault(l.Key, "no card waits for the last one")
			}
		}
	}
}

func partsAbove(lines []CutCard) []map[int]bool {
	index := make(map[string]int, len(lines))
	for i, l := range lines {
		index[l.Key] = i
	}
	out := make([]map[int]bool, len(lines))
	for i := range lines {
		out[i] = map[int]bool{}
		stack := []int{i}
		for len(stack) > 0 {
			at := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, key := range lines[at].After {
				if j, ok := index[key]; ok && !out[i][j] {
					out[i][j] = true
					stack = append(stack, j)
				}
			}
		}
	}
	return out
}

func bothClaim(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			switch {
			case claims(x, y):
				return y
			case claims(y, x):
				return x
			}
		}
	}
	return ""
}

func claims(claim, file string) bool {
	claim, file = strings.ToLower(claim), strings.ToLower(file)
	return claim == file || strings.HasPrefix(file, claim+"/")
}

func beforeCode(b Board, step string) bool {
	code, ok := developerStep(b)
	if !ok {
		return false
	}
	order := routeOrder(b)
	at := slices.Index(order, step)
	return at >= 0 && at < slices.Index(order, code.ID)
}

// joinFacts is what checkJoin needs beside the two cards.
type joinFacts struct {
	// Agent says that no person adds the card.
	Agent bool
	Why   string
	// Claimed says that an agent works on the card now.
	Claimed bool
	// In is the number of the epic that the card is in.
	In int
	// Listed says that the card's own list of cards waits for an answer.
	Listed bool
	// From is the branch that the card lands in today.
	From string
	// Ring is the refusal of a wait that would close a circle.
	Ring error
}

// checkJoin says why the card can not join the epic. The form shows the same words that the command answers. A card that is not stored yet has no id.
func checkJoin(epic, c Card, f joinFacts) error {
	if err := epicTakes(epic); err != nil {
		return err
	}
	switch {
	case c.Epic != nil:
		return errJoinEpic
	case c.Part != nil:
		return errJoinPart
	case c.InEpic != nil && c.InEpic.ID == epic.ID:
		return errors.New("this card is in this epic already")
	case c.InEpic != nil:
		return fmt.Errorf("this card is in epic #%d", f.In)
	case c.Board != epic.Board:
		return errJoinBoard
	case closed(c.State):
		return errJoinClosed
	case c.Draft:
		return errJoinDraft
	case f.Listed:
		return errJoinList
	}
	if err := joinBranch(epic, c, f); err != nil {
		return err
	}
	if f.Ring != nil {
		return f.Ring
	}
	if f.Agent && strings.TrimSpace(f.Why) == "" {
		return errJoinWhy
	}
	return nil
}

func epicTakes(epic Card) error {
	switch e := epic.Epic; {
	case e == nil:
		return errors.New("this card is not an epic")
	case closed(epic.State) || e.Closing != nil:
		return errEpicClosed
	case e.Lands == landsBranch && !e.BranchReady:
		return errJoinBranch
	}
	return nil
}

// elsewhere is a refusal that names branches. Plain is for a person who may not read the work.
type elsewhere struct {
	text, plain string
	cause       error
}

func (e elsewhere) Error() string { return e.text }

func (e elsewhere) Unwrap() error { return e.cause }

func withoutBranches(err error) error {
	if away, ok := errors.AsType[elsewhere](err); ok {
		return errors.New(away.plain)
	}
	return err
}

// joinBranch refuses a card whose work would land elsewhere than the epic. Its advice asks the same rule that lets Edit change the branch.
func joinBranch(epic, c Card, f joinFacts) error {
	shared := epic.Epic.Lands == landsBranch
	target := epic.Epic.target()
	if shared {
		target = epic.Epic.Branch
	}
	switch {
	case prIsOpen(c.PR) && (shared || cmp.Or(c.PR.Base, defaultBase) != target):
		return elsewhere{text: fmt.Sprintf("its pull request into %s is open", cmp.Or(c.PR.Base, defaultBase)), plain: "its pull request is open"}
	case cmp.Or(f.From, defaultBase) == target:
		return nil
	case c.Base != "" || c.Branch != "" || c.BaseFixed || f.Claimed || c.Landing != nil && c.Landing.Commit != "":
		from := cmp.Or(f.From, defaultBase)
		if c.baseSettled() {
			return elsewhere{
				text:  fmt.Sprintf("its code already started from %s, so its branch can no longer change, and this epic lands in %s", from, target),
				plain: "its code already started from another branch than this epic, so its branch can no longer change",
			}
		}
		return elsewhere{
			text:  fmt.Sprintf("it merges into %s, and this epic lands in %s. Change Merge into in Edit of the card first", from, target),
			plain: "it merges into another branch than this epic. Change Merge into in Edit of the card first",
		}
	}
	return nil
}

// epicMaking says what Clubmate makes for an approved epic before its cards stand on the board. Unmade says that some of them do not. It names no branch and no reason of git, so everybody reads the same words.
func epicMaking(e Card, unmade bool, fails int) string {
	switch {
	case e.State != stateEpic || e.Epic.Closing != nil:
		return ""
	case e.Epic.needsBranch() && fails > 0:
		return "The shared branch was not made. Trying again"
	case e.Epic.needsBranch():
		return "Making the shared branch"
	case unmade:
		return "Making the cards"
	}
	return ""
}

type acceptAct string

const (
	// acceptWait: Accept and land has not started, so it only waits for one card more.
	acceptWait acceptAct = "wait"
	// acceptPark: its code step runs. The run is parked with its branch and goes on later in the same session.
	acceptPark acceptAct = "park"
	// acceptBack: it goes back to its code step, and a run or an answer after that step counts no more.
	acceptBack acceptAct = "back"
)

type acceptFacts struct {
	// Card is Accept and land.
	Card Card
	// Claimed says that an agent works on it now, Ran that one did before.
	Claimed, Ran bool
	// Code is the step where it writes code.
	Code string
}

// acceptMove says what a new card in the epic does to Accept and land. It decides; the caller stores the change and then stops the run.
func acceptMove(f acceptFacts) (acceptAct, error) {
	c := f.Card
	switch {
	case closed(c.State):
		return "", errEpicClosed
	case c.Landing != nil && !c.Landing.Let.IsZero():
		return "", errAcceptLands
	case c.State == statePullRequest && prIsOpen(c.PR):
		// A card that was sent back keeps its pull request open and goes on with it, so only the wait for the merge refuses.
		return "", fmt.Errorf("its pull request is open; send #%s back first", cardNo(c))
	case f.Claimed && c.Step == f.Code:
		return acceptPark, nil
	case f.Claimed:
		return acceptBack, nil
	case c.Step == f.Code && (!f.Ran || c.State == stateWaitsForCard):
		return acceptWait, nil
	}
	return acceptBack, nil
}

// acceptWaits gives the waits of Accept and land: one for each card of the epic that is open.
func acceptWaits(members []Card, now time.Time) []CardWait {
	var out []CardWait
	for _, c := range members {
		if !closed(c.State) && !c.accepts() {
			out = append(out, CardWait{Card: c.ID, No: c.Number, By: userLocal, At: now, Epic: true})
		}
	}
	return out
}

// epicResult is what a card outside gets from an epic that it waited for.
type epicResult struct {
	// End is waitDone or waitClosed; empty while the epic goes on.
	End string
	// Into is the branch that has the work.
	Into string
	// Commits are those on Into: one with a shared branch, else one for each card that landed.
	Commits []string
}

func epicOutcome(epic Card, members []Card) epicResult {
	out := epicResult{End: endOf(epic, true), Into: epic.Epic.target()}
	for _, c := range members {
		if c.State == stateDone && !c.landsShared() && c.Landing != nil && c.Landing.Commit != "" && !c.Landing.Reverted {
			out.Commits = append(out.Commits, c.Landing.Commit)
		}
	}
	return out
}

type epicCounts struct{ Total, Done, Open, Left int }

func epicCount(members []Card) epicCounts {
	n := epicCounts{Total: len(members)}
	for _, c := range members {
		switch c.State {
		case stateDone:
			n.Done++
		case stateWontDo:
			n.Left++
		default:
			n.Open++
		}
	}
	return n
}

func (n epicCounts) String() string {
	return fmt.Sprintf("%d of %s done", n.Done, countNoun(n.Total, "card"))
}

// epicFacts is an epic as one reader sees it.
type epicFacts struct {
	Epic    Card
	Members []Card
	// Asks has the cards that wait for this reader, the epic too.
	Asks map[string]bool
}

// epicNow is the one answer to how an epic stands. The list, the page and Needs you show it and decide nothing themselves.
type epicNow struct {
	Group, Word string
	Count       epicCounts
	// Asks and Stuck are cards of the epic, in the order of their numbers.
	Asks, Stuck []Card
}

func epicGroup(f epicFacts) string {
	switch {
	case closed(f.Epic.State):
		return groupDone
	case f.Asks[f.Epic.ID] || slices.ContainsFunc(f.Members, func(c Card) bool { return f.Asks[c.ID] }):
		return groupNeeds
	case f.Epic.State == stateEpic || stopped(f.Epic.State):
		return groupProgress
	}
	return groupChecking
}

var epicWords = map[string]string{groupNeeds: "Needs you", groupProgress: "In progress", groupChecking: "Checking", groupDone: "Done"}

func epicState(f epicFacts) epicNow {
	now := epicNow{Group: epicGroup(f), Count: epicCount(f.Members)}
	now.Word = epicWords[now.Group]
	switch {
	case f.Epic.State == stateWontDo:
		now.Word = "Won't do"
	case stopped(f.Epic.State):
		now.Word = "Stuck"
	}
	for _, c := range f.Members {
		if f.Asks[c.ID] {
			now.Asks = append(now.Asks, c)
		}
		if stopped(c.State) {
			now.Stuck = append(now.Stuck, c)
		}
	}
	return now
}
