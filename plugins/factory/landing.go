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

	"clubmate/pkg/cmdid"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	defaultBase     = "main"
	revertSuffix    = "~revert"
	maxLandRefusals = 2
	maxCloseTries   = 3
	taskTimeout     = 5 * time.Second
	shortCommit     = 9
	factoryOwner    = "factory"

	markLanded       = "landed "
	markRefused      = "landing refused: "
	markRevertLanded = "revert landed "
	markReverted     = "reverted by you"
	whyRefusedTwice  = "the landing was refused twice: "
	whyLandFailed    = "the landing failed: "
)

var (
	errNoCodeStep      = errors.New("the board has no code step to start a run on")
	errNoDeveloper     = errors.New("no agent can take the role of the first code step now")
	errUserOnlyRevert  = errors.New("only the user can revert a card")
	errNotLanded       = errors.New("only a done card that landed can be reverted")
	errAlreadyReverted = errors.New("this card was reverted already")
)

type revertArgs struct {
	Card string `json:"card"`
}

func revertCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args revertArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyRevert
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	if err := checkRevertable(c); err != nil {
		return nil, err
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	commit := c.Landing.Commit
	if _, err := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if err := checkRevertable(*cur); err != nil {
			return err
		}
		cur.Landing.Reverted = true
		return nil
	}); err != nil {
		return nil, err
	}
	into := cmp.Or(b.Base, defaultBase)
	run, err := a.startCodeRun(ctx, ws, c, b, c.ID+revertSuffix, revertBranch(c, commit), revertPrompt(c, commit, into), false)
	if err != nil {
		a.unmarkReverted(ctx, ws, c.ID)
		return nil, err
	}
	if err := a.exec.Land(ctx, run, into); err != nil {
		return nil, fmt.Errorf("the revert run %s started; asking it to land failed: %w", run, err)
	}
	cur, _ := a.store.card(ws, c.ID)
	if _, err := a.record(ctx, ws, cur, []Entry{{Kind: entryMark, By: userLocal, Step: cur.Step, Text: markReverted, Run: run}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, cur), nil
}

func checkRevertable(c Card) error {
	switch {
	case c.State != stateDone || c.Landing == nil || c.Landing.Commit == "":
		return errNotLanded
	case c.Landing.Reverted:
		return errAlreadyReverted
	}
	return nil
}

func (a *app) unmarkReverted(ctx context.Context, ws, card string) {
	_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		if c.Landing == nil {
			return errNoChange
		}
		c.Landing.Reverted = false
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: unmark revert of card %s: %v\n", card, err)
	}
}

func (a *app) landPass(ctx context.Context, ws string) error {
	var errs []error
	for _, c := range a.store.cards(ws, "") {
		switch {
		case c.Landing == nil:
		case c.Landing.Go && !c.Landing.Asked && c.State == stateQueued:
			if err := a.requestLanding(ctx, ws, c); err != nil {
				errs = append(errs, fmt.Errorf("land card #%d: %w", c.Number, err))
			}
		case c.State == stateDone && c.Landing.Commit != "" && !c.Landing.TaskClosed && c.Backlog > 0 && c.Landing.CloseTries < maxCloseTries:
			a.closeLandedTask(ctx, ws, c)
		}
	}
	a.postAway(ctx, ws)
	return errors.Join(errs...)
}

func (a *app) requestLanding(ctx context.Context, ws string, c Card) error {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	into := cmp.Or(b.Base, defaultBase)
	run, err := a.landRun(ctx, ws, c, b, into)
	if err != nil {
		return err
	}
	_, err = a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if cur.Landing == nil || !cur.Landing.Go || cur.Landing.Asked || cur.State != stateQueued {
			return errNoChange
		}
		cur.Landing.Asked = true
		cur.State = stateWorking
		if !slices.Contains(cur.LandRuns, run) {
			cur.LandRuns = append(cur.LandRuns, run)
		}
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	return err
}

