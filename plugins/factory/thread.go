package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
)

const (
	maxPost      = 4000
	viaBacklog   = "backlog"
	sessionAgent = "agent"

	boardChangedText = "Board changed: %s; applies from your next move"
	mentionWhy       = "@-mention in the thread"
	unansweredMark   = "did not answer the mention: "
	whyNoPost        = "its session closed before it posted"
	whyRunGone       = "its run on this card is gone"

	sendTimeout = 6 * time.Second
	answerTime  = 15 * time.Minute
	reopenTime  = 2 * time.Minute
)

var whySilent = fmt.Sprintf("no post in %d minutes", int(answerTime.Minutes()))

var (
	errPostText      = fmt.Errorf("invalid_params: text must be 1 to %d characters", maxPost)
	errQuietPost     = errors.New("invalid_params: quiet is only for the user and the editors plugin")
	errPluginPost    = errors.New("only the user, agent sessions and the editors plugin post to a card thread")
	errSinceNotFound = errors.New("invalid_params: since is not an entry of this card")
)

type threadPostArgs struct {
	Card  string `json:"card"`
	Text  string `json:"text"`
	Quiet bool   `json:"quiet"`
	Over  bool   `json:"over"`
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
	Asked      string    `json:"asked,omitempty"`
	NotAsked   string    `json:"notAsked,omitempty"`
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

	Post    string     `json:"post,omitempty"`
	Mention bool       `json:"mention,omitempty"`
	From    string     `json:"from,omitempty"`
	Sent    *time.Time `json:"sent,omitempty"`
	Failing *time.Time `json:"failing,omitempty"`
}

type poster struct {
	by      Address
	from    string
	run     string
	outside bool
	tracked bool
}

type wakeTarget struct {
	agent Address
	run   string
	step  string
}

func (p pastRun) target() wakeTarget {
	return wakeTarget{agent: p.Agent, run: p.Run, step: p.Step}
}

func threadPostCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args threadPostArgs) (any, error) {
	if strings.TrimSpace(args.Text) == "" || len([]rune(args.Text)) > maxPost {
		return nil, errPostText
	}
	if _, talks := a.talkOfCaller(ctx, cmd); talks {
		return nil, errTalkPost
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
	if role, seated := a.seatOfRun(ws, c.ID, p.run); seated && c.atWork().seat(role) != nil {
		return nil, errSeatPost
	}
	post := madeBy(entryPrefix, cmd)
	if old, ok, err := a.postedBefore(ctx, ws, c, post, post); ok {
		return old, err
	}
	if args.Over {
		if err := a.sayWhyOver(ctx, ws, c, p, strings.TrimSpace(args.Text)); err != nil {
			return nil, err
		}
	}
	if user {
		reply, err := a.postByUser(ctx, ws, c, b, post, args)
		if err != nil {
			return nil, err
		}
		a.actDone(ctx, ws, c.ID, post)
		return reply, nil
	}
	to, asks, err := a.addressee(ctx, ws, b, args.Text, p.by, a.repliesTo(ws, c.ID, p.run))
	if err != nil {
		return nil, err
	}
	if asks && cmd.Caller != "" {
		reply, err := a.askPerson(ctx, ws, c, Entry{ID: post, By: p.by, From: p.from, Step: c.Step, Text: args.Text, Run: p.run}, to, cmd.Caller)
		if err != nil {
			return nil, err
		}
		a.answeredBy(ctx, ws, c.ID, p.run)
		a.actDone(ctx, ws, c.ID, post)
		return reply, nil
	}
	targets := a.mentions(ws, c, b, args.Text, p.by)
	cl, held := a.store.claim(ws, c.ID)
	aside := p.run != "" && (!held || cl.Run != p.run)
	entry, err := a.tl.append(ctx, ws, c.ID, Entry{ID: post, Kind: entryPost, By: p.by, From: p.from, Step: c.Step, Text: args.Text, Run: p.run, Aside: aside})
	if err != nil {
		return nil, err
	}
	a.answeredBy(ctx, ws, c.ID, p.run)
	reply := newPostReply(entry)
	if p.outside && len(targets) > 0 {
		taken, err := a.takeOutsideWakes(ctx, ws, c.ID, len(targets))
		if err != nil {
			return nil, err
		}
		reply.CapReached = taken < len(targets)
		targets = targets[:taken]
	}
	reply.Queued = a.queueFor(ctx, ws, c.ID, targets, p.by)
	wakes, err := a.holdWakes(ctx, ws, c, p, entry, "", targets)
	if err != nil {
		return nil, err
	}
	a.actDone(ctx, ws, c.ID, post)
	return reply, a.tryWakes(ctx, ws, wakes, reply)
}

func newPostReply(entry Entry) *threadPostReply {
	return &threadPostReply{Entry: entry, Woke: []Address{}, Held: []Address{}}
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
		w := heldWake{ID: id.New(heldPrefix), Card: i.Card, Run: cl.Run, Agent: cl.Agent, Text: text, At: a.now()}
		if err := a.store.putWake(ctx, ws, w); err != nil {
			fmt.Fprintf(os.Stderr, "factory: hold the board change for card %s: %v\n", i.Card, err)
		}
	}
	a.poke(ws)
}

