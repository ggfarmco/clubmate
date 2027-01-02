package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	markJoined     = "added to epic #%d"
	markEpicAdded  = "added #%s"
	postEpicAdded  = "Added #%s. %s"
	whyJoined      = "#%s joined the epic"
	whyOpenAgain   = "#%s is open again"
	markAcceptHeld = "%s, so this card waits for it and checks the whole again"
	markCheckHeld  = "%s, so the end check stopped; it starts again when the cards are closed"

	textHeldPark = "#%s waits for #%s now. " + textStops
	textHeldBack = "#%s waits for #%s now and goes back. This step is over: end your turn now and do not call factory_step_done or git_land."

	stopAgain = time.Second
	stopTries = 30
)

var (
	errJoinNoEpic  = errors.New("invalid_params: epic is required with card: name the epic that gets it")
	errJoinTalk    = errors.New("this branch is the shared branch of an open epic: add the card without the talk, or pick another branch")
	errJoinOne     = errors.New("invalid_params: an existing card keeps its words, its branch and its waits: leave title, text, base and after out")
	errJoinWhyLong = fmt.Errorf("invalid_params: why is longer than %d characters", maxTitle*2)
	errEpicMove    = errors.New("an epic has no step; move its cards")
)

// joinAsk is a call that adds a card to an epic.
type joinAsk struct {
	By  Address
	Why string
	// Agent says that no person adds the card, and Run is the run of the session that does.
	Agent bool
	Run   string
}

// heldBack is what a card that came into an epic did to its Accept and land, or to the epic's own check. The caller stores its card and then gives this to letGo.
type heldBack struct {
	Card    Card
	Entries []Entry
	// Stop is the run to stop. A session that adds the card itself ends its turn by itself, and Own tells it so.
	Stop, Own string
	// Epic got a card, and Said tells its thread.
	Epic Card
	Said []Entry
}

// stored leaves out what the thread of the epic tells when the card was not written.
func (h heldBack) stored(err error) heldBack {
	if err != nil {
		h.Epic, h.Said = Card{}, nil
	}
	return h
}

// joinEpic adds a card to an epic: a new one, or the existing one that the call names.
func (a *app) joinEpic(ctx context.Context, cmd pluginsdk.CommandRun, args cardAddArgs) (any, error) {
	by, automation, err := origin(ctx, cmd, args)
	if err != nil {
		return nil, err
	}
	ask := joinAsk{By: by, Why: strings.TrimSpace(args.Why), Agent: automation}
	switch {
	case args.talk:
		return nil, errJoinTalk
	case args.Epic == "":
		return nil, errJoinNoEpic
	case len([]rune(ask.Why)) > maxTitle*2:
		return nil, errJoinWhyLong
	case args.Card != "" && (args.Title != "" || args.Text != "" || args.Base != "" || len(args.After) > 0):
		return nil, errJoinOne
	}
	ws := cmd.WorkspaceID
	e, err := a.store.findSeen(ctx, ws, args.Epic)
	if err != nil {
		return nil, err
	}
	if err := a.store.mayWrite(ctx, ws); err != nil {
		return nil, err
	}
	ask.Run, _ = a.runOfCaller(ctx, cmd)
	if args.Card != "" {
		return a.joinCard(ctx, cmd, args, e.ID, ask)
	}
	title, err := args.titled()
	if err != nil {
		return nil, err
	}
	made := madeBy(cardIDPrefix, cmd)
	if c, ok := a.store.card(ws, made); ok {
		return c, nil
	}
	who := waitCaller{By: by, User: isHuman(by)}
	asks, err := a.store.afterAsks(ctx, ws, args.After, who)
	if err != nil {
		return nil, err
	}
	c := args.card(ctx, title, by)
	c.ID = cmp.Or(made, id.New(cardIDPrefix))
	if c.From == "" && cmd.Via == "" && cmd.Caller != "" {
		c.From = a.titles.sessionTitle(ctx, ws, cmd.Caller)
	}
	c, held, done, err := a.addMember(ctx, ws, e.ID, c, ask, asks)
	a.letGo(ctx, ws, held)
	if err != nil {
		return nil, err
	}
	said := []string{held.Own}
	if len(asks) > 0 {
		b, _ := a.store.board(ws, c.Board)
		a.tellWaits(ctx, ws, c, b, by, c.After)
		said = append([]string{a.waitReply(ctx, ws, c, b, who, done).Text}, said...)
	}
	a.poke(ws)
	return joinReply(c, said, done), nil
}

