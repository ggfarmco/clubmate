package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	waitingNow   = "waiting"
	waitRecorded = "recorded"
	waitNone     = "goOn"

	turnKey     = "turn/"
	turnAgain   = time.Minute
	turnTimeout = 20 * time.Second

	markWaitsFor  = "waits for %s from %s"
	markWaitedNow = "#%s waits for this card"
	markWaitedFor = "#%s will wait for this card at %s"
	markWaitOff   = "no longer waits for %s"
	markWaitStart = "started without %s"
	markGoesOn    = "goes on"

	whyWaitsCard = "the card waits for another card"
	yesLost      = " no longer counts."
	whyBackAfter = "%s The approval was for landing after #%d, so it" + yesLost

	textWaits    = "Card #%s waits for %s."
	textStops    = "This step stops here: end your turn now. Clubmate prompts you in this session when it goes on."
	textRecorded = "Recorded: card #%s waits for %s from %s."
	textGoOn     = "Go on with your step."
	textOff      = "Card #%s no longer waits for %s."
	textNoWait   = "Nothing to wait for. Go on."
	textTurnOff  = "The step goes on when this turn ends: end your turn now. Clubmate prompts you in this session."
)

var (
	errWaitOn       = fmt.Errorf("invalid_params: on must name 1 to %d cards, as in [\"39\"]", maxCardWaits)
	errWaitWhy      = errors.New("invalid_params: why is required: say what this card needs from the other card")
	errWaitWhyLong  = fmt.Errorf("invalid_params: why is longer than %d characters", maxWaitReason)
	errWaitCaller   = errors.New("only the user, the session that works the card's current step and the session that lands the card record what it waits for")
	errWaitStart    = errors.New("only the user can start a card that waits")
	errWaitClosed   = errors.New("the card is closed: it waits for nothing")
	errWaitPR       = errors.New("the pull request of this card is open already, so the card does not wait for another card")
	errWaitFull     = fmt.Errorf("a card waits for at most %d other cards", maxCardWaits)
	errWaitNotThere = errors.New("this card does not wait for that card")
	errWaitOfUser   = errors.New("the user recorded this wait, and only the user can remove it")
	errWaitNothing  = errors.New("this card waits for no other card now")
	errWaitIsEpic   = errors.New("an epic has no work of its own: let its cards wait")
)

func waitsRevision(c Card) string { return revisionOf(c.ID, c.handWaits()) }

type cardWaitArgs struct {
	Seen   string   `json:"seen,omitempty"`
	Card   string   `json:"card"`
	On     []string `json:"on"`
	Step   string   `json:"step"`
	Why    string   `json:"why"`
	Remove bool     `json:"remove"`
	Start  bool     `json:"start"`
}

type cardWaitReply struct {
	Card  Card     `json:"card"`
	State string   `json:"state"`
	Text  string   `json:"text"`
	Done  []string `json:"done,omitempty"`
}

type addAfter struct {
	On   string `json:"on"`
	Step string `json:"step"`
	Why  string `json:"why"`
}

type waitAsk struct {
	On   string
	Step string
	Why  string
}

type waitCaller struct {
	By   Address
	Run  string
	User bool
}

type waitRing struct {
	path []Card
	user bool
}

func (r waitRing) Error() string {
	names := make([]string, len(r.path))
	for i, c := range r.path {
		if names[i] = "#" + strconv.Itoa(c.Number); c.Number == 0 {
			names[i] = "this card"
		}
	}
	if len(names) == 2 {
		return fmt.Sprintf("%s can not wait for itself", names[0])
	}
	if !r.user {
		return fmt.Sprintf("%s: %s already waits for %s", strings.Join(names, " → "), names[1], names[2])
	}
	var legs []string
	for i := 1; i+1 < len(names); i++ {
		word := "waits for "
		if i == 1 {
			word = "already waits for "
		}
		legs = append(legs, names[i]+" "+word+names[i+1])
	}
	last := len(legs) - 1
	text := legs[last]
	if last > 0 {
		text = strings.Join(legs[:last], ", ") + ", and " + text
	}
	count := "two"
	if n := len(names) - 1; n > 2 {
		count = countWord(n)
	}
	return fmt.Sprintf("%s. The %s cards would wait for each other for ever.", text, count)
}

// errRingHidden is the refusal of a circle that goes through a board which the person does not see.
var errRingHidden = errors.New("the cards would wait for each other for ever")

