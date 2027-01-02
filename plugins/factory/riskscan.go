package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	riskBudget  = 10 * time.Second
	unreadGrace = time.Minute

	unreadGone = "gone"
	unreadSlow = "slow"
	unreadMany = "many"
	unreadGit  = "git"

	riskKey = "risk/"

	markOnlyYou = "waits only for you: "
	markUnread  = "waits for you: the changed files could not be read"

	markOnlyYouOpen = "waits for you: only your approval opens a pull request"
)

type riskJob struct {
	board Board
	card  Card
}

func (a *app) scanRisk(ctx context.Context, ws string) map[string]string {
	tips := map[string]string{}
	var jobs []riskJob
	for _, b := range a.store.boards(ws) {
		if len(b.Risk) == 0 {
			continue
		}
		for _, c := range a.store.cards(ws, b.ID) {
			if !closed(c.State) && onFinal(b, c) && !c.landsShared() && endsOf(b, c) != endsPR && a.hasOpenRequest(ws, c.ID) {
				jobs = append(jobs, riskJob{board: b, card: c})
			}
		}
	}
	slices.SortStableFunc(jobs, func(x, y riskJob) int { return boolInt(x.unread()) - boolInt(y.unread()) })
	ctx, cancel := context.WithTimeout(ctx, a.riskLimit())
	defer cancel()
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		if tip, ok := a.readRisk(ctx, ws, j.board, j.card); ok {
			tips[j.card.ID] = tip
		}
	}
	return tips
}

func (a *app) pokeRisk(ws string, c Card) {
	if b, ok := a.store.board(ws, c.Board); ok && len(b.Risk) > 0 && onFinal(b, c) {
		a.pokeSettle(ws)
	}
}

func holdNow(b Board, c Card, tips map[string]string) hold {
	h := holdOf(b, c)
	if len(b.Risk) == 0 || h.Kind != holdNone {
		return h
	}
	if tip, ok := tips[c.ID]; !ok || tip != c.Risk.Tip {
		return hold{Kind: holdReading}
	}
	return h
}

func (a *app) holdLanding(ctx, reads context.Context, ws string, b Board, c Card) (bool, error) {
	if c.Landing != nil && !c.Landing.ByUser && (c.Landing.Ends == endsPR || endsOf(b, c) == endsPR) {
		return true, a.keepForUser(ctx, ws, c.ID)
	}
	if len(b.Risk) == 0 || c.Landing == nil || c.Landing.ByUser || c.landsShared() {
		return false, nil
	}
	key := riskKey + c.ID
	if a.backingOff(key) || reads.Err() != nil {
		return true, nil
	}
	_, read := a.readRisk(reads, ws, b, c)
	a.markFailed(key, !read)
	var returned *Request
	var marks []RiskMark
	held := true
	c, _, err := a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
		returned = nil
		cur, ok := a.store.board(ws, c.Board)
		if !ok || c.Landing == nil || !c.Landing.Go || c.Landing.Asked || c.Landing.ByUser || c.State != stateQueued {
			return errNoChange
		}
		h := holdOf(cur, *c)
		marks = h.Marks
		switch {
		case h.Kind == holdNone:
			held = false
			if c.Landing.UnreadAt.IsZero() {
				return errNoChange
			}
			c.Landing.UnreadAt = time.Time{}
			return nil
		case h.Kind == holdReading:
			return errNoChange
		case h.Kind == holdUnread && !unreadAgain(c.Landing, a.now()):
			return noteUnread(c.Landing, a.now())
		}
		r := a.returnToUser(ws, c, cur, "", a.now(), put)
		returned = &r
		return nil
	})
	if errors.Is(err, errNoChange) {
		return held, nil
	}
	if err != nil {
		return true, err
	}
	if returned != nil {
		return true, a.tellReturned(ctx, ws, c, *returned, returnedText(marks))
	}
	return held, nil
}

func returnedText(marks []RiskMark) string {
	if len(marks) > 0 {
		return markOnlyYou + markWords(marks)
	}
	return markUnread
}

func (a *app) keepForUser(ctx context.Context, ws, card string) error {
	var returned Request
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		b, _ := a.store.board(ws, c.Board)
		if l := c.Landing; l == nil || l.Ends != endsPR && endsOf(b, *c) != endsPR || l.ByUser || l.Asked || c.State != stateQueued {
			return errNoChange
		}
		returned = a.returnToUser(ws, c, b, "", a.now(), put)
		return nil
	})
	if err != nil {
		if errors.Is(err, errNoChange) {
			return nil
		}
		return err
	}
	return a.tellReturned(ctx, ws, c, returned, markOnlyYouOpen)
}