func joinReply(c Card, said []string, done []CardWait) any {
	text := strings.TrimSpace(strings.Join(said, " "))
	if text == "" {
		return c
	}
	out := cardAdded{Card: c, Text: text}
	for _, w := range done {
		out.Done = append(out.Done, fmt.Sprintf("#%d", w.No))
	}
	return out
}

// addMember stores a new card of the epic. Accept and land, or the epic's check, goes back before it, so a failure between the two writes only makes that work start again.
func (a *app) addMember(ctx context.Context, ws, epic string, c Card, ask joinAsk, asks []waitAsk) (_ Card, held heldBack, done []CardWait, err error) {
	defer a.store.lock(ws)()
	no := func(err error) (Card, heldBack, []CardWait, error) { return Card{}, held, nil, err }
	if c, ok := a.store.card(ws, c.ID); ok {
		return c, held, nil, nil
	}
	b, ok := a.store.board(ws, c.Board)
	switch {
	case !ok:
		return no(errBoardNotFound)
	case len(b.Steps) == 0:
		return no(errNoSteps)
	}
	if err := mayEnter(ctx, b, b.Steps[0].ID); err != nil {
		return no(err)
	}
	c.Step, c.BoardVersion, c.Since = b.Steps[0].ID, b.Version, a.now()
	if done, err = a.store.recordAfter(ws, &c, b, waitCaller{By: ask.By, User: isHuman(ask.By)}, asks); err != nil {
		return no(err)
	}
	e, err := a.store.enterLocked(ctx, ws, epic, &c, ask)
	if err != nil {
		return no(err)
	}
	c.Priority = e.Priority
	day, taken := a.now().Format(time.DateOnly), 0
	if ask.Agent {
		if taken, err = a.store.automationLeft(ctx, ws, b, day); err != nil {
			return no(err)
		}
	}
	if c.Number, err = a.store.reserveNumbersLocked(ctx, ws, 1); err != nil {
		return no(err)
	}
	if held, err = a.holdAccept(ctx, ws, c, fmt.Sprintf(whyJoined, cardNo(c)), ask); err != nil {
		return no(err)
	}
	if c, err = a.store.putNewLocked(ctx, ws, c); err != nil {
		return no(err)
	}
	held.Epic, held.Said = e, joinedSaid(c, ask)
	if ask.Agent {
		a.store.countAutomation(ctx, ws, b.ID, day, taken+1)
	}
	return c, held, done, nil
}

// joinCard puts a card that exists into the epic. Its work, its session and its waits stay.
func (a *app) joinCard(ctx context.Context, cmd pluginsdk.CommandRun, args cardAddArgs, epic string, ask joinAsk) (any, error) {
	ws, act := cmd.WorkspaceID, actOf(cmd)
	c, err := a.store.findSeen(ctx, ws, args.Card)
	if err != nil {
		return nil, err
	}
	card := c.ID
	if c, _, ok, err := a.repeated(ctx, ws, card, act); ok {
		return c, err
	}
	var held heldBack
	var entries []Entry
	c, err = a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.acts.state(act) != "" {
			return errActTwice
		}
		var err error
		if held, entries, err = a.comesIn(ctx, ws, c, epic, ask); err != nil {
			return err
		}
		c.acts, entries = c.acts.start(act, entries, a.now())
		return nil
	})
	a.letGo(ctx, ws, held.stored(err))
	if errors.Is(err, errActTwice) {
		c, _, _, err := a.repeated(ctx, ws, card, act)
		return c, err
	}
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, c, entries); err != nil {
		return nil, err
	}
	a.actDone(ctx, ws, card, act)
	a.poke(ws)
	return joinReply(c, []string{held.Own}, nil), nil
}