// hideRing takes the numbers out of the refusal of a circle when the person does not see one of its cards. The check itself reads all boards.
func hideRing(err error, sees func(Card) bool) error {
	ring, ok := errors.AsType[waitRing](err)
	if ok && slices.ContainsFunc(ring.path, func(c Card) bool { return !sees(c) }) {
		return errRingHidden
	}
	return err
}

func countWord(n int) string {
	words := []string{"two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
	if n >= 2 && n-2 < len(words) {
		return words[n-2]
	}
	return strconv.Itoa(n)
}

func cardWaitCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardWaitArgs) (any, error) {
	user, why := isUser(cmd), strings.TrimSpace(args.Why)
	switch {
	case args.Start && !user:
		return nil, errWaitStart
	case args.Start:
		return a.startNow(ctx, cmd.WorkspaceID, args.Card)
	case len(args.On) == 0 || len(args.On) > maxCardWaits:
		return nil, errWaitOn
	}
	if err := waitReason(why, user); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	if _, ok := a.store.card(ws, args.Card); !ok {
		return nil, errCardNotFound
	}
	who := waitCaller{By: actorOf(ctx), User: true}
	if !user {
		run, ok := a.runOfCaller(ctx, cmd)
		if !ok {
			return nil, errWaitCaller
		}
		by, _ := a.store.cardRun(ws, args.Card, run)
		who = waitCaller{By: by, Run: run}
	}
	asks := make([]waitAsk, 0, len(args.On))
	for _, on := range args.On {
		c, err := a.store.findSeen(ctx, ws, on)
		if err != nil {
			return nil, err
		}
		asks = append(asks, waitAsk{On: c.ID, Step: strings.TrimSpace(args.Step), Why: why})
	}
	if args.Remove {
		return a.dropWaits(ctx, ws, args.Card, who, asks, why, args.Seen)
	}
	return a.addWaits(ctx, ws, args.Card, who, asks)
}

func (s *store) afterAsks(ctx context.Context, ws string, after []addAfter, who waitCaller) ([]waitAsk, error) {
	if len(after) > maxCardWaits {
		return nil, errWaitFull
	}
	asks := make([]waitAsk, 0, len(after))
	for _, w := range after {
		why := strings.TrimSpace(w.Why)
		if err := waitReason(why, who.User); err != nil {
			return nil, err
		}
		on, err := s.findSeen(ctx, ws, w.On)
		if err != nil {
			return nil, err
		}
		asks = append(asks, waitAsk{On: on.ID, Step: strings.TrimSpace(w.Step), Why: why})
	}
	return asks, nil
}

func (s *store) recordAfter(ws string, c *Card, b Board, who waitCaller, asks []waitAsk) ([]CardWait, error) {
	var done []CardWait
	for _, ask := range asks {
		_, over, err := s.recordWait(ws, s.cardsAll(ws, ""), c, b, who, ask, c.Since)
		if err != nil {
			return nil, err
		}
		if over {
			done = append(done, s.doneWait(ws, ask.On))
		}
	}
	return done, nil
}

func (s *store) doneWait(ws, card string) CardWait {
	on, _ := s.card(ws, card)
	return CardWait{Card: on.ID, No: on.Number}
}

// findSeen gives a card on a board that the caller sees. A card elsewhere reads as a card that is not there.
func (s *store) findSeen(ctx context.Context, ws, ref string) (Card, error) {
	c, err := s.findCard(ws, ref)
	if err == nil && mayChange(ctx, c.Board, contract.RightBoardWatch) != nil {
		return Card{}, noSuchCard(strings.TrimPrefix(strings.TrimSpace(ref), "#"))
	}
	return c, err
}

func noSuchCard(ref string) error {
	return fmt.Errorf("invalid_params: there is no card #%s in this workspace", ref)
}

func (s *store) findCard(ws, ref string) (Card, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "#")
	if whole, part, cut := strings.Cut(ref, "."); cut && whole != "" && part != "" {
		return Card{}, fmt.Errorf("invalid_params: #%s is a part of a card: wait for #%s", ref, whole)
	}
	if c, ok := s.card(ws, ref); ok && c.Part != nil {
		return Card{}, fmt.Errorf("invalid_params: #%s is a part of a card: wait for #%d", cardNo(c), c.Number)
	}
	for _, c := range s.cardsAll(ws, "") {
		if c.ID == ref || strconv.Itoa(c.Number) == ref {
			return c, nil
		}
	}
	return Card{}, noSuchCard(ref)
}

