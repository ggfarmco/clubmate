package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/id"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/coalesce"
)

const (
	pullTick      = 30 * time.Second
	startTimeout  = 3 * time.Minute
	maxStartFails = 3
	maxTries      = 2

	whyNoResult = "the step ended without a step result"
	whyFailed   = "the step's session failed: "
	whyRunEnded = "the session ended"
	whyNoAsk    = "the session asks nothing"
	whyNoStart  = "the step did not start: "
	askYourStep = "the %s step is yours: do it, then move the card"
	askToStart  = "a person brought this card: move it to start the work"

	waitsForSignIn = "waits for a sign-in to %s"

	waitsForBranches = "Clubmate could not read the branches of the repository"

	waitsForBase = "waits for the network: a new card starts from the newest code on origin"
)

const everyTurnTalks = -1

var (
	errNoChange  = errors.New("no change")
	errBaseMoved = errors.New("the branch that the card lands in changed")
)

type claim struct {
	Card    string    `json:"card"`
	Step    string    `json:"step"`
	Agent   Address   `json:"agent"`
	Run     string    `json:"run"`
	At      time.Time `json:"at"`
	Tries   int       `json:"tries"`
	Reuse   bool      `json:"reuse,omitempty"`
	Started bool      `json:"started,omitempty"`
	Fails   int       `json:"fails,omitempty"`
	Runtime string    `json:"runtime,omitempty"`
	Model   string    `json:"model,omitempty"`
	Effort  string    `json:"effort,omitempty"`
	Moved   bool      `json:"moved,omitempty"`
	Moving  bool      `json:"moving,omitempty"`

	MoveRuntime string `json:"moveRuntime,omitempty"`
	MoveModel   string `json:"moveModel,omitempty"`
	MoveEffort  string `json:"moveEffort,omitempty"`

	Handing *handingMark `json:"handing,omitempty"`
	// Session is the one that the run was handed to. Empty is the session that the run started.
	Session string `json:"session,omitempty"`

	BoardTexts bool `json:"boardTexts,omitempty"`
}

// handingMark says that the session of the claim is being handed off to the agent that the user picked.
type handingMark struct {
	Request string    `json:"request"`
	Runtime string    `json:"runtime,omitempty"`
	Model   string    `json:"model,omitempty"`
	Effort  string    `json:"effort,omitempty"`
	At      time.Time `json:"at"`
}

type pastRun struct {
	Run     string  `json:"run"`
	Step    string  `json:"step"`
	Agent   Address `json:"agent"`
	Ended   bool    `json:"ended,omitempty"`
	Runtime string  `json:"runtime,omitempty"`
	Model   string  `json:"model,omitempty"`
	Seat    string  `json:"seat,omitempty"`
	Woken   bool    `json:"woken,omitempty"`
	Turn    int     `json:"turn,omitempty"`
	Parked  bool    `json:"parked,omitempty"`
	Over    bool    `json:"over,omitempty"`

	BoardTexts bool `json:"boardTexts,omitempty"`
}

func (cl claim) past() pastRun {
	return pastRun{Run: cl.Run, Step: cl.Step, Agent: cl.Agent, Runtime: cl.Runtime, Model: cl.Model, BoardTexts: cl.BoardTexts}
}

type puller struct {
	bg     context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	mu        sync.Mutex
	poked     map[string]bool
	starting  map[string]bool
	failed    map[string]time.Time
	unread    map[string]pause
	sent      map[sentKey]string
	dots      map[string]int
	turns     map[string]time.Time
	opening   map[string]time.Time
	answering map[string]bool
	fails     map[string]int
	synced    map[string]syncState
	epoch     int64
	seq       int64
	dossiers  coalesce.Keyed
	files     coalesce.Keyed
}

func (a *app) startWork() {
	bg, cancel := context.WithCancel(ownContext("the engine of the boards starts agents by the rules of a board"))
	a.ui = newScreenUI()
	a.notes = newNoteCache()
	a.spends = spendReads()
	a.prs = newPRs()
	a.reviews = newReviewReads()
	a.pl = &puller{
		bg:       bg,
		cancel:   cancel,
		wake:     make(chan struct{}, 1),
		poked:    map[string]bool{},
		starting: map[string]bool{},
		failed:   map[string]time.Time{},
		unread:   map[string]pause{},
		sent:     map[sentKey]string{},
		dots:     map[string]int{},
		turns:    map[string]time.Time{},
		opening:  map[string]time.Time{},

		answering: map[string]bool{},
		fails:     map[string]int{},
		synced:    map[string]syncState{},
		epoch:     time.Now().UnixNano(),
	}
}

func (a *app) startLoop() {
	a.startScreens()
	a.startRefs()
	a.pl.wg.Add(3)
	go a.loop()
	go a.prLoop()
	go a.spendLoop()
}

func (a *app) stopWork() {
	if a.pl == nil {
		return
	}
	a.pl.cancel()
	a.pl.wg.Wait()
	a.pl.dossiers.Wait()
	a.pl.files.Wait()
	a.reviews.jobs.Wait()
}

func (a *app) poke(ws string) {
	a.pokeWith(ws, false)
}

func (a *app) pokeSettle(ws string) {
	a.pokeWith(ws, true)
}

func (a *app) pokeWith(ws string, settle bool) {
	if a.pl == nil || ws == "" {
		return
	}
	a.pl.mu.Lock()
	a.pl.poked[ws] = a.pl.poked[ws] || settle
	a.pl.mu.Unlock()
	select {
	case a.pl.wake <- struct{}{}:
	default:
	}
}

func (a *app) pullOnce(ctx context.Context, ws string) error {
	if err := a.store.ensure(ctx, ws); err != nil {
		return err
	}
	errs := []error{a.restoreEpics(ctx, ws), a.waitPass(ctx, ws), a.epicPass(ctx, ws), a.store.endParts(ctx, ws), a.store.requeueOrphans(ctx, ws), a.councilPass(ctx, ws)}
	for _, cl := range a.store.claimList(ws) {
		switch {
		case a.store.staleClaim(ws, cl):
			errs = append(errs, a.dropStale(ctx, ws, cl))
		case !cl.Started && !a.backingOff(cl.Run):
			a.launch(ws, cl)
		}
	}
	rts := a.runtimeReader(ctx, ws)
	errs = append(errs, a.handingPass(ctx, ws), a.moveLimited(ctx, ws, rts))
	seen := map[string]bool{}
	for _, line := range a.store.pullLines(ws) {
		fairQueue(line, func(item pullItem, first bool) bool {
			seen[item.Card.ID] = true
			later, err := a.take(ctx, ws, item, rts, first)
			if err != nil {
				errs = append(errs, fmt.Errorf("card #%s: %w", cardNo(item.Card), err))
			}
			return later
		})
	}
	errs = append(errs, a.store.dropOldWaits(ctx, ws, seen))
	return errors.Join(errs...)
}

