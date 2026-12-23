package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	kindReview  = "review"
	seatPrefix  = "seat/"
	seatTries   = 2
	seatNudges  = 1
	seatIdles   = 2
	tailEntries = 80

	nudgeText = "Your turn ended and your opinion is not in. Give it now with factory_opinion {card: %q, council: %q, word, reason, change}."
	goOnText  = "Go on with your opinion. End with factory_opinion {card: %q, council: %q, word, reason, change}."
)

var (
	errGiveOpinion   = errors.New("you are an expert on this card, you do not end its step: give your opinion with factory_opinion")
	errSeatPost      = errors.New("the experts do not talk to each other before all are done: give your opinion with factory_opinion")
	errCouncilGone   = errors.New("this council is over: your opinion is not needed any more, stop here")
	errNotSeated     = errors.New("only an expert of this council gives an opinion")
	errOpinionTwice  = errors.New("your opinion is in already")
	errOpinionWord   = fmt.Errorf("invalid_params: word must be one of %s", strings.Join(councilWords, ", "))
	errOpinionReason = errors.New("invalid_params: reason is required")
	errOpinionLong   = fmt.Errorf("invalid_params: reason and change are longer than %d characters together", maxPost)
	errUserOnlySkip  = errors.New("only the user goes on without an expert")
	errSeatClosed    = errors.New("this expert is not awaited any more")
)

type opinionArgs struct {
	Card    string `json:"card"`
	Council string `json:"council"`
	Word    string `json:"word"`
	Reason  string `json:"reason"`
	Change  string `json:"change"`
}

type opinionReply struct {
	In     int  `json:"in"`
	Of     int  `json:"of"`
	Closed bool `json:"closed"`
}

type councilSkipArgs struct {
	Card    string `json:"card"`
	Council string `json:"council"`
	Role    string `json:"role"`
}

func seatKey(run string) string { return seatPrefix + run }

func needsCouncil(c Card, step Step) bool {
	return c.State == stateQueued && !c.Draft && c.Landing == nil && len(step.Experts) > 0 &&
		(c.council == nil || c.council.Over || c.council.Step != c.Step)
}

func waitsSeat(c Card) bool {
	k := c.atWork()
	return k != nil && k.count(seatWaiting) > 0
}

func (a *app) councilPass(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range a.store.cards(ws, "") {
		if len(c.councils()) == 0 && !a.lostBallot(ws, c) {
			continue
		}
		ctx, ok := a.loopAction(ctx, ws, c.Board)
		if !ok {
			continue
		}
		for _, pass := range []func(context.Context, string, string) error{a.mendBallot, a.passSeats, a.postCouncils, a.settleBallot, a.stopStrays} {
			if err := ignoreNoChange(pass(ctx, ws, c.ID)); err != nil {
				errs = append(errs, fmt.Errorf("experts of card #%s: %w", cardNo(c), err))
			}
		}
	}
	return errors.Join(errs...)
}

func (a *app) passSeats(ctx context.Context, ws, card string) error {
	now := a.now()
	c, _ := a.store.card(ws, card)
	if c.tickSeats(now) {
		if _, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
			if !c.tickSeats(now) {
				return errNoChange
			}
			return nil
		}); err != nil && !errors.Is(err, errNoChange) {
			return err
		}
	}
	c, _ = a.store.card(ws, card)
	k := c.atWork()
	if k == nil {
		return nil
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	for _, s := range k.Seats {
		if s.State != seatWorking {
			continue
		}
		if !s.Started {
			a.launchSeat(ws, card, k.ID, s)
			continue
		}
		if a.moveSeat(ws, b, c, k, s) {
			_, err := a.onSeat(ctx, ws, card, k.ID, s.Role, func(_ *Card, cur *seat) error {
				if cur.Run != s.Run || cur.State != seatWorking {
					return errNoChange
				}
				cur.again()
				cur.Tries--
				return nil
			})
			if ignoreNoChange(err) != nil {
				return err
			}
		}
	}
	return nil
}