func (s *store) recordWait(ws string, all []Card, c *Card, b Board, who waitCaller, ask waitAsk, at time.Time) (added, done bool, err error) {
	on, end := s.waitEnd(ws, ask.On)
	switch end {
	case waitGone:
		return false, false, errCardNotFound
	case waitClosed:
		return false, false, errors.New(wontDoFact(on) + " There is nothing to wait for")
	case waitDone:
		return false, true, nil
	}
	switch {
	case ask.Step == "":
	case !hasStep(b, ask.Step):
		return false, false, fmt.Errorf("invalid_params: the board has no step %q", ask.Step)
	case !mayHold(b, ask.Step):
		return false, false, fmt.Errorf("invalid_params: the step %q is in Done, so nothing waits there: name an earlier step", ask.Step)
	}
	if path := ringOf(append(slices.Clone(all), *c), c.ID, on.ID); path != nil {
		ring := waitRing{user: who.User}
		for _, id := range path {
			one, ok := s.card(ws, id)
			if !ok && id == c.ID {
				one = *c
			}
			ring.path = append(ring.path, one)
		}
		return false, false, ring
	}
	step := waitStep(b, *c, ask.Step)
	old, had := c.waitOn(on.ID)
	switch {
	case had && old.End == waitUser && !who.User:
		return false, false, fmt.Errorf("the user started this card without #%d. Go on without it; if the work can not go on, ask the user", on.Number)
	case had && old.open() && old.Epic:
		return false, false, nil
	case had && old.open():
		moved, changed := old.asked(b, who, step, ask.Why)
		if changed {
			c.After[slices.Index(c.After, old)] = moved
		}
		return changed, false, nil
	case len(c.handWaits()) >= maxCardWaits:
		return false, false, errWaitFull
	}
	c.After = slices.DeleteFunc(c.After, func(w CardWait) bool { return w.Card == on.ID })
	c.After = keepWaits(append(c.After, CardWait{Card: on.ID, No: on.Number, Step: step, Why: ask.Why, By: who.By, At: at}))
	return true, false, nil
}

func (a *app) mayRecord(ws string, c Card, who waitCaller) error {
	if err := waitRefusal(c); err != nil {
		return err
	}
	switch {
	case who.User:
	default:
		if cl, held := a.store.claim(ws, c.ID); held && cl.Run == who.Run {
			return nil
		}
		if a.store.parked(ws, c.ID, who.Run) || a.landsBy(c, who.Run) {
			return nil
		}
		return errWaitCaller
	}
	return nil
}

func (a *app) landsBy(c Card, run string) bool {
	return c.lands() && run != "" && (slices.Contains(c.LandRuns, run) || c.Landing.Run == run)
}

func (a *app) addWaits(ctx context.Context, ws, cardID string, who waitCaller, asks []waitAsk) (cardWaitReply, error) {
	turn := 0
	if who.Run != "" {
		turn = a.exec.Turn(who.Run)
	}
	var added, done []CardWait
	var b Board
	parks := false
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		added, done = nil, nil
		var ok bool
		if b, ok = a.store.board(ws, c.Board); !ok {
			return errBoardNotFound
		}
		if err := a.mayRecord(ws, *c, who); err != nil {
			return err
		}
		all := a.store.cardsAll(ws, "")
		for _, ask := range asks {
			fresh, over, err := a.store.recordWait(ws, all, c, b, who, ask, a.now())
			if err != nil {
				return err
			}
			w, _ := c.waitOn(ask.On)
			switch {
			case over:
				done = append(done, a.store.doneWait(ws, ask.On))
			case fresh:
				added = append(added, w)
			}
		}
		parked, err := a.parkRun(ctx, ws, c, b, who, turn, put)
		if parks = parked; err != nil {
			return err
		}
		if len(added) == 0 && !parks {
			return errNoChange
		}
		return nil
	})
	if ignoreNoChange(err) != nil {
		return cardWaitReply{}, err
	}
	if errors.Is(err, errNoChange) {
		c, _ = a.store.card(ws, cardID)
	}
	if len(added) > 0 {
		a.tellWaits(ctx, ws, c, b, who.By, added)
	}
	a.poke(ws)
	return a.waitReply(ctx, ws, c, b, who, done), nil
}

