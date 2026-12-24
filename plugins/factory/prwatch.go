package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	prCheckEnv    = "CLUBMATE_FACTORY_PR_CHECK"
	prReadLimit   = 3 * time.Minute
	prCheckLimit  = 20 * time.Second
	accessFresh   = time.Minute
	nameRepoLimit = 10 * time.Second
	maxPRTries    = 3
	prKey         = "pr/"
	endKey        = "~end"

	prNotifyKind = "stuck"
)

var errPRCheckUser = errors.New("only the user can check the pull requests of a board")

type prCheckArgs struct {
	Board string `json:"board"`
}

type pause struct {
	until time.Time
	step  time.Duration
}

type repoState struct {
	access PRAccess
	fail   *forgeError
	ahead  int
	at     time.Time
}

type prs struct {
	againWait time.Duration
	every     time.Duration
	turn      chan struct{}

	mu      sync.Mutex
	open    map[string]*opening
	hosts   map[string]pause
	bases   map[string]pause
	read    map[string]time.Time
	tried   map[string]time.Time
	repos   map[string]repoState
	held    map[string]int
	looking map[string]bool
}

type prJob struct {
	ws     string
	card   Card
	board  Board
	revert bool
	pr     PullRequest
}

type prChange struct {
	entries []Entry
	merged  bool
	done    bool
	news    string
}

func newPRs() *prs {
	p := &prs{
		againWait: prAgainWait, every: readSoon, turn: make(chan struct{}, 1),
		open: map[string]*opening{}, hosts: map[string]pause{}, bases: map[string]pause{}, read: map[string]time.Time{},
		tried: map[string]time.Time{}, repos: map[string]repoState{}, held: map[string]int{}, looking: map[string]bool{},
	}
	if d, err := time.ParseDuration(os.Getenv(prCheckEnv)); err == nil && d > 0 {
		p.every = d
	}
	return p
}

func prCheckCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args prCheckArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errPRCheckUser
	}
	if args.Board != "" {
		if _, ok := a.store.board(cmd.WorkspaceID, args.Board); !ok {
			return nil, errBoardNotFound
		}
		if err := a.still(ctx, cmd.WorkspaceID, args.Board); err != nil {
			return nil, err
		}
	}
	a.prLater(func(ctx context.Context) {
		if !a.prs.enter(ctx) {
			return
		}
		a.prs.free()
		a.prs.leave()
		a.checkPRs(ctx, func(j prJob) bool {
			return j.ws == cmd.WorkspaceID && (args.Board == "" || j.board.ID == args.Board)
		})
	})
	return struct{}{}, nil
}

func (a *app) prLoop() {
	defer a.pl.wg.Done()
	pluginsdk.Every(a.pl.bg, min(a.prs.every, pullTick), func() {
		a.checkPRs(a.pl.bg, func(j prJob) bool { return a.prs.due(j, a.now()) })
		a.settlePRs(a.pl.bg)
	})
}

func (a *app) prLater(work func(context.Context)) {
	if a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	a.pl.wg.Add(1)
	go func() {
		defer a.pl.wg.Done()
		work(a.pl.bg)
	}()
}

func (a *app) lookAtPR(ws string, c Card) {
	b, ok := a.store.board(ws, c.Board)
	if !ok || a.guest != nil {
		return
	}
	now := a.now()
	jobs := slices.DeleteFunc(prJobs(ws, b, c), func(j prJob) bool {
		return a.prs.paused(j.pr.Host, now) || now.Sub(a.prs.lastRead(j)) < readOnOpenAge
	})
	if len(jobs) == 0 || !a.prs.look(c.ID, true) {
		return
	}
	a.prLater(func(ctx context.Context) {
		defer a.prs.look(c.ID, false)
		for _, j := range jobs {
			a.checkPR(ctx, j)
		}
	})
}