// comesIn puts a stored card into the epic and holds its Accept and land, or does nothing with no epic. It runs under the lock, and the caller stores the card.
func (a *app) comesIn(ctx context.Context, ws string, c *Card, epic string, ask joinAsk) (held heldBack, entries []Entry, err error) {
	if epic == "" {
		return held, nil, nil
	}
	e, err := a.store.enterLocked(ctx, ws, epic, c, ask)
	if err != nil {
		return held, nil, err
	}
	if b, ok := a.store.board(ws, c.Board); ok {
		unstick(c, b)
	}
	if held, err = a.holdAccept(ctx, ws, *c, fmt.Sprintf(whyJoined, cardNo(*c)), ask); err != nil {
		return held, nil, err
	}
	held.Epic, held.Said = e, joinedSaid(*c, ask)
	return held, []Entry{{Kind: entryMark, By: ask.By, Step: c.Step, Text: fmt.Sprintf(markJoined, e.Number), Why: ask.Why, Cards: []string{e.ID}}}, nil
}

// takesCards says why no card can come into the epic now, whatever card it is. The command and the sheet Add card both ask it.
func (s *store) takesCards(ws string, e Card) error {
	if err := epicTakes(e); err != nil {
		return err
	}
	lead, ok := s.leadOf(ws, e)
	if !ok {
		return nil
	}
	b, _ := s.board(ws, e.Board)
	_, err := s.acceptMoveOf(ws, b, lead)
	return err
}

// enterLocked checks that the card can join the epic now and makes it a card of it. Nothing is stored here.
func (s *store) enterLocked(ctx context.Context, ws, epic string, c *Card, ask joinAsk) (Card, error) {
	e, ok := s.card(ws, epic)
	if !ok {
		return Card{}, errCardNotFound
	}
	if err := mayChange(ctx, e.Board, contract.RightBoardAct); err != nil {
		return Card{}, err
	}
	if err := s.takesCards(ws, e); err != nil {
		return Card{}, byBase(e, *c, err)
	}
	if err := checkJoin(e, *c, s.joinFacts(ws, s.cardsAll(ws, ""), e, *c, ask)); err != nil {
		return Card{}, byBase(e, *c, err)
	}
	b, _ := s.board(ws, e.Board)
	if err := b.takesAutomation(); ask.Agent && err != nil && !(errors.Is(err, errAutomationOff) && s.runOfEpic(ws, e.ID, ask.Run)) {
		return Card{}, byBase(e, *c, err)
	}
	enterEpic(c, e, InEpic{Why: ask.Why, By: ask.By, At: s.now()})
	if !c.landsShared() {
		c.Conditions = keepLabels(b.Risk, e.Conditions, c.Conditions)
	}
	return e, nil
}

// byBase tells a caller who only named a branch why the card joins an epic.
func byBase(e, c Card, err error) error {
	if e.Epic == nil || c.Base == "" || c.Base != e.Epic.Branch {
		return err
	}
	return elsewhere{text: fmt.Sprintf("%s is the shared branch of epic #%d, so the card joins it: %v", c.Base, e.Number, err), plain: withoutBranches(err).Error(), cause: err}
}

// joinFacts reads what checkJoin needs. All are the cards of the workspace; a card that is not stored yet is not in them.
func (s *store) joinFacts(ws string, all []Card, e, c Card, ask joinAsk) joinFacts {
	b, _ := s.board(ws, c.Board)
	f := joinFacts{Agent: ask.Agent, Why: ask.Why, From: landsIn(c, b), Ring: joinRing(all, e, c, !ask.Agent)}
	_, f.Claimed = s.claim(ws, c.ID)
	if in, ok := s.epicOf(ws, c); ok {
		f.In = in.Number
	}
	f.Listed = slices.ContainsFunc(s.requestsOf(ws, c.ID), func(r Request) bool { return r.Verdict == nil && r.Cut != nil })
	return f
}