func (a *app) tellWaits(ctx context.Context, ws string, c Card, b Board, by Address, added []CardWait) {
	var entries []Entry
	for _, w := range added {
		entries = append(entries, Entry{Kind: entryMark, By: by, Step: c.Step, Text: fmt.Sprintf(markWaitsFor, waitNames([]CardWait{w}), titleOfStep(b, w.Step)), Why: w.Why, Cards: []string{w.Card}})
	}
	if _, err := a.record(ctx, ws, c, entries); err != nil {
		fmt.Fprintf(os.Stderr, "factory: write the waits of card #%s: %v\n", cardNo(c), err)
	}
	for _, w := range added {
		text := fmt.Sprintf(markWaitedNow, cardNo(c))
		if !holds(b, w, c.Step) {
			text = fmt.Sprintf(markWaitedFor, cardNo(c), titleOfStep(b, w.Step))
		}
		a.tellOther(ctx, ws, w.Card, c.ID, by, text)
	}
}

func (a *app) tellOther(ctx context.Context, ws, card, from string, by Address, text string) {
	on, ok := a.store.card(ws, card)
	if !ok {
		return
	}
	ctx = pluginsdk.AsPlugin(ctx, "another card waits for this one")
	if _, err := a.record(ctx, ws, on, []Entry{{Kind: entryMark, By: by, Step: on.Step, Text: text, Cards: []string{from}}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: tell card #%d who waits for it: %v\n", on.Number, err)
	}
}

func (a *app) waitReply(ctx context.Context, ws string, c Card, b Board, who waitCaller, done []CardWait) cardWaitReply {
	reply := cardWaitReply{Card: a.withColumn(ws, c), State: waitNone}
	var said []string
	for _, w := range done {
		fact := a.store.waitFact(ws, c, b, w)
		reply.Done = append(reply.Done, "#"+strconv.Itoa(w.No))
		said = append(said, "Not recorded: "+factFor(ctx, fact.Text))
	}
	holding, later := c.holding(b), c.laterWaits(b)
	switch {
	case len(holding) > 0:
		reply.State = waitingNow
		said = append(said, fmt.Sprintf(textWaits, cardNo(c), numbersOf(holding)))
		if who.Run != "" {
			said = append(said, textStops)
		}
	case who.Run != "" && a.store.parked(ws, c.ID, who.Run):
		reply.State = waitingNow
		said = append(said, textTurnOff)
	case len(later) > 0:
		reply.State = waitRecorded
		said = append(said, fmt.Sprintf(textRecorded, cardNo(c), numbersOf(later), titleOfStep(b, later[0].Step)))
		if who.Run != "" {
			said = append(said, textGoOn)
		}
	case who.Run != "":
		said = append(said, textNoWait)
	}
	reply.Text = strings.Join(said, " ")
	return reply
}

func (a *app) dropWaits(ctx context.Context, ws, cardID string, who waitCaller, asks []waitAsk, why, seen string) (cardWaitReply, error) {
	var gone []CardWait
	var b Board
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, _ func(Request) Request) error {
		if seen != "" && seen != waitsRevision(*c) {
			return errFormChanged
		}
		gone = nil
		var ok bool
		if b, ok = a.store.board(ws, c.Board); !ok {
			return errBoardNotFound
		}
		if err := a.mayRecord(ws, *c, who); err != nil {
			return err
		}
		held := len(c.holding(b)) > 0
		for _, ask := range asks {
			i := slices.IndexFunc(c.After, func(w CardWait) bool { return w.Card == ask.On && w.open() })
			switch {
			case i < 0:
				return errWaitNotThere
			case c.After[i].Epic:
				return a.store.keptByEpic(ws, *c)
			case !who.User && isHuman(c.After[i].By):
				return errWaitOfUser
			}
			end := waitAgent
			if who.User {
				end = waitUser
			}
			c.After[i].End, c.After[i].EndAt, c.After[i].EndBy = end, a.now(), who.By
			gone = append(gone, c.After[i])
		}
		if held && len(c.holding(b)) == 0 {
			return mayEnter(ctx, b, c.Step)
		}
		return nil
	})
	if err != nil {
		return cardWaitReply{}, err
	}
	a.sayWaitsEnd(ctx, ws, c, who.By, markWaitOff, gone, why)
	reply := a.waitReply(ctx, ws, c, b, who, nil)
	reply.Text = fmt.Sprintf(textOff, cardNo(c), numbersOf(gone)) + " " + reply.Text
	a.poke(ws)
	return reply, nil
}

func (a *app) sayWaitsEnd(ctx context.Context, ws string, c Card, by Address, mark string, gone []CardWait, why string) {
	e := Entry{Kind: entryMark, By: by, Step: c.Step, Text: fmt.Sprintf(mark, numbersOf(gone)), Why: why}
	for _, w := range gone {
		e.Cards = append(e.Cards, w.Card)
	}
	if _, err := a.record(ctx, ws, c, []Entry{e}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: write the end of the waits of card #%s: %v\n", cardNo(c), err)
	}
}