func (a *app) moveSeat(ws string, b Board, c Card, k *council, s seat) bool {
	if !s.limitedAt(a.now()) || s.LimitBack != nil && !s.LimitBack.After(a.now().Add(moveAfter)) {
		return false
	}
	step, role, ok := seatStep(b, k, s.Role)
	if !ok {
		return false
	}
	infos, known := a.exec.RuntimesNow(ws, b.Repo)
	if !known {
		return false
	}
	open := a.store.openClaims(ws)
	open.drop(s.Agent, c.Board)
	d := a.pick(ws, b, decision{Step: step, Role: role}, a.seatFillers(ws, c, k, role, nil), "", Step{}, func() []RuntimeInfo { return infos }, open)
	return d.Kind == decideClaim && d.Route.Runtime != cmp.Or(s.Runtime, defaultRuntime)
}

func (s *seat) again() {
	s.claim = claim{Card: s.Card, Step: s.claim.Step, Tries: s.Tries}
	s.State, s.Fresh, s.Limited, s.LimitBack = seatWaiting, true, false, nil
}

func (s *seat) crash(fault string) {
	s.Fault = clip(strings.TrimSpace(fault), maxSkipWhy)
	if s.Tries >= seatTries {
		s.miss(whyCrashed)
		return
	}
	s.again()
}

func (s *seat) miss(why string) {
	s.State, s.Why, s.Limited, s.LimitBack, s.WaitsFor = seatMissing, why, false, nil, nil
}

func seatStep(b Board, k *council, name string) (Step, Role, bool) {
	step, ok := stepOf(b, k.Step)
	if !ok {
		return Step{}, Role{}, false
	}
	role, ok := roleOf(b, name)
	return step, role, ok
}

func (a *app) onSeat(ctx context.Context, ws, card, councilID, role string, fn func(c *Card, s *seat) error) (Card, error) {
	return a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		k := c.councilOf(councilID)
		if !c.live(k) {
			return errNoChange
		}
		s := k.seat(role)
		if s == nil {
			return errNoChange
		}
		if err := fn(c, s); err != nil {
			return err
		}
		c.settleSeats(k)
		return nil
	})
}

func (a *app) openCouncil(ctx context.Context, ws string, b Board, c Card, step Step) error {
	if len(a.strays(ws, c)) > 0 {
		return nil
	}
	var from branchFrom
	if c.Branch == "" && (step.Code || startBase(c, b) != "") {
		var ok bool
		var err error
		if from, ok, err = a.readBranches(ctx, ws, b, c, step.ID, committeeOf(step.ID)); err != nil || !ok {
			return err
		}
	}
	if err := a.still(ctx, ws, b.ID); err != nil {
		return err
	}
	_, err := a.store.mutateCard(ctx, ws, c.ID, func(c *Card) error {
		if c.Step != step.ID || !needsCouncil(*c, step) || c.council != nil && !c.council.Posted {
			return errNoChange
		}
		if _, held := a.store.claim(ws, c.ID); held {
			return errNoChange
		}
		k := &council{ID: id.New("fk"), Kind: councilOpinions, Step: step.ID, Opened: a.now(), Seats: a.seatsFor(ws, b, *c, step, step.Experts)}
		c.council, c.State, c.Ask, c.Why, c.LimitBack = k, stateCouncil, "", "", nil
		c.noWait()
		if err := a.nameBranch(ws, c, step, from); err != nil {
			return err
		}
		c.settleSeats(k)
		return nil
	})
	if err == nil {
		a.poke(ws)
	}
	if errors.Is(err, errBaseMoved) {
		return nil
	}
	return ignoreNoChange(err)
}

func (a *app) seatsFor(ws string, b Board, c Card, step Step, roles []string) []seat {
	out := make([]seat, 0, len(roles))
	for _, name := range roles {
		role, ok := roleOf(b, name)
		s := seat{Role: name, Title: cmp.Or(role.Title, name), State: seatWaiting}
		if skip, skipped := skipOf(c, step, name); skipped {
			s.State, s.Why = seatSkipped, skip.Why
		} else if !ok || len(a.roleAgents(ws, role)) == 0 {
			s.State, s.Why = seatMissing, whyNobody
		}
		out = append(out, s)
	}
	return out
}