func prJobs(ws string, b Board, c Card) []prJob {
	var out []prJob
	for _, revert := range []bool{false, true} {
		if p := *ownPR(&c, revert); p != nil && p.watched(c, revert) {
			out = append(out, prJob{ws: ws, card: c, board: b, revert: revert, pr: *p})
		}
	}
	return out
}

func (a *app) checkPRs(ctx context.Context, wanted func(prJob) bool) {
	for _, ws := range a.store.workspaces() {
		for _, b := range a.store.boards(ws) {
			if _, ok := a.loopAction(ctx, ws, b.ID); !ok {
				continue
			}
			for _, c := range a.store.cards(ws, b.ID) {
				for _, j := range prJobs(ws, b, c) {
					if ctx.Err() != nil {
						return
					}
					if wanted(j) && !a.prs.paused(j.pr.Host, a.now()) {
						a.checkPR(ctx, j)
					}
				}
			}
		}
	}
}

func (a *app) checkPR(ctx context.Context, j prJob) {
	ctx, cancel := context.WithTimeout(withAction(ctx), prReadLimit)
	defer cancel()
	if !a.prs.enter(ctx) {
		return
	}
	defer a.prs.leave()
	asked := a.now()
	read, err := a.exec.ReadPR(ctx, j.place(), j.pr)
	if a.pl != nil && a.pl.bg.Err() != nil {
		return
	}
	a.prs.sawTry(j.key(), asked)
	if err != nil {
		fail := forgeFail(err)
		if fail.temporary() {
			a.prs.pause(j.pr.Host, a.now())
		}
		err = a.unread(context.WithoutCancel(ctx), j, fail)
	} else {
		a.prs.resume(j.pr.Host)
		err = a.applyRead(ctx, j.ws, j.card.ID, j.revert, j.pr.Number, read, asked)
	}
	if ignoreNoChange(err) != nil {
		fmt.Fprintf(os.Stderr, "factory: read the pull request of card #%d: %v\n", j.card.Number, err)
	}
}

func (a *app) unread(ctx context.Context, j prJob, fail forgeError) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	last := a.prs.lastRead(j)
	_, err := a.store.mutateCard(ctx, j.ws, j.card.ID, func(c *Card) error {
		p := *ownPR(c, j.revert)
		if p == nil || p.Number != j.pr.Number || p.Unread != nil && p.Unread.Kind == fail.Kind {
			return errNoChange
		}
		next := &PRUnread{Since: last, Kind: fail.Kind, Why: fail.Error()}
		if p.Unread != nil {
			next.Since = p.Unread.Since
		}
		p.Unread = next
		return nil
	})
	return err
}

func (a *app) applyRead(ctx context.Context, ws, card string, revert bool, number int, read forgePR, asked time.Time) error {
	var out prChange
	var pr PullRequest
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		out = prChange{}
		own := ownPR(c, revert)
		p := *own
		if p == nil || p.Number != number || p.ReadAt.After(asked) {
			return errNoChange
		}
		now := a.now()
		next := p.with(read, now)
		if sameForge(p.forgePR, next.forgePR) && p.Unread == nil && now.Sub(p.ReadAt) < readKept {
			return errNoChange
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		pr = next
		*own = &pr
		if revert {
			a.revertRead(c, *p, pr, &out)
			return nil
		}
		return a.prRead(ctx, ws, c, b, *p, put, now, &out)
	})
	key := card
	if revert {
		key += revertSuffix
	}
	if err == nil || errors.Is(err, errNoChange) {
		a.prs.sawRead(key, asked)
	}
	if err != nil {
		return ignoreNoChange(err)
	}
	if _, err := a.record(ctx, ws, c, out.entries); err != nil {
		return err
	}
	if out.done {
		a.cardDone(ctx, ws, c, userLocal, pr.Commit, false)
	}
	if out.merged {
		a.prs.sawTry(card+endKey, time.Time{})
	}
	if out.news != "" {
		a.postPR(ctx, ws, c, out.news)
	}
	if len(out.entries) > 0 {
		a.poke(ws)
	}
	return nil
}