func (a *app) startNow(ctx context.Context, ws, cardID string) (any, error) {
	var gone []CardWait
	c, err := a.store.mutateCard(ctx, ws, cardID, func(c *Card) error {
		gone = nil
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		if err := mayEnter(ctx, b, c.Step); err != nil {
			return err
		}
		for i, w := range c.After {
			if !w.open() || !holds(b, w, c.Step) {
				continue
			}
			if w.Epic {
				return a.store.keptByEpic(ws, *c)
			}
			c.After[i].End, c.After[i].EndAt, c.After[i].EndBy = waitUser, a.now(), actorOf(ctx)
			gone = append(gone, w)
		}
		if len(gone) == 0 {
			return errWaitNothing
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.sayWaitsEnd(ctx, ws, c, actorOf(ctx), markWaitStart, gone, "")
	a.poke(ws)
	return a.withColumn(ws, c), nil
}

func (a *app) parkRun(ctx context.Context, ws string, c *Card, b Board, who waitCaller, turn int, put func(Request) Request) (bool, error) {
	if len(c.holding(b)) == 0 {
		return false, nil
	}
	if cl, held := a.store.claim(ws, c.ID); held {
		if cl.Run != who.Run {
			return false, nil
		}
		return true, a.parkStep(ctx, ws, c, cl, turn, put)
	}
	if !c.lands() {
		return false, nil
	}
	run := who.Run
	if run == "" {
		run, _ = a.store.codeRun(ws, *c, b)
		turn = a.exec.Turn(run)
	}
	err := a.store.updatePastLocked(ctx, ws, c.ID, run, func(p *pastRun) { p.Parked, p.Over, p.Turn = true, false, turn })
	if err != nil {
		return false, err
	}
	a.store.endLimitLocked(ctx, ws, c)
	c.Landing.Asked, c.Landing.Over, c.Landing.Waits, c.State = false, false, "", stateQueued
	return true, nil
}

func (a *app) parkStep(ctx context.Context, ws string, c *Card, cl claim, turn int, put func(Request) Request) error {
	past := cl.past()
	past.Turn, past.Parked = turn, true
	if err := a.store.setPastLocked(ctx, ws, c.ID, past); err != nil {
		return err
	}
	if err := a.store.dropClaimLocked(ctx, ws, c.ID); err != nil {
		return err
	}
	a.closeQuestions(ws, c.ID, cl.Run, put, verdictDropped, whyWaitsCard)
	a.store.endLimitLocked(ctx, ws, c)
	c.State, c.Ask, c.Why = stateQueued, "", ""
	return nil
}

func (s *store) parked(ws, card, run string) bool {
	p, ok := s.pastRun(ws, card, run)
	if !ok || !p.Parked {
		return false
	}
	cl, held := s.claim(ws, card)
	return !held || cl.Run != run
}

// keptByEpic refuses to take off a wait of Accept and land: the epic would land without that card.
func (s *store) keptByEpic(ws string, c Card) error {
	e, _ := s.epicOf(ws, c)
	return fmt.Errorf("it waits for the cards of epic #%d; take a card out with Won't do", e.Number)
}

func (s *store) waitFact(ws string, c Card, b Board, w CardWait) waitFact {
	on, ok := s.card(ws, w.Card)
	board, _ := s.board(ws, on.Board)
	at := waitPlace{Repo: board.Repo, Into: landsIn(on, board)}
	own := waitPlace{Repo: b.Repo, Into: landsIn(c, b)}
	if e, in := s.epicOf(ws, c); in && c.landsShared() {
		own.From = e.Epic.target()
	}
	switch {
	case w.Epic:
		fact := factOf(w, on, ok, at, at)
		fact.Bad = false
		return fact
	case ok && on.Epic != nil:
		return epicFact(w, on, s.membersOf(ws, on.ID), at, own)
	case on.landsShared() && at.Into != own.Into:
		if e, in := s.epicOf(ws, on); in {
			on, at = outOfEpic(on, e, s.membersOf(ws, e.ID), at)
		}
	}
	return factOf(w, on, ok, at, own)
}

// waitEnd gives the card that another one waits for and how that wait ended; empty means that it goes on. A card that an open epic will still make is not gone: its line stands for it.
func (s *store) waitEnd(ws, card string) (Card, string) {
	on, ok := s.card(ws, card)
	if !ok {
		if on, ok = s.unmadeCard(ws, card); !ok {
			return Card{}, waitGone
		}
	}
	return on, endOf(on, ok)
}

func (a *app) waitPass(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range a.store.cardsAll(ws, "") {
		turnOpen := a.store.turnOpen(ws, c.ID)
		if closed(c.State) || c.restsOnNothing(turnOpen) {
			continue
		}
		if err := a.endWaits(ctx, ws, c.ID); err != nil {
			errs = append(errs, fmt.Errorf("the waits of card #%s: %w", cardNo(c), err))
		}
		if turnOpen {
			a.askTurn(ws, c.ID)
		}
	}
	return errors.Join(errs...)
}

type endedWaits struct {
	entries []Entry
	// bad is the first wait whose card did not bring its work here, and why says it.
	bad *CardWait
	why string
	// later says that one of them was for a step after this one.
	later bool
}

// endedWaits closes the waits for cards that ended.
func (s *store) endedWaits(ws string, c *Card, b Board) endedWaits {
	var out endedWaits
	for i, w := range c.After {
		_, end := s.waitEnd(ws, w.Card)
		if !w.open() || end == "" {
			continue
		}
		fact := s.waitFact(ws, *c, b, w)
		out.later = out.later || !holds(b, w, c.Step)
		c.After[i].End, c.After[i].EndAt = end, s.now()
		out.entries = append(out.entries, Entry{Kind: entryMark, By: w.By, Step: c.Step, Text: strings.TrimRight(fact.Text, "."), Cards: []string{w.Card}})
		if fact.Bad && out.bad == nil {
			out.bad, out.why = &c.After[i], fact.Text
		}
	}
	return out
}

func (a *app) endWaits(ctx context.Context, ws, cardID string) error {
	var entries []Entry
	var opened *Request
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		entries, opened = nil, nil
		b, _ := a.store.board(ws, c.Board)
		held := len(c.holding(b)) > 0
		over := a.store.endedWaits(ws, c, b)
		bad, badWhy := over.bad, over.why
		entries, held = over.entries, held && !over.later
		if len(entries) == 0 {
			if _, claimed := a.store.claim(ws, c.ID); waitState(b, *c, a.store.turnOpen(ws, c.ID), claimed) == c.State {
				return errNoChange
			}
			return nil
		}
		if bad == nil || !approved(b, *c) || c.Landing.Asked || c.Landing.Commit != "" {
			if held && len(c.holding(b)) == 0 {
				entries[len(entries)-1].Text += keySeparator + markGoesOn
			}
			return nil
		}
		more, again := a.takeYesBack(ws, c, b, *bad, badWhy, put)
		entries, opened = append(entries, more...), again
		return nil
	})
	if err != nil {
		return ignoreNoChange(err)
	}
	if _, err := a.record(ctx, ws, c, entries); err != nil {
		return err
	}
	if opened != nil {
		a.emitGateWaits(ctx, ws, *opened)
	}
	return nil
}

// yesAt is when a person approved the step where the card stands.
func (s *store) yesAt(ws string, c Card) (at time.Time) {
	for _, r := range s.requestsOf(ws, c.ID) {
		if r.Kind == requestGate && r.Step == c.Step && r.Verdict != nil && r.Verdict.Kind == verdictApprove && isHuman(r.Verdict.By) && !r.GivenBack {
			at = r.Verdict.At
		}
	}
	return at
}

func (a *app) takeYesBack(ws string, c *Card, b Board, w CardWait, why string, put func(Request) Request) ([]Entry, *Request) {
	gone := YesGone{Yes: a.store.yesAt(ws, *c), At: a.now(), From: c.Step, Card: w.Card, No: w.No, Why: why}
	code, ok := lastCodeStep(b)
	if !ok {
		c.YesGone = &gone
		r := a.returnToUser(ws, c, b, "", a.now(), put)
		return []Entry{{Kind: entryMark, By: w.By, Step: c.Step, Text: fmt.Sprintf(whyBackAfter, why, w.No), Cards: []string{w.Card}}}, &r
	}
	gone.To = code.ID
	c.tellAt(b, code.ID)
	entries := backTo(c, b, code.ID, w.By)
	c.YesGone = &gone
	for i := range entries {
		entries[i].Why, entries[i].Cards = fmt.Sprintf(whyBackAfter, why, w.No), []string{w.Card}
	}
	return entries, nil
}

func (a *app) askTurn(ws, card string) {
	c, ok := a.store.card(ws, card)
	if !ok || c.State != stateWaitsForCard {
		return
	}
	b, _ := a.store.board(ws, c.Board)
	i := slices.IndexFunc(a.store.pastRuns(ws, card), pastRun.turnOpen)
	if i < 0 || len(c.holding(b)) > 0 {
		return
	}
	run := a.store.pastRuns(ws, card)[i].Run
	if slices.ContainsFunc(a.store.wakeList(ws), func(w heldWake) bool { return w.Card == card && w.Run == run && w.Sent != nil }) {
		return
	}
	a.pl.mu.Lock()
	at, asked := a.pl.turns[run]
	due := !asked || a.now().Sub(at) >= turnAgain
	if due {
		a.pl.turns[run] = a.now()
	}
	a.pl.mu.Unlock()
	if !due {
		return
	}
	a.launchAsync(ws, turnKey+run, func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, turnTimeout)
		defer cancel()
		over, err := a.exec.TurnOver(ctx, run)
		if err != nil || !over {
			return err
		}
		return a.turnIsOver(ctx, ws, card, run)
	}, func(error, int) {})
}