func (a *app) landRun(ctx context.Context, ws string, c Card, b Board, into string) (string, error) {
	if run, ok := a.codeRun(ws, c, b); ok {
		err := a.exec.Land(ctx, run, into)
		if err == nil || !errors.Is(err, errUnknownRun) {
			return run, err
		}
	}
	run, err := a.startCodeRun(ctx, ws, c, b, c.ID, c.Branch, landPrompt(c, into), true)
	if err != nil {
		return "", err
	}
	return run, a.exec.Land(ctx, run, into)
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

func (a *app) codeRun(ws string, c Card, b Board) (string, bool) {
	for _, p := range slices.Backward(a.store.pastRuns(ws, c.ID)) {
		if s, ok := stepOf(b, p.Step); ok && s.Code && !p.Ended {
			return p.Run, true
		}
	}
	return "", false
}

func (a *app) startCodeRun(ctx context.Context, ws string, c Card, b Board, key, branch, prompt string, remember bool) (string, error) {
	step, ok := developerStep(b)
	if !ok {
		return "", errNoCodeStep
	}
	role, ok := roleOf(b, step.Role)
	if !ok {
		return "", errNoDeveloper
	}
	for _, ag := range a.candidates(ws, b, c, step, role) {
		if limited, _ := a.limitedFor(ag.Runtime); limited {
			continue
		}
		run := id.New("fs")
		start := StepStart{
			Workspace: ws,
			Card:      key,
			Ref:       cardRef(c, b, step),
			Step:      step.ID,
			Kind:      cmp.Or(step.Kind, kindCode),
			Size:      sizeCode,
			Model:     ag.Model,
			Effort:    ag.Effort,
			Prompt:    prompt,
			Branch:    branch,
			Base:      b.Base,
			Repo:      b.Repo,
			Run:       run,
			Runtime:   cmp.Or(ag.Runtime, defaultRuntime),
		}
		if _, err := a.exec.StartStep(ctx, start); err != nil {
			return "", fmt.Errorf("start the run: %w", err)
		}
		if remember {
			if err := a.rememberRun(ctx, ws, c.ID, pastRun{Run: run, Step: step.ID, Agent: ag.address()}); err != nil {
				return "", err
			}
		}
		return run, nil
	}
	return "", errNoDeveloper
}

func (a *app) rememberRun(ctx context.Context, ws, card string, p pastRun) error {
	defer a.store.lock(ws)()
	return a.store.setPastLocked(ctx, ws, card, p)
}

func (a *app) enterFinal(c *Card, b Board, by Address, now time.Time, put func(Request) Request) *Request {
	s, ok := stepOf(b, c.Step)
	if !ok || s.Gate == nil || !s.Gate.Final || c.State == stateDone {
		return nil
	}
	g := *s.Gate
	if g.Decider == "" || !gateApplies(g, *c) {
		c.Landing = &Landing{Go: true, Gateless: true}
		c.State = stateQueued
		return nil
	}
	r := put(openGate(*c, g, by, now))
	c.Landing = nil
	c.State = gateState(r.To)
	return &r
}

func enterFinalByHand(c *Card, b Board) {
	if s, ok := stepOf(b, c.Step); ok && s.Gate != nil && s.Gate.Final && c.State != stateDone {
		c.Landing = &Landing{Go: true, Gateless: s.Gate.Decider == ""}
	}
}

func dropUncommittedLanding(c *Card) {
	if c.Landing != nil && c.Landing.Commit == "" {
		c.Landing = nil
	}
}

func approveFinal(c *Card, b Board, step string) bool {
	s, ok := stepOf(b, step)
	if !ok || s.Gate == nil || !s.Gate.Final {
		return false
	}
	c.Landing = &Landing{Go: true}
	c.State = stateQueued
	c.Ask = ""
	return true
}

func (a *app) landed(ctx context.Context, ev ExecEvent) error {
	ws := ev.Workspace
	if card, ok := strings.CutSuffix(ev.Card, revertSuffix); ok {
		return a.revertLanded(ctx, ws, card, ev.Commit)
	}
	now := cmp.Or(ev.At, a.now())
	var entries []Entry
	var from string
	c, _, err := a.store.mutateGate(ctx, ws, ev.Card, func(c *Card, put func(Request) Request) error {
		entries = nil
		if c.State == stateDone || c.State == stateWontDo {
			return errNoChange
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		s, _ := stepOf(b, c.Step)
		if s.Gate == nil || !s.Gate.Final {
			return errNoChange
		}
		next, ok := mainNext(b, c.Step)
		if !ok {
			next, ok = doneStep(b)
		}
		if !ok {
			return ErrNotAllowed
		}
		by := a.landBy(ws, *c, b)
		a.dropGates(ws, *c, put, now, "landed")
		from = c.Step
		landing := Landing{Commit: ev.Commit, At: now}
		if c.Landing != nil {
			landing.Gateless = c.Landing.Gateless
		}
		c.Landing = &landing
		c.Why = ""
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
	a.emit(ctx, topicCardDone, CardDone{Workspace: ws, Card: c.ID, Board: c.Board, Commit: ev.Commit})
	a.closeLandedTask(ctx, ws, c)
	if err := a.startTeamRetro(ctx, ws, c); err != nil {
		fmt.Fprintf(os.Stderr, "factory: start the retro of card #%d: %v\n", c.Number, err)
	}
	return nil
}

func (a *app) revertLanded(ctx context.Context, ws, card, commit string) error {
	c, ok := a.store.card(ws, card)
	if !ok {
		return errCardNotFound
	}
	_, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: markRevertLanded + short(commit)}})
	return err
}

func (a *app) landWaits(ctx context.Context, ev ExecEvent) error {
	_, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		if c.Landing == nil || !c.Landing.Asked || c.Landing.Waits == ev.Text {
			return errNoChange
		}
		c.Landing.Waits = ev.Text
		return nil
	})
	return err
}