// joinRing refuses a card that waits for the epic or for its Accept and land: these two wait for the card from now on.
func joinRing(all []Card, epic, c Card, user bool) error {
	known := map[string]Card{}
	for _, x := range all {
		known[x.ID] = x
	}
	if _, ok := known[c.ID]; !ok {
		all, known[c.ID] = append(slices.Clone(all), c), c
	}
	for _, x := range all {
		if x.ID != epic.ID && (!x.accepts() || x.InEpic.ID != epic.ID) {
			continue
		}
		path := ringOf(all, x.ID, c.ID)
		if path == nil {
			continue
		}
		ring := waitRing{user: user}
		for _, id := range path {
			ring.path = append(ring.path, known[id])
		}
		return ring
	}
	return nil
}

// runOfEpic says that the run works, or worked, on the epic or on one of its cards.
func (s *store) runOfEpic(ws, epic, run string) bool {
	if run == "" {
		return false
	}
	ids := []string{epic}
	for _, c := range s.membersOf(ws, epic) {
		ids = append(ids, c.ID)
	}
	return slices.ContainsFunc(ids, func(card string) bool { _, ok := s.cardRun(ws, card, run); return ok })
}

// joins says that the call adds a card to an epic. A new card that starts from the shared branch of an open epic belongs to that epic.
func (s *store) joins(ws string, args *cardAddArgs) bool {
	if args.Epic != "" || args.Card != "" {
		return true
	}
	e, ok := s.epicOnBranch(ws, args.Board, strings.TrimSpace(args.Base))
	args.Epic = e.ID
	return ok
}

// joinsByBase gives the epic that a card joins because its base changed to the shared branch. Mark is empty when the base did not change.
func (s *store) joinsByBase(ws string, c Card, mark string) string {
	if mark == "" {
		return ""
	}
	e, _ := s.epicOnBranch(ws, c.Board, c.Base)
	return e.ID
}

// epicOnBranch gives the open epic of this shared branch. The epic can be on another board of the same repository, and then the card can not join it.
func (s *store) epicOnBranch(ws, board, branch string) (Card, bool) {
	at, _ := s.board(ws, board)
	list := s.cardsWhere(ws, func(c Card) bool {
		if branch == "" || c.Epic == nil || c.Epic.Branch != branch || epicTakes(c) != nil {
			return false
		}
		b, ok := s.board(ws, c.Board)
		return ok && b.Repo == at.Repo
	})
	if len(list) == 0 {
		return Card{}, false
	}
	return list[0], true
}

// leadOf gives the card that brings the epic to its end: Accept and land, or with no shared branch the epic itself.
func (s *store) leadOf(ws string, e Card) (Card, bool) {
	if e.Epic.Lands != landsBranch {
		return e, true
	}
	return acceptOf(s.membersOf(ws, e.ID))
}

// acceptMoveOf reads the facts of Accept and land and says what a card that comes in does to it.
func (s *store) acceptMoveOf(ws string, b Board, accept Card) (acceptAct, error) {
	if accept.Epic != nil {
		return acceptBack, nil
	}
	code, _ := developerStep(b)
	f := acceptFacts{Card: accept, Code: code.ID}
	_, f.Claimed = s.claim(ws, accept.ID)
	f.Ran = s.acceptRan(ws, accept)
	return acceptMove(f)
}

func (s *store) acceptRan(ws string, accept Card) bool {
	_, held := s.claim(ws, accept.ID)
	return held || closed(accept.State) || len(s.stepRuns(ws, accept.ID)) > 0
}

// acceptStarted says that the card is in a shared branch that Accept and land took into its own branch already.
func (s *store) acceptStarted(ws string, c Card) bool {
	e, ok := s.epicOf(ws, c)
	if !ok {
		return false
	}
	lead, ok := s.leadOf(ws, e)
	if !ok || lead.InEpic == nil {
		return false
	}
	b, _ := s.board(ws, lead.Board)
	code, _ := developerStep(b)
	return lead.Step != code.ID || s.acceptRan(ws, lead)
}