func (a *app) turnIsOver(ctx context.Context, ws, card, run string) error {
	err := a.store.updatePast(ctx, ws, card, run, func(p *pastRun) { p.Over = p.Parked })
	a.poke(ws)
	return err
}

func (s *store) rests(ws, card, run string) bool {
	p, _ := s.pastRun(ws, card, run)
	return s.parked(ws, card, run) && !p.turnOpen()
}

func (a *app) parkedTurn(ctx context.Context, ev ExecEvent) bool {
	if !a.store.parked(ev.Workspace, ev.Card, ev.Run) {
		return false
	}
	p, _ := a.store.pastRun(ev.Workspace, ev.Card, ev.Run)
	asks := ev.Kind == execAsks && ev.Request == "" && ev.Doc == nil && ev.Turn > p.Turn
	switch {
	case asks, ev.Kind == execQuiet, ev.Kind == execIdle, ev.Kind == execLandRefused:
	case ev.Kind == execFailed && ev.Text != landClosedText:
	default:
		return false
	}
	if s, ok := a.exec.CardSession(ev.Card); ok && s.Run == ev.Run && s.Limit.After(a.now()) {
		return asks
	}
	if err := a.turnIsOver(ctx, ev.Workspace, ev.Card, ev.Run); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the end of the turn of run %s: %v\n", ev.Run, err)
	}
	return asks
}