func (a *app) deliverHeld(ctx context.Context, ws string) {
	for _, r := range a.store.allRequests(ws) {
		if r.Paused && len(r.WaitsOn) > 0 && r.Verdict == nil {
			a.timersGoOn(ctx, ws, r.Card, false)
		}
	}
	for _, w := range a.store.wakeList(ws) {
		a.passWake(ctx, ws, w)
	}
}

func (a *app) passWake(ctx context.Context, ws string, w heldWake) {
	if _, busy := a.waking.LoadOrStore(w.ID, true); busy {
		return
	}
	defer a.waking.Delete(w.ID)
	w, ok := a.store.wake(ws, w.ID)
	if !ok || a.closedAsk(ctx, ws, w) {
		return
	}
	open := a.runOpen(ws, w.Card, w.Run)
	switch {
	case w.Sent != nil && open:
		if a.now().Sub(*w.Sent) >= answerTime {
			a.unanswered(ctx, ws, w, whySilent)
		}
		return
	case w.Sent != nil:
		a.unanswered(ctx, ws, w, whyNoPost)
		return
	case !open && !w.Mention:
		a.dropWake(ctx, ws, w)
		return
	case !open && !a.reopens(ws, w):
		a.unanswered(ctx, ws, w, whyRunGone)
		return
	}
	if _, err := a.deliverOrHold(ctx, ws, w); err != nil {
		fmt.Fprintf(os.Stderr, "factory: hold a wake of run %s: %v\n", w.Run, err)
	}
}

func (a *app) sentFailed(ctx context.Context, ev ExecEvent) {
	for _, w := range a.store.wakeList(ev.Workspace) {
		if w.Sent != nil && w.Card == ev.Card && w.Run == ev.Run {
			a.unanswered(ctx, ev.Workspace, w, ev.Text)
		}
	}
}

func (a *app) poster(ctx context.Context, cmd pluginsdk.CommandRun, card string, user bool) poster {
	if user {
		return poster{by: actorOf(ctx)}
	}
	if run, ok := a.runOfCaller(ctx, cmd); ok {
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
	open, ended := a.openRuns(ws, c.ID), a.endedRuns(ws, c)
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
	pick := func(agent Address, step string, his func(pastRun) bool) {
		if i := slices.IndexFunc(open, his); i >= 0 {
			add(open[i].target())
			return
		}
		if step != "" && a.queueable(ws, c, b, step) {
			add(wakeTarget{agent: agent, step: step})
			return
		}
		if i := slices.IndexFunc(ended, his); i >= 0 {
			add(ended[i].target())
		}
	}
	for _, r := range b.Roles {
		if !mentioned(lower, r.ID) && !mentioned(lower, r.Title) {
			continue
		}
		pick("", roleStep(b, r.ID), func(p pastRun) bool { return p.role(b) == r.ID })
	}
	for _, ag := range a.store.agents(ws) {
		if !mentioned(lower, ag.Name) {
			continue
		}
		addr, step := agentAddress(ag.ID), ""
		if r := slices.IndexFunc(b.Roles, func(r Role) bool { return fills(ag, r) }); r >= 0 {
			step = roleStep(b, b.Roles[r].ID)
		}
		pick(addr, step, func(p pastRun) bool { return p.Agent == addr })
	}
	return out
}

func (a *app) openRuns(ws, card string) []pastRun {
	var out []pastRun
	cl, held := a.store.claim(ws, card)
	if held {
		out = append(out, cl.past())
	}
	for _, p := range slices.Backward(a.store.pastRuns(ws, card)) {
		if !p.Ended && (!held || p.Run != cl.Run) {
			out = append(out, p)
		}
	}
	return out
}

func (a *app) endedRuns(ws string, c Card) []pastRun {
	if closed(c.State) {
		return nil
	}
	var out []pastRun
	for _, p := range slices.Backward(a.store.pastRuns(ws, c.ID)) {
		if p.Ended && a.stillHere(ws, p.Agent) {
			out = append(out, p)
		}
	}
	return out
}

func (a *app) stillHere(ws string, agent Address) bool {
	_, ref, _ := ParseAddress(string(agent))
	_, known := a.store.agent(ws, ref)
	return known || !isAgentAddress(agent)
}

func (a *app) reopens(ws string, w heldWake) bool {
	c, ok := a.store.card(ws, w.Card)
	return ok && slices.ContainsFunc(a.endedRuns(ws, c), func(p pastRun) bool { return p.Run == w.Run })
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
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandTimeout)
	defer cancel()
	delivered, err := a.deliverWake(ctx, keep, ws, w)
	switch {
	case delivered:
		return true, nil
	case err == nil && w.Failing == nil:
		return false, nil
	case err == nil:
		w.Failing = nil
		return false, a.store.putWake(keep, ws, w)
	}
	fmt.Fprintf(os.Stderr, "factory: deliver a wake to run %s: %v\n", w.Run, err)
	if w.Failing == nil {
		w.Failing = new(a.now())
		return false, a.store.putWake(keep, ws, w)
	}
	if w.Mention && a.now().Sub(*w.Failing) >= reopenTime {
		a.unanswered(keep, ws, w, notSent(err))
	}
	return false, nil
}

