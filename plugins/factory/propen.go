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

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitapi"
)

const (
	prOpenLimit  = 1090 * time.Second
	prWorkLimit  = 17 * time.Minute
	prAgainWait  = 60 * time.Second
	maxPRBody    = 60000
	whyPRNotOpen = "the pull request did not open: "
	whyPRTwice   = "the pull request did not open in two tries: "
	whyPRTurn    = "the session ended its turn without opening it"
	whyPRSession = "the session closed before it opened it"

	whyUndoRestart = "Clubmate restarted before its session was asked. Press Revert again"

	markPROpened  = "opened "
	markPRUpdated = "updated "
	markPRClosed  = "closed without a merge: "
	markPRAgain   = "open again: "
	markPRMerged  = "merged "
	markUndoOpen  = "opened the revert "
	markUndoEnded = "the revert was closed without a merge: "
	markNoUndo    = "no revert pull request: "

	replyPROpened  = "Pull request %s is open: %s. Add labels and reviewers now if the repo's rules ask for them, then end your turn. Do not merge it."
	replyPRUpdated = "Your commits are in %s: %s. Its title and text on the host did not change. End your turn."
	replyPRFound   = "The branch already had an open pull request, %s: %s. Your commits are in it; its title and text did not change. End your turn."
	replyPRClosed  = "%s was closed on the host, so nothing was pushed. The user decides now. End your turn."
	replyPRMerged  = "%s is merged already, so nothing was pushed. End your turn."
	replyPREnded   = "Your commits were pushed, but %s was merged or closed at the same time. The card shows it. End your turn."
	replyPRTaken   = "Pull request %s is open: %s. The user took the approval back in between; the card says that it is open. End your turn."
	replyPRBlocked = "%s. Nothing was opened. The card is stuck and the user sees why. Do not call factory_pr_open again: end your turn."
	replyPRLater   = "%s. Clubmate asks again when it is reachable. End your turn."

	againReceipt = "Nothing was pushed: %s Then call factory_pr_open again in this turn."
	againDirty   = "Nothing was pushed: %s. Commit them, run git_test and call factory_pr_open again in this turn."
	againBehind  = "Nothing was pushed: origin has commits on this branch that you do not have. Run git fetch origin, merge the branch from origin (do not rebase and never force), run git_test and call factory_pr_open again in this turn."
	againHook    = "Nothing was pushed: the repo's pre-push hook refused.\n%s\nFix what it names, run git_test and call factory_pr_open again in this turn."
	againOther   = "Nothing was pushed: %s"
	againHost    = "No pull request was opened: %s. If you can fix the cause in this branch, fix it and call factory_pr_open again in this turn; else end your turn."
)

var (
	errPRAgentOnly = errors.New("only the session that the Factory asked to open this card's pull request can call factory_pr_open")
	errPRNoYes     = errors.New("the user did not approve a pull request for this card, or took the approval back. Nothing was pushed. End your turn")
	errPRTakenBack = errors.New("the user took the approval back while this ran. No pull request was opened. End your turn")
	errPRUndoOpen  = errors.New("the revert pull request of this card is open already, and one press on Revert opens one. Nothing was pushed. End your turn")
	errPRTitle     = fmt.Errorf("invalid_params: title is needed, on one line and at most %d characters", maxForgeTitle)
	errPRBody      = fmt.Errorf("invalid_params: body is longer than %d characters", maxPRBody)
	errPRStill     = errors.New("still pushing: call factory_pr_open again in this turn")
)

type prOpenArgs struct {
	Card  string `json:"card"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`
}

type prOpenReply struct {
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
	Text   string `json:"text"`
}

type opening struct {
	ask  prAsk
	stop context.CancelFunc
	done chan struct{}
	out  prOpenReply
	err  error

	over *ExecEvent
	shut bool
}

type prAsk struct {
	ws     string
	key    string
	run    string
	revert bool
	card   Card
	board  Board
	open   PROpen
}

func prOpenCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args prOpenArgs) (any, error) {
	run, ok := a.runOfCaller(ctx, cmd)
	if !ok {
		return nil, errPRAgentOnly
	}
	title := strings.TrimSpace(args.Title)
	if n := len([]rune(title)); n < 1 || n > maxForgeTitle || strings.ContainsAny(title, "\n\r") {
		return nil, errPRTitle
	}
	if len([]rune(args.Body)) > maxPRBody {
		return nil, errPRBody
	}
	ask, err := a.store.prAskOf(cmd.WorkspaceID, args.Card, run)
	if err != nil {
		return nil, err
	}
	if !ask.revert {
		if err := a.store.acceptOpen(cmd.WorkspaceID, ask.card); err != nil {
			return nil, fmt.Errorf("%w. Nothing was pushed. End your turn", err)
		}
		if err := a.mergedFirst(ctx, cmd.WorkspaceID, ask.card); err != nil {
			return nil, err
		}
	}
	ask.open.Title, ask.open.Body, ask.open.Draft = title, args.Body, args.Draft
	return a.openOnce(ctx, ask)
}

func (s *store) prAskOf(ws, card, run string) (prAsk, error) {
	c, ok := s.card(ws, card)
	if !ok {
		return prAsk{}, errCardNotFound
	}
	b, ok := s.board(ws, c.Board)
	if !ok {
		return prAsk{}, errBoardNotFound
	}
	ask := prAsk{ws: ws, key: c.ID, run: run, card: c, board: b}
	l := c.Landing
	switch {
	case l == nil:
		return prAsk{}, errPRNoYes
	case l.RevertRun == run && run != "":
		if !undoable(c) || !l.Reverted {
			return prAsk{}, errPRNoYes
		}
		if c.RevertPR != nil {
			return prAsk{}, errPRUndoOpen
		}
		ask.revert, ask.key = true, c.ID+revertSuffix
		ask.open.Base, ask.open.Origin, ask.open.Account = c.PR.Base, c.PR.Repo, l.RevertBy
	case l.Run != run:
		return prAsk{}, errPRAgentOnly
	case l.asksPR() && c.State == stateWaitsForCard:
		return prAsk{}, waitsOpen(c, b)
	case !l.asksPR() || c.State != stateWorking && c.State != stateQueued:
		return prAsk{}, errPRNoYes
	default:
		ask.open.Base, ask.open.Account, ask.open.Origin = l.Base, l.Account, l.Repo
		if prIsOpen(c.PR) {
			ask.open.PR = c.PR
		}
	}
	if ask.open.Base == "" || ask.open.Account == "" || ask.open.Origin == "" {
		return prAsk{}, errPRNoYes
	}
	ask.open.PRPlace = PRPlace{Workspace: ws, Repo: b.Repo, Card: ask.key}
	return ask, nil
}

func (s *store) yesHolds(ask prAsk) error {
	now, err := s.prAskOf(ask.ws, ask.card.ID, ask.run)
	if err != nil || now.revert != ask.revert || now.open.Base != ask.open.Base || now.open.Account != ask.open.Account || now.open.Origin != ask.open.Origin {
		return errPRTakenBack
	}
	if !ask.revert && s.acceptOpen(ask.ws, now.card) != nil {
		return errPRTakenBack
	}
	return nil
}

func (a *app) stopTakenBack(ws string) {
	for _, op := range a.prs.openings() {
		if op.ask.ws == ws && a.store.yesHolds(op.ask) != nil {
			op.stop()
		}
	}
}

func (a *app) openOnce(ctx context.Context, ask prAsk) (any, error) {
	ask.open.Still = func() error { return a.store.yesHolds(ask) }
	push, stop := context.WithCancel(a.pl.bg)
	op, mine := a.prs.begin(ask, stop)
	if !mine {
		stop()
	} else {
		a.pl.wg.Add(1)
		go func() {
			defer a.pl.wg.Done()
			defer stop()
			work, cancel := context.WithTimeout(a.pl.bg, prWorkLimit+commandTimeout)
			defer cancel()
			push, cancelPush := context.WithTimeout(push, prWorkLimit)
			defer cancelPush()
			op.out, op.err = a.openPR(work, push, ask)
			a.settleOpening(work, ask, op)
		}()
	}
	wait := prOpenLimit
	if !mine {
		wait = a.prs.againWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-op.done:
		if op.err != nil {
			return nil, op.err
		}
		return op.out, nil
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, errPRStill
}

func (a *app) settleOpening(ctx context.Context, ask prAsk, op *opening) {
	ev := a.prs.finish(ask.key, op)
	defer a.prs.forget(ask.key, op)
	if ev == nil {
		return
	}
	if err := a.landRefused(ctx, *ev); err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: end the turn of run %s: %v\n", ev.Run, err)
	}
	a.poke(ask.ws)
}