func (a *app) parkEnded(ctx context.Context, ws string, ev ExecEvent) bool {
	_, _, err := a.store.mutateGate(ctx, ws, ev.Card, func(c *Card, put func(Request) Request) error {
		b, _ := a.store.board(ws, c.Board)
		cl, held := a.store.claim(ws, c.ID)
		if !held || cl.Run != ev.Run || len(c.holding(b)) == 0 {
			return errNoChange
		}
		if err := a.parkStep(ctx, ws, c, cl, 0, put); err != nil {
			return err
		}
		return a.store.updatePastLocked(ctx, ws, c.ID, cl.Run, func(p *pastRun) { p.Ended = true })
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: park run %s that ended: %v\n", ev.Run, err)
	}
	return err == nil
}

func (s *store) parkedStep(ws, card string) error {
	c, _ := s.card(ws, card)
	b, _ := s.board(ws, c.Board)
	return waitsOpen(c, b)
}

func waitsOpen(c Card, b Board) error {
	if holding := c.holding(b); len(holding) > 0 {
		return fmt.Errorf("card #%s waits for %s: end your turn. Clubmate prompts you in this session when it goes on", cardNo(c), numbersOf(holding))
	}
	return errors.New("the step goes on when this turn ends: end your turn. Clubmate prompts you in this session")
}

func (a *app) unpark(ctx context.Context, ws, card, run string) error {
	if p, ok := a.store.pastRun(ws, card, run); !ok || !p.Parked {
		return nil
	}
	if err := a.exec.Reopen(ctx, run); err != nil {
		return fmt.Errorf("reopen the session that waited: %w", err)
	}
	a.forgetOpening(run)
	return a.store.updatePast(ctx, ws, card, run, func(p *pastRun) {
		p.Parked, p.Over, p.Ended, p.Woken, p.Turn = false, false, false, false, 0
	})
}

func (a *app) unparkLanding(ctx context.Context, ws, card, run string) error {
	err := a.unpark(ctx, ws, card, run)
	if err == nil || !errors.Is(err, errUnknownRun) && !a.opensLong(run) {
		return err
	}
	a.forgetOpening(run)
	return errors.Join(errUnknownRun, a.store.updatePast(ctx, ws, card, run, (*pastRun).giveUp))
}

func (a *app) opensLong(run string) bool {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	first, ok := a.pl.opening[run]
	if !ok {
		a.pl.opening[run] = a.now()
	}
	return ok && a.now().Sub(first) >= reopenTime
}

func (a *app) forgetOpening(run string) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	delete(a.pl.opening, run)
	delete(a.pl.turns, run)
}

