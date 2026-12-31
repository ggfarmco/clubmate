package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	changeUpdate   = "update"
	changeStream   = "stream"
	changeStatus   = agentsapi.ChangeStatus
	changeCreated  = agentsapi.ChangeCreated
	changeDeleted  = agentsapi.ChangeDeleted
	changeResolved = agentsapi.ChangeResolved
	changeReview   = agentsapi.ChangeReview
	changeUsage    = agentsapi.ChangeUsage
	changeLinks    = agentsapi.ChangeLinks
	changeTalk     = agentsapi.ChangeTalk
	changeTitle    = agentsapi.ChangeTitle

	notifyPermission = "permission"
	notifyQuestion   = "question"
	notifyAsks       = "needs-input"
	notifyDone       = "done"
	notifyStuck      = "stuck"

	endPostMax       = 2
	endPostWindow    = 10 * time.Second
	endHold          = 5 * time.Second
	endHoldEnv       = "CLUBMATE_AGENTS_END_HOLD"
	saveHoldEnv      = "CLUBMATE_AGENTS_SAVE_HOLD"
	turnRetryBase    = time.Second
	turnRetryMax     = 30 * time.Second
	shutdownFlush    = 1500 * time.Millisecond
	shutdownFlushEnv = "CLUBMATE_AGENTS_SHUTDOWN_FLUSH"

	postedKey      = "notify/posted-ends"
	postedCardsKey = "notify/posted-cards"

	doneOpenFormat   = "Done · %d open"
	listedOpenFormat = "%s · %d open"
)

var (
	permObjects = map[string]string{"execute": "a command", "edit": "a file", "delete": "a file", "move": "a file", "read": "a file", "fetch": "a URL"}
	endMessages = map[string]string{notifyAsks: "Asks you a question", notifyStuck: "Stopped with an error", notifyDone: "Finished"}
	endKinds    = []string{notifyAsks, notifyStuck, notifyDone}
)

type notifier struct {
	host   *pluginsdk.Host
	kv     sessionStore
	dir    string
	mu     sync.Mutex
	order  []change
	seen   map[change]bool
	saves  map[*session]bool
	outs   []turnOut
	retry  *time.Timer
	asks   []change
	cards  []cardPost
	pubs   []agentsapi.Changed
	ends   []ending
	endq   endQueue
	posted map[string]string
	lists  []cardList
	shown  map[string]postedCard
	timer  *time.Timer
	wake   chan struct{}
	hold   time.Duration
	back   time.Duration

	flushes   chan chan struct{}
	hurry     chan struct{}
	hurryOnce sync.Once
	above     func(*session) []*session
	saved     func(*session)
	news      *newsWire
}

type turnOut struct {
	s     *session
	t     agentsapi.Turn
	tries int
	due   time.Time
}

type cardPost struct {
	post  notifyPost
	still func() bool
	card  *postedCard
}

type ending struct {
	workspace string
	session   string
	title     string
	kind      string
	policy    string
	open      int
	quiet     bool
	due       time.Time
	of        *session
	turn      int
}

type endQueue struct {
	hold time.Duration
	held map[string][]ending
	sent map[string][]time.Time
}

type notifyPost struct {
	WorkspaceID string `json:"workspaceId"`
	Session     string `json:"session"`
	Collapse    string `json:"collapse,omitempty"`
	Title       string `json:"title,omitempty"`
	Message     string `json:"message"`
	Kind        string `json:"kind"`
	Quiet       bool   `json:"quiet,omitempty"`
	Always      bool   `json:"always,omitempty"`
	Request     string `json:"request,omitempty"`
	Source      string `json:"source,omitempty"`
	MacMessage  string `json:"macMessage,omitempty"`
	Listed      bool   `json:"listed,omitempty"`
	To          string `json:"to,omitempty"`

	Open *contract.NotificationOpen `json:"open,omitempty"`

	ends []ending
}

type change struct {
	session     *session
	kind        string
	request     string
	requestKind string
}

func (n *notifier) ancestorsOf(order []change) []*session {
	if n.above == nil {
		return nil
	}
	sent := map[*session]bool{}
	for _, c := range order {
		sent[c.session] = true
	}
	var out []*session
	for _, c := range order {
		if c.kind != changeStatus && c.kind != changeResolved {
			continue
		}
		for _, up := range n.above(c.session) {
			if !sent[up] {
				sent[up] = true
				out = append(out, up)
			}
		}
	}
	return out
}