func (s *store) dropOldWaits(ctx context.Context, ws string, seen map[string]bool) error {
	var errs []error
	for _, c := range s.cardsAll(ws, "") {
		if seen[c.ID] || c.State != stateQueued || c.Waits == "" {
			continue
		}
		errs = append(errs, s.setWaits(ctx, ws, c, "", nil))
	}
	return errors.Join(errs...)
}

// endParts stops what an older Clubmate still built in parts inside a card, since nothing starts or lands a part now. The card stands as stuck: Try again gives what is left to one developer, in the branch of the card.
func (s *store) endParts(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range s.cardsWhere(ws, func(c Card) bool { return c.State == stateParts }) {
		_, err := s.mutateCard(ctx, ws, c.ID, func(c *Card) error {
			if c.State != stateParts {
				return errNoChange
			}
			c.State, c.Why = stateBlocked, whyPartsGone
			return nil
		})
		errs = append(errs, ignoreNoChange(err))
	}
	for _, cl := range s.claimList(ws) {
		if c, ok := s.card(ws, cl.Card); ok && c.Part != nil {
			s.dropClaimIf(ctx, ws, cl.Card, cl.Run)
		}
	}
	return errors.Join(errs...)
}

func (s *store) requeueOrphans(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range s.cardsAll(ws, "") {
		if !s.orphaned(ws, c) {
			continue
		}
		_, err := s.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
			if !s.orphaned(ws, *cur) {
				return errNoChange
			}
			cur.State = stateQueued
			return nil
		})
		if err != nil && !errors.Is(err, errNoChange) {
			errs = append(errs, fmt.Errorf("requeue card #%d: %w", c.Number, err))
		}
	}
	return errors.Join(errs...)
}

func (s *store) orphaned(ws string, c Card) bool {
	if c.State != stateWorking || c.Landing != nil && c.Landing.Asked {
		return false
	}
	if _, held := s.claim(ws, c.ID); held {
		return false
	}
	_, waits := s.waitingGate(ws, c)
	return !waits
}

func (a *app) take(ctx context.Context, ws string, item pullItem, rts *runtimeReader, first bool) (later bool, err error) {
	b, c := item.Board, item.Card
	if waitsSeat(c) {
		return a.takeSeats(ctx, ws, b, c, rts, first)
	}
	if step, ok := stepOf(b, c.Step); ok && needsCouncil(c, step) {
		if err := a.openCouncil(ctx, ws, b, c, step); err != nil {
			return false, err
		}
		if c, _ = a.store.card(ws, c.ID); waitsSeat(c) {
			return a.takeSeats(ctx, ws, b, c, rts, first)
		}
		return false, nil
	}
	if c.opinionsUnposted() {
		return false, nil
	}
	infos := func() []RuntimeInfo { return rts.of(b.Repo) }
	open, refused := a.store.openClaims(ws), map[Address]bool{}
	for {
		d := a.decide(ws, b, c, infos, open)
		switch d.Kind {
		case decideUser:
			return false, a.handToUser(ctx, ws, c.ID, d.Step, d.Role.Filler)
		case decideWait, decideNobody, decideSignIn:
			return false, a.store.setWaits(ctx, ws, c, d.Why, d.Busy)
		case decideLimit:
			return false, a.holdForLimit(ctx, ws, c.ID, d.Step.ID, d.Route)
		case decideBlock:
			return false, a.blockQueued(ctx, ws, c.ID, d.Step.ID, d.Agent.address(), d.Why, nil)
		case decideClaim:
		default:
			return false, nil
		}
		if first && d.goesOn(b, open) {
			return true, nil
		}
		from, ok, err := a.branchStart(ctx, ws, b, c, d)
		if err != nil || !ok {
			return false, err
		}
		cl, ok, err := a.claimCard(ctx, ws, b, c.ID, d.Step, d.Agent.address(), d.Route, from)
		if errors.Is(err, errBaseMoved) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !ok {
			refused[d.Agent.address()] = true
			open = a.store.openClaims(ws)
			for addr := range refused {
				open.shut(addr)
			}
			continue
		}
		switch d.Route.Kind {
		case routeFallback:
			a.markClaim(ctx, ws, cl, a.fallbackMark(d.Agent, d.Route))
		case routeInstall:
			a.markClaim(ctx, ws, cl, fmt.Sprintf(markInstall, d.Agent.Name, d.Route.Runtime, installSize(d.Route.Why)))
		}
		a.launch(ws, cl)
		return false, nil
	}
}