func (a *app) roleAgents(ws string, role Role) []Agent {
	if kind, _, err := ParseAddress(string(role.Filler)); err == nil && kind == addrModel {
		return []Agent{modelFiller(role.Filler, role)}
	}
	return slices.DeleteFunc(a.store.agents(ws), func(ag Agent) bool { return !fills(ag, role) })
}

func (a *app) seatFillers(ws string, c Card, k *council, role Role, open loads) []Agent {
	out := a.roleAgents(ws, role)
	var prev Address
	for _, p := range slices.Backward(a.store.pastRuns(ws, c.ID)) {
		if p.Seat == role.ID && p.Step == k.Step {
			prev = p.Agent
			break
		}
	}
	rank := func(ag Agent) int {
		if ag.address() == prev {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(x, y Agent) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), cmp.Compare(open[x.address()].Total, open[y.address()].Total), cmp.Compare(open[x.address()].on(c.Board), open[y.address()].on(c.Board)))
	})
	return out
}

func (a *app) takeSeats(ctx context.Context, ws string, b Board, c Card, rts *runtimeReader, first bool) (later bool, err error) {
	k := c.atWork()
	var errs []error
	for _, s := range k.Seats {
		if s.State != seatWaiting {
			continue
		}
		held, err := a.takeSeat(ctx, ws, b, c, k, s, rts, first)
		later, errs = later || held, append(errs, ignoreNoChange(err))
	}
	return later, errors.Join(errs...)
}

func (a *app) takeSeat(ctx context.Context, ws string, b Board, c Card, k *council, s seat, rts *runtimeReader, first bool) (later bool, err error) {
	step, role, ok := seatStep(b, k, s.Role)
	open := a.store.openClaims(ws)
	for {
		d := decision{Kind: decideNobody}
		if ok {
			d = a.pick(ws, b, decision{Step: step, Role: role}, a.seatFillers(ws, c, k, role, open), "", Step{}, func() []RuntimeInfo { return rts.of(b.Repo) }, open)
		}
		if d.Kind != decideClaim {
			return false, a.holdSeat(ctx, ws, c.ID, k.ID, s, d)
		}
		if first && d.goesOn(b, open) {
			return true, nil
		}
		addr := d.Agent.address()
		if err := a.still(ctx, ws, b.ID); err != nil {
			return false, err
		}
		full := false
		var taken seat
		_, err := a.onSeat(ctx, ws, c.ID, k.ID, s.Role, func(c *Card, cur *seat) error {
			if cur.State != seatWaiting {
				return errNoChange
			}
			if full = !mayTake(d.Agent, a.store.openClaims(ws)[addr], b.ID); full {
				return errNoChange
			}
			cur.claim = claim{Card: c.ID, Step: k.Step, Agent: addr, Run: id.New("fs"), At: a.now(), Tries: cur.Tries + 1, Runtime: d.Route.Runtime, Model: d.Route.Model, Effort: d.Route.Effort}
			cur.State, cur.Why, cur.Limited, cur.LimitBack, cur.WaitsFor, cur.Nudges, cur.Idles = seatWorking, "", false, nil, nil, 0, 0
			if past, ok := a.seatRun(ws, *c, k.Step, s.Role, addr, d.Route.Runtime); ok && !cur.Fresh {
				cur.Run, cur.Reuse, cur.BoardTexts = past.Run, true, past.BoardTexts
				taken = *cur
				return nil
			}
			taken = *cur
			return a.store.setPastLocked(ctx, ws, c.ID, pastRun{Run: cur.Run, Step: k.Step, Agent: addr, Runtime: cur.Runtime, Seat: s.Role})
		})
		switch {
		case full:
			open.shut(addr)
			continue
		case err != nil:
			return false, err
		}
		a.launchSeat(ws, c.ID, k.ID, taken)
		return false, nil
	}
}

