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

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	defaultBase     = "main"
	revertSuffix    = "~revert"
	landKey         = "land/"
	maxLandRefusals = 2
	shortCommit     = 9

	markLanded       = "landed "
	markRefused      = "landing refused: "
	markRevertLanded = "revert landed "
	markReverted     = "reverted by you"
	markNoRevert     = "the revert did not land: "
	revertLimit      = 110 * time.Second
	whyRefusedTwice  = "the landing was refused twice: "
	whyLandFailed    = "the landing failed: "
)

var (
	errNoCodeStep      = errors.New("the board has no code step to start a run on")
	errNoDeveloper     = errors.New("no agent can take the role of the first code step now")
	errUserOnlyRevert  = errors.New("only the user can revert a card")
	errNotLanded       = errors.New("only a done card that landed can be reverted")
	errAlreadyReverted = errors.New("this card was reverted already")
	errRevertShared    = errors.New("Accept and land of this epic has the commit already: add a card that fixes it, or revert Accept and land when it is done")
)

type revertArgs struct {
	Card string `json:"card"`
}

type codeStart struct {
	Key      string
	Branch   string
	Prompt   func(Agent) string
	Remote   string
	Remember bool
}

func revertCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args revertArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyRevert
	}
	if err := mayWake(ctx, wakesAgent); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if err := checkRevertable(c, a.store.acceptStarted(ws, c)); err != nil {
		return nil, err
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	by := ""
	if undoable(c) {
		access, err := a.accessNow(ctx, ws, b, c)
		if err != nil {
			return nil, err
		}
		by = access.Account
	}
	commit := c.Landing.Commit
	if !undoable(c) {
		if err := a.openTarget(ctx, ws, c, b, openBaseTimeout); err != nil {
			return nil, err
		}
	}
	if _, err := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if err := checkRevertable(*cur, a.store.acceptStarted(ws, *cur)); err != nil {
			return err
		}
		cur.Landing.Reverted, cur.Landing.RevertBy = true, by
		if !undoable(*cur) {
			cur.Landing.RevertRun = ""
		}
		return nil
	}); err != nil {
		return nil, err
	}
	into := landsIn(c, b)
	text, remote := revertPrompt(c, commit, into), ""
	if undoable(c) {
		text, remote = undoPrompt(c), c.PR.Base
	}
	run, err := a.startCodeRun(ctx, ws, c, b, codeStart{Key: c.ID + revertSuffix, Branch: revertBranch(b, c, commit), Remote: remote, Prompt: func(ag Agent) string {
		return sections(text, a.landerMemory(ctx, ws, ag), fmt.Sprintf(threadPointer, c.ID))
	}})
	if err != nil {
		a.store.unmarkReverted(context.WithoutCancel(ctx), ws, c.ID)
		return nil, err
	}
	if err = a.askRevert(ctx, ws, c, run, into); err != nil {
		a.store.unmarkReverted(context.WithoutCancel(ctx), ws, c.ID)
		return nil, fmt.Errorf("the revert run %s started; asking it to land failed: %w", run, err)
	}
	cur, _ := a.store.card(ws, c.ID)
	if _, err := a.record(ctx, ws, cur, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: cur.Step, Text: markReverted, Run: run}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, cur), nil
}

func (a *app) askRevert(ctx context.Context, ws string, c Card, run, into string) error {
	if undoable(c) {
		return a.askUndo(ctx, ws, c.ID, run)
	}
	if err := a.store.keepRevertRun(ctx, ws, c.ID, run); err != nil {
		return err
	}
	return a.exec.Land(ctx, run, into, "")
}

// checkRevertable says why the commit of the card can not be reverted. AcceptStarted says that Accept and land of its epic has the commit already.
func checkRevertable(c Card, acceptStarted bool) error {
	switch {
	case c.State != stateDone || c.Landing == nil || c.Landing.Commit == "" && !undoable(c):
		return errNotLanded
	case c.Landing.Reverted:
		return errAlreadyReverted
	case acceptStarted && c.landsShared():
		return errRevertShared
	}
	return nil
}

func (s *store) unmarkReverted(ctx context.Context, ws, card string) {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.Landing == nil {
			return errNoChange
		}
		c.Landing.Reverted, c.Landing.RevertRun = false, ""
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: unmark revert of card %s: %v\n", card, err)
	}
}