func (a *app) holdForLimit(ctx context.Context, ws, cardID, step string, r route) error {
	_, err := a.store.mutateCard(ctx, ws, cardID, func(c *Card) error {
		known := c.State == stateWaitsForLimit && councils.SameLimit(c.Limit, r.Limit)
		if c.State != stateQueued && c.State != stateWaitsForLimit || known || c.Step != step {
			return errNoChange
		}
		if _, held := a.store.claim(ws, c.ID); held {
			return errNoChange
		}
		c.State, c.LimitBack, c.Limit = stateWaitsForLimit, r.Until, r.Limit
		c.noWait()
		a.store.standStartLocked(ctx, ws, c.ID, cmp.Or(r.Runtime, legacyRuntime), a.now())
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (a *app) handToUser(ctx context.Context, ws, cardID string, step Step, who Address) error {
	if c, ok := a.store.card(ws, cardID); ok && c.Epic != nil {
		return a.askEpicEnd(ctx, ws, cardID, step, who)
	}
	_, err := a.store.mutateCard(ctx, ws, cardID, func(c *Card) error {
		if c.State != stateQueued || c.Step != step.ID || c.Landing != nil || !a.stillFills(ws, c.Board, step.ID, who) {
			return errNoChange
		}
		if _, held := a.store.claim(ws, c.ID); held {
			return errNoChange
		}
		c.State, c.Ask = stateAsksYou, fmt.Sprintf(askYourStep, cmp.Or(step.Title, step.ID))
		if c.Unstarted && isPerson(who) {
			c.Ask = askToStart
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (s *store) heldForLimit(ws string, cards []Card) []Card {
	return slices.DeleteFunc(slices.Clone(cards), func(c Card) bool {
		if c.State != stateWaitsForLimit || c.Draft {
			return true
		}
		_, held := s.claim(ws, c.ID)
		return held
	})
}

func (a *app) limitedFor(runtime, model string) (bool, *time.Time) {
	c := a.exec.Capacity(runtime, model)
	return !c.Free, c.LimitUntil
}

func (a *app) candidates(ws string, b Board, c Card, step Step, role Role, open loads) []Agent {
	out := a.fillers(ws, b, step, role)
	prev, _ := a.store.pastOpen(ws, c.ID, step.ID, "")
	same, _ := a.store.sameAgent(ws, b, c, step)
	rank := func(ag Agent) int {
		switch ag.address() {
		case prev.Agent:
			return 0
		case same:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(x, y Agent) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(open[x.address()].Total, open[y.address()].Total), cmp.Compare(open[x.address()].on(b.ID), open[y.address()].on(b.ID)))
	})
	return out
}

func (s *store) sameAgent(ws string, b Board, c Card, step Step) (Address, Step) {
	if p, ok := s.parkedRun(ws, c.ID, step.ID); ok {
		return p.Agent, step
	}
	if step.SameAgentAs == "" {
		return "", Step{}
	}
	did, ok := stepOf(b, step.SameAgentAs)
	if !ok {
		return "", Step{}
	}
	p, ok := s.pastOfStep(ws, c.ID, did.ID)
	if !ok {
		return "", Step{}
	}
	return p.Agent, did
}

func (s *store) setWaits(ctx context.Context, ws string, c Card, text string, busy []busyAgent) error {
	if c.Waits == text && councils.SameBusy(c.WaitsFor, busy) {
		return nil
	}
	_, err := s.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if cur.State != stateQueued || cur.Step != c.Step || cur.Waits == text && councils.SameBusy(cur.WaitsFor, busy) {
			return errNoChange
		}
		if _, held := s.claim(ws, cur.ID); held {
			return errNoChange
		}
		cur.Waits, cur.WaitsFor = text, busy
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

// standsFree says that the card waits at this step and that nothing of its own keeps an agent away. It runs under the lock of the workspace.
func (s *store) standsFree(ws string, b Board, c Card, step Step) bool {
	if c.State != stateQueued && c.State != stateWaitsForLimit || c.Step != step.ID {
		return false
	}
	if _, held := s.claim(ws, c.ID); held {
		return false
	}
	if _, waits := s.waitingGate(ws, c); waits {
		return false
	}
	return !s.epicHolds(ws, b, c) && !needsCouncil(c, step) && !c.opinionsUnposted()
}

func (a *app) claimCard(ctx context.Context, ws string, b Board, cardID string, step Step, addr Address, r route, from branchFrom) (claim, bool, error) {
	var cl claim
	_, err := a.store.mutateCard(ctx, ws, cardID, func(c *Card) error {
		if !a.store.standsFree(ws, b, *c, step) {
			return errNoChange
		}
		ag, ok := a.fillerOf(ws, b, step, addr)
		if !ok || !a.stillFills(ws, c.Board, step.ID, addr) || !mayTake(ag, a.store.openClaims(ws)[addr], c.Board) {
			return errNoChange
		}
		cl = claim{Card: c.ID, Step: step.ID, Agent: addr, Run: id.New("fs"), At: a.now(), Tries: 1, Runtime: r.Runtime, Model: r.Model, Effort: r.Effort}
		if past, ok := a.store.pastOpen(ws, c.ID, step.ID, addr); ok && cmp.Or(past.Runtime, ag.Runtime, legacyRuntime) == r.Runtime {
			cl.Run, cl.Reuse, cl.BoardTexts = past.Run, true, past.BoardTexts
		} else if err := a.store.forgetParkedLocked(ctx, ws, c.ID, step.ID); err != nil {
			return err
		}
		if err := a.store.nameBranch(ws, c, step, from); err != nil {
			return err
		}
		c.State, c.Ask, c.Why, c.LimitBack = stateWorking, "", "", nil
		c.noWait()
		if q, ok := openQuestion(a.store.requestsOf(ws, c.ID), cl.Run); ok && cl.Reuse && q.asksNow() {
			c.State, c.Ask = stateAsksYou, q.Ask
		}
		a.store.standEndLocked(ctx, ws, c.ID, a.now())
		return a.store.setClaimLocked(ctx, ws, cl)
	})
	switch {
	case errors.Is(err, errNoChange):
		return claim{}, false, nil
	case err != nil:
		if cl.Run != "" {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandTimeout)
			a.store.dropClaimIf(cleanup, ws, cardID, cl.Run)
			cancel()
		}
		return claim{}, false, err
	}
	return cl, true, nil
}

type branchFrom struct {
	read  bool
	base  string
	taken []string
}

func (s *store) nameBranch(ws string, c *Card, step Step, from branchFrom) error {
	if !step.Code || c.Branch != "" {
		return nil
	}
	now, ok := s.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	if !from.read || startBase(*c, now) != from.base {
		return errBaseMoved
	}
	takeBranch(c, now, branchName(now, *c, from.taken))
	return nil
}

func (a *app) branchStart(ctx context.Context, ws string, b Board, c Card, d decision) (branchFrom, bool, error) {
	if !d.Step.Code || c.Branch != "" {
		return branchFrom{}, true, nil
	}
	return a.readBranches(ctx, ws, b, c, d.Step.ID, d.Agent.address())
}

func (a *app) readBranches(ctx context.Context, ws string, b Board, c Card, step string, by Address) (branchFrom, bool, error) {
	list, err := a.branches(ctx, ws, b.Repo)
	if errors.Is(err, errNoRepo) {
		return branchFrom{}, false, a.blockQueued(ctx, ws, c.ID, step, by, whyNoStart+errNoRepo.Error(), nil)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: branches for card #%s: %v\n", cardNo(c), err)
		return branchFrom{}, false, a.store.setWaits(ctx, ws, c, waitsForBranches, nil)
	}
	base := startBase(c, b)
	if c.Branch == "" && base != "" && endsOf(b, c) != endsPR && !slices.Contains(list.Local, base) {
		why := whyNoStart + fmt.Sprintf(whyNoBranch, base)
		return branchFrom{}, false, a.blockQueued(ctx, ws, c.ID, step, by, why, &Stuck{Kind: stuckNoBranch, Branch: base, Why: why})
	}
	return branchFrom{read: true, base: base, taken: slices.Concat(list.Local, list.Origin)}, true, nil
}

func (a *app) launch(ws string, cl claim) {
	pl := a.pl
	if pl == nil || pl.bg.Err() != nil {
		return
	}
	pl.mu.Lock()
	if pl.starting[cl.Run] {
		pl.mu.Unlock()
		return
	}
	if cur, held := a.store.claim(ws, cl.Card); !held || cur.Run != cl.Run || cur.Started {
		pl.mu.Unlock()
		return
	}
	pl.starting[cl.Run] = true
	pl.mu.Unlock()
	pl.wg.Add(1)
	go func() {
		defer pl.wg.Done()
		ctx, cancel := context.WithTimeout(pl.bg, startTimeout)
		told, err := a.startClaim(ctx, ws, cl)
		cancel()
		a.afterStart(ws, cl, told, err)
		pl.mu.Lock()
		delete(pl.starting, cl.Run)
		pl.mu.Unlock()
		a.poke(ws)
	}()
}

func (a *app) startClaim(ctx context.Context, ws string, cl claim) (comments, error) {
	c, ok := a.store.card(ws, cl.Card)
	if !ok {
		return comments{}, errCardNotFound
	}
	b, step, ag, err := a.claimed(ws, c, cl)
	if err != nil {
		return comments{}, err
	}
	return a.startStep(ctx, ws, c, b, step, ag, cl)
}

func (a *app) claimed(ws string, c Card, cl claim) (Board, Step, Agent, error) {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return Board{}, Step{}, Agent{}, errBoardNotFound
	}
	step, ok := stepOf(b, cl.Step)
	if !ok {
		return Board{}, Step{}, Agent{}, fmt.Errorf("the board has no step %q", cl.Step)
	}
	ag, ok := a.fillerOf(ws, b, step, cl.Agent)
	if !ok {
		return Board{}, Step{}, Agent{}, errAgentNotFound
	}
	return b, step, ag, nil
}

func (a *app) afterStart(ws string, cl claim, told comments, err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.pl.bg), writeTimeout)
	defer cancel()
	if err == nil {
		a.store.updateClaim(ctx, ws, cl.Card, cl.Run, func(cl *claim) { cl.Started, cl.Fails = true, 0 })
		a.store.toldWaits(ctx, ws, cl.Card, cl.Run)
		a.markTold(ctx, ws, cl, told)
		if board, ok := a.boardOf(ws, cl.Card); ok {
			a.prs.baseBack(boardRef(ws, liveBoard(board)))
		}
		a.pl.mu.Lock()
		delete(a.pl.failed, cl.Run)
		a.pl.mu.Unlock()
		return
	}
	fmt.Fprintf(os.Stderr, "factory: start run %s of card %s: %v\n", cl.Run, cl.Card, err)
	if a.pl.bg.Err() != nil {
		return
	}
	if errors.Is(err, errBaseOffline) {
		a.waitForBase(ctx, ws, cl)
		return
	}
	a.pl.mu.Lock()
	a.pl.failed[cl.Run] = a.now()
	a.pl.mu.Unlock()
	if p, ok := a.store.pastRun(ws, cl.Card, cl.Run); ok && p.Parked {
		switch {
		case errors.Is(err, errUnknownRun), a.opensLong(cl.Run), !errors.Is(err, errHandingOff) && cl.Fails+1 >= maxStartFails:
			a.startFresh(ctx, ws, cl)
			return
		case errors.Is(err, errHandingOff):
			return
		}
	}
	var fails int
	a.store.updateClaim(ctx, ws, cl.Card, cl.Run, func(cl *claim) {
		cl.Fails++
		fails = cl.Fails
	})
	if errors.Is(err, errBaseGone) || fails >= maxStartFails {
		a.blockStart(ctx, ws, cl, err)
	}
}

func (a *app) blockStart(ctx context.Context, ws string, cl claim, cause error) {
	why := whyNoStart + cause.Error()
	if errors.Is(cause, errBaseGone) || opensNot(cause) {
		_, err := a.store.mutateCard(ctx, ws, cl.Card, func(c *Card) error {
			b, ok := a.store.board(ws, c.Board)
			if cur, held := a.store.claim(ws, c.ID); !ok || !held || cur.Run != cl.Run {
				return errNoChange
			}
			c.stick(stuckKind(cause), landsIn(*c, b), why)
			return nil
		})
		if err != nil && !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: note why card %s stands: %v\n", cl.Card, err)
		}
	}
	a.block(ctx, ws, cl.Card, cl.Run, why)
}

func (a *app) waitForBase(ctx context.Context, ws string, cl claim) {
	_, err := a.store.mutateCard(ctx, ws, cl.Card, func(c *Card) error {
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != cl.Run {
			return errNoChange
		}
		a.prs.pauseBase(boardRef(ws, liveBoard(c.Board)), a.now())
		c.State, c.Waits, c.WaitsFor = stateQueued, waitsForBase, nil
		return a.store.dropClaimLocked(ctx, ws, c.ID)
	})
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: queue card %s: %v\n", cl.Card, err)
	}
}

func (a *app) backingOff(run string) bool {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	at, ok := a.pl.failed[run]
	return ok && a.now().Sub(at) < pullTick
}

func (s *store) staleClaim(ws string, cl claim) bool {
	c, ok := s.card(ws, cl.Card)
	if !ok || c.Step != cl.Step {
		return true
	}
	switch c.State {
	case stateWorking, stateAsksYou, stateWaitsForLimit:
		return false
	}
	return true
}

func (a *app) dropStale(ctx context.Context, ws string, cl claim) error {
	if a.isStarting(cl.Run) {
		return nil
	}
	if err := a.stopRun(ctx, ws, cl.Card, cl.Run); err != nil {
		return err
	}
	_, err := a.store.mutateCard(ctx, ws, cl.Card, func(c *Card) error {
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != cl.Run || !a.store.staleClaim(ws, cur) {
			return errNoChange
		}
		return a.store.dropClaimLocked(ctx, ws, c.ID)
	})
	if errors.Is(err, errNoChange) || errors.Is(err, errCardNotFound) {
		if errors.Is(err, errCardNotFound) {
			a.store.dropClaimIf(ctx, ws, cl.Card, cl.Run)
		}
		return nil
	}
	return err
}

func (a *app) block(ctx context.Context, ws, cardID, run, why string) {
	var by Address
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		cl, ok := a.store.claim(ws, c.ID)
		if !ok || cl.Run != run {
			return errNoChange
		}
		by = cl.Agent
		a.closeQuestions(ws, c.ID, run, put, verdictDropped, why)
		c.State, c.Why, c.Ask, c.LimitBack = stateBlocked, why, "", nil
		return a.store.dropClaimLocked(ctx, ws, c.ID)
	})
	if err != nil {
		if !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: block card %s: %v\n", cardID, err)
		}
		return
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: why, Run: run}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: block card %s: %v\n", cardID, err)
	}
}