func (a *app) holdSeat(ctx context.Context, ws, card, councilID string, s seat, d decision) error {
	want := s
	want.WaitsFor = nil
	switch d.Kind {
	case decideNobody:
		want.miss(whyNobody)
	case decideBlock:
		want.miss(d.Why)
	case decideLimit:
		want.Limited, want.LimitBack, want.Limit = true, d.Route.Until, d.Route.Limit
		want.Why = "waits for the limit"
	case decideSignIn:
		want.Limited, want.LimitBack, want.Limit = true, nil, nil
		want.Why = d.Why
	default:
		want.Limited, want.LimitBack, want.Why, want.WaitsFor = false, nil, "", d.Busy
	}
	if want.State == s.State && want.Limited == s.Limited && want.Why == s.Why && sameTime(want.LimitBack, s.LimitBack) && sameLimit(want.Limit, s.Limit) && sameBusy(want.WaitsFor, s.WaitsFor) {
		return nil
	}
	_, err := a.onSeat(ctx, ws, card, councilID, s.Role, func(_ *Card, cur *seat) error {
		if cur.State != seatWaiting {
			return errNoChange
		}
		cur.State, cur.Why, cur.Limited, cur.LimitBack, cur.Limit, cur.WaitsFor = want.State, want.Why, want.Limited, want.LimitBack, want.Limit, want.WaitsFor
		return nil
	})
	if err == nil && want.State == seatMissing {
		a.poke(ws)
	}
	return err
}

func (a *app) seatRun(ws string, c Card, step, role string, agent Address, runtime string) (pastRun, bool) {
	for _, p := range slices.Backward(a.store.pastRuns(ws, c.ID)) {
		if p.Seat != role || p.Step != step || p.Agent != agent || cmp.Or(p.Runtime, defaultRuntime) != cmp.Or(runtime, defaultRuntime) {
			continue
		}
		if s := c.council.seatOf(p.Run); s != nil && s.State == seatMissing {
			return pastRun{}, false
		}
		return p, true
	}
	return pastRun{}, false
}

func (a *app) launchSeat(ws, card, councilID string, s seat) {
	a.launchAsync(ws, seatKey(s.Run), func(ctx context.Context) error {
		return a.startSeat(ctx, ws, card, councilID, s.Role, s.Run)
	}, func(err error, _ int) {
		a.seatNotStarted(ws, card, councilID, s, err)
	})
}