// heldWork is the work that a card which comes in finds on Accept and land, or on the epic itself.
type heldWork struct {
	claim
	// Lands is the run of the adding session when it has no claim any more, since it lands the card.
	Lands string
	Turn  int
	// Card came in, and Mark tells the other card so.
	Card Card
	Mark Entry
}

// holdAccept makes Accept and land of the card's epic wait for this card, which is new in the epic or open again, and stops the epic's own check. It runs under the lock of the workspace, before the card is stored. Why says what happened to the card; with no why nothing did.
func (a *app) holdAccept(ctx context.Context, ws string, c Card, why string, ask joinAsk) (heldBack, error) {
	if why == "" {
		return heldBack{}, nil
	}
	lead, ok, err := a.store.heldLead(ws, c)
	if err != nil || !ok {
		return heldBack{}, err
	}
	w := heldWork{Card: c, Mark: Entry{Kind: entryMark, By: cmp.Or(ask.By, userLocal), Step: lead.Step, Text: fmt.Sprintf(markAcceptHeld, why), Cards: []string{c.ID}}}
	if lead.Epic != nil {
		w.Mark.Text = fmt.Sprintf(markCheckHeld, why)
	}
	w.claim, _ = a.store.claim(ws, lead.ID)
	if w.Run == "" && ask.Run != "" && a.landsBy(lead, ask.Run) {
		w.Lands = ask.Run
	}
	if run := cmp.Or(w.Run, w.Lands); run != "" {
		w.Turn = a.exec.Turn(run)
	}
	var held heldBack
	parked := w.Lands != ""
	held.Card, _, err = a.store.mutateGateLocked(ctx, ws, lead.ID, func(l *Card, put func(Request) Request) error {
		b, ok := a.store.board(ws, l.Board)
		if !ok {
			return errBoardNotFound
		}
		act, err := a.store.acceptMoveOf(ws, b, *l)
		switch {
		case err != nil:
			return err
		case act == acceptPark:
			parked, held.Entries = true, []Entry{w.Mark}
			err = a.parkStep(ctx, ws, l, w.claim, w.Turn, put)
		case act == acceptBack:
			held.Entries, err = a.store.takeBackLocked(ctx, ws, l, b, w, put)
		}
		if l.Epic == nil {
			l.keepAcceptWaits(withCard(a.store.membersOf(ws, l.InEpic.ID), c), a.now())
		}
		return err
	})
	if err != nil {
		return heldBack{}, err
	}
	switch run := cmp.Or(w.Run, w.Lands); {
	case run == "" || run != ask.Run:
		held.Stop = w.Run
	case parked:
		held.Own = fmt.Sprintf(textHeldPark, cardNo(held.Card), cardNo(c))
	default:
		held.Own = fmt.Sprintf(textHeldBack, cardNo(held.Card), cardNo(c))
	}
	return held, nil
}

// heldLead gives the card that must wait for this one, when the epic of this one has such a card.
func (s *store) heldLead(ws string, c Card) (Card, bool, error) {
	e, ok := s.epicOf(ws, c)
	if !ok {
		return Card{}, false, nil
	}
	if err := epicTakes(e); err != nil {
		return Card{}, false, err
	}
	lead, ok := s.leadOf(ws, e)
	return lead, ok && lead.ID != c.ID && lead.State != stateEpic, nil
}