func (a *app) loop() {
	pl := a.pl
	defer pl.wg.Done()
	ctx := pl.bg
	for _, ws := range a.knownWorkspaces(ctx) {
		a.pass(ctx, ws)
		a.tellDay(ws)
	}
	ticker := time.NewTicker(pullTick)
	defer ticker.Stop()
	events := a.exec.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			a.onEvent(ctx, ev)
		case <-pl.wake:
			pl.mu.Lock()
			poked := maps.Clone(pl.poked)
			clear(pl.poked)
			pl.mu.Unlock()
			for _, ws := range slices.Sorted(maps.Keys(poked)) {
				if poked[ws] {
					a.tick(ctx, ws)
					continue
				}
				a.pass(ctx, ws)
			}
		case <-ticker.C:
			for _, ws := range a.store.workspaces() {
				a.tick(ctx, ws)
			}
		}
	}
}

func (a *app) tick(ctx context.Context, ws string) {
	a.settleDue(ctx, ws, a.scanRisk(ctx, ws))
	a.pass(ctx, ws)
	a.touchDates(ws)
	a.touchClock(ws)
}

func (a *app) touchDates(ws string) {
	now := a.now()
	soon := func(at *time.Time) bool {
		return at != nil && at.Sub(now) <= dateAhead && at.Sub(now) > dateAhead-2*pullTick
	}
	for _, c := range a.store.cardsAll(ws, "") {
		if r, ok := a.waitingRequest(ws, c); ok && (soon(r.Deadline) || soon(r.LimitBack)) {
			a.touch(ws, c.ID, c.Board)
		}
	}
}