func landsNext(c Card) bool {
	return c.Landing != nil && c.Landing.Go && !c.Landing.Asked && c.State == stateQueued
}

func (a *app) landPass(ctx context.Context, ws string) error {
	errs := []error{a.store.endLets(ctx, ws)}
	reads, cancel := context.WithTimeout(ctx, a.riskLimit())
	defer cancel()
	for _, c := range a.store.cardsAll(ws, "") {
		if !landsNext(c) {
			continue
		}
		if c.Landing.asksPR() {
			a.askLater(ws, c)
			continue
		}
		if b, ok := a.store.board(ws, c.Board); ok && startBase(c, b) != "" {
			a.landInBase(ws, c)
			continue
		}
		if err := a.requestLanding(ctx, reads, ws, c); err != nil {
			errs = append(errs, fmt.Errorf("land card #%s: %w", cardNo(c), err))
		}
	}
	return errors.Join(errs...)
}

func (a *app) landInBase(ws string, c Card) {
	key := landKey + c.ID
	a.launchAsync(ws, key, func(ctx context.Context) error {
		cur, ok := a.store.card(ws, c.ID)
		if !ok || !landsNext(cur) {
			return nil
		}
		b, ok := a.store.board(ws, cur.Board)
		if !ok {
			return errBoardNotFound
		}
		if err := a.openTarget(ctx, ws, cur, b, startTimeout); err != nil {
			return err
		}
		reads, cancel := context.WithTimeout(ctx, a.riskLimit())
		defer cancel()
		return a.requestLanding(ctx, reads, ws, cur)
	}, func(err error, tries int) {
		if errors.Is(err, errBaseGone) || tries >= maxStartFails && opensNot(err) {
			a.blockLanding(ws, c.ID, err)
			a.forgetFails(key)
		}
	})
}

func (a *app) openTarget(ctx context.Context, ws string, c Card, b Board, limit time.Duration) error {
	base := startBase(c, b)
	if base == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_, err := a.exec.OpenBase(ctx, ws, b.Repo, base)
	return err
}

func (a *app) blockLanding(ws, card string, cause error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(a.pl.bg), writeTimeout)
	defer cancel()
	var by Address
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok || !landsNext(*c) {
			return errNoChange
		}
		by = a.store.landBy(ws, *c, b)
		c.State, c.Why = stateBlocked, whyNotLanded+cause.Error()
		c.stick(stuckKind(cause), landsIn(*c, b), c.Why)
		return nil
	})
	if err == nil {
		_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: c.Why}})
	}
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: block the landing of card %s: %v\n", card, err)
	}
}

