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
	councils "clubmate/plugins/factory/internal/council"
)

const (
	kindReview  = "review"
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

var askTexts = map[string]string{councils.AskRemind: nudgeText, councils.AskGoOn: goOnText}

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

type cardSeats struct{ a *app }

var _ councils.Owner = cardSeats{}

func seatKey(run string) string { return councils.StartKey(run) }

func seatRef(ws, card string, k *council) councils.Ref {
	return councils.Ref{Workspace: ws, ID: card, Council: k.ID}
}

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
	if err := a.leaveCouncils(ctx, ws, card); err != nil {
		return err
	}
	c, _ := a.store.card(ws, card)
	k := c.atWork()
	if k == nil {
		return nil
	}
	if _, ok := a.store.board(ws, c.Board); !ok {
		return errBoardNotFound
	}
	return a.seats.Tick(ctx, seatRef(ws, card, k), k.limitRule())
}

func (a *app) launchSeats(ws, key string, run func(ctx context.Context) error) {
	a.launchAsync(ws, key, run, func(error, int) {})
}

func (a *app) leaveCouncils(ctx context.Context, ws, card string) error {
	gone := func(c Card) []*council {
		return slices.DeleteFunc(c.councils(), func(k *council) bool { return !k.Open() || c.live(k) })
	}
	if c, _ := a.store.card(ws, card); len(gone(c)) == 0 {
		return nil
	}
	_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		left := gone(*c)
		if len(left) == 0 {
			return errNoChange
		}
		for _, k := range left {
			k.leave()
		}
		return nil
	})
	return ignoreNoChange(err)
}

func (o cardSeats) Read(ref councils.Ref) (councils.Council, bool) {
	c, _ := o.a.store.card(ref.Workspace, ref.ID)
	k := c.councilOf(ref.Council)
	if !c.live(k) {
		return councils.Council{}, false
	}
	return k.Council, true
}

func (o cardSeats) Edit(ctx context.Context, ref councils.Ref, fn func(c *councils.Council) error) error {
	_, err := o.a.store.mutateCard(ctx, ref.Workspace, ref.ID, func(c *Card) error {
		k := c.councilOf(ref.Council)
		if !c.live(k) {
			return councils.ErrOver
		}
		if err := fn(&k.Council); err != nil {
			return err
		}
		c.settleSeats(k)
		return nil
	})
	return err
}

func (o cardSeats) Free(councils.Ref, councils.Council, seat) councils.Room { return councils.Room{} }

func (o cardSeats) Move(ref councils.Ref, _ councils.Council, s seat) bool {
	c, _ := o.a.store.card(ref.Workspace, ref.ID)
	b, ok := o.a.store.board(ref.Workspace, c.Board)
	k := c.councilOf(ref.Council)
	return ok && k != nil && o.a.moveSeat(ref.Workspace, b, c, k, s)
}

func (o cardSeats) Start(ctx context.Context, ref councils.Ref, s seat) error {
	return seatStart(o.a.startSeat(ctx, ref, s))
}

func seatStart(err error) error {
	switch {
	case errors.Is(err, errUnknownRun):
		return fmt.Errorf("%s%w: %w", whyNoStart, err, councils.ErrGone)
	case err != nil:
		return fmt.Errorf("%s%w", whyNoStart, err)
	}
	return nil
}

func (o cardSeats) Remind(ctx context.Context, ref councils.Ref, s seat, ask string) error {
	if err := o.a.stillCard(ctx, ref.Workspace, ref.ID); err != nil {
		return fmt.Errorf("%w: %w", councils.ErrNotNow, err)
	}
	if err := o.a.exec.Deliver(ctx, Delivery{Card: ref.ID, Run: s.Run, Text: fmt.Sprintf(askTexts[ask], ref.ID, ref.Council), Wake: true}); err != nil {
		return errors.New(clip(strings.TrimSpace(err.Error()), maxSkipWhy))
	}
	return nil
}