func (a *app) askUser(ws string, c *Card, old Request, now time.Time, put func(Request) Request) Request {
	r := openGate(*c, Gate{Decider: userLocal}, old.From, now)
	b, _ := a.store.board(ws, c.Board)
	r.Past, r.Ends = old.decided(), new(endsOf(b, *c))
	c.Marks.DecidedForYou = a.store.decidedElsewhere(ws, c.ID, old.ID)
	c.Landing, c.State, c.Ask, c.Why = nil, stateWaitsForApproval, "", ""
	return put(r)
}

func (a *app) tellReturned(ctx context.Context, ws string, c Card, r Request, text string) error {
	_, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: r.From, Step: r.Step, Text: text}})
	a.emitGateWaits(ctx, ws, r)
	return err
}

func markWords(marks []RiskMark) string {
	out := make([]string, 0, len(marks))
	for _, m := range marks {
		if m.Path == "" {
			out = append(out, m.Label)
			continue
		}
		out = append(out, m.Label+" · "+m.Path)
	}
	return strings.Join(out, ", ")
}

func unreadAgain(l *Landing, now time.Time) bool {
	return !l.UnreadAt.IsZero() && now.Sub(l.UnreadAt) >= unreadGrace
}

func noteUnread(l *Landing, now time.Time) error {
	if !l.UnreadAt.IsZero() {
		return errNoChange
	}
	l.UnreadAt = now
	return nil
}

func (a *app) readRisk(ctx context.Context, ws string, b Board, c Card) (string, bool) {
	next := CardRisk{Rules: rulesHash(b.Risk)}
	var files []string
	var err error
	if c.Branch != "" {
		next.Tip, files, err = a.exec.Changed(ctx, c.ID, diffBase(b, c))
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", false
		}
		fmt.Fprintf(os.Stderr, "factory: read the changed files of card #%d: %v\n", c.Number, err)
		next.Err, next.Tip = unreadCode(err), ""
	} else {
		next.Marks = riskMarks(b.Risk, files)
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandTimeout)
	defer cancel()
	if serr := a.keepRisk(save, ws, c, next); serr != nil {
		if !errors.Is(serr, errNoChange) {
			fmt.Fprintf(os.Stderr, "factory: keep the changed files of card #%d: %v\n", c.Number, serr)
		}
		return "", false
	}
	return next.Tip, err == nil
}

func (a *app) keepRisk(ctx context.Context, ws string, c Card, next CardRisk) error {
	same := false
	_, err := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		b, ok := a.store.board(ws, cur.Board)
		if !ok || cur.Step != c.Step || cur.Branch != c.Branch || rulesHash(b.Risk) != next.Rules {
			return errNoChange
		}
		if old := cur.Risk; old != nil && old.Rules == next.Rules {
			if next.Err != "" {
				next.Tip, next.Marks = old.Tip, old.Marks
			}
			if old.Tip == next.Tip && old.Err == next.Err && slices.Equal(old.Marks, next.Marks) {
				same = true
				return errNoChange
			}
		}
		next.At = a.now()
		cur.Risk = &next
		return nil
	})
	if same {
		return nil
	}
	return err
}

func unreadCode(err error) string {
	switch {
	case errors.Is(err, errWorktreeGone):
		return unreadGone
	case errors.Is(err, errReadSlow), errors.Is(err, context.DeadlineExceeded):
		return unreadSlow
	case errors.Is(err, errManyFiles):
		return unreadMany
	}
	return unreadGit
}

func (a *app) hasOpenRequest(ws, card string) bool {
	return slices.ContainsFunc(a.store.requestsOf(ws, card), func(r Request) bool { return r.Verdict == nil })
}

func (a *app) markFailed(key string, failed bool) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	if failed {
		a.pl.failed[key] = a.now()
		return
	}
	delete(a.pl.failed, key)
}

func (a *app) riskLimit() time.Duration {
	if a.riskWait > 0 {
		return a.riskWait
	}
	return riskBudget
}

func (j riskJob) unread() bool {
	return j.card.Risk != nil && j.card.Risk.Err != ""
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