func (a *app) startFresh(ctx context.Context, ws string, old claim) {
	_, err := a.store.mutateCard(ctx, ws, old.Card, func(c *Card) error {
		cl, held := a.store.claim(ws, c.ID)
		if !held || cl.Run != old.Run {
			return errNoChange
		}
		if err := a.store.updatePastLocked(ctx, ws, c.ID, cl.Run, (*pastRun).giveUp); err != nil {
			return err
		}
		cl.Run, cl.At, cl.Reuse, cl.BoardTexts, cl.Fails = id.New("fs"), a.now(), false, false, 0
		return a.store.setClaimLocked(ctx, ws, cl)
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: start a new run for card %s that waited: %v\n", old.Card, err)
	}
	a.forgetOpening(old.Run)
}

func (s *store) toldWaits(ctx context.Context, ws, card, run string) {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		b, _ := s.board(ws, c.Board)
		if !c.tellWaits(b, run) {
			return errNoChange
		}
		return nil
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: note what run %s was told: %v\n", run, err)
	}
}

func (c *Card) tellWaits(b Board, run string) bool {
	told := false
	for i, w := range c.After {
		if w.news(b, c.Step, "") {
			c.After[i].Told, told = run, true
		}
	}
	return told
}

func (w CardWait) news(b Board, step, run string) bool {
	return !w.open() && w.End != waitAgent && (w.Told == "" || w.Told == run) && holds(b, w, step)
}

func (s *store) waitFacts(ws string, c Card, b Board, run string) string {
	var facts []waitFact
	ofEpic := false
	for _, w := range c.After {
		switch {
		case !w.news(b, c.Step, run):
		case w.Epic:
			ofEpic = true
		default:
			facts = append(facts, s.waitFact(ws, c, b, w))
		}
	}
	if e, ok := s.epicOf(ws, c); ok && ofEpic {
		// The cards of the epic and not the waits: a card can join and close before a wait for it is written.
		members := slices.DeleteFunc(s.membersOf(ws, e.ID), func(m Card) bool { return m.ID == c.ID })
		facts = append([]waitFact{acceptFact(e.Epic.Branch, members)}, facts...)
	}
	return factsPrompt(facts)
}

func (p *pastRun) giveUp() { p.Parked, p.Over, p.Ended = false, false, true }

func (p pastRun) mayGoOn() bool { return !p.Ended || p.Parked }

func (p pastRun) turnOpen() bool { return p.Parked && !p.Over && !p.Ended }

func (s *store) turnOpen(ws, card string) bool {
	return slices.ContainsFunc(s.pastRuns(ws, card), pastRun.turnOpen)
}

func (s *store) parkedRun(ws, card, step string) (pastRun, bool) {
	for _, p := range slices.Backward(s.stepRuns(ws, card)) {
		if p.Parked && p.Step == step {
			return p, true
		}
	}
	return pastRun{}, false
}

func (s *store) settleWaitLocked(ctx context.Context, ws string, c *Card, at time.Time) {
	turnOpen := s.turnOpen(ws, c.ID)
	if c.restsOnNothing(turnOpen) {
		return
	}
	b, _ := s.board(ws, c.Board)
	_, claimed := s.claim(ws, c.ID)
	next := waitState(b, *c, turnOpen, claimed)
	if next == c.State {
		return
	}
	if c.State == stateWaitsForLimit {
		s.standEndLocked(ctx, ws, c.ID, at)
		c.LimitBack = nil
	}
	if c.State = next; next == stateWaitsForCard {
		c.noWait()
	}
}

func (s *store) forgetParkedLocked(ctx context.Context, ws, card, step string) error {
	for _, p := range s.stepRuns(ws, card) {
		if !p.Parked || p.Step != step {
			continue
		}
		if err := s.updatePastLocked(ctx, ws, card, p.Run, func(p *pastRun) { p.Parked, p.Over = false, false }); err != nil {
			return err
		}
	}
	return nil
}