func (a *app) pass(ctx context.Context, ws string) {
	if err := a.store.ensure(ctx, ws); err == nil {
		a.moveNotes(ctx, ws)
		a.startLogs(ctx, ws)
		a.dayPass(ctx, ws)
	}
	if err := a.pullOnce(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: pull %s: %v\n", ws, err)
	}
	a.startPending(ctx, ws)
	a.postRetros(ctx, ws)
	a.stopTakenBack(ws)
	a.askCutOff(ctx, ws)
	a.askNewYes(ctx, ws)
	a.deliverHeld(ctx, ws)
	a.sendAsks(ctx, ws)
	if err := a.landPass(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: land %s: %v\n", ws, err)
	}
	a.stopEnded(ctx, ws)
	a.settleTalks(ctx, ws)
	a.sendAgents(ctx, ws)
	a.sendBacklog(ctx, ws)
	a.pokeDossier(ws)
}

func (a *app) onEvent(ctx context.Context, ev ExecEvent) {
	if ev.Kind == execReady {
		a.forgetSent()
		a.asksChecked.Clear()
		for _, ws := range a.store.workspaces() {
			a.askAfterStart(ctx, ws)
			a.tellAsking(ws)
			a.tellDay(ws)
			a.touch(ws, "", "")
			a.sendAgents(ctx, ws)
		}
		a.resumeAsks()
		return
	}
	if ev.Kind == execNewsRead {
		a.forgetNews(ev.Workspace)
		a.sendNews(ctx, ev.Workspace)
		return
	}
	if ev.Kind == execAskAnswered {
		a.settleSoon(ev.Workspace, ev.Request)
		return
	}
	if ev.Workspace != "" && ev.Card == "" && ev.Kind == execEnded {
		a.writerEnded(ctx, ev.Workspace, ev.Run)
	}
	if ev.Workspace == "" || ev.Card == "" {
		return
	}
	if err := a.store.ensure(ctx, ev.Workspace); err != nil {
		fmt.Fprintf(os.Stderr, "factory: event %s: %v\n", ev.Kind, err)
		return
	}
	if dayretro.IsDay(ev.Card) {
		a.dayEvent(ctx, ev)
		return
	}
	a.applyEvent(ctx, ev)
}

func (a *app) applyEvent(ctx context.Context, ev ExecEvent) {
	a.followHandoff(ctx, ev.Workspace, ev.Card)
	if ev.Kind == execTalk {
		if c, ok := a.store.card(ev.Workspace, ev.Card); ok {
			a.touch(ev.Workspace, c.ID, c.Board)
		}
		a.settleTalks(ctx, ev.Workspace)
		a.sendNeeds(ctx, ev.Workspace)
		return
	}
	if slices.Contains(codeKinds, ev.Kind) {
		a.renewReviews(func(rd reviewRead) bool { return rd.ws == ev.Workspace && rd.card == ev.Card })
	}
	if ev.Kind == execPerson || ev.Kind == execPeople {
		a.peopleAsked(ctx, ev)
		return
	}
	if ev.Kind == execDiff || ev.Kind == execResult || ev.Kind == execDoc {
		if c, ok := a.store.card(ev.Workspace, ev.Card); ok {
			a.touch(ev.Workspace, c.ID, c.Board)
		}
		return
	}
	if ev.Kind == execAskGone {
		if a.quiet(ctx, ev) {
			a.pass(ctx, ev.Workspace)
		}
		return
	}
	if a.dropsEvent(ev) || a.seatEvent(ctx, ev) {
		a.pass(ctx, ev.Workspace)
		return
	}
	if ev.Kind == execSession {
		if c, ok := a.store.card(ev.Workspace, ev.Card); ok {
			a.touch(ev.Workspace, c.ID, c.Board)
		}
		a.sendNeeds(ctx, ev.Workspace)
		return
	}
	if a.parkedTurn(ctx, ev) {
		a.pass(ctx, ev.Workspace)
		return
	}
	if ev.Kind == execQuiet {
		a.finishedTurn(ctx, ev)
		if !a.quiet(ctx, ev) {
			return
		}
	}
	var err error
	switch ev.Kind {
	case execStarted:
		a.store.updateClaim(ctx, ev.Workspace, ev.Card, ev.Run, func(cl *claim) { cl.Started = true })
	case execAsks:
		err = a.asksOrEnds(ctx, ev)
	case execAnswered:
		err = a.answered(ctx, ev)
	case execLimit, execLimitOver:
		err = a.limit(ctx, ev)
	case execLanded:
		err = a.landed(ctx, ev)
	case execLandWaits:
		err = a.store.landWaits(ctx, ev)
	case execLandRefused:
		err = a.landRefused(ctx, ev)
	case execFailed:
		if err = a.landFailed(ctx, ev); errors.Is(err, errNoChange) {
			err = nil
			a.failed(ctx, ev)
		}
		a.sentFailed(ctx, ev)
	case execEnded:
		a.ended(ctx, ev)
	}
	if ev.Kind == execLanded && errors.Is(err, errNoChange) {
		return
	}
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: event %s of run %s: %v\n", ev.Kind, ev.Run, err)
	}
	a.pass(ctx, ev.Workspace)
}

func (a *app) asksOrEnds(ctx context.Context, ev ExecEvent) error {
	if ev.outlivesStep() || !a.finishedTurn(ctx, ev) {
		return a.asks(ctx, ev)
	}
	a.quiet(ctx, ev)
	if p, _ := a.store.pastRun(ev.Workspace, ev.Card, ev.Run); p.Ended {
		return nil
	}
	closed, err := a.exec.CloseDone(ctx, ev.Run)
	if err != nil || closed {
		return err
	}
	return a.turnIsOver(ctx, ev.Workspace, ev.Card, ev.Run)
}