func (a *app) openPR(ctx, push context.Context, ask prAsk) (prOpenReply, error) {
	asked := a.now()
	got, err := a.exec.OpenPR(push, ask.open)
	if err != nil {
		if errors.Is(err, errPRTakenBack) || push.Err() != nil && a.store.yesHolds(ask) != nil {
			return prOpenReply{}, errPRTakenBack
		}
		return a.notOpened(ctx, ask, err)
	}
	pr, name := got.PR, prName(got.PR)
	if pr.State != prOpen {
		if got.How != openedNothing {
			asked = a.now()
		}
		if err := a.applyRead(ctx, ask.ws, ask.card.ID, ask.revert, pr.Number, pr.forgePR, asked); err != nil {
			return prOpenReply{}, err
		}
		text := replyPRClosed
		switch {
		case got.How != openedNothing:
			text = replyPREnded
		case pr.State == prMerged:
			text = replyPRMerged
		}
		return prOpenReply{Number: pr.Number, URL: pr.URL, Text: fmt.Sprintf(text, name)}, nil
	}
	taken, err := a.keepPR(ctx, ask, got)
	if errors.Is(err, errNoChange) {
		return prOpenReply{Number: pr.Number, URL: pr.URL, Text: fmt.Sprintf(replyPREnded, name)}, nil
	}
	if err != nil {
		return prOpenReply{}, fmt.Errorf("%s is open at %s, but the card could not be saved: call factory_pr_open again in this turn: %w", name, pr.URL, err)
	}
	text := map[string]string{openedNew: replyPROpened, openedUpdated: replyPRUpdated, openedFound: replyPRFound}[got.How]
	if taken {
		text = replyPRTaken
	}
	a.poke(ask.ws)
	return prOpenReply{Number: pr.Number, URL: pr.URL, Text: fmt.Sprintf(text, name, pr.URL)}, nil
}

func (a *app) keepPR(ctx context.Context, ask prAsk, got PROpened) (taken bool, err error) {
	now := a.now()
	pr := got.PR
	pr.OpenedAt, pr.PushedAt, pr.Pushed, pr.ReadAt, pr.ChangedAt = now, now, got.Head, now, now
	mark := markPROpened
	var by Address
	c, err := a.store.mutateCard(ctx, ask.ws, ask.card.ID, func(c *Card) error {
		own := ownPR(c, ask.revert)
		if old := *own; old != nil && old.Number == pr.Number && old.Host == pr.Host {
			if old.State == prMerged {
				return errNoChange
			}
			next := old.with(pr.forgePR, now)
			next.PushedAt, next.Pushed, next.Account = now, got.Head, pr.Account
			pr, mark = next, markPRUpdated
		}
		stored := pr
		*own = &stored
		if ask.revert {
			by, mark = userLocal, markUndoOpen
			if taken = c.Landing == nil || !c.Landing.Reverted; c.Landing != nil {
				c.Landing.Over = false
			}
			return nil
		}
		b, _ := a.store.board(ask.ws, c.Board)
		by = a.store.landBy(ask.ws, *c, b)
		l := c.Landing
		taken = !l.asksPR() || l.Run != ask.run || !slices.Contains([]string{stateWorking, stateQueued, stateWaitsForCard}, c.State)
		if taken {
			if c.State == stateWaitsForApproval {
				c.Landing = nil
			}
			return nil
		}
		l.Asked, l.Refused, l.Waits, l.Fail, l.Over = true, 0, "", nil, false
		c.State, c.Why = statePullRequest, ""
		c.noWait()
		return nil
	})
	if err != nil {
		return false, err
	}
	a.prs.sawRead(ask.key, now)
	_, err = a.record(ctx, ask.ws, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: mark + prMark(pr), Run: ask.run}})
	return taken, err
}