func (a *app) deliverWake(ctx, keep context.Context, ws string, w heldWake) (bool, error) {
	if !a.exec.Capacity(a.wakeRoute(ws, w)).Free {
		return false, nil
	}
	cl, held := a.store.claim(ws, w.Card)
	c, _ := a.store.card(ws, w.Card)
	_, seated := c.liveSeat(w.Run)
	beside := (!held || cl.Run != w.Run) && seated == nil
	if beside {
		l, _ := a.answers.LoadOrStore(ws+"/"+string(w.Agent), &sync.Mutex{})
		lock := l.(*sync.Mutex)
		if !lock.TryLock() {
			return false, nil
		}
		defer lock.Unlock()
		if !a.answerFree(ws, w) {
			return false, nil
		}
	}
	if _, closing := a.sending.LoadOrStore(w.ID, true); closing {
		return false, nil
	}
	defer a.sending.Delete(w.ID)
	if _, ok := a.store.wake(ws, w.ID); !ok {
		return false, nil
	}
	if err := a.send(ctx, ws, w); err != nil {
		if _, ok := a.store.wake(ws, w.ID); !ok {
			a.notHanded(keep, ws, w, notSent(err))
			return false, nil
		}
		return false, err
	}
	if !beside || !w.Mention {
		a.settleWake(keep, ws, w, gotHanded, "", true)
		return true, nil
	}
	if err := a.store.sentWake(keep, ws, w, a.now()); err != nil {
		fmt.Fprintf(os.Stderr, "factory: keep the sent wake %s: %v\n", w.ID, err)
	}
	return true, nil
}

func (a *app) send(ctx context.Context, ws string, w heldWake) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	rested := a.rests(ws, w.Card, w.Run)
	if !a.runOpen(ws, w.Card, w.Run) {
		if err := a.exec.Reopen(ctx, w.Run); err != nil {
			return fmt.Errorf(reopenWhy+": %w", err)
		}
		if err := a.store.reopenPast(ctx, ws, w.Card, w.Run, true); err != nil {
			return err
		}
	}
	if rested {
		if err := a.store.updatePast(ctx, ws, w.Card, w.Run, func(p *pastRun) { p.Over = false }); err != nil {
			return err
		}
	}
	err := a.exec.Deliver(ctx, Delivery{Key: w.ID, Card: w.Card, Run: w.Run, Text: w.Text, Wake: true})
	if err != nil && rested {
		return errors.Join(err, a.turnIsOver(context.WithoutCancel(ctx), ws, w.Card, w.Run))
	}
	return err
}

func (a *app) answerFree(ws string, w heldWake) bool {
	_, ref, _ := ParseAddress(string(w.Agent))
	ag, known := a.store.agent(ws, ref)
	if !known {
		return true
	}
	load, answers := a.answerLoads(ws, w)
	c, _ := a.store.card(ws, w.Card)
	return mayAnswer(ag, load[w.Agent], answers[w.Agent], c.Board)
}

func (a *app) answerLoads(ws string, w heldWake) (loads, loads) {
	load, answers := a.store.openClaims(ws), loads{}
	runs := map[string]bool{}
	for _, o := range a.store.wakeList(ws) {
		if o.Sent == nil || o.Agent != w.Agent || o.Run == w.Run || runs[o.Run] {
			continue
		}
		runs[o.Run] = true
		c, _ := a.store.card(ws, o.Card)
		load.add(w.Agent, c.Board, o.Card)
		answers.add(w.Agent, c.Board, o.Card)
	}
	return load, answers
}