func (a *app) asks(ctx context.Context, ev ExecEvent) error {
	c, puts, err := a.store.mutateGate(ctx, ev.Workspace, ev.Card, func(c *Card, put func(Request) Request) error {
		if c.State == stateDone || c.State == stateWontDo {
			return errNoChange
		}
		cl, held := a.store.claim(ev.Workspace, c.ID)
		if held && cl.Run == ev.Run && cl.Reuse && !cl.Started && ev.Request == "" && ev.Doc == nil {
			return errNoChange
		}
		_, seated := a.store.seatOfRun(ev.Workspace, c.ID, ev.Run)
		_, closing := a.store.closingOf(ev.Workspace, c.ID)
		own := !seated && !closing && c.atWork() == nil && (c.State == stateWorking || c.State == stateWaitsForLimit || c.State == stateAsksYou) && (!held || cl.Run == ev.Run)
		q, ok := openQuestion(a.store.requestsOf(ev.Workspace, c.ID), ev.Run)
		if ev.Doc != nil && ev.Doc.State == agentsapi.AskWaitHeld {
			return holdDoc(c, q, own && !a.otherQuestions(ev.Workspace, c.ID, ev.Run), *ev.Doc, put)
		}
		if ok && ((q.Doc == nil) != (ev.Doc == nil) || q.Doc.held() && q.Doc.Request != ev.Doc.Request) {
			put(q.goneTo(ev.Doc, a.now()))
			q, ok = Request{}, false
		}
		if ok && q.otherQuestion(ev) {
			if !a.isAnswering(q.ID) {
				put(q.overtaken(a.now()))
			}
			q, ok = Request{}, false
		}
		doc := askedDocOf(ev.Doc)
		if ok && q.sameDoc(doc) && q.ExecRequest == ev.Request && (ev.Ref == "" || q.Ref == ev.Ref) && q.Ask == ev.Text && (ev.Form == nil || reflect.DeepEqual(q.Form, ev.Form)) && (!own || c.State == stateAsksYou && c.Ask == ev.Text) {
			return errNoChange
		}
		if !ok {
			q = Request{Step: c.Step, Kind: requestQuestion, To: userLocal, Decider: userLocal, Created: cmp.Or(ev.At, a.now()), Run: ev.Run}
			if doc != nil {
				q.Created = cmp.Or(ev.Doc.Since, q.Created)
			}
			if held && cl.Run == ev.Run {
				q.From = cl.Agent
			} else if agent, known := a.store.cardRun(ev.Workspace, c.ID, ev.Run); known {
				q.From = agent
			}
			if fb := a.questionFallback(ev.Workspace, *c, q.From); fb != nil && doc == nil {
				deadline := q.Created.Add(fb.After)
				q.Fallback, q.Deadline = fb, &deadline
			}
		}
		if ev.Form != nil || q.ExecRequest != ev.Request || q.Ask != ev.Text {
			q.Form = ev.Form
		}
		q.ExecRequest, q.Ask, q.Doc = ev.Request, ev.Text, doc
		keepRef(ev, &q)
		put(q)
		if own {
			c.State, c.Ask, c.LimitBack = stateAsksYou, ev.Text, nil
		}
		return nil
	})
	if err != nil {
		return err
	}
	return a.recordDocs(ctx, ev.Workspace, c, puts)
}

func (a *app) finishedTurn(ctx context.Context, ev ExecEvent) bool {
	if cl, held := a.store.claim(ev.Workspace, ev.Card); held && cl.Run == ev.Run || a.seatAwaited(ev) {
		return false
	}
	c, _ := a.store.card(ev.Workspace, ev.Card)
	p, ok := a.store.pastRun(ev.Workspace, ev.Card, ev.Run)
	switch {
	case !ok:
		return false
	case p.Turn != 0:
		return ev.Turn <= p.Turn
	case c.Landing != nil && p.Seat == "":
		return false
	}
	err := a.store.updatePast(ctx, ev.Workspace, ev.Card, ev.Run, func(p *pastRun) { p.Turn = ev.Turn })
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the last turn of run %s: %v\n", ev.Run, err)
	}
	return true
}

func (a *app) answered(ctx context.Context, ev ExecEvent) error {
	c, puts, err := a.store.mutateGate(ctx, ev.Workspace, ev.Card, func(c *Card, put func(Request) Request) error {
		closed := a.closeQuestions(ev.Workspace, c.ID, ev.Run, func(r Request) Request {
			if ev.Doc != nil {
				r.Doc = askedDocOf(ev.Doc)
			}
			return put(r)
		}, verdictAnswer, "")
		reset := c.State == stateAsksYou && !a.otherQuestions(ev.Workspace, c.ID, ev.Run)
		if reset {
			c.State, c.Ask = stateWorking, ""
		}
		if !closed && !reset {
			return errNoChange
		}
		return nil
	})
	if err != nil {
		return err
	}
	a.pokeDossier(ev.Workspace)
	return a.recordDocs(ctx, ev.Workspace, c, puts)
}

func (a *app) recordDocs(ctx context.Context, ws string, c Card, reqs []Request) error {
	var entries []Entry
	for _, r := range reqs {
		if mark := r.docMark(); mark != "" {
			entries = append(entries, Entry{Kind: entryMark, By: r.Verdict.By, Step: r.Step, Text: mark, Run: r.Run})
		}
	}
	_, err := a.record(ctx, ws, c, entries)
	return err
}

func (a *app) quiet(ctx context.Context, ev ExecEvent) bool {
	q, ok := openQuestion(a.store.requestsOf(ev.Workspace, ev.Card), ev.Run)
	if !ok {
		return false
	}
	_, _, err := a.store.mutateGate(ctx, ev.Workspace, ev.Card, func(c *Card, put func(Request) Request) error {
		if !a.closeQuestions(ev.Workspace, c.ID, ev.Run, put, verdictDropped, whyNoAsk) {
			return errNoChange
		}
		if c.State == stateAsksYou && c.Ask == q.Ask && !a.otherQuestions(ev.Workspace, c.ID, ev.Run) {
			c.State, c.Ask = stateWorking, ""
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: close the questions of run %s: %v\n", ev.Run, err)
	}
	return err == nil
}

func (a *app) limit(ctx context.Context, ev ExecEvent) error {
	_, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		cl, held := a.store.claim(ev.Workspace, c.ID)
		gate, waits := a.store.waitingGate(ev.Workspace, *c)
		waits = waits && !held
		switch {
		case held && !cl.holds(ev), c.atWork() != nil, waits && ev.Kind == execLimit:
			return errNoChange
		case ev.Kind == execLimit && (c.State == stateWorking || c.State == stateWaitsForLimit):
			limit := cmp.Or(ev.Limit, &agentsapi.Limit{Runtime: a.runtimeOfCard(ev.Workspace, *c)})
			runtime := cmp.Or(limit.Runtime, a.runtimeOfCard(ev.Workspace, *c))
			if c.State == stateWaitsForLimit && councils.SameTime(c.LimitBack, ev.Until) && councils.SameLimit(c.Limit, limit) {
				return errNoChange
			}
			c.State, c.LimitBack, c.Limit = stateWaitsForLimit, ev.Until, limit
			a.store.standStartLocked(ctx, ev.Workspace, c.ID, runtime, cmp.Or(ev.At, a.now()))
		case ev.Kind == execLimitOver && c.State == stateWaitsForLimit:
			c.State, c.LimitBack = stateWorking, nil
			switch {
			case waits:
				c.State = gateState(gate.To)
			case !held && !(c.Landing != nil && c.Landing.Asked):
				c.State = stateQueued
			}
			a.store.standEndLocked(ctx, ev.Workspace, c.ID, cmp.Or(ev.At, a.now()))
		default:
			return errNoChange
		}
		return nil
	})
	return err
}