func (a *app) requestLanding(ctx, reads context.Context, ws string, c Card) error {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	if _, asking := a.landing.LoadOrStore(c.ID, true); asking {
		return nil
	}
	defer a.landing.Delete(c.ID)
	c, ok = a.store.card(ws, c.ID)
	if !ok || !landsNext(c) {
		return nil
	}
	if held, err := a.holdLanding(ctx, reads, ws, b, c); held || err != nil {
		return err
	}
	if c.Landing.asksPR() {
		return nil
	}
	into := landsIn(c, b)
	run, err := a.landRun(ctx, ws, c, b, into)
	if err != nil {
		return err
	}
	_, err = a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if !landsNext(*cur) {
			return errNoChange
		}
		cur.Landing.Asked = true
		cur.State = stateWorking
		cur.tellWaits(b, run)
		cur.landsWith(run)
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

// landsWith makes a run the newest of those that were asked to merge the card.
func (c *Card) landsWith(run string) {
	c.LandRuns = append(slices.DeleteFunc(slices.Clone(c.LandRuns), func(old string) bool { return old == run }), run)
}

// lander is the run that was asked last to merge the card.
func (c Card) lander() string {
	if len(c.LandRuns) == 0 {
		return ""
	}
	return c.LandRuns[len(c.LandRuns)-1]
}

func (a *app) landRun(ctx context.Context, ws string, c Card, b Board, into string) (string, error) {
	facts := a.store.landFacts(ws, c, b)
	if run, ok := a.store.codeRun(ws, c, b); ok {
		err := a.unparkLanding(ctx, ws, c.ID, run)
		if err == nil {
			err = a.exec.Land(ctx, run, into, sections(facts, a.handover(ctx, ws, b, c, run), landWaitRule(b, c)))
		}
		if err == nil || !errors.Is(err, errUnknownRun) {
			return run, err
		}
	}
	run, err := a.startCodeRun(ctx, ws, c, b, codeStart{Key: c.ID, Branch: c.Branch, Remember: true, Prompt: func(ag Agent) string {
		return sections(landPrompt(c, into), facts, landWaitRule(b, c), a.landerMemory(ctx, ws, ag), cmp.Or(a.handover(ctx, ws, b, c, ""), fmt.Sprintf(threadPointer, c.ID)))
	}})
	if err != nil {
		return "", err
	}
	return run, a.exec.Land(ctx, run, into, "")
}

func landers(c Card, entries []Entry) map[string]bool {
	out := map[string]bool{}
	for _, run := range c.LandRuns {
		out[sessionOf(run)] = true
	}
	for _, e := range entries {
		if e.Kind == entryMark && e.Run != "" && slices.ContainsFunc([]string{markLanded, markRefused, whyLandFailed}, func(mark string) bool { return strings.HasPrefix(e.Text, mark) }) {
			out[sessionOf(e.Run)] = true
		}
	}
	return out
}

func (s *store) codeRun(ws string, c Card, b Board) (string, bool) {
	for _, p := range slices.Backward(s.stepRuns(ws, c.ID)) {
		if codeStep(b, p.Step) && p.mayGoOn() {
			return p.Run, true
		}
	}
	return "", false
}

func (a *app) startCodeRun(ctx context.Context, ws string, c Card, b Board, s codeStart) (string, error) {
	step, ok := lastCodeStep(b)
	if !ok {
		return "", errNoCodeStep
	}
	role, ok := roleOf(b, step.Role)
	if !ok {
		return "", errNoDeveloper
	}
	for _, ag := range a.candidates(ws, b, c, step, role, a.store.openClaims(ws)) {
		if limited, _ := a.limitedFor(cmp.Or(ag.Runtime, legacyRuntime), ag.Model); limited {
			continue
		}
		run := id.New("fs")
		start := StepStart{
			Workspace: ws,
			Card:      s.Key,
			Ref:       cardRef(c, b, step),
			Step:      step.ID,
			Kind:      cmp.Or(step.Kind, kindCode),
			Size:      sizeCode,
			Model:     ag.Model,
			Effort:    ag.Effort,
			Prompt:    s.Prompt(ag),
			Branch:    s.Branch,
			Base:      startBase(c, b),
			Remote:    s.Remote,
			Repo:      b.Repo,
			Run:       run,
			Runtime:   cmp.Or(ag.Runtime, legacyRuntime),
		}
		if _, err := a.exec.StartStep(ctx, start); err != nil {
			return "", fmt.Errorf("start the run: %w", err)
		}
		if s.Remember {
			if err := a.store.rememberRun(ctx, ws, c.ID, pastRun{Run: run, Step: step.ID, Agent: ag.address(), Runtime: start.Runtime, Model: ag.Model, Turn: everyTurnTalks}); err != nil {
				return "", err
			}
		}
		return run, nil
	}
	return "", errNoDeveloper
}

func (s *store) rememberRun(ctx context.Context, ws, card string, p pastRun) error {
	defer s.lock(ws)()
	return s.setPastLocked(ctx, ws, card, p)
}

func (a *app) enterFinal(c *Card, b Board, by Address, now time.Time, put func(Request) Request) *Request {
	s, ok := stepOf(b, c.Step)
	if !ok || s.Gate == nil || !s.Gate.Final || c.State == stateDone {
		return nil
	}
	g := *s.Gate
	if endsOf(b, *c) == endsPR {
		g = Gate{}
	}
	g.Decider = gateDecider(b, *c, s)
	if g.Decider == "" || !gateApplies(g, *c) {
		c.Landing = &Landing{Go: true, Gateless: true}
		c.State = stateQueued
		return nil
	}
	r := openGate(*c, g, by, now)
	r.Ends = new(endsOf(b, *c))
	r = put(r)
	c.Landing = nil
	c.State = gateState(r.To)
	return &r
}

func enterFinalByHand(c *Card, b Board) {
	if s, ok := stepOf(b, c.Step); ok && s.Gate != nil && s.Gate.Final && c.State != stateDone {
		ends := endsOf(b, *c)
		c.Landing = &Landing{Go: true, Gateless: gateDecider(b, *c, s) == "", ByUser: true, Ends: ends}
	}
}

func dropUncommittedLanding(c *Card) {
	if c.Landing != nil && c.Landing.Commit == "" {
		c.Landing = nil
	}
}

func approveFinal(c *Card, b Board, step string, byUser bool) bool {
	s, ok := stepOf(b, step)
	if !ok || !isFinal(s) {
		return false
	}
	c.Landing = &Landing{Go: true, ByUser: byUser, Ends: endsOf(b, *c)}
	c.State, c.YesGone = stateQueued, nil
	c.settleLost(b)
	c.Ask = ""
	return true
}

func (a *app) landed(ctx context.Context, ev ExecEvent) error {
	ws := ev.Workspace
	if card, ok := strings.CutSuffix(ev.Card, revertSuffix); ok {
		return a.revertLanded(ctx, ws, card, ev.Run, ev.Commit)
	}
	now := cmp.Or(ev.At, a.now())
	if earlierVisit(a.store.log(ws, ev.Card), now) {
		return errNoChange
	}
	if err := a.store.giveConditions(ctx, ws, ev.Card); err != nil {
		return err
	}
	var entries []Entry
	var from string
	late := false
	c, _, err := a.store.mutateGate(ctx, ws, ev.Card, func(c *Card, put func(Request) Request) error {
		entries = nil
		if late = c.State == stateWontDo; late {
			if c.Landing != nil && c.Landing.Commit == ev.Commit {
				return errNoChange
			}
			c.Landing, c.Settled = &Landing{Commit: ev.Commit, At: now}, false
			b, _ := a.store.board(ws, c.Board)
			entries = []Entry{{Kind: entryMark, By: a.store.landBy(ws, *c, b), Step: c.Step, Text: markLanded + short(ev.Commit) + markLandedLate, Run: ev.Run}}
			return nil
		}
		if c.State == stateDone {
			return errNoChange
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		s, _ := stepOf(b, c.Step)
		if (s.Gate == nil || !s.Gate.Final) && c.State != stateWontDo {
			return errNoChange
		}
		next, ok := stepAfter(b, c.Step)
		if c.State == stateWontDo {
			next, ok = doneStep(b)
		}
		if !ok {
			return ErrNotAllowed
		}
		by := a.store.landBy(ws, *c, b)
		a.store.keepVerdict(ws, c, put)
		a.store.dropGates(ws, *c, put, now, "landed")
		from = c.Step
		landing := Landing{Commit: ev.Commit, At: now}
		if c.Landing != nil {
			landing.Gateless = c.Landing.Gateless
		}
		c.Landing = &landing
		c.Why, c.Ended = "", nil
		enter(c, b, next)
		entries = []Entry{
			{Kind: entryMark, By: by, Step: from, Text: markLanded + short(ev.Commit), Run: ev.Run},
			{Kind: entryMove, By: by, From: from, To: next},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := a.record(ctx, ws, c, entries); err != nil {
		return err
	}
	if late {
		return nil
	}
	a.cardDone(ctx, ws, c, ev.Commit, false)
	return nil
}

func (s *store) keepVerdict(ws string, c *Card, put func(Request) Request) {
	open, ok := s.waitingGate(ws, *c)
	if !ok || open.NoFallback != noFallbackTakenBack {
		return
	}
	old, ok := s.lastByFallback(ws, c.ID, func(r Request) bool { return r.Step == c.Step && r.GivenBack })
	if !ok {
		return
	}
	old.GivenBack, old.Read = false, false
	put(old)
	c.Marks.DecidedForYou = true
}

func (a *app) revertLanded(ctx context.Context, ws, card, run, commit string) error {
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.Landing == nil {
			return errNoChange
		}
		if settled := settleRevert(c, run); !settled && !c.Landing.RevertedAt.IsZero() {
			return errNoChange
		}
		c.Landing.RevertedAt = cmp.Or(c.Landing.RevertedAt, a.now())
		if !undoable(*c) {
			c.Landing.Reverted, c.Landing.RevertRun = true, ""
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		c, _ = a.store.card(ws, card)
		err = nil
	}
	if err != nil {
		return err
	}
	if err := a.tl.load(ctx, ws, card); err != nil {
		return err
	}
	text := markRevertLanded + short(commit)
	if slices.ContainsFunc(a.tl.list(ws, card, 0, a.tl.count(ws, card)), func(e Entry) bool { return e.Kind == entryMark && e.Text == text }) {
		return errNoChange
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: text}})
	return err
}

func settleRevert(c *Card, run string) bool {
	if c.Landing.RevertRun == "" || undoable(*c) || !c.Landing.Reverted && c.Landing.RevertRun != run {
		return false
	}
	c.Landing.Reverted, c.Landing.RevertRun = true, ""
	return true
}

func (a *app) revertEnded(ctx context.Context, ev ExecEvent) (handled bool, err error) {
	id, revert := strings.CutSuffix(ev.Card, revertSuffix)
	if !revert {
		return false, nil
	}
	return true, a.noRevert(ctx, ev.Workspace, id, ev.Run, ev.Text)
}

func earlierVisit(log []spell, at time.Time) bool {
	var since time.Time
	for i, s := range log {
		if i == 0 || log[i-1].Step != s.Step {
			since = s.At
		}
	}
	return at.Truncate(time.Millisecond).Before(since.Truncate(time.Millisecond))
}

func (c Card) lands() bool {
	return c.Landing != nil && c.Landing.Asked && (c.State == stateWorking || c.State == stateWaitsForLimit)
}

func (s *store) endLimitLocked(ctx context.Context, ws string, c *Card) {
	if c.State == stateWaitsForLimit {
		s.standEndLocked(ctx, ws, c.ID, s.now())
		c.LimitBack = nil
	}
}

func (s *store) landWaits(ctx context.Context, ev ExecEvent) error {
	_, err := s.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		if c.Landing == nil || !c.Landing.Asked || c.Landing.Waits == ev.Text {
			return errNoChange
		}
		c.Landing.Waits = ev.Text
		return nil
	})
	return err
}

func (a *app) landRefused(ctx context.Context, ev ExecEvent) error {
	if handled, err := a.prTurnEnded(ctx, ev); handled {
		return err
	}
	if handled, err := a.revertEnded(ctx, ev); handled {
		return err
	}
	var entries []Entry
	var by Address
	c, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		entries = nil
		if !c.lands() {
			return errNoChange
		}
		b, _ := a.store.board(ev.Workspace, c.Board)
		by = a.store.landBy(ev.Workspace, *c, b)
		a.store.endLimitLocked(ctx, ev.Workspace, c)
		c.Landing.Asked, c.Landing.Over, c.Landing.Let = false, false, time.Time{}
		c.State = stateQueued
		fail, said := c.Landing.Fail, c.Landing.Waits
		if c.Landing.asksPR() && fail != nil && passing(fail.Kind) {
			return nil
		}
		c.Landing.Waits = ""
		c.Landing.Refused++
		mark, twice, text := markRefused, whyRefusedTwice, ev.Text
		if c.Landing.Ends == endsPR {
			mark, twice, text = whyPRNotOpen, whyPRTwice, whyPRTurn
			if fail != nil && said != "" {
				text = said
			}
		}
		entries = []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: mark + text, Run: ev.Run}}
		if c.Landing.Refused >= maxLandRefusals {
			c.State, c.Why = stateBlocked, twice+text
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := a.record(ctx, ev.Workspace, c, entries); err != nil {
		return err
	}
	a.keepFindings(ev.Workspace, c)
	return nil
}