func (a *app) notOpened(ctx context.Context, ask prAsk, err error) (prOpenReply, error) {
	if push, ok := errors.AsType[pushError](err); ok {
		return prOpenReply{}, pushAgain(push)
	}
	fail, ok := errors.AsType[forgeError](err)
	if !ok {
		return prOpenReply{}, fmt.Errorf(againOther, err.Error())
	}
	why := upperFirstWord(fail)
	if ask.revert {
		return prOpenReply{Text: fmt.Sprintf(replyPRBlocked, why)}, a.noRevert(ctx, ask.ws, ask.card.ID, ask.run, fail.Error())
	}
	if fail.definite() {
		return prOpenReply{Text: fmt.Sprintf(replyPRBlocked, why)}, a.blockPR(ctx, ask.ws, ask.card.ID, fail)
	}
	if !fail.temporary() {
		return prOpenReply{}, errors.Join(fmt.Errorf(againHost, why), a.store.noteFail(ctx, ask.ws, ask.card.ID, fail))
	}
	a.prs.pause(fail.Host, a.now())
	return prOpenReply{Text: fmt.Sprintf(replyPRLater, why)}, a.store.noteFail(ctx, ask.ws, ask.card.ID, fail)
}

func (s *store) noteFail(ctx context.Context, ws, card string, fail forgeError) error {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if !c.Landing.asksPR() {
			return errNoChange
		}
		c.Landing.Fail, c.Landing.Waits = failOf(fail), fail.Error()
		return nil
	})
	return ignoreNoChange(err)
}

func pushAgain(e pushError) error {
	switch e.Kind {
	case gitapi.PushNoReceipt:
		return fmt.Errorf(againReceipt, e.Text)
	case gitapi.PushDirty:
		return fmt.Errorf(againDirty, e.Text)
	case gitapi.PushBehind:
		return errors.New(againBehind)
	case gitapi.PushHook:
		return fmt.Errorf(againHook, e.Text)
	}
	return fmt.Errorf(againOther, e.Text)
}

func (a *app) blockPR(ctx context.Context, ws, card string, fail forgeError) error {
	var by Address
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if !c.Landing.asksPR() || c.State != stateQueued && c.State != stateWorking {
			return errNoChange
		}
		b, _ := a.store.board(ws, c.Board)
		by = a.store.landBy(ws, *c, b)
		c.Landing.Asked, c.Landing.Waits, c.Landing.Fail, c.Landing.Over = false, "", failOf(fail), false
		c.State, c.Why = stateBlocked, whyPRNotOpen+fail.Error()
		return nil
	})
	if err != nil {
		if errors.Is(err, errNoChange) {
			return nil
		}
		return err
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: c.Why}})
	return err
}

func failOf(e forgeError) *PRFail {
	return &PRFail{Kind: e.Kind, Host: e.Host, Tool: e.Tool, Account: e.Account, Detail: e.Detail}
}

func (l *Landing) boundTo(access PRAccess) error {
	switch {
	case l.Repo == "" || l.Account == "":
		return forgeError{Kind: failUnseen, Host: access.Host, Account: access.Account, Detail: access.repo()}
	case !strings.EqualFold(l.Repo, access.repo()):
		return forgeError{Kind: failMoved, Host: access.Host, Account: access.repo(), Detail: l.Repo}
	case l.Account != access.Account:
		return forgeError{Kind: failAccount, Host: access.Host, Tool: toolOf(access.Kind), Account: access.Account, Detail: l.Account}
	}
	return nil
}

func (l *Landing) asksPR() bool {
	return l != nil && l.Go && l.ByUser && l.Ends == endsPR
}

func (a *app) askLater(ws string, c Card) {
	if a.pl == nil || a.pl.bg.Err() != nil || a.backingOff(prKey+c.ID) || a.prs.opens(c.ID) {
		return
	}
	if f := c.Landing.Fail; f != nil && a.prs.paused(f.Host, a.now()) {
		return
	}
	if _, asking := a.landing.LoadOrStore(c.ID, true); asking {
		return
	}
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		defer a.landing.Delete(c.ID)
		work, cancel := context.WithTimeout(a.pl.bg, startTimeout)
		defer cancel()
		if err := a.askPR(work, ws, c.ID); err != nil && a.pl.bg.Err() == nil {
			fmt.Fprintf(os.Stderr, "factory: ask card #%d for its pull request: %v\n", c.Number, err)
			a.markFailed(prKey+c.ID, true)
		}
	}()
}