func (a *app) prRead(ctx context.Context, ws string, c *Card, b Board, old PullRequest, put func(Request) Request, now time.Time, out *prChange) error {
	pr := c.PR
	step := nextPR(*c, old.State, pr.State)
	name := prMark(*pr)
	mark := func(text string) {
		out.entries = append(out.entries, Entry{Kind: entryMark, By: userLocal, Step: c.Step, Text: text + name})
	}
	if step.Done {
		return a.prDone(ctx, ws, c, b, put, now, out)
	}
	was := c.State
	c.State = step.State
	if c.Landing != nil && step.Asked != c.Landing.Asked {
		c.Landing.Asked = step.Asked
	}
	switch {
	case step.Closed:
		c.Why = ""
		c.noWait()
		mark(markPRClosed)
	case was == statePRClosed && c.State != was:
		mark(markPRAgain)
	}
	if c.State == statePullRequest && pr.newProblem() {
		pr.Notified = pr.Head
		out.news = stuckText(*pr) + " in " + prName(*pr)
	}
	return nil
}

func (a *app) prDone(ctx context.Context, ws string, c *Card, b Board, put func(Request) Request, now time.Time, out *prChange) error {
	pr := c.PR
	entry := Entry{Kind: entryMark, By: userLocal, Step: c.Step, Text: markPRMerged + prMark(*pr)}
	out.merged = true
	landing := Landing{Commit: pr.Commit, At: cmp.Or(pr.EndedAt, now)}
	if final(*c) && c.Landing != nil && c.Landing.Commit != "" {
		landing = *c.Landing
	}
	if final(*c) {
		if c.State == stateWontDo {
			entry.Text += markLandedLate
			c.Settled = false
		}
		c.Landing, out.entries = &landing, []Entry{entry}
		return nil
	}
	from := c.Step
	last := from
	if s, ok := finalStep(b); ok {
		last = s.ID
	}
	next, ok := stepAfter(b, last)
	if !ok {
		return ErrNotAllowed
	}
	if err := a.dropWork(ctx, ws, *c, put, now); err != nil {
		return err
	}
	if c.Landing != nil {
		landing.Gateless = c.Landing.Gateless
	}
	c.Landing, c.Why, c.LimitBack = &landing, "", nil
	enter(c, b, next)
	out.done = true
	out.entries = []Entry{entry, {Kind: entryMove, By: userLocal, From: from, To: next}}
	return nil
}

func (a *app) dropWork(ctx context.Context, ws string, c Card, put func(Request) Request, now time.Time) error {
	for _, r := range a.store.requestsOf(ws, c.ID) {
		if r.Verdict == nil {
			r.Verdict = &Verdict{Kind: verdictDropped, Notes: "merged", By: userLocal, At: now}
			put(r)
		}
	}
	cl, held := a.store.claim(ws, c.ID)
	if !held {
		return nil
	}
	if err := a.store.setPastLocked(ctx, ws, c.ID, cl.past()); err != nil {
		return err
	}
	return a.store.dropClaimLocked(ctx, ws, c.ID)
}

func (a *app) revertRead(c *Card, old, pr PullRequest, out *prChange) {
	mark := func(text string) {
		out.entries = []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: text}}
	}
	switch {
	case pr.State == old.State:
	case pr.State == prMerged:
		if c.Landing != nil {
			c.Landing.RevertedAt = cmp.Or(pr.EndedAt, a.now())
		}
		mark(markRevertLanded + short(pr.Commit))
	case pr.State == prClosed:
		if c.Landing != nil {
			c.Landing.Reverted = false
		}
		mark(markUndoEnded + prMark(pr))
	}
}