func (a *app) landRefused(ctx context.Context, ev ExecEvent) error {
	var entries []Entry
	var by Address
	c, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		entries = nil
		if c.Landing == nil || !c.Landing.Asked || c.State != stateWorking {
			return errNoChange
		}
		b, _ := a.store.board(ev.Workspace, c.Board)
		by = a.landBy(ev.Workspace, *c, b)
		c.Landing.Asked = false
		c.Landing.Waits = ""
		c.Landing.Refused++
		c.State = stateQueued
		entries = []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: markRefused + ev.Text, Run: ev.Run}}
		if c.Landing.Refused >= maxLandRefusals {
			c.State, c.Why = stateBlocked, whyRefusedTwice+ev.Text
		}
		return nil
	})
	if err != nil {
		return err
	}
	_, err = a.record(ctx, ev.Workspace, c, entries)
	return err
}

func (a *app) landFailed(ctx context.Context, ev ExecEvent) error {
	var by Address
	c, err := a.store.mutateCard(ctx, ev.Workspace, ev.Card, func(c *Card) error {
		if c.Landing == nil || !c.Landing.Asked || c.State != stateWorking {
			return errNoChange
		}
		b, _ := a.store.board(ev.Workspace, c.Board)
		by = a.landBy(ev.Workspace, *c, b)
		c.Landing.Asked = false
		c.State, c.Why = stateBlocked, whyLandFailed+ev.Text
		return nil
	})
	if err != nil {
		return err
	}
	_, err = a.record(ctx, ev.Workspace, c, []Entry{{Kind: entryMark, By: by, Step: c.Step, Text: c.Why, Run: ev.Run}})
	return err
}

func (a *app) landBy(ws string, c Card, b Board) Address {
	for _, p := range slices.Backward(a.store.pastRuns(ws, c.ID)) {
		if s, ok := stepOf(b, p.Step); ok && s.Code && p.Agent != "" {
			return p.Agent
		}
	}
	return userLocal
}

func (a *app) closeLandedTask(ctx context.Context, ws string, c Card) {
	err := a.closeTask(ctx, ws, c, c.Landing.Commit, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: close the backlog task of card #%d: %v\n", c.Number, err)
	}
	_, merr := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if cur.Landing == nil || cur.Landing.TaskClosed {
			return errNoChange
		}
		if err != nil {
			cur.Landing.CloseTries++
			return nil
		}
		cur.Landing.TaskClosed = true
		return nil
	})
	if merr != nil && !errors.Is(merr, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: save the task mark of card #%d: %v\n", c.Number, merr)
	}
}

func (a *app) closeTask(ctx context.Context, ws string, c Card, commit string, wontDo bool) error {
	if c.Backlog <= 0 || a.host == nil {
		return nil
	}
	title := ""
	if b, ok := a.store.board(ws, c.Board); ok {
		title = b.Title
	}
	ctx, cancel := context.WithTimeout(ctx, taskTimeout)
	defer cancel()
	if wontDo {
		reason := fmt.Sprintf("Won't do on board %s as #%d", title, c.Number)
		return a.host.RunCommand(ctx, cmdid.BacklogClose, ws, map[string]any{"id": c.Backlog, "reason": reason, "owner": factoryOwner}, nil)
	}
	note := fmt.Sprintf("Done on board %s as #%d, %s", title, c.Number, short(commit))
	return a.host.RunCommand(ctx, cmdid.BacklogDone, ws, map[string]any{"id": c.Backlog, "note": note, "owner": factoryOwner}, nil)
}

func developerStep(b Board) (Step, bool) {
	for _, id := range routeOrder(b) {
		if s, ok := stepOf(b, id); ok && s.Code {
			return s, true
		}
	}
	return Step{}, false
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
	return fmt.Sprintf("%s Card #%d %q passed its gates. Its work is on the branch %s. Run git_test, then git_land into %s.", promptBlock, c.Number, c.Title, cmp.Or(c.Branch, "of this worktree"), into)
}

func revertPrompt(c Card, commit, into string) string {
	return fmt.Sprintf("%s Card #%d %q landed in %s as %s and the user asks to take it back. Run git revert %s on this branch, solve conflicts, run git_test, then git_land into %s.", promptBlock, c.Number, c.Title, into, short(commit), commit, into)
}

func revertBranch(c Card, commit string) string {
	return fmt.Sprintf("factory/revert-%d-%s", c.Number, short(commit))
}
