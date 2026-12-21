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
	"unicode"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	maxPost      = 4000
	viaBacklog   = "backlog"
	sessionAgent = "agent"

	boardChangedText = "Board changed: %s; applies from your next move"
	mentionWhy       = "@-mention in the thread"
)

var (
	errPostText      = fmt.Errorf("invalid_params: text must be 1 to %d characters", maxPost)
	errQuietPost     = errors.New("invalid_params: quiet is only for the user and the editor-nvim plugin")
	errPluginPost    = errors.New("only the user, agent sessions and the editor-nvim plugin post to a card thread")
	errSinceNotFound = errors.New("invalid_params: since is not an entry of this card")
)

type threadPostArgs struct {
	Card  string `json:"card"`
	Text  string `json:"text"`
	Quiet bool   `json:"quiet"`
}

type threadArgs struct {
	Card  string `json:"card"`
	Since string `json:"since"`
}

type threadPostReply struct {
	Entry      Entry     `json:"entry"`
	Woke       []Address `json:"woke"`
	Held       []Address `json:"held"`
	Queued     string    `json:"queued,omitempty"`
	CapReached bool      `json:"capReached"`
}

type threadReply struct {
	Entries []Entry `json:"entries"`
	More    bool    `json:"more"`
}

type heldWake struct {
	ID    string    `json:"id"`
	Card  string    `json:"card"`
	Run   string    `json:"run"`
	Agent Address   `json:"agent"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
}

type poster struct {
	by      Address
	from    string
	run     string
	outside bool
}

type wakeTarget struct {
	agent Address
	run   string
	step  string
}

func threadPostCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args threadPostArgs) (any, error) {
	if strings.TrimSpace(args.Text) == "" || len([]rune(args.Text)) > maxPost {
		return nil, errPostText
	}
	user := reviewCaller(cmd)
	if !user && !teamCaller(cmd) {
		return nil, errPluginPost
	}
	if args.Quiet && !user {
		return nil, errQuietPost
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	p := a.poster(ctx, cmd, c.ID, user)
	var targets []wakeTarget
	if !args.Quiet {
		targets = a.mentions(ws, c, b, args.Text, p.by)
	}
	entry, err := a.tl.append(ctx, ws, c.ID, Entry{Kind: entryPost, By: p.by, From: p.from, Step: c.Step, Text: args.Text, Run: p.run})
	if err != nil {
		return nil, err
	}
	a.resumeAsked(ctx, ws, c.ID, p.by)
	reply := threadPostReply{Entry: entry, Woke: []Address{}, Held: []Address{}}
	if p.outside && len(targets) > 0 {
		taken, err := a.takeOutsideWakes(ctx, ws, c.ID, len(targets))
		if err != nil {
			return nil, err
		}
		reply.CapReached = taken < len(targets)
		targets = targets[:taken]
	}
	text := wakeText(c, p, args.Text)
	for _, t := range targets {
		if t.run == "" {
			if _, _, err := a.advance(ctx, ws, c.ID, t.step, p.by, mentionWhy); err != nil {
				fmt.Fprintf(os.Stderr, "factory: queue card %s for %s: %v\n", c.ID, t.step, err)
				continue
			}
			reply.Queued = t.step
			continue
		}
		delivered, err := a.deliverOrHold(ctx, ws, heldWake{Card: c.ID, Run: t.run, Agent: t.agent, Text: text})
		switch {
		case err != nil:
			return nil, err
		case delivered:
			reply.Woke = append(reply.Woke, t.agent)
		default:
			reply.Held = append(reply.Held, t.agent)
		}
	}
	return reply, nil
}

func threadCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args threadArgs) (any, error) {
	ws := cmd.WorkspaceID
	if _, ok := a.store.card(ws, args.Card); !ok {
		return nil, errCardNotFound
	}
	if err := a.tl.load(ctx, ws, args.Card); err != nil {
		return nil, err
	}
	entries := a.tl.list(ws, args.Card, 0, a.tl.count(ws, args.Card))
	if args.Since != "" {
		i := slices.IndexFunc(entries, func(e Entry) bool { return e.ID == args.Since })
		if i < 0 {
			return nil, errSinceNotFound
		}
		entries = entries[i+1:]
	}
	reply := threadReply{Entries: orEmpty(entries[:min(len(entries), maxTimelinePage)]), More: len(entries) > maxTimelinePage}
	return reply, nil
}

func (a *app) tellBoardChange(ctx context.Context, ws string, b Board, changes []Impact) {
	for _, i := range changes {
		cl, held := a.store.claim(ws, i.Card)
		if !held {
			continue
		}
		text := fmt.Sprintf(boardChangedText, changeSummary(b, i))
		if _, err := a.tl.append(ctx, ws, i.Card, Entry{Kind: entryPost, By: userLocal, Step: i.Now, Text: text}); err != nil {
			fmt.Fprintf(os.Stderr, "factory: tell card %s of the board change: %v\n", i.Card, err)
			continue
		}
		w := heldWake{ID: id.New("fw"), Card: i.Card, Run: cl.Run, Agent: cl.Agent, Text: text, At: a.now()}
		if err := a.store.putWake(ctx, ws, w); err != nil {
			fmt.Fprintf(os.Stderr, "factory: hold the board change for card %s: %v\n", i.Card, err)
		}
	}
	a.poke(ws)
}

func (a *app) deliverHeld(ctx context.Context, ws string) {
	for _, w := range a.store.wakeList(ws) {
		if !a.runOpen(ws, w.Card, w.Run) {
			a.dropWake(ctx, ws, w)
			continue
		}
		if !a.wakeFree(ws, w) {
			continue
		}
		if err := a.exec.Deliver(ctx, Delivery{Card: w.Card, Run: w.Run, Text: w.Text, Wake: true}); err != nil {
			fmt.Fprintf(os.Stderr, "factory: deliver a held wake to run %s: %v\n", w.Run, err)
			continue
		}
		a.dropWake(ctx, ws, w)
	}
}

func (a *app) poster(ctx context.Context, cmd pluginsdk.CommandRun, card string, user bool) poster {
	if user {
		return poster{by: userLocal}
	}
	if run, ok := a.runOfCaller(cmd); ok {
		if agent, ok := a.cardRun(cmd.WorkspaceID, card, run); ok {
			return poster{by: agent, run: run}
		}
	}
	if cmd.Caller == "" {
		return poster{by: Address(addrSession + ":" + sessionAgent), outside: true}
	}
	p := poster{by: Address(addrSession + ":" + cmd.Caller), outside: true}
	if a.titles != nil {
		p.from = a.titles.sessionTitle(ctx, cmd.WorkspaceID, cmd.Caller)
	}
	return p
}

func (a *app) cardRun(ws, card, run string) (Address, bool) {
	if cl, ok := a.store.claim(ws, card); ok && cl.Run == run {
		return cl.Agent, true
	}
	for _, p := range a.store.pastRuns(ws, card) {
		if p.Run == run {
			return p.Agent, true
		}
	}
	for _, r := range a.store.requestsOf(ws, card) {
		if r.Run == run && r.To != "" {
			return r.To, true
		}
	}
	return "", false
}

func (a *app) mentions(ws string, c Card, b Board, text string, by Address) []wakeTarget {
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "@") {
		return nil
	}
	runs := a.openRuns(ws, c.ID)
	var out []wakeTarget
	add := func(t wakeTarget) {
		if t.run != "" && t.agent == by {
			return
		}
		if slices.ContainsFunc(out, func(o wakeTarget) bool { return o.run == t.run && (t.run != "" || o.step == t.step) }) {
			return
		}
		out = append(out, t)
	}
	queue := func(agent Address, step string) {
		if step != "" && a.queueable(ws, c, b, step) {
			add(wakeTarget{agent: agent, step: step})
		}
	}
	for _, r := range b.Roles {
		if !mentioned(lower, r.ID) && !mentioned(lower, r.Title) {
			continue
		}
		i := slices.IndexFunc(runs, func(p pastRun) bool {
			s, _ := stepOf(b, p.Step)
			return s.Role == r.ID
		})
		if i >= 0 {
			add(wakeTarget{agent: runs[i].Agent, run: runs[i].Run, step: runs[i].Step})
			continue
		}
		queue("", roleStep(b, r.ID))
	}
	for _, ag := range a.store.agents(ws) {
		if !mentioned(lower, ag.Name) {
			continue
		}
		addr := agentAddress(ag.ID)
		if i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Agent == addr }); i >= 0 {
			add(wakeTarget{agent: addr, run: runs[i].Run, step: runs[i].Step})
			continue
		}
		if r := slices.IndexFunc(b.Roles, func(r Role) bool { return fills(ag, b, r) }); r >= 0 {
			queue(addr, roleStep(b, b.Roles[r].ID))
		}
	}
	return out
}

func (a *app) openRuns(ws, card string) []pastRun {
	var out []pastRun
	cl, held := a.store.claim(ws, card)
	if held {
		out = append(out, pastRun{Run: cl.Run, Step: cl.Step, Agent: cl.Agent, Runtime: cl.Runtime})
	}
	for _, p := range slices.Backward(a.store.pastRuns(ws, card)) {
		if !p.Ended && (!held || p.Run != cl.Run) {
			out = append(out, p)
		}
	}
	return out
}

func (a *app) runOpen(ws, card, run string) bool {
	return slices.ContainsFunc(a.openRuns(ws, card), func(p pastRun) bool { return p.Run == run })
}

func (a *app) queueable(ws string, c Card, b Board, step string) bool {
	if _, held := a.store.claim(ws, c.ID); held || c.State != stateQueued || step == c.Step {
		return false
	}
	_, ok := allowed(b, c.Step, step)
	return ok
}

func (a *app) takeOutsideWakes(ctx context.Context, ws, card string, n int) (int, error) {
	var taken int
	_, err := a.store.mutateCard(ctx, ws, card, func(c *Card) error {
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		taken = min(n, max(0, b.OutsideWakeCap-c.OutsideWakes))
		if taken == 0 {
			return errNoChange
		}
		c.OutsideWakes += taken
		return nil
	})
	if errors.Is(err, errNoChange) {
		return 0, nil
	}
	return taken, err
}

func (a *app) deliverOrHold(ctx context.Context, ws string, w heldWake) (bool, error) {
	if a.wakeFree(ws, w) {
		err := a.exec.Deliver(ctx, Delivery{Card: w.Card, Run: w.Run, Text: w.Text, Wake: true})
		if err == nil {
			return true, nil
		}
		fmt.Fprintf(os.Stderr, "factory: deliver a wake to run %s: %v\n", w.Run, err)
	}
	w.ID, w.At = id.New("fw"), a.now()
	return false, a.store.putWake(ctx, ws, w)
}

func (a *app) wakeFree(ws string, w heldWake) bool {
	_, ref, _ := ParseAddress(string(w.Agent))
	ag, known := a.store.agent(ws, ref)
	if !a.exec.Capacity(a.wakeRuntime(ws, w)).Free {
		return false
	}
	if cl, held := a.store.claim(ws, w.Card); held && cl.Run == w.Run {
		return true
	}
	return !known || a.store.openClaims(ws)[w.Agent] < max(1, ag.CardsAtOnce)
}

func (a *app) wakeRuntime(ws string, w heldWake) string {
	runs := a.openRuns(ws, w.Card)
	if i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == w.Run }); i >= 0 && runs[i].Runtime != "" {
		return runs[i].Runtime
	}
	runtime, _ := a.runtimeOf(ws, w.Agent)
	return cmp.Or(runtime, defaultRuntime)
}

func (a *app) resumeAsked(ctx context.Context, ws, card string, by Address) {
	if by == userLocal {
		return
	}
	now := a.now()
	_, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		resumed := false
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Kind != requestGate || r.Verdict != nil || !r.Paused {
				continue
			}
			deadline := now.Add(r.PausedLeft)
			r.Deadline, r.Paused, r.PausedLeft = &deadline, false, 0
			put(r)
			resumed = true
		}
		if !resumed {
			return errNoChange
		}
		return nil
	})
	if err != nil && !errors.Is(err, errNoChange) {
		fmt.Fprintf(os.Stderr, "factory: resume the gate timer of card %s: %v\n", card, err)
	}
}

func (a *app) dropWake(ctx context.Context, ws string, w heldWake) {
	if err := a.store.dropWake(ctx, ws, w); err != nil {
		fmt.Fprintf(os.Stderr, "factory: drop the held wake %s: %v\n", w.ID, err)
	}
}

func wakeText(c Card, p poster, text string) string {
	who := string(p.by)
	if p.from != "" {
		who += " (from " + p.from + ")"
	}
	language := ""
	if p.by == userLocal {
		language = " The user reads your answer: write it in the language of their message."
	}
	return fmt.Sprintf("%s wrote in the thread of card #%d %s (%s):\n%s\n\nAnswer in the thread with factory_thread_post {card: %q, text}.%s Outside your own step you answer in the thread only: do not end a step or change the card's worktree.", who, c.Number, c.Title, c.ID, text, c.ID, language)
}

func changeSummary(b Board, i Impact) string {
	switch i.Kind {
	case impactStepRemoved:
		return fmt.Sprintf("version %d, your step %s is gone and the user picks where the card goes", b.Version, i.Now)
	case impactNextMoveChanges:
		var next []string
		for _, m := range movesFrom(b, i.Now) {
			next = append(next, m.To)
		}
		return fmt.Sprintf("version %d, the next steps from %s are now %s", b.Version, i.Now, cmp.Or(strings.Join(next, ", "), "none"))
	}
	return fmt.Sprintf("version %d, your step %s and its next steps stay", b.Version, i.Now)
}

func mentioned(lower, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	needle := "@" + name
	for rest := lower; ; {
		i := strings.Index(rest, needle)
		if i < 0 {
			return false
		}
		rest = rest[i+len(needle):]
		next, _ := firstRune(rest)
		if next == 0 || !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != '_' && next != '-' {
			return true
		}
	}
}

func firstRune(s string) (rune, bool) {
	for _, r := range s {
		return r, true
	}
	return 0, false
}

func roleStep(b Board, role string) string {
	for _, id := range routeOrder(b) {
		if s, ok := stepOf(b, id); ok && s.Role == role {
			return id
		}
	}
	return ""
}

func (s *store) pastRuns(ws, card string) []pastRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	return slices.Clone(st.past[card])
}

func (s *store) wakeList(ws string) []heldWake {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]heldWake, 0, len(st.wakes))
	for _, w := range st.wakes {
		out = append(out, w)
	}
	slices.SortFunc(out, func(x, y heldWake) int { return cmp.Or(x.At.Compare(y.At), strings.Compare(x.ID, y.ID)) })
	return out
}

func (s *store) putWake(ctx context.Context, ws string, w heldWake) error {
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	if err := s.h.StorageSet(ctx, wakeKey(ws, w.Card, w.ID), w); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].wakes[w.ID] = w
	return nil
}

func (s *store) dropWake(ctx context.Context, ws string, w heldWake) error {
	defer s.lock(ws)()
	if err := s.h.StorageDelete(ctx, wakeKey(ws, w.Card, w.ID)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state[ws].wakes, w.ID)
	return nil
}

func wakeKey(ws, card, id string) string {
	return wakePrefix(ws) + card + "/" + id
}

func wakePrefix(ws string) string {
	return "wake/" + ws + "/"
}