func (a *app) postPR(ctx context.Context, ws string, c Card, news string) {
	if a.host == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notifyTimeout)
	defer cancel()
	note := contract.Notification{WorkspaceID: ws, Title: upperFirst(news), Kind: prNotifyKind, Message: c.Title, Open: &contract.NotificationOpen{Section: factorySection, Page: cardPage(c.ID)}}
	if err := a.host.Call(ctx, notifyPostMethod, note, nil); err != nil {
		fmt.Fprintf(os.Stderr, "factory: post the pull request of card #%d: %v\n", c.Number, err)
	}
}

func (a *app) settlePRs(ctx context.Context) {
	for _, ws := range a.store.workspaces() {
		for _, c := range a.store.cards(ws, "") {
			if ctx.Err() != nil {
				return
			}
			undone := c.RevertPR != nil && c.RevertPR.State == prMerged && !c.RevertPR.dropped()
			if c.State != stateDone || !undoable(c) || c.PR.settled() && !undone || a.prs.paused(c.PR.Host, a.now()) || !a.prs.dueEnd(c.ID, a.now()) {
				continue
			}
			act, ok := a.loopAction(ctx, ws, c.Board)
			if !ok {
				continue
			}
			if err := a.settlePR(act, ws, c); err != nil {
				fmt.Fprintf(os.Stderr, "factory: finish the pull request of card #%d: %v\n", c.Number, err)
			}
		}
	}
}

func (a *app) settlePR(ctx context.Context, ws string, c Card) error {
	ctx, cancel := context.WithTimeout(ctx, prReadLimit)
	defer cancel()
	if !a.prs.enter(ctx) {
		return nil
	}
	defer a.prs.leave()
	a.prs.sawTry(c.ID+endKey, a.now())
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return errBoardNotFound
	}
	at := PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID}
	pr := *c.PR
	if p := c.RevertPR; p != nil && p.State == prMerged && !p.dropped() {
		if err := a.dropUndo(ctx, ws, b, c); err != nil {
			return err
		}
	}
	if pr.settled() {
		return nil
	}
	if err := a.stopRuns(ctx, ws, c.ID); err != nil {
		return err
	}
	if pr.Undo == nil {
		undo, commit, err := a.findUndo(ctx, at, pr)
		if err != nil {
			switch fail := forgeFail(err); {
			case fail.temporary():
				a.prs.pause(pr.Host, a.now())
				return nil
			case mustAct(fail.Kind):
				return nil
			}
			fmt.Fprintf(os.Stderr, "factory: find how to undo card #%d: %v\n", c.Number, err)
		}
		if err := a.updatePR(ctx, ws, c, func(cur *Card, p *PullRequest) {
			p.UndoTries++
			switch {
			case err == nil && undo.Kind != "":
				p.Undo = &undo
			case p.UndoTries >= maxPRTries:
				p.Undo = &Undo{Kind: undoNone}
			}
			if commit != "" && p.Commit == "" {
				p.Commit, cur.Landing.Commit = commit, commit
			}
			pr = *p
		}); err != nil || pr.Undo == nil {
			return err
		}
	}
	left, err := a.exec.DropBranch(ctx, at, pr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: remove the branch of card #%d: %v\n", c.Number, err)
	}
	return a.updatePR(ctx, ws, c, func(_ *Card, p *PullRequest) {
		p.DropTries++
		p.Dropped, p.Left = err == nil, left
	})
}

func (a *app) dropUndo(ctx context.Context, ws string, b Board, c Card) error {
	if c.Landing != nil && c.Landing.RevertRun != "" {
		if err := a.exec.Stop(ctx, c.Landing.RevertRun); err != nil {
			return err
		}
	}
	left, err := a.exec.DropBranch(ctx, PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID + revertSuffix}, *c.RevertPR)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: remove the revert branch of card #%d: %v\n", c.Number, err)
	}
	return a.updatePR(ctx, ws, c, func(cur *Card, _ *PullRequest) {
		if p := cur.RevertPR; p != nil && p.Number == c.RevertPR.Number {
			p.DropTries++
			p.Dropped, p.Left = err == nil, left
		}
	})
}