func (a *app) startSeat(ctx context.Context, ws, card, councilID, role, run string) error {
	c, ok := a.store.card(ws, card)
	if !ok {
		return nil
	}
	k := c.councilOf(councilID)
	if !c.live(k) {
		return nil
	}
	s := k.seat(role)
	if s == nil || s.Run != run || s.State != seatWorking || s.Started {
		return nil
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	step, r, ok := seatStep(b, k, role)
	if !ok {
		return fmt.Errorf("the board has no step %q or no role %q", k.Step, role)
	}
	ag, ok := a.seatAgent(ws, r, s.Agent)
	if !ok {
		return errAgentNotFound
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	place, err := a.stepPlace(ctx, ws, c, b, step)
	if err != nil {
		return err
	}
	pages := a.readPages(ctx, ws, ag.Knowledge)
	in := expertInput{Place: place, Card: c, Board: b, Step: step, Council: k, Seat: *s, Agent: ag, Notes: a.promptNotes(ctx, ws, ag.ID), Pages: pages, Thread: a.tl.list(ws, c.ID, 0, tailEntries), Patch: noDiffYet}
	if k.Kind == councilVotes && step.Code {
		in.Stat, in.Patch = a.readDiff(ctx, b, c)
	}
	prompt := expertPrompt(in)
	if err := a.still(ctx, ws, b.ID); err != nil {
		return err
	}
	if !s.BoardTexts && len(instructionLines(b, seatWork(*s))) > 0 {
		if err := a.store.updatePast(ctx, ws, c.ID, run, func(p *pastRun) { p.BoardTexts = true }); err != nil {
			return err
		}
	}
	if s.Reuse {
		if err := a.wakeSeat(ctx, ws, c.ID, run, prompt); err != nil {
			return err
		}
	} else {
		ref := cardRef(c, b, step)
		ref.Role, ref.Expert = s.Title, true
		start := StepStart{
			Workspace: ws, Card: c.ID, Ref: ref, Step: step.ID, Kind: kindReview, Size: sizeOther, Model: s.Model, Effort: s.Effort,
			Prompt: prompt, Base: startBase(c, b), Repo: b.Repo, Worktree: place.Path, Under: a.under(ws, c), Knowledge: pages, Run: run, Runtime: cmp.Or(s.Runtime, defaultRuntime),
		}
		if step.Code {
			start.onBranch(b, c)
		}
		if _, err := a.exec.StartStep(ctx, start); err != nil {
			return err
		}
	}
	keep, cancel := context.WithTimeout(withAction(context.WithoutCancel(ctx)), writeTimeout)
	defer cancel()
	_, err = a.onSeat(keep, ws, card, councilID, role, func(_ *Card, cur *seat) error {
		if cur.Run != run || cur.Started {
			return errNoChange
		}
		cur.Started, cur.Fails = true, 0
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) seatAgent(ws string, r Role, addr Address) (Agent, bool) {
	kind, ref, err := ParseAddress(string(addr))
	switch {
	case err != nil:
		return Agent{}, false
	case kind == addrModel:
		return modelFiller(addr, r), true
	}
	return a.store.agent(ws, ref)
}

func (a *app) wakeSeat(ctx context.Context, ws, card, run, text string) error {
	if !a.runOpen(ws, card, run) {
		if err := a.exec.Reopen(ctx, run); err != nil {
			return fmt.Errorf("reopen its session: %w", err)
		}
	}
	if err := a.store.reopenPast(ctx, ws, card, run, false); err != nil {
		return err
	}
	if err := a.stillCard(ctx, ws, card); err != nil {
		return err
	}
	return a.exec.Deliver(ctx, Delivery{Card: card, Run: run, Text: text, Wake: true})
}

func (a *app) seatNotStarted(ws, card, councilID string, s seat, err error) {
	ctx, cancel := context.WithTimeout(withAction(context.WithoutCancel(a.pl.bg)), writeTimeout)
	defer cancel()
	_, saved := a.onSeat(ctx, ws, card, councilID, s.Role, func(_ *Card, cur *seat) error {
		if cur.Run != s.Run || cur.State != seatWorking || cur.Started {
			return errNoChange
		}
		cur.Fails++
		switch {
		case cur.Reuse && (errors.Is(err, errUnknownRun) || cur.Fails >= maxStartFails):
			cur.again()
			cur.Tries--
		case cur.Fails >= maxStartFails:
			cur.miss(whyNoStart + err.Error())
		}
		return nil
	})
	if ignoreNoChange(saved) != nil {
		fmt.Fprintf(os.Stderr, "factory: count the failed start of run %s: %v\n", s.Run, saved)
	}
}

func opinionCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args opinionArgs) (any, error) {
	said := opinion{Reason: strings.TrimSpace(args.Reason), Change: strings.TrimSpace(args.Change), At: a.now()}
	switch {
	case !slices.Contains(councilWords, args.Word):
		return nil, errOpinionWord
	case said.Reason == "":
		return nil, errOpinionReason
	case len([]rune(said.Reason))+len([]rune(said.Change)) > maxPost:
		return nil, errOpinionLong
	}
	ws := cmd.WorkspaceID
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return nil, errNotSeated
	}
	turn := a.exec.Turn(run)
	var reply opinionReply
	_, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		k := c.councilOf(args.Council)
		s := k.seatOf(run)
		switch {
		case k == nil || s == nil && !c.live(k):
			return errCouncilGone
		case s == nil:
			return errNotSeated
		case s.State == seatIn:
			return errOpinionTwice
		case !c.live(k) || s.State != seatWorking && s.State != seatMissing:
			return errCouncilGone
		}
		if err := a.store.setOpinionLocked(ctx, ws, c.ID, k.ID, s.Role, said); err != nil {
			return err
		}
		if err := a.store.updatePastLocked(ctx, ws, c.ID, run, func(p *pastRun) { p.Turn = turn }); err != nil {
			return err
		}
		a.closeQuestions(ws, c.ID, run, put, verdictDropped, whyNoAsk)
		s.State, s.Word, s.Why, s.Started, s.Limited, s.LimitBack = seatIn, args.Word, "", true, false, nil
		closed := c.settleSeats(k)
		reply = opinionReply{In: k.count(seatIn), Of: len(k.Seats) - k.leftOut(), Closed: closed}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.endedAsk(ctx, ws, args.Card, run)
	return reply, nil
}

func (k *council) leftOut() int {
	n := 0
	for _, s := range k.Seats {
		if s.State == seatSkipped && !s.ByUser {
			n++
		}
	}
	return n
}

func councilSkipCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args councilSkipArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlySkip
	}
	ws := cmd.WorkspaceID
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		k := c.councilOf(args.Council)
		if !c.live(k) {
			return errSeatClosed
		}
		s := k.seat(args.Role)
		if s == nil || !s.open() {
			return errSeatClosed
		}
		a.closeQuestions(ws, c.ID, s.Run, put, verdictDropped, whyWentOn)
		s.State, s.Why, s.ByUser, s.Limited, s.LimitBack = seatSkipped, whyWentOn, true, false, nil
		c.settleSeats(k)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.withColumn(ws, c), nil
}