// wakeRoute is the runtime and the model that the woken run goes on with.
func (a *app) wakeRoute(ws string, w heldWake) (runtime, model string) {
	who, _ := a.participantOf(ws, w.Agent)
	who.Runtime = cmp.Or(who.Runtime, legacyRuntime)
	runs := append(a.openRuns(ws, w.Card), a.store.pastRuns(ws, w.Card)...)
	if i := slices.IndexFunc(runs, func(p pastRun) bool { return p.Run == w.Run }); i >= 0 && runs[i].Runtime != "" {
		model = runs[i].Model
		if model == "" && runs[i].Runtime == who.Runtime {
			model = who.Model
		}
		return runs[i].Runtime, model
	}
	return who.Runtime, who.Model
}

func (a *app) unanswered(ctx context.Context, ws string, w heldWake, why string) {
	c, ok := a.store.card(ws, w.Card)
	if !ok || closed(c.State) {
		a.closeWake(ctx, ws, w)
		return
	}
	text := unansweredMark + why
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: w.Agent, Step: c.Step, Text: text}}); err != nil {
		fmt.Fprintf(os.Stderr, "factory: mark an unanswered mention on card %s: %v\n", c.ID, err)
		return
	}
	if cl, held := a.store.claim(ws, c.ID); held && cl.Run == w.From {
		told := heldWake{ID: id.New(heldPrefix), Card: c.ID, Run: cl.Run, Agent: cl.Agent, Text: unansweredWake(c, a.whoName(ws, w.Agent), text), At: a.now()}
		if err := a.store.putWake(ctx, ws, told); err != nil {
			fmt.Fprintf(os.Stderr, "factory: tell run %s of an unanswered mention: %v\n", cl.Run, err)
		}
		a.poke(ws)
	}
	a.settleWake(ctx, ws, w, gotFailed, why, w.Sent != nil)
}

func notSent(err error) string {
	if why := err.Error(); strings.HasPrefix(why, reopenWhy) {
		return why
	}
	return notSentWhy + ": " + err.Error()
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
	if isHuman(p.by) {
		language = " The user reads your answer: write it in the language of their message."
	}
	return fmt.Sprintf("%s wrote in the thread of card #%s %s (%s):\n%s\n\nAnswer in the thread with factory_thread_post {card: %q, text}.%s Outside your own step you answer in the thread only: do not end a step or change the card's worktree.", who, cardNo(c), c.Title, c.ID, text, c.ID, language)
}

func unansweredWake(c Card, who, text string) string {
	return fmt.Sprintf("%s %s. This is card #%s %s (%s). Do not wait for the answer: go on with what the card and its thread say, or send the card back to the step that must answer.", who, text, cardNo(c), c.Title, c.ID)
}

func changeSummary(b Board, i Impact) string {
	switch i.Kind {
	case impactStepRemoved:
		if i.After != "" {
			return fmt.Sprintf("version %d, your step %s is gone and the part goes back to %s", b.Version, i.Now, i.After)
		}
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
	from, _ := mentionAt(lower, name)
	return from >= 0
}

// mentionAt finds @name as a whole word: an address of a mail names nobody.
func mentionAt(lower, name string) (from, to int) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return -1, -1
	}
	needle := "@" + name
	for at := 0; ; {
		i := strings.Index(lower[at:], needle)
		if i < 0 {
			return -1, -1
		}
		from, to = at+i, at+i+len(needle)
		before, _ := utf8.DecodeLastRuneInString(lower[:from])
		next, _ := firstRune(lower[to:])
		if !inName(before) && !inName(next) {
			return from, to
		}
		at = to
	}
}

func inName(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }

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

func (s *store) wake(ws, id string) (heldWake, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return heldWake{}, false
	}
	w, ok := st.wakes[id]
	return w, ok
}

func (s *store) putWake(ctx context.Context, ws string, w heldWake) error {
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	return s.putWakeLocked(ctx, ws, w)
}

func (s *store) putWakeLocked(ctx context.Context, ws string, w heldWake) error {
	if err := s.h.StorageSet(ctx, wakeKey(ws, w.Card, w.ID), w); err != nil {
		return err
	}
	s.mu.Lock()
	s.state[ws].wakes[w.ID] = w
	s.mu.Unlock()
	if w.Post != "" {
		s.touched(ws, w.Card, "")
	}
	return nil
}

func (s *store) sentWake(ctx context.Context, ws string, w heldWake, at time.Time) error {
	defer s.lock(ws)()
	if _, ok := s.wake(ws, w.ID); !ok {
		return nil
	}
	w.Sent, w.Failing = &at, nil
	return s.putWakeLocked(ctx, ws, w)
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

func (p pastRun) role(b Board) string {
	if p.Seat != "" {
		return p.Seat
	}
	s, _ := stepOf(b, p.Step)
	return s.Role
}