func (a *app) findUndo(ctx context.Context, at PRPlace, pr PullRequest) (Undo, string, error) {
	commit := ""
	if pr.Commit == "" {
		read, err := a.exec.ReadPR(ctx, at, pr)
		if err != nil || read.Commit == "" {
			return Undo{}, "", err
		}
		commit, pr.Commit = read.Commit, read.Commit
	}
	undo, err := a.exec.Undo(ctx, at, pr)
	return undo, commit, err
}

func (a *app) updatePR(ctx context.Context, ws string, c Card, set func(*Card, *PullRequest)) error {
	_, err := a.store.mutateCard(ctx, ws, c.ID, func(cur *Card) error {
		if cur.State != stateDone || !undoable(*cur) || cur.PR.Number != c.PR.Number || cur.Landing == nil {
			return errNoChange
		}
		set(cur, cur.PR)
		return nil
	})
	return ignoreNoChange(err)
}

func (a *app) nameRepo(ctx context.Context, ws string, b Board, c Card) {
	key := boardRef(ws, b.ID)
	if st, _ := a.prs.repo(key); st.access.repo() != "" || endsOf(b, c) != endsPR {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, nameRepoLimit)
	defer cancel()
	access, err := a.exec.Access(ctx, PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID})
	st := repoState{access: access}
	if err != nil {
		st.fail = new(forgeFail(err))
	}
	a.prs.keepRepo(key, st)
}

func (a *app) accessNow(ctx context.Context, ws string, b Board, c Card) (PRAccess, error) {
	ctx, cancel := context.WithTimeout(ctx, prCheckLimit)
	defer cancel()
	access, err := a.exec.Access(ctx, PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID})
	if err != nil {
		return access, forgeFail(err)
	}
	return access, repoRef{Host: access.Host, Path: access.Path}.sameRepo(c.PR.Repo)
}

func (a *app) endOf(ws string, b Board, c Card) cardEnd {
	out := cardEnd{Ends: endsOf(b, c), Lost: numbersOf(c.lostWaits(b))}
	if out.Ends == endsPR {
		st, _ := a.prs.repo(boardRef(ws, b.ID))
		out.Repo, out.Account, out.Base = st.access.repo(), st.access.Account, prBase(b, c)
	}
	return out
}

func (a *app) bind(ws string, b Board, c *Card) {
	end := a.endOf(ws, b, *c)
	l := c.Landing
	l.Repo, l.Account, l.Base = end.Repo, end.Account, cmp.Or(l.Base, end.Base)
}

func (a *app) readAccess(ctx context.Context, ws string, b Board, at PRPlace) (PRAccess, error) {
	access, err := a.exec.Access(ctx, at)
	st := repoState{access: access, at: a.now()}
	if err != nil {
		fail := forgeFail(err)
		fail.Host = cmp.Or(fail.Host, access.Host)
		st.fail, err = &fail, fail
	}
	if n, aheadErr := a.exec.Unpushed(ctx, PRPlace{Workspace: ws, Repo: b.Repo}, baseOf(b)); aheadErr == nil {
		st.ahead = n
	}
	a.prs.keepRepo(boardRef(ws, b.ID), st)
	return access, err
}

func (a *app) lookAtRepo(ws string, b Board, c *Card) {
	if a.guest != nil {
		return
	}
	key := boardRef(ws, b.ID)
	st, ok := a.prs.repo(key)
	held := true
	if c != nil {
		_, held = a.prs.heldBy(c.ID)
	}
	if ok && held && a.now().Sub(st.at) < accessFresh || !a.prs.look(key, true) {
		return
	}
	a.prLater(func(ctx context.Context) {
		defer a.prs.look(key, false)
		ctx, cancel := context.WithTimeout(ctx, prCheckLimit*3)
		defer cancel()
		_, _ = a.readAccess(ctx, ws, b, PRPlace{Workspace: ws, Repo: b.Repo})
		if c != nil {
			if n, err := a.exec.Unpushed(ctx, PRPlace{Workspace: ws, Repo: b.Repo, Card: c.ID}, prBase(b, *c)); err == nil {
				a.prs.holds(c.ID, n)
			}
			a.touch(ws, c.ID, b.ID)
		}
		a.touch(ws, "", b.ID)
	})
}