func (a *app) landFailed(ctx context.Context, ev ExecEvent) error {
	if handled, err := a.prTurnEnded(ctx, ev); handled {
		return err
	}
	if handled, err := a.revertEnded(ctx, ev); handled {
		return err
	}
	var by Address
	c, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		if !c.lands() {
			return errNoChange
		}
		b, _ := a.store.board(ev.Workspace, c.Board)
		by = a.store.landBy(ev.Workspace, *c, b)
		a.store.endLimitLocked(ctx, ev.Workspace, c)
		c.Landing.Asked, c.Landing.Over, c.Landing.Let = false, false, time.Time{}
		c.State, c.Why = stateBlocked, whyLandFailed+ev.Text
		switch {
		case c.Landing.asksPR() && c.Landing.Fail != nil && passing(c.Landing.Fail.Kind):
			c.State, c.Why = stateQueued, ""
		case c.Landing.Ends == endsPR:
			c.Why = whyPRNotOpen + strings.Replace(ev.Text, landClosedText, whyPRSession, 1)
		}
		return nil
	})
	if err != nil || c.Why == "" {
		return err
	}
	_, err = a.record(ctx, ev.Workspace, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: c.Why, Run: ev.Run}})
	return err
}

func (s *store) landBy(ws string, c Card, b Board) Address {
	for _, p := range slices.Backward(s.stepRuns(ws, c.ID)) {
		if codeStep(b, p.Step) && p.Agent != "" {
			return p.Agent
		}
	}
	return userLocal
}