func newNotifier(h *pluginsdk.Host, stateDir string) *notifier {
	n := &notifier{host: h, kv: h, dir: stateDir, seen: map[change]bool{}, saves: map[*session]bool{}, endq: newEndQueue(envDelay(endHoldEnv, endHold)), wake: make(chan struct{}, 1), hold: envDelay(saveHoldEnv, 0), back: turnRetryBase, flushes: make(chan chan struct{}), hurry: make(chan struct{})}
	go n.run()
	return n
}

func (n *notifier) mark(s *session, kind string, save bool) {
	publish := kind != changeUpdate
	if !publish && !save {
		return
	}
	n.mu.Lock()
	c := change{session: s, kind: kind}
	if publish && !n.seen[c] {
		n.seen[c] = true
		n.order = append(n.order, c)
	}
	if save {
		n.saves[s] = true
	}
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) resolved(s *session, kind, request string) {
	n.mu.Lock()
	n.order = append(n.order, change{session: s, kind: changeResolved, request: request, requestKind: kind})
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) requested(s *session, kind, request string) {
	n.mu.Lock()
	n.asks = append(n.asks, change{session: s, request: request, requestKind: kind})
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) carded(p notifyPost) {
	n.cardedIf(cardPost{post: p})
}

func (n *notifier) cardedIf(p cardPost) {
	n.mu.Lock()
	n.cards = append(n.cards, p)
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) cardsListed(l cardList) {
	n.mu.Lock()
	n.lists = append(n.lists, l)
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) withdrawn(c agentsapi.Changed) {
	n.mu.Lock()
	n.pubs = append(n.pubs, c)
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) turn(s *session, p agentsapi.Turn) {
	s.mu.Lock()
	s.turnsOwed = withOwed(s.turnsOwed, p)
	s.rec.LastEnd = turnMarkOf(p, time.Now())
	s.mu.Unlock()
	n.mu.Lock()
	n.outs = append(n.outs, turnOut{s: s, t: p})
	n.saves[s] = true
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) turnOwed(s *session, p agentsapi.Turn) {
	n.mu.Lock()
	n.outs = append(n.outs, turnOut{s: s, t: p})
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) ended(e ending) {
	n.mu.Lock()
	n.ends = append(n.ends, e)
	n.mu.Unlock()
	n.poke()
}

func (n *notifier) superseded(session string) {
	n.ended(ending{session: session})
}

func (n *notifier) postedEnds(ctx context.Context) map[string]string {
	if n.posted == nil {
		n.posted = map[string]string{}
		if _, err := n.kv.StorageGet(ctx, postedKey, &n.posted); err != nil {
			fmt.Fprintln(os.Stderr, "agents: load posted ends:", err)
		}
	}
	return n.posted
}

func (n *notifier) poke() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *notifier) run() {
	for {
		select {
		case <-n.wake:
			n.batch()
		case done := <-n.flushes:
			n.batch()
			close(done)
		}
	}
}

func (n *notifier) flush(ctx context.Context) error {
	n.hurryOnce.Do(func() { close(n.hurry) })
	done := make(chan struct{})
	select {
	case n.flushes <- done:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (n *notifier) batch() {
	n.mu.Lock()
	order, saves, outs, asks, cards, pubs, lists, ends := n.order, n.saves, n.outs, n.asks, n.cards, n.pubs, n.lists, n.ends
	n.order, n.seen, n.saves, n.outs, n.asks, n.cards, n.pubs, n.lists, n.ends = nil, map[change]bool{}, map[*session]bool{}, nil, nil, nil, nil, nil, nil
	n.mu.Unlock()
	if len(saves) > 0 && n.hold > 0 {
		t := time.NewTimer(n.hold)
		select {
		case <-t.C:
		case <-n.hurry:
			t.Stop()
		}
	}
	ctx, cancel := context.WithTimeout(n.host.Own("save and publish the changes"), callTimeout)
	for s := range saves {
		n.persist(ctx, s)
	}
	for _, c := range order {
		rec := c.session.snapshot()
		if _, err := n.host.Publish(ctx, agentsapi.TopicChanged, agentsapi.Changed{Workspace: rec.Workspace, Session: rec.ID, Kind: c.kind, Status: rec.Status, Request: c.request, RequestKind: c.requestKind}); err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish:", err)
		}
	}
	for _, up := range n.ancestorsOf(order) {
		rec := up.snapshot()
		if _, err := n.host.Publish(ctx, agentsapi.TopicChanged, agentsapi.Changed{Workspace: rec.Workspace, Session: rec.ID, Kind: agentsapi.ChangeBelow, Status: rec.Status}); err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish:", err)
		}
	}
	n.sendTurns(outs)
	now := time.Now()
	save := false
	for _, e := range ends {
		if e.kind != "" {
			n.endq.add(e, now)
			continue
		}
		n.endq.drop(e.session).noticeOut(0)
		if ws, ok := n.postedEnds(ctx)[e.session]; ok {
			delete(n.posted, e.session)
			save = true
			if _, err := n.host.Publish(ctx, agentsapi.TopicChanged, agentsapi.Changed{Workspace: ws, Session: e.session, Kind: changeResolved, RequestKind: agentsapi.RequestEnd}); err != nil {
				fmt.Fprintln(os.Stderr, "agents: publish:", err)
			}
		}
	}
	for _, c := range asks {
		n.notify(ctx, c)
	}
	for _, c := range pubs {
		if _, err := n.host.Publish(ctx, agentsapi.TopicChanged, c); err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish:", err)
		}
	}
	n.postCards(ctx, cards, pubs, lists)
	posts, wait := n.endq.take(now)
	for _, p := range posts {
		n.postEnds(ctx, p)
		if p.Session != "" {
			n.postedEnds(ctx)[p.Session] = p.WorkspaceID
			save = true
		}
	}
	if save {
		if err := n.kv.StorageSet(ctx, postedKey, n.posted); err != nil {
			fmt.Fprintln(os.Stderr, "agents: save posted ends:", err)
		}
	}
	if n.timer != nil {
		n.timer.Stop()
	}
	if wait > 0 {
		n.timer = time.AfterFunc(wait, n.poke)
	}
	cancel()
}