func undoable(c Card) bool {
	return c.PR != nil && c.PR.State == prMerged
}

func (p PullRequest) settled() bool {
	return p.Undo != nil && p.dropped()
}

func (p PullRequest) dropped() bool {
	return p.Dropped || p.DropTries >= maxPRTries
}

func (j prJob) key() string {
	if j.revert {
		return j.card.ID + revertSuffix
	}
	return j.card.ID
}

func (j prJob) place() PRPlace {
	return PRPlace{Workspace: j.ws, Repo: j.board.Repo, Card: j.card.ID}
}

func (p *prs) begin(ask prAsk, stop context.CancelFunc) (*opening, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if op := p.open[ask.key]; op != nil && !op.shut {
		return op, false
	}
	op := &opening{ask: ask, stop: stop, done: make(chan struct{})}
	p.open[ask.key] = op
	return op, true
}

func (p *prs) openings() []*opening {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Collect(maps.Values(p.open))
}

func (p *prs) finish(key string, op *opening) *ExecEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	op.shut = true
	close(op.done)
	return op.over
}

func (p *prs) forget(key string, op *opening) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open[key] == op {
		delete(p.open, key)
	}
}

func (p *prs) turnOver(ev ExecEvent) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	op := p.open[ev.Card]
	if op == nil || op.shut {
		return false
	}
	op.over = &ev
	return true
}

func (p *prs) opens(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open[key] != nil
}

func (p *prs) enter(ctx context.Context) bool {
	select {
	case p.turn <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (p *prs) leave() { <-p.turn }

func (p *prs) pause(host string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hosts[host] = p.hosts[host].longer(now, pullTick, maxHostPause)
}

func (p *prs) resume(host string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.hosts, host)
}

func (p *prs) free() {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.hosts)
}

func (p *prs) paused(host string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.hosts[host].until)
}

func (p *prs) pauseBase(board string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bases[board] = p.bases[board].longer(now, minBasePause, maxBasePause)
}

func (p *prs) basePaused(board string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Before(p.bases[board].until)
}

func (p *prs) baseBack(board string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.bases, board)
}

func (s pause) longer(now time.Time, first, most time.Duration) pause {
	if now.Before(s.until) {
		return s
	}
	step := doublePause(s.step, first, most)
	return pause{until: now.Add(step), step: step}
}

func (p *prs) sawRead(key string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.read[key], p.tried[key] = at, at
}

func (p *prs) sawTry(key string, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tried[key] = at
}

func (p *prs) lastRead(j prJob) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return later(j.pr.ReadAt, p.read[j.key()])
}

func (p *prs) due(j prJob, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	every := j.pr.readEvery(j.card, j.revert, now)
	if every == readSoon {
		every = p.every
	}
	return now.Sub(p.tried[j.key()]) >= every
}

func (p *prs) dueEnd(card string, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Sub(p.tried[card+endKey]) >= p.every
}

func (p *prs) repo(key string) (repoState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, ok := p.repos[key]
	return st, ok
}

func (p *prs) keepRepo(key string, st repoState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if was := p.repos[key].access; st.fail != nil && st.fail.temporary() && st.access.Account == "" && was.repo() == st.access.repo() {
		st.access.Account = was.Account
	}
	p.repos[key] = st
}

func (p *prs) holds(card string, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.held[card] = n
}

func (p *prs) heldBy(card string) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n, ok := p.held[card]
	return n, ok
}

func (p *prs) look(key string, on bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !on {
		delete(p.looking, key)
		return true
	}
	if p.looking[key] {
		return false
	}
	p.looking[key] = true
	return true
}