func codeStep(b Board, step string) bool {
	s, ok := stepOf(b, step)
	return ok && s.Code
}

func developerStep(b Board) (Step, bool) {
	for _, id := range routeOrder(b) {
		if s, ok := stepOf(b, id); ok && s.Code {
			return s, true
		}
	}
	return Step{}, false
}

func isFinal(s Step) bool {
	return s.Gate != nil && s.Gate.Final
}

func onFinal(b Board, c Card) bool {
	s, ok := stepOf(b, c.Step)
	return ok && isFinal(s)
}

func finalStep(b Board) (Step, bool) {
	for _, id := range routeOrder(b) {
		if s, ok := stepOf(b, id); ok && isFinal(s) {
			return s, true
		}
	}
	return Step{}, false
}

func stepAfter(b Board, from string) (string, bool) {
	if next, ok := mainNext(b, from); ok {
		return next, true
	}
	return doneStep(b)
}

func doneStep(b Board) (string, bool) {
	for _, s := range b.Steps {
		if columnKind(b, s.Column) == columnDone {
			return s.ID, true
		}
	}
	return "", false
}

func short(commit string) string {
	return commit[:min(len(commit), shortCommit)]
}

func landPrompt(c Card, into string) string {
	return fmt.Sprintf("%s Card #%s %q passed its gates. Its work is on the branch %s. Run git_test, then git_land into %s.", promptBlock, cardNo(c), c.Title, cmp.Or(c.Branch, "of this worktree"), into)
}