func (a *app) moveSeat(ws string, b Board, c Card, k *council, s seat) bool {
	if !s.LimitedAt(a.now()) || s.LimitBack != nil && !s.LimitBack.After(a.now().Add(moveAfter)) {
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

func seatStep(b Board, k *council, name string) (Step, Role, bool) {
	step, ok := stepOf(b, k.Step)
	if !ok {
		return Step{}, Role{}, false
	}
	role, ok := roleOf(b, name)
	return step, role, ok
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
		k := &council{Council: councils.Council{ID: id.New("fk"), Opened: a.now(), Seats: a.seatsFor(ws, b, *c, step, step.Experts)}, Kind: councilOpinions, Step: step.ID}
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
		s := councils.NewSeat(name, cmp.Or(role.Title, name))
		if skip, skipped := skipOf(c, step, name); skipped {
			s.LeaveOut(skip.Why)
		} else if !ok || len(a.roleAgents(ws, role)) == 0 {
			s.Miss(whyNobody)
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
		later, errs = later || held, append(errs, err)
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
			return false, a.holdSeat(ctx, ws, c.ID, k, s, d)
		}
		if first && d.goesOn(b, open) {
			return true, nil
		}
		addr := d.Agent.address()
		if err := a.still(ctx, ws, b.ID); err != nil {
			return false, err
		}
		full := false
		err := a.seats.Take(ctx, seatRef(ws, c.ID, k), s.Role, func(cur seat) (councils.Work, error) {
			if full = !mayTake(d.Agent, a.store.openClaims(ws)[addr], b.ID); full {
				return councils.Work{}, councils.ErrNoChange
			}
			w := councils.Work{Card: c.ID, Step: k.Step, Agent: addr, Run: id.New("fs"), Runtime: d.Route.Runtime, Model: d.Route.Model, Effort: d.Route.Effort}
			now, _ := a.store.card(ws, c.ID)
			if past, ok := a.seatRun(ws, now, k.Step, s.Role, addr, d.Route.Runtime); ok && !cur.Fresh {
				w.Run, w.Reuse, w.BoardTexts = past.Run, true, past.BoardTexts
				return w, nil
			}
			return w, a.store.setPastLocked(ctx, ws, c.ID, pastRun{Run: w.Run, Step: k.Step, Agent: addr, Runtime: w.Runtime, Seat: s.Role})
		})
		if err != nil || !full {
			return false, err
		}
		open.shut(addr)
	}
}

func (a *app) holdSeat(ctx context.Context, ws, card string, k *council, s seat, d decision) error {
	var h councils.Hold
	switch d.Kind {
	case decideNobody:
		h = councils.Hold{Missing: true, Why: whyNobody}
	case decideBlock:
		h = councils.Hold{Missing: true, Why: d.Why}
	case decideLimit:
		h = councils.Hold{Limited: true, Back: d.Route.Until, Limit: d.Route.Limit, Why: "waits for the limit"}
	case decideSignIn:
		h = councils.Hold{Limited: true, Why: d.Why}
	default:
		h = councils.Hold{Busy: d.Busy}
	}
	err := a.seats.Hold(ctx, seatRef(ws, card, k), s.Role, h)
	if err == nil && h.Missing {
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

func (a *app) startSeat(ctx context.Context, ref councils.Ref, s seat) error {
	ws, run := ref.Workspace, s.Run
	c, _ := a.store.card(ws, ref.ID)
	k := c.councilOf(ref.Council)
	if k == nil {
		return errCouncilGone
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	step, r, ok := seatStep(b, k, s.Role)
	if !ok {
		return fmt.Errorf("the board has no step %q or no role %q", k.Step, s.Role)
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
	in := expertInput{Place: place, Card: c, Board: b, Step: step, Council: k, Seat: s, Agent: ag, Notes: a.promptNotes(ctx, ws, ag.ID), Pages: pages, Thread: a.tl.list(ws, c.ID, 0, tailEntries), Patch: noDiffYet}
	if k.Kind == councilVotes && step.Code {
		in.Stat, in.Patch = a.readDiff(ctx, b, c)
	}
	prompt := expertPrompt(in)
	if err := a.still(ctx, ws, b.ID); err != nil {
		return err
	}
	if !s.BoardTexts && len(instructionLines(b, seatWork(s))) > 0 {
		if err := a.store.updatePast(ctx, ws, c.ID, run, func(p *pastRun) { p.BoardTexts = true }); err != nil {
			return err
		}
	}
	if s.Reuse {
		return a.wakeSeat(ctx, ws, c.ID, run, prompt)
	}
	shown := cardRef(c, b, step)
	shown.Role, shown.Expert = s.Title, true
	start := StepStart{
		Workspace: ws, Card: c.ID, Ref: shown, Step: step.ID, Kind: kindReview, Size: sizeOther, Model: s.Model, Effort: s.Effort,
		Prompt: prompt, Base: startBase(c, b), Repo: b.Repo, Worktree: place.Path, Under: a.under(ws, c), Knowledge: pages, Run: run, Runtime: cmp.Or(s.Runtime, defaultRuntime),
	}
	if step.Code {
		start.onBranch(b, c)
	}
	_, err = a.exec.StartStep(ctx, start)
	return err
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
		if err := c.hearOpinion(k, run, args.Word); err != nil {
			return err
		}
		if err := a.store.setOpinionLocked(ctx, ws, c.ID, k.ID, k.seatOf(run).Role, said); err != nil {
			return err
		}
		if err := a.store.updatePastLocked(ctx, ws, c.ID, run, func(p *pastRun) { p.Turn = turn }); err != nil {
			return err
		}
		a.closeQuestions(ws, c.ID, run, put, verdictDropped, whyNoAsk)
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

func (c Card) hearOpinion(k *council, run, word string) error {
	if k == nil {
		return errCouncilGone
	}
	live := c.live(k)
	switch err := k.Answer(run, word); {
	case errors.Is(err, councils.ErrTwice):
		return errOpinionTwice
	case !live || errors.Is(err, councils.ErrOver) || errors.Is(err, councils.ErrNotAsked):
		return errCouncilGone
	case err != nil:
		return errNotSeated
	}
	return nil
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
		if !k.Skip(args.Role, whyWentOn) {
			return errSeatClosed
		}
		a.closeQuestions(ws, c.ID, k.seat(args.Role).Run, put, verdictDropped, whyWentOn)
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
		err = a.runSeat(ctx, ev, councils.SeatEvent{Kind: councils.EventStarted})
	case execAsks:
		err = a.asksOrEnds(ctx, ev)
	case execAnswered:
		err = a.answered(ctx, ev)
	case execLimit:
		err = a.runSeat(ctx, ev, councils.SeatEvent{Kind: councils.EventLimit, Back: ev.Until, Limit: ev.Limit})
	case execLimitOver:
		err = a.runSeat(ctx, ev, councils.SeatEvent{Kind: councils.EventLimitOver})
	case execQuiet:
		a.finishedTurn(ctx, ev)
		a.dropQuestions(ctx, ws, ev.Card, ev.Run)
		err = a.runSeat(ctx, ev, councils.SeatEvent{Kind: councils.EventTurnEnded, Why: whySilentSeat})
	case execIdle:
		if _, asks := openQuestion(a.store.requestsOf(ws, ev.Card), ev.Run); !asks {
			err = a.runSeat(ctx, ev, councils.SeatEvent{Kind: councils.EventStill, Why: whySilentSeat})
		}
	case execEnded, execFailed:
		if ev.Kind == execEnded {
			err = a.store.endPast(ctx, ws, ev.Card, ev.Run)
		} else {
			a.sentFailed(ctx, ev)
		}
		a.dropQuestions(ctx, ws, ev.Card, ev.Run)
		err = errors.Join(err, a.runSeat(ctx, ev, seatGone(ev.Text)))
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

func seatGone(fault string) councils.SeatEvent {
	return councils.SeatEvent{Kind: councils.EventGone, Why: clip(strings.TrimSpace(fault), maxSkipWhy)}
}

func (a *app) runSeat(ctx context.Context, ev ExecEvent, said councils.SeatEvent) error {
	c, _ := a.store.card(ev.Workspace, ev.Card)
	k, s := c.liveSeat(ev.Run)
	if s == nil {
		return nil
	}
	return a.seats.Event(ctx, seatRef(ev.Workspace, ev.Card, k), ev.Run, said)
}