// takeBackLocked ends the work of Accept and land after its code step, or the epic's own check: the run, its questions, the open gate and a yes count no more.
func (s *store) takeBackLocked(ctx context.Context, ws string, l *Card, b Board, w heldWork, put func(Request) Request) ([]Entry, error) {
	if err := s.endWorkLocked(ctx, ws, l.ID, w); err != nil {
		return nil, err
	}
	s.dropGates(ws, *l, put, s.now(), w.Mark.Text)
	s.endLimitLocked(ctx, ws, l)
	if l.Epic != nil {
		backToEpic(l)
		l.Epic.Result = ""
		return []Entry{w.Mark}, nil
	}
	code, ok := developerStep(b)
	if !ok {
		return nil, errNoCodeStep
	}
	if approved(b, *l) {
		l.YesGone = &YesGone{Yes: s.yesAt(ws, *l), At: s.now(), From: l.Step, To: code.ID, Card: w.Card.ID, No: w.Card.Number, Why: capital(w.Mark.Text) + ".", Joined: true}
	}
	entries := backTo(l, b, code.ID, w.Mark.By)
	l.Why = ""
	if len(entries) == 0 {
		return []Entry{w.Mark}, nil
	}
	for i := range entries {
		entries[i].Why, entries[i].Cards = w.Mark.Text, w.Mark.Cards
	}
	return entries, nil
}

// endWorkLocked takes the claim off. The session that lands the card keeps its run until the end of its turn, as when it records a wait itself.
func (s *store) endWorkLocked(ctx context.Context, ws, card string, w heldWork) error {
	if w.Lands != "" {
		return s.updatePastLocked(ctx, ws, card, w.Lands, func(p *pastRun) { p.Parked, p.Over, p.Turn = true, false, w.Turn })
	}
	if w.Run == "" {
		return nil
	}
	past := w.past()
	past.Turn = w.Turn
	if err := s.setPastLocked(ctx, ws, card, past); err != nil {
		return err
	}
	return s.dropClaimLocked(ctx, ws, card)
}

// withCard gives the cards of an epic with this one as it is going to be stored.
func withCard(cards []Card, c Card) []Card {
	return append(slices.DeleteFunc(cards, func(x Card) bool { return x.ID == c.ID }), c)
}

// letGo does what holdAccept could not do under the lock: it tells the cards, ends an opening of a pull request and stops the run.
func (a *app) letGo(ctx context.Context, ws string, h heldBack) {
	tell := func(c Card, entries []Entry) {
		if _, err := a.record(ctx, ws, c, entries); err != nil {
			fmt.Fprintf(os.Stderr, "factory: tell card #%s about a card of its epic: %v\n", cardNo(c), err)
		}
	}
	tell(h.Epic, h.Said)
	if h.Card.ID == "" {
		return
	}
	tell(h.Card, h.Entries)
	a.closeAsks(ctx, ws, h.Card.ID)
	a.stopTakenBack(ws)
	if h.Stop == "" || a.pl == nil {
		return
	}
	a.pl.wg.Go(func() {
		untilDone(a.pl.bg, func() bool {
			if cl, _ := a.store.claim(ws, h.Card.ID); cl.Run == h.Stop {
				return true
			}
			// A session that starts now can not be stopped yet.
			if a.isStarting(h.Stop) {
				return false
			}
			if err := a.stopRun(a.pl.bg, ws, h.Card.ID, h.Stop); err != nil {
				fmt.Fprintf(os.Stderr, "factory: card #%s waits and its session goes on: %v\n", cardNo(h.Card), err)
				return false
			}
			a.poke(ws)
			return true
		})
	})
}

func untilDone(ctx context.Context, try func() bool) {
	for range stopTries {
		if ctx.Err() != nil || try() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(stopAgain):
		}
	}
}

// joinedSaid tells the epic who added the card and why.
func joinedSaid(c Card, ask joinAsk) []Entry {
	said := Entry{Kind: entryMark, By: ask.By, Text: fmt.Sprintf(markEpicAdded, cardNo(c)), Cards: []string{c.ID}}
	if ask.Why != "" {
		said.Kind, said.Text, said.Run = entryPost, fmt.Sprintf(postEpicAdded, cardNo(c), ask.Why), ask.Run
	}
	return []Entry{said}
}

// draftsWay tells the Analyst of a draft how its work gets into the epic.
func draftsWay(err error) error {
	if !errors.Is(err, errJoinDraft) {
		return err
	}
	return fmt.Errorf("%w. Or add the work as a new card with factory_card_add {epic, why}, then end this draft with factory_step_done {close}", err)
}