func (a *app) ended(ctx context.Context, ev ExecEvent) {
	ws := ev.Workspace
	if err := a.store.endPast(ctx, ws, ev.Card, ev.Run); err != nil {
		fmt.Fprintf(os.Stderr, "factory: end run %s: %v\n", ev.Run, err)
	}
	a.deciderEnded(ctx, ev)
	a.retroEnded(ctx, ev)
	cl, ok := a.store.claim(ws, ev.Card)
	if !ok || cl.Run != ev.Run || a.halted(ws, ev.Card, ev.Run) {
		a.dropQuestions(ctx, ws, ev.Card, ev.Run)
		return
	}
	if cl.Moving {
		a.swapMoved(ctx, ws, ev.Card, ev.Run)
		return
	}
	if a.parkEnded(ctx, ws, ev) {
		return
	}
	if cl.Tries >= maxTries {
		a.block(ctx, ws, ev.Card, ev.Run, whyNoResult)
		return
	}
	var next claim
	_, _, err := a.store.mutateGate(ctx, ws, ev.Card, func(c *Card, put func(Request) Request) error {
		cur, ok := a.store.claim(ws, c.ID)
		if !ok || cur.Run != ev.Run {
			return errNoChange
		}
		a.closeQuestions(ws, c.ID, ev.Run, put, verdictDropped, whyNoResult)
		next = claim{Card: cur.Card, Step: cur.Step, Agent: cur.Agent, Run: id.New("fs"), At: a.now(), Tries: cur.Tries + 1, Runtime: cur.Runtime, Model: cur.Model, Effort: cur.Effort, Moved: cur.Moved}
		c.State, c.Ask, c.LimitBack = stateWorking, "", nil
		return a.store.setClaimLocked(ctx, ws, next)
	})
	if err != nil {
		if !errors.Is(err, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: restart the step of card %s: %v\n", ev.Card, err)
		}
		return
	}
	a.launch(ws, next)
}

func (a *app) dropQuestions(ctx context.Context, ws, card, run string) {
	_, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		if !a.closeQuestions(ws, c.ID, run, put, verdictDropped, whyRunEnded) {
			return errNoChange
		}
		return nil
	})
	if err == nil {
		a.pokeDossier(ws)
	}
	if err != nil && !errors.Is(err, errNoChange) && !errors.Is(err, errCardNotFound) {
		fmt.Fprintf(os.Stderr, "factory: drop the questions of run %s: %v\n", run, err)
	}
}

func (a *app) failed(ctx context.Context, ev ExecEvent) {
	ws := ev.Workspace
	a.deciderFailed(ctx, ev)
	a.retroEnded(ctx, ev)
	cl, ok := a.store.claim(ws, ev.Card)
	switch {
	case !ok || !cl.holds(ev):
	case cl.Moving:
		a.swapMoved(ctx, ws, ev.Card, ev.Run)
	default:
		a.block(ctx, ws, ev.Card, ev.Run, whyFailed+ev.Text)
	}
}

func (a *app) closeQuestions(ws, card, run string, put func(Request) Request, kind, notes string) bool {
	closed := false
	for _, r := range a.store.requestsOf(ws, card) {
		if r.Kind == requestQuestion && r.Verdict == nil && r.Run == run && !a.isAnswering(r.ID) {
			r.Verdict = &Verdict{Kind: kind, Notes: notes, By: userLocal, At: a.now()}
			put(r)
			closed = true
		}
	}
	return closed
}

func (a *app) knownWorkspaces(ctx context.Context) []string {
	if err := a.loadKnown(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "factory: load boards: %v\n", err)
	}
	return a.store.workspaces()
}

func (a *app) loadKnown(ctx context.Context) error {
	if a.allLoaded.Load() {
		return nil
	}
	keys, err := a.store.h.StorageList(ctx, "board/")
	if err != nil {
		return fmt.Errorf("list boards: %w", err)
	}
	var errs []error
	for _, key := range keys {
		parts := strings.Split(key, "/")
		if len(parts) < 3 {
			continue
		}
		if err := a.store.ensure(ctx, parts[1]); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", parts[1], err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := a.loadPins(ctx); err != nil {
		return err
	}
	a.allLoaded.Store(true)
	a.refs.mark(a.store.workspaces()...)
	return nil
}

func openQuestion(reqs []Request, run string) (Request, bool) {
	for _, r := range slices.Backward(reqs) {
		if r.Kind == requestQuestion && r.Verdict == nil && (run == "" || r.Run == run) {
			return r, true
		}
	}
	return Request{}, false
}

func (a *app) cardQuestion(ws, card string) (Request, bool) {
	reqs := a.store.requestsOf(ws, card)
	if c, ok := a.store.card(ws, card); ok {
		if q, asks := seatQuestion(c, reqs); asks {
			return q, true
		}
	}
	if s, ok := a.exec.CardSession(card); ok && s.Run != "" {
		if q, ok := openQuestion(reqs, s.Run); ok {
			return q, true
		}
	}
	return openQuestion(reqs, "")
}

func pullable(cards []Card) []Card {
	return inTurn(cards, func(c Card) bool { return c.State == stateQueued || waitsSeat(c) })
}

func inTurn(cards []Card, keep func(Card) bool) []Card {
	out := slices.DeleteFunc(cards, func(c Card) bool { return !keep(c) })
	slices.SortStableFunc(out, byAge)
	return out
}

func agentAddress(id string) Address {
	return Address(addrAgent + ":" + id)
}

func (a *app) runtimeOfCard(ws string, c Card) string {
	if cl, ok := a.store.claim(ws, c.ID); ok {
		runtime, _ := a.runtimeOf(ws, cl.Agent)
		return cmp.Or(cl.Runtime, runtime, legacyRuntime)
	}
	return legacyRuntime
}

func (s *store) workspaces() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Sorted(func(yield func(string) bool) {
		for ws := range s.state {
			if !yield(ws) {
				return
			}
		}
	})
}

func (s *store) claim(ws, card string) (claim, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return claim{}, false
	}
	cl, ok := st.claims[card]
	return cl, ok
}

func (s *store) claimList(ws string) []claim {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]claim, 0, len(st.claims))
	for _, cl := range st.claims {
		out = append(out, cl)
	}
	slices.SortFunc(out, func(x, y claim) int { return cmp.Or(x.At.Compare(y.At), strings.Compare(x.Card, y.Card)) })
	return out
}

func (s *store) openClaims(ws string) loads {
	out := loads{}
	for _, cl := range s.claimList(ws) {
		c, _ := s.card(ws, cl.Card)
		out.add(cl.Agent, c.Board, cl.Card)
	}
	for _, c := range s.cardsAll(ws, "") {
		if k := c.atWork(); k != nil {
			for _, w := range k.Seats {
				if w.State == seatWorking {
					out.add(w.Agent, c.Board, c.ID)
				}
			}
		}
	}
	return out
}