func (n *notifier) sendTurns(outs []turnOut) {
	var held []turnOut
	blocked := map[string]bool{}
	now := time.Now()
	for _, o := range outs {
		if blocked[o.t.Session] || now.Before(o.due) {
			blocked[o.t.Session] = true
			held = append(held, o)
			continue
		}
		ctx, cancel := context.WithTimeout(n.host.Own("publish ended turns"), callTimeout)
		_, err := n.host.Publish(ctx, agentsapi.TopicTurn, o.t)
		cancel()
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: publish turn:", err)
			o.tries++
			o.due = time.Now().Add(min(n.back<<min(o.tries-1, 8), turnRetryMax))
			blocked[o.t.Session] = true
			held = append(held, o)
			continue
		}
		o.s.paid(o.t)
		n.mark(o.s, changeUpdate, true)
	}
	if len(held) == 0 {
		return
	}
	n.mu.Lock()
	n.outs = append(held, n.outs...)
	if n.retry != nil {
		n.retry.Stop()
	}
	if next := nextDue(held); !next.IsZero() {
		n.retry = time.AfterFunc(max(time.Until(next), 0), n.poke)
	}
	n.mu.Unlock()
}

func nextDue(held []turnOut) time.Time {
	var next time.Time
	for _, o := range held {
		if !o.due.IsZero() && (next.IsZero() || o.due.Before(next)) {
			next = o.due
		}
	}
	return next
}

func (n *notifier) notify(ctx context.Context, c change) {
	summary := c.session.requestSummary(c.requestKind, c.request)
	if summary == nil {
		return
	}
	rec := c.session.snapshot()
	if rec.Card != nil {
		return
	}
	kind, message := notifyPermission, "Wants permission"
	if verb, ok := permVerbs[summary.Tool]; ok {
		message = "Wants to " + verb + " " + permObjects[summary.Tool]
	}
	if c.requestKind == entryElicitation {
		kind, message = notifyQuestion, "Has a question"
	}
	n.post(ctx, notifyPost{WorkspaceID: rec.Workspace, Session: rec.ID, Collapse: rec.ID, Title: rec.Title, Message: message, Kind: kind})
}

func (n *notifier) post(ctx context.Context, req notifyPost) bool {
	req.Listed = req.Kind == notifyAsks || req.Kind == notifyQuestion || req.Kind == notifyPermission
	err := n.host.Call(ctx, "notify.post", req, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: notify:", err)
	}
	return err == nil
}