func (a *app) askPR(ctx context.Context, ws, card string) error {
	c, ok := a.store.card(ws, card)
	if !ok || !landsNext(c) || !c.Landing.asksPR() {
		return nil
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	access, err := a.readAccess(ctx, ws, b, PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID})
	if err == nil {
		err = c.Landing.boundTo(access)
	}
	if err != nil {
		fail := forgeFail(err)
		if fail.definite() {
			return a.blockPR(ctx, ws, c.ID, fail)
		}
		a.prs.pause(fail.Host, a.now())
		return a.store.waitPR(ctx, ws, c.ID, fail)
	}
	text := sections(a.store.landFacts(ws, c, b), prPrompt(c, b), landWaitRule(b, c))
	run, ok := a.store.codeRun(ws, c, b)
	if ok {
		if err = a.unparkLanding(ctx, ws, c.ID, run); err != nil && !errors.Is(err, errUnknownRun) {
			return err
		}
	}
	if ok && err == nil {
		if err = a.store.markAsked(ctx, ws, c.ID, run); err != nil {
			return ignoreNoChange(err)
		}
		if err = a.exec.AskPR(ctx, run, sections(text, a.handover(ctx, ws, b, c, run))); err == nil {
			return nil
		}
		if !errors.Is(err, errUnknownRun) {
			return errors.Join(err, a.store.unmarkAsked(ctx, ws, c.ID))
		}
		if err = a.store.unmarkAsked(ctx, ws, c.ID); err != nil {
			return err
		}
	}
	run, err = a.startCodeRun(ctx, ws, c, b, codeStart{Key: c.ID, Branch: c.Branch, Remote: prBase(b, c), Remember: true, Prompt: func(ag Agent) string {
		return sections(text, a.landerMemory(ctx, ws, ag), cmp.Or(a.handover(ctx, ws, b, c, ""), fmt.Sprintf(threadPointer, c.ID)))
	}})
	if errors.Is(err, errBaseOffline) {
		a.prs.pause(access.Host, a.now())
		return a.store.waitPR(ctx, ws, c.ID, forgeError{Kind: failOffline, Host: access.Host})
	}
	if err != nil {
		return err
	}
	if err = a.store.markAsked(ctx, ws, c.ID, run); err != nil {
		return ignoreNoChange(err)
	}
	if err = a.exec.AskPR(ctx, run, ""); err != nil {
		return errors.Join(err, a.store.unmarkAsked(ctx, ws, c.ID))
	}
	return nil
}

func (a *app) askUndo(ctx context.Context, ws, card, run string) error {
	if err := a.store.keepRevertRun(ctx, ws, card, run); err != nil {
		return err
	}
	return a.exec.AskPR(ctx, run, "")
}

func (s *store) keepRevertRun(ctx context.Context, ws, card, run string) error {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.Landing == nil || !c.Landing.Reverted {
			return errNoChange
		}
		c.Landing.RevertRun, c.RevertPR = run, nil
		return nil
	})
	return err
}

func (a *app) askAfterStart(ctx context.Context, ws string) {
	for _, c := range a.store.cards(ws, "") {
		l := c.Landing
		if l == nil || a.prs.opens(c.ID) || a.prs.opens(c.ID+revertSuffix) {
			continue
		}
		if _, asking := a.landing.Load(c.ID); asking {
			continue
		}
		var err error
		switch {
		case c.State == stateWorking && l.asksPR() && l.Asked && !a.exec.Asked(l.Run):
			err = a.store.unmarkAsked(ctx, ws, c.ID)
		case c.State == stateDone && undoable(c) && l.Reverted && c.RevertPR == nil && !a.exec.Asked(l.RevertRun):
			err = a.noRevert(ctx, ws, c.ID, l.RevertRun, whyUndoRestart)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: ask card #%d again after the start: %v\n", c.Number, err)
		}
	}
}

func ignoreNoChange(err error) error {
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (s *store) markAsked(ctx context.Context, ws, card, run string) error {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if !landsNext(*c) {
			return errNoChange
		}
		c.Landing.Asked, c.Landing.Run, c.Landing.Waits, c.Landing.Fail = true, run, "", nil
		c.State = stateWorking
		if b, ok := s.board(ws, c.Board); ok {
			c.tellWaits(b, run)
		}
		c.landsWith(run)
		return nil
	})
	return err
}

func (s *store) unmarkAsked(ctx context.Context, ws, card string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandTimeout)
	defer cancel()
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if !c.Landing.asksPR() || !c.Landing.Asked || c.State != stateWorking {
			return errNoChange
		}
		c.Landing.Asked, c.State = false, stateQueued
		return nil
	})
	return ignoreNoChange(err)
}