func (a *app) busyWith(ws string, b Board, ag Agent, l agentLoad) busyAgent {
	out := busyAgent{Agent: ag.address(), Name: ag.Name}
	var held []Card
	for _, id := range l.Cards {
		if c, ok := a.store.card(ws, id); ok && (!boardFills(ag, l) || onBoard(b, c)) {
			held = append(held, c)
		}
	}
	slices.SortFunc(held, func(x, y Card) int {
		return cmp.Or(cmp.Compare(x.Number, y.Number), strings.Compare(x.ID, y.ID))
	})
	for _, c := range slices.CompactFunc(held, func(x, y Card) bool { return x.ID == y.ID }) {
		card := busyCard{Card: c.ID, No: cardNo(c)}
		card.State, card.Back = a.heldState(ws, c, out.Agent)
		if other, ok := a.store.board(ws, liveBoard(c.Board)); ok && !onBoard(b, c) {
			card.On = other.Title
		}
		out.Cards = append(out.Cards, card)
	}
	return out
}

func (a *app) waitsChanged(ws string, cards map[string]bool) bool {
	if len(cards) == 0 {
		return false
	}
	old := func(ag busyAgent) bool {
		return slices.ContainsFunc(ag.Cards, func(held busyCard) bool {
			if !cards[held.Card] {
				return false
			}
			c, ok := a.store.card(ws, held.Card)
			state, back := a.heldState(ws, c, ag.Agent)
			return !ok || state != held.State || !councils.SameTime(back, held.Back)
		})
	}
	for _, q := range a.store.cardsAll(ws, "") {
		if slices.ContainsFunc(q.waitsForAll(), old) {
			return true
		}
	}
	return false
}

func (s *store) setClaimLocked(ctx context.Context, ws string, cl claim) error {
	if err := s.h.StorageSet(ctx, claimKey(ws, cl.Card), cl); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].claims[cl.Card] = cl
	s.touched(ws, cl.Card, "")
	return nil
}

func (s *store) dropClaimLocked(ctx context.Context, ws, card string) error {
	if err := s.h.StorageDelete(ctx, claimKey(ws, card)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state[ws].claims, card)
	s.touched(ws, card, "")
	return nil
}

func (s *store) dropClaimIf(ctx context.Context, ws, card, run string) {
	defer s.lock(ws)()
	if cl, ok := s.claim(ws, card); ok && cl.Run == run {
		if err := s.dropClaimLocked(ctx, ws, card); err != nil {
			fmt.Fprintf(os.Stderr, "factory: drop claim of card %s: %v\n", card, err)
		}
	}
}

func (s *store) updateClaim(ctx context.Context, ws, card, run string, fn func(*claim)) {
	defer s.lock(ws)()
	cl, ok := s.claim(ws, card)
	if !ok || cl.Run != run {
		return
	}
	before := cl
	fn(&cl)
	if cl == before {
		return
	}
	if err := s.setClaimLocked(ctx, ws, cl); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save claim of card %s: %v\n", card, err)
	}
}

func (s *store) pastOpen(ws, card, step string, agent Address) (pastRun, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return pastRun{}, false
	}
	for _, p := range slices.Backward(st.past[card]) {
		if p.Seat == "" && p.Step == step && p.mayGoOn() && (agent == "" || p.Agent == agent) {
			return p, true
		}
	}
	return pastRun{}, false
}

func (s *store) pastOfStep(ws, card, step string) (pastRun, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return pastRun{}, false
	}
	for _, p := range slices.Backward(st.past[card]) {
		if p.Seat == "" && p.Step == step {
			return p, true
		}
	}
	return pastRun{}, false
}

func (s *store) pastRun(ws, card, run string) (pastRun, bool) {
	runs := s.pastRuns(ws, card)
	if i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == run }); i >= 0 {
		return runs[i], true
	}
	return pastRun{}, false
}

func (s *store) setPastLocked(ctx context.Context, ws, card string, p pastRun) error {
	s.mu.RLock()
	runs := slices.DeleteFunc(slices.Clone(s.state[ws].past[card]), func(old pastRun) bool {
		return old.Run == p.Run || p.Seat == "" && old.Seat == "" && old.Step == p.Step && !old.Parked && (old.Ended || old.Agent == p.Agent)
	})
	s.mu.RUnlock()
	runs = append(runs, p)
	if err := s.h.StorageSet(ctx, pastKey(ws, card), runs); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].past[card] = runs
	return nil
}

func (s *store) endPast(ctx context.Context, ws, card, run string) error {
	return s.updatePast(ctx, ws, card, run, func(p *pastRun) { p.Ended, p.Woken = true, false })
}

func (s *store) reopenPast(ctx context.Context, ws, card, run string, woken bool) error {
	return s.updatePast(ctx, ws, card, run, func(p *pastRun) {
		p.Ended, p.Woken = false, woken
		if !woken {
			p.Turn = 0
		}
	})
}

func (s *store) updatePast(ctx context.Context, ws, card, run string, fn func(*pastRun)) error {
	defer s.lock(ws)()
	return s.updatePastLocked(ctx, ws, card, run, fn)
}

func (s *store) updatePastLocked(ctx context.Context, ws, card, run string, fn func(*pastRun)) error {
	s.mu.RLock()
	runs := slices.Clone(s.state[ws].past[card])
	s.mu.RUnlock()
	i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == run })
	if i < 0 {
		return nil
	}
	before := runs[i]
	if fn(&runs[i]); runs[i] == before {
		return nil
	}
	if err := s.h.StorageSet(ctx, pastKey(ws, card), runs); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].past[card] = runs
	return nil
}

func claimKey(ws, card string) string {
	return "claim/" + ws + "/" + card
}

func pastKey(ws, card string) string {
	return "runs/" + ws + "/" + card
}

func (a *app) tellAsking(ws string) {
	runs := map[string]bool{}
	for _, c := range a.store.cardsAll(ws, "") {
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Kind == requestQuestion && r.Verdict == nil && r.Run != "" {
				runs[r.Run] = true
			}
		}
	}
	a.tell(runs)
}

func (a *app) tell(runs map[string]bool) {
	if len(runs) == 0 || a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		for _, run := range slices.Sorted(maps.Keys(runs)) {
			a.exec.Tell(a.pl.bg, run)
		}
	}()
}

// pullLines gives the cards that an agent may take, the most important line first.
func (s *store) pullLines(ws string) [][]pullItem {
	lines := make([][]pullItem, 2)
	for _, b := range s.boards(ws) {
		cards := s.cardsAll(ws, b.ID)
		lines[0] = append(lines[0], s.pullItems(ws, b, pullable(cards))...)
		lines[1] = append(lines[1], s.pullItems(ws, b, s.heldForLimit(ws, cards))...)
	}
	return lines
}

func (s *store) pullItems(ws string, b Board, cards []Card) []pullItem {
	var out []pullItem
	for _, c := range cards {
		if !b.Live && !c.Draft || s.epicHolds(ws, b, c) {
			continue
		}
		out = append(out, pullItem{Board: b, Card: c})
	}
	return out
}