func (n *notifier) postCards(ctx context.Context, cards []cardPost, pubs []agentsapi.Changed, lists []cardList) {
	if len(cards)+len(pubs)+len(lists) == 0 {
		return
	}
	shown := n.shownCards(ctx)
	save := false
	for _, c := range pubs {
		key := needKey(c.Session, c.To)
		if _, ok := shown[key]; ok {
			delete(shown, key)
			save = true
		}
	}
	for _, l := range lists {
		for id, request := range l.moved {
			if p, ok := shown[id]; ok {
				p.Request = request
				shown[id] = p
				save = true
			}
		}
		for _, id := range l.gone(shown) {
			if l.listed != nil && l.listed(id) {
				continue
			}
			if _, err := n.host.Publish(ctx, agentsapi.TopicChanged, cardResolved(l.workspace, id)); err != nil {
				fmt.Fprintln(os.Stderr, "agents: publish:", err)
				continue
			}
			delete(shown, id)
			save = true
		}
	}
	for _, c := range cards {
		key := needKey(c.post.Session, c.post.To)
		if c.still != nil && !c.still() || c.card != nil && c.card.shownIn(shown, key) {
			continue
		}
		if n.post(ctx, c.post) && c.card != nil {
			shown[key] = *c.card
			save = true
		}
	}
	if !save || n.shown == nil {
		return
	}
	if err := n.kv.StorageSet(ctx, postedCardsKey, shown); err != nil {
		fmt.Fprintln(os.Stderr, "agents: save posted cards:", err)
	}
}

func (n *notifier) shownCards(ctx context.Context) map[string]postedCard {
	if n.shown != nil {
		return n.shown
	}
	shown := map[string]postedCard{}
	if _, err := n.kv.StorageGet(ctx, postedCardsKey, &shown); err != nil {
		fmt.Fprintln(os.Stderr, "agents: load posted cards:", err)
		return map[string]postedCard{}
	}
	n.shown = shown
	return shown
}

// postEnd says if a notification about the end waits to go out.
func (a *app) postEnd(s *session, t agentsapi.Turn) (waits bool) {
	kind := notifyDone
	switch {
	case t.Status != statusError && t.Status != statusDone:
		return false
	case s.snapshot().connectWaits() || s.snapshot().askDocWaits() || s.snapshot().taskWaits():
		kind = notifyAsks
	case t.Status == statusError:
		kind = notifyStuck
	case t.Asks:
		kind = notifyAsks
	}
	rec := s.snapshot()
	if kind == notifyDone && (rec.askWaits() || rec.gateWaits() || a.queues.waits(rec.ID) || a.childWaits(rec.ID) || a.questions.Owed(rec.ID) > 0) {
		return false
	}
	if _, reminded := a.reminders.at(rec.Workspace, rec.ID); reminded && kind != notifyStuck {
		return false
	}
	if rec.aboutCard() != nil || rec.ParentSession != "" && !rec.isAside() || rec.isAside() && kind != notifyAsks || rec.restricted() || rec.Run != nil && kind != notifyAsks || rec.silentDone(kind) || kind == notifyDone && a.activeBelow(rec.Workspace, rec.ID) {
		return false
	}
	s.mu.RLock()
	woken := !s.asked && ownWake(s.entries, t.Turn, rec.ID)
	s.mu.RUnlock()
	if kind == notifyDone && rec.OpenCount == 0 && woken && a.reminders.repeating(rec.Workspace, rec.ID) {
		return false
	}
	s.mu.Lock()
	s.rec.noticeWaits()
	s.mu.Unlock()
	a.notes.ended(ending{of: s, turn: t.Turn, workspace: rec.Workspace, session: rec.ID, title: rec.Title, kind: kind, policy: a.effectiveNotify(rec), open: rec.OpenCount, quiet: kind == notifyDone && (rec.OpenCount > 0 || s.askedInTurn())})
	return true
}

// postEnds posts the notification about some ends and stores for which turns it is out.
func (n *notifier) postEnds(ctx context.Context, p notifyPost) {
	posted := p.Message != "" && n.post(ctx, p)
	for _, e := range p.ends {
		if posted {
			e.of.noticeOut(e.turn)
		} else {
			e.of.noticeOut(0)
		}
	}
}

// noticeOut says that no notification about the end of a turn waits any more: it is out, or nobody needs it.
func (s *session) noticeOut(turn int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if turn > 0 {
		s.rec.NotifiedTurn = turn
	}
	gone := s.rec.noticeOver()
	s.mu.Unlock()
	if turn > 0 || gone {
		s.changed(changeUpdate, true)
	}
}

func (q *askingSection) notNotified() {
	q.NotifiedTurn = 0
}

func (r record) silentDone(kind string) bool {
	return kind == notifyDone && (r.GateFor != nil || (r.CronJob != "" || r.Trigger != "") && r.OpenCount == 0)
}

func (e ending) allowed() bool {
	return e.policy == notifyAll || e.policy == notifyNeedsInput && e.kind == notifyAsks
}

func (e ending) message() string {
	if e.kind == notifyDone && e.open > 0 {
		return fmt.Sprintf(doneOpenFormat, e.open)
	}
	return endMessages[e.kind]
}

func (e ending) listed() string {
	if e.kind == notifyDone && e.open > 0 {
		return fmt.Sprintf(listedOpenFormat, e.title, e.open)
	}
	return e.title
}