func revertPrompt(c Card, commit, into string) string {
	return fmt.Sprintf("%s Card #%d %q landed in %s as %s and the user asks to take it back. Run git revert %s on this branch, solve conflicts, run git_test, then git_land into %s.", promptBlock, c.Number, c.Title, into, short(commit), commit, into)
}

func undoPrompt(c Card) string {
	pr := c.PR
	base, from, w := pr.Base, originRef(pr.Base), pr.words()
	var p strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&p, format+"\n", args...) }
	line("%s %s of card #%d %q is merged into %s and the user asks to take the whole change back with one new %s.", promptBlock, prName(*pr), c.Number, c.Title, base, w.Long)
	line("1. Run git fetch origin. This branch starts at %s; merge it if it moved.", from)
	undo := Undo{Kind: undoNone}
	if pr.Undo != nil {
		undo = *pr.Undo
	}
	switch undo.Kind {
	case undoMainline:
		line("2. Run git revert -m 1 %s. It takes back the merge commit with the whole %s.", undo.Commit, w.Long)
	case undoRange:
		line("2. Run git revert --no-edit %s~%d..%s. It takes back the %d commits of the %s.", undo.Commit, undo.Count, undo.Commit, undo.Count, w.Long)
	case undoCommit:
		line("2. Run git revert --no-edit %s. It takes back the squashed commit of the %s.", undo.Commit, w.Long)
	default:
		line("2. Clubmate could not tell which commits belong to %s (%s). Find all of them in %s, revert each one, then compare the result with the diff of the %s: nothing of it may stay and nothing else may go.", prName(*pr), cmp.Or(pr.Commit, pr.URL), from, w.Long)
	}
	line("3. Solve conflicts, run git_test with into %s, and the checks that the repo's own instructions ask for.", from)
	line("4. Write the title and the text by the repo's template and rules, then call factory_pr_open {card: %q, title, body}. Clubmate pushes the branch and opens the %s. Do not run git push, gh pr create or glab mr create, do not call git_land, and never merge it.", c.ID, w.Long)
	line("5. Do what the answer says, then end your turn.")
	return p.String()
}