func (s *store) waitPR(ctx context.Context, ws, card string, fail forgeError) error {
	_, err := s.mutateCard(ctx, ws, card, func(c *Card) error {
		if !landsNext(*c) || c.Landing.Waits == fail.Error() {
			return errNoChange
		}
		c.Landing.Waits, c.Landing.Fail = fail.Error(), failOf(fail)
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) prTurnEnded(ctx context.Context, ev ExecEvent) (handled bool, err error) {
	id, revert := strings.CutSuffix(ev.Card, revertSuffix)
	c, ok := a.store.card(ev.Workspace, id)
	if !ok || c.Landing == nil {
		return false, nil
	}
	if revert && !undoable(c) || !revert && c.Landing.Ends != endsPR {
		return false, nil
	}
	if a.prs.turnOver(ev) {
		_, err := a.store.mutateCard(ctx, ev.Workspace, id, func(c *Card) error {
			if c.Landing == nil || c.Landing.Over {
				return errNoChange
			}
			c.Landing.Over = true
			return nil
		})
		return true, ignoreNoChange(err)
	}
	switch {
	case revert && c.Landing.RevertRun != ev.Run:
		return true, nil
	case revert && c.RevertPR == nil:
		return true, a.noRevert(ctx, ev.Workspace, id, ev.Run, ev.Text)
	case !revert && (c.State != statePullRequest || c.Landing.Run != ev.Run):
		return false, nil
	}
	if err := a.exec.Stop(ctx, ev.Run); err != nil {
		return true, err
	}
	return true, a.store.endPast(ctx, ev.Workspace, id, ev.Run)
}

func (a *app) noRevert(ctx context.Context, ws, card, run, why string) error {
	c, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.Landing == nil || !c.Landing.Reverted || c.Landing.RevertRun != run {
			return errNoChange
		}
		c.Landing.Reverted, c.Landing.Over = false, false
		return nil
	})
	if err != nil {
		return ignoreNoChange(err)
	}
	mark := markNoRevert
	if undoable(c) {
		mark = markNoUndo
	}
	_, err = a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: mark + why}})
	return err
}

func (a *app) askCutOff(ctx context.Context, ws string) {
	for _, c := range a.store.cards(ws, "") {
		key := c.ID
		if c.State == stateDone {
			key += revertSuffix
		}
		if c.Landing == nil || !c.Landing.Over || a.prs.opens(key) {
			continue
		}
		_, err := a.store.mutateCard(ctx, ws, c.ID, func(c *Card) error {
			if c.Landing == nil || !c.Landing.Over {
				return errNoChange
			}
			c.Landing.Over = false
			switch {
			case c.State == stateDone && c.Landing.Reverted && c.RevertPR == nil:
				c.Landing.Reverted = false
			case c.State == stateWorking && c.Landing.asksPR() && c.Landing.Asked:
				c.Landing.Asked, c.State = false, stateQueued
			}
			return nil
		})
		if ignoreNoChange(err) != nil {
			fmt.Fprintf(os.Stderr, "factory: ask card #%d again: %v\n", c.Number, err)
		}
	}
}

func prPrompt(c Card, b Board) string {
	base := cmp.Or(c.Landing.Base, prBase(b, c))
	var p strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&p, format+"\n", args...) }
	line("%s The final gate passed: the user approved card #%d %q. This allows one thing: the branch %s goes into one pull request into %s.", promptBlock, c.Number, c.Title, cmp.Or(c.Branch, "of this worktree"), base)
	line("1. Run git fetch origin and merge %s into this branch. Do not rebase.", originRef(base))
	if prIsOpen(c.PR) {
		line("2. %s is open already. Merge origin/%s too if it has commits that you do not have.", prName(*c.PR), c.Branch)
	} else {
		line("2. Solve conflicts, if there are any.")
	}
	line("3. Run git_test with into %s, and the checks that the repo's own instructions ask for.", originRef(base))
	line("4. Write the title and the text by the repo's pull request template and rules, then call factory_pr_open {card: %q, title, body}. Clubmate pushes the branch and opens the pull request. Do not run git push, gh pr create or glab mr create, do not call git_land, and never merge the pull request.", c.ID)
	line("5. Do what the answer says, then end your turn.")
	return p.String()
}