func newEndQueue(hold time.Duration) endQueue {
	return endQueue{hold: hold, held: map[string][]ending{}, sent: map[string][]time.Time{}}
}

func (q *endQueue) add(e ending, now time.Time) {
	e.due = now.Add(q.hold)
	held := slices.DeleteFunc(q.held[e.workspace], func(h ending) bool { return h.session == e.session })
	q.held[e.workspace] = append(held, e)
}

func (q *endQueue) drop(session string) (gone *session) {
	for ws, held := range q.held {
		if i := slices.IndexFunc(held, func(h ending) bool { return h.session == session }); i >= 0 {
			gone = held[i].of
		}
		held = slices.DeleteFunc(held, func(h ending) bool { return h.session == session })
		if len(held) == 0 {
			delete(q.held, ws)
		} else {
			q.held[ws] = held
		}
	}
	return gone
}

func (q *endQueue) take(now time.Time) ([]notifyPost, time.Duration) {
	var posts []notifyPost
	var wait time.Duration
	sooner := func(d time.Duration) {
		if wait == 0 || d < wait {
			wait = d
		}
	}
	for ws, held := range q.held {
		var ripe, waiting []ending
		for _, e := range held {
			if e.due.After(now) {
				waiting = append(waiting, e)
				sooner(e.due.Sub(now))
			} else {
				ripe = append(ripe, e)
			}
		}
		if len(ripe) == 0 {
			continue
		}
		sent := slices.DeleteFunc(q.sent[ws], func(t time.Time) bool { return !t.After(now.Add(-endPostWindow)) })
		if len(sent) >= endPostMax {
			q.sent[ws] = sent
			sooner(sent[0].Add(endPostWindow).Sub(now))
			continue
		}
		if len(waiting) == 0 {
			delete(q.held, ws)
		} else {
			q.held[ws] = waiting
		}
		post, ok := endPost(slices.Clone(ripe))
		if ok {
			q.sent[ws] = append(sent, now)
		}
		post.ends = ripe
		posts = append(posts, post)
	}
	return posts, wait
}

func endPost(held []ending) (notifyPost, bool) {
	if len(held) > 1 {
		held = slices.DeleteFunc(held, func(e ending) bool { return !e.allowed() })
	}
	switch len(held) {
	case 0:
		return notifyPost{}, false
	case 1:
		e := held[0]
		return notifyPost{WorkspaceID: e.workspace, Session: e.session, Collapse: e.session, Title: e.title, Message: e.message(), Kind: e.kind, Quiet: e.quiet}, true
	}
	post := notifyPost{WorkspaceID: held[0].workspace, Title: fmt.Sprintf("%d agent sessions", len(held))}
	var lines []string
	for _, kind := range endKinds {
		var titles []string
		for _, e := range held {
			if e.kind == kind {
				titles = append(titles, e.listed())
			}
		}
		if len(titles) > 0 {
			post.Kind = cmp.Or(post.Kind, kind)
			lines = append(lines, endMessages[kind]+": "+strings.Join(titles, ", "))
		}
	}
	post.Message = strings.Join(lines, "\n")
	return post, true
}

func (n *notifier) persist(ctx context.Context, s *session) {
	logError("save session", n.save(ctx, s))
}

func (n *notifier) save(ctx context.Context, s *session) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	rec, deleted := s.rec, s.deleted
	rec.Queue = s.storedQueueLocked()
	rec.markStopping(s.stoppingLocked())
	rec.TurnsOwed = slices.Clone(s.turnsOwed)
	s.mu.Unlock()
	if deleted {
		err := n.kv.StorageDelete(ctx, sessionStorageKey(rec))
		n.storedNews(rec)
		if err := os.RemoveAll(filepath.Join(n.dir, uploadsDir, rec.ID)); err != nil {
			fmt.Fprintln(os.Stderr, "agents: drop uploads:", err)
		}
		return err
	}
	spilled, err := spillQueue(n.dir, rec.ID, rec.Queue)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: spill queue:", err)
	}
	if spilled {
		rec.Queue, rec.QueueSpilled = nil, true
	}
	if err := n.kv.StorageSet(ctx, sessionStorageKey(rec), rec); err != nil {
		return err
	}
	s.mu.Lock()
	released := s.rec.release()
	s.mu.Unlock()
	if released && n.saved != nil {
		go n.saved(s)
	}
	n.storedNews(rec)
	if !spilled {
		if err := dropSpilledQueue(n.dir, rec.ID); err != nil {
			fmt.Fprintln(os.Stderr, "agents: drop spilled queue:", err)
		}
	}
	return nil
}