func (a *app) postCouncils(ctx context.Context, ws, card string) error {
	c, ok := a.store.card(ws, card)
	if !ok {
		return nil
	}
	for _, k := range []*council{c.council, c.ballot} {
		if k == nil || k.Posted || !k.Closed && !k.Over {
			continue
		}
		if err := a.postCouncil(ctx, ws, c, k); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) postCouncil(ctx context.Context, ws string, c Card, k *council) error {
	by := committeeOf(k.Step)
	var entries []Entry
	for _, s := range k.inOrder() {
		if s.State != seatIn {
			continue
		}
		if said, ok := a.store.opinion(ws, c.ID, k.ID, s.Role); ok {
			entries = append(entries, Entry{ID: councilEntryID(k.ID, s.Role), At: said.At, Kind: k.entryKind(), By: s.Agent, Step: k.Step, Text: said.text(), Run: s.Run, Council: k.ID, Role: s.Role, Word: s.Word})
		}
	}
	r, _ := a.store.request(ws, k.Request)
	if k.Outcome == outcomeBack && c.Loops[k.Step+reviseKey] >= reviseCap {
		k.Outcome = outcomeUser
	}
	entries = append(entries, Entry{ID: councilEntryID(k.ID, "mark/"), Kind: entryMark, By: by, Step: k.Step, Council: k.ID, Text: k.markText(r.Verdict != nil && isUserAddress(r.Verdict.By) && r.Verdict.Kind != verdictDropped)})
	if _, err := a.record(ctx, ws, c, entries); err != nil {
		return err
	}
	if err := a.store.dropOpinions(ctx, ws, c.ID, k.ID); err != nil {
		return err
	}
	_, err := a.store.mutateCard(ctx, ws, c.ID, func(c *Card) error {
		cur := c.councilOf(k.ID)
		if cur == nil || cur.Posted {
			return errNoChange
		}
		cur.Posted = true
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) strays(ws string, c Card) []pastRun {
	ks := c.councils()
	if len(ks) == 0 {
		return nil
	}
	return slices.DeleteFunc(a.store.pastRuns(ws, c.ID), func(p pastRun) bool { return p.Seat == "" || p.Ended || p.Woken || !strayRun(c, ks, p) })
}

func strayRun(c Card, ks []*council, p pastRun) bool {
	if s := c.atWork().seat(p.Seat); s != nil && (s.Run == p.Run && s.State != seatSkipped || s.State == seatWaiting && !s.Fresh) {
		return false
	}
	named, kept, here := false, false, false
	for _, k := range ks {
		here = here || k.Step == p.Step
		s := k.seatOf(p.Run)
		if s == nil {
			continue
		}
		named = true
		switch {
		case s.State == seatIn:
			kept = true
		case s.State == seatWorking || s.State == seatSkipped:
			return true
		}
	}
	return !kept && (named || here)
}

func (a *app) stopStrays(ctx context.Context, ws, card string) error {
	c, ok := a.store.card(ws, card)
	if !ok {
		return nil
	}
	var errs []error
	for _, p := range a.strays(ws, c) {
		if a.isStarting(seatKey(p.Run)) {
			continue
		}
		if err := a.stopRun(ctx, ws, card, p.Run); err != nil {
			errs = append(errs, err)
			continue
		}
		a.dropQuestions(ctx, ws, card, p.Run)
	}
	return errors.Join(errs...)
}

func (a *app) seatOfRun(ws, card, run string) (string, bool) {
	for _, p := range a.store.pastRuns(ws, card) {
		if p.Run == run {
			return p.Seat, p.Seat != ""
		}
	}
	return "", false
}

func (a *app) seatEvent(ctx context.Context, ev ExecEvent) bool {
	ws := ev.Workspace
	if _, ok := a.seatOfRun(ws, ev.Card, ev.Run); !ok || ev.Kind == execLanded {
		return false
	}
	var err error
	switch ev.Kind {
	case execStarted:
		err = a.runSeat(ctx, ev, func(s *seat) { s.Started = true })
	case execAsks:
		err = a.asksOrEnds(ctx, ev)
	case execAnswered:
		err = a.answered(ctx, ev)
	case execLimit:
		err = a.runSeat(ctx, ev, func(s *seat) { s.Limited, s.LimitBack, s.Limit = true, ev.Until, ev.Limit })
	case execLimitOver:
		err = a.runSeat(ctx, ev, func(s *seat) { s.Limited, s.LimitBack = false, nil })
	case execQuiet:
		a.finishedTurn(ctx, ev)
		a.dropQuestions(ctx, ws, ev.Card, ev.Run)
		err = a.nudgeSeat(ctx, ev, nudgeText, seatNudges, func(s *seat) *int { return &s.Nudges })
	case execIdle:
		if _, asks := openQuestion(a.store.requestsOf(ws, ev.Card), ev.Run); !asks {
			err = a.nudgeSeat(ctx, ev, goOnText, seatIdles, func(s *seat) *int { return &s.Idles })
		}
	case execEnded, execFailed:
		if ev.Kind == execEnded {
			err = a.store.endPast(ctx, ws, ev.Card, ev.Run)
		} else {
			a.sentFailed(ctx, ev)
		}
		a.dropQuestions(ctx, ws, ev.Card, ev.Run)
		err = errors.Join(err, a.runSeat(ctx, ev, func(s *seat) { s.crash(ev.Text) }))
	}
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: event %s of expert run %s: %v\n", ev.Kind, ev.Run, err)
	}
	return true
}

func (a *app) seatAwaited(ev ExecEvent) bool {
	c, _ := a.store.card(ev.Workspace, ev.Card)
	_, s := c.liveSeat(ev.Run)
	return s != nil && s.State == seatWorking
}

func (a *app) runSeat(ctx context.Context, ev ExecEvent, fn func(*seat)) error {
	c, _ := a.store.card(ev.Workspace, ev.Card)
	k, s := c.liveSeat(ev.Run)
	if s == nil {
		return nil
	}
	_, err := a.onSeat(ctx, ev.Workspace, ev.Card, k.ID, s.Role, func(_ *Card, cur *seat) error {
		if cur.Run != ev.Run || cur.State != seatWorking {
			return errNoChange
		}
		fn(cur)
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) nudgeSeat(ctx context.Context, ev ExecEvent, text string, most int, count func(*seat) *int) error {
	c, _ := a.store.card(ev.Workspace, ev.Card)
	k, s := c.liveSeat(ev.Run)
	if s == nil || s.State != seatWorking || !s.Started {
		return nil
	}
	if *count(s) >= most {
		return a.runSeat(ctx, ev, func(s *seat) { s.miss(whySilentSeat) })
	}
	if err := a.still(ctx, ev.Workspace, c.Board); err != nil {
		return err
	}
	if err := a.exec.Deliver(ctx, Delivery{Card: c.ID, Run: ev.Run, Text: fmt.Sprintf(text, c.ID, k.ID), Wake: true}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: remind expert run %s: %v\n", ev.Run, err)
		return a.runSeat(ctx, ev, func(s *seat) { s.crash(err.Error()) })
	}
	return a.runSeat(ctx, ev, func(s *seat) { *count(s)++ })
}
