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

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actMoreRounds = "moreRounds"
	actByHand     = "byHand"
	actToAnalyst  = "toAnalyst"
	actWontDo     = "wontDo"

	maxMoreRounds = 10
	postTimeout   = 5 * time.Second
	stoodWindow   = 24 * time.Hour

	agentsSection = "agents"
	pageAway      = "away"

	notifyPostMethod = "notify.post"

	markMoreRounds = "more rounds: "
	markByHand     = "taken by hand"
	askByHand      = "You took this card by hand: move it when you are done."
	roleAnalyst    = "analyst"

	capBefore = "old"
)

var (
	errUserOnlyAway   = errors.New("only the user can say they are away")
	errUserOnlyBroken = errors.New("only the user can act on a broken card")
	errNotBroken      = errors.New("only a stuck card has these actions (blocked, or past its round cap)")
	errNoAnalystStep  = errors.New("the board has no analyst step")
	errCapDecided     = errors.New("this stop is already decided")
	errActUnknown     = fmt.Errorf("invalid_params: act must be %s, %s, %s or %s", actMoreRounds, actByHand, actToAnalyst, actWontDo)
	errRoundsRange    = fmt.Errorf("invalid_params: rounds must be from 1 to %d", maxMoreRounds)
)

type Away struct {
	On      bool      `json:"on"`
	Since   time.Time `json:"since,omitzero"`
	Until   time.Time `json:"until,omitzero"`
	Pending string    `json:"pending,omitempty"`
}

type Span struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
}

type CardLine struct {
	Card   string    `json:"card"`
	Number int       `json:"number"`
	Board  string    `json:"board"`
	Title  string    `json:"title"`
	Step   string    `json:"step"`
	State  string    `json:"state"`
	Text   string    `json:"text,omitempty"`
	Since  time.Time `json:"since"`
	Commit string    `json:"commit,omitempty"`
	Part   string    `json:"part,omitempty"`
}

type LimitStood struct {
	Runtime string    `json:"runtime"`
	Count   int       `json:"count"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to,omitzero"`
}

type Morning struct {
	Away        *Span        `json:"away"`
	WaitsForYou []CardLine   `json:"waitsForYou"`
	Broken      []CardLine   `json:"broken"`
	Settled     []CardLine   `json:"settled"`
	Landed      []CardLine   `json:"landed"`
	LimitStood  []LimitStood `json:"limitStood"`
}

type stood struct {
	Card    string    `json:"card"`
	Runtime string    `json:"runtime"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to,omitzero"`
}

type awayArgs struct {
	On *bool `json:"on"`
}

type brokenArgs struct {
	Card    string `json:"card"`
	Act     string `json:"act"`
	Rounds  int    `json:"rounds"`
	Request string `json:"request,omitempty"`
}

func awayCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args awayArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyAway
	}
	ws := cmd.WorkspaceID
	now := a.now()
	var on, switched bool
	got, err := a.store.mutateAway(ctx, ws, func(v *Away) error {
		on = !v.On
		if args.On != nil {
			on = *args.On
		}
		switched = false
		if v.On == on {
			return nil
		}
		switched = true
		if on {
			*v = Away{On: true, Since: now, Pending: v.Pending}
			return nil
		}
		v.On, v.Until = false, now
		m := a.morningOf(ws, &Span{Since: v.Since, Until: now})
		if n := len(m.Settled) + len(m.Landed); n > 0 {
			v.Pending = fmt.Sprintf("While you were away: %d settled, %d landed", len(m.Settled), len(m.Landed))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if switched && on {
		a.settleDue(ctx, ws, nil)
		a.pokeSettle(ws)
	}
	if switched {
		a.touch(ws, "", "")
	}
	a.postAway(ctx, ws)
	return got, nil
}

func (a *app) postAway(ctx context.Context, ws string) {
	if a.host == nil {
		return
	}
	a.awayMu.Lock()
	defer a.awayMu.Unlock()
	cur := a.store.awayOf(ws)
	if cur.Pending == "" {
		return
	}
	postCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), postTimeout)
	defer cancel()
	req := contract.Notification{WorkspaceID: ws, Title: notifyTitle, Kind: notifyKind, Message: cur.Pending, Open: &contract.NotificationOpen{Section: agentsSection, Page: pageAway}}
	if err := a.host.Call(postCtx, notifyPostMethod, req, nil); err != nil {
		fmt.Fprintf(os.Stderr, "factory: post the away row of %s: %v\n", ws, err)
		return
	}
	_, err := a.store.mutateAway(ctx, ws, func(v *Away) error {
		if v.Pending == cur.Pending {
			v.Pending = ""
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the away row of %s: %v\n", ws, err)
	}
}

func morningCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	return a.morning(cmd.WorkspaceID), nil
}

func (a *app) morning(ws string) Morning {
	return a.morningOf(ws, awaySpan(a.store.awayOf(ws), a.now()))
}

func (a *app) morningOf(ws string, span *Span) Morning {
	m := Morning{
		Away:        span,
		WaitsForYou: []CardLine{},
		Broken:      []CardLine{},
		Settled:     []CardLine{},
		Landed:      []CardLine{},
		LimitStood:  []LimitStood{},
	}
	boards := map[string]Board{}
	for _, b := range a.store.boards(ws) {
		boards[b.ID] = b
	}
	cards := map[string]Card{}
	for _, c := range a.cardsInList(ws) {
		cards[c.ID] = c
	}
	line := func(c Card, text string, since time.Time) CardLine {
		b := boards[c.Board]
		step, _ := stepOf(b, c.Step)
		return CardLine{Card: c.ID, Number: c.Number, Board: b.Title, Title: c.Title, Step: cmp.Or(step.Title, c.Step), State: c.State, Text: text, Since: since}
	}
	for _, n := range a.needList(ws) {
		if c, ok := cards[n.ID]; ok && c.State != stateCapReached {
			m.WaitsForYou = append(m.WaitsForYou, line(c, n.Text, n.Since))
		}
		p, _ := a.store.card(ws, n.ID)
		c, part := a.parentOf(ws, p)
		if again := slices.ContainsFunc(m.WaitsForYou, func(l CardLine) bool { return l.Card == c.ID }); part && !again {
			l := line(c, cardNo(p)+" asks you: "+strings.TrimPrefix(n.Text, onTheMac), n.Since)
			l.Part = p.ID
			m.WaitsForYou = append(m.WaitsForYou, l)
		}
	}
	for _, c := range cards {
		switch {
		case c.State == stateBlocked:
			m.Broken = append(m.Broken, line(c, cmp.Or(c.Why, wordStuck), c.Updated))
		case c.State == stateCapReached:
			m.Broken = append(m.Broken, line(c, markCapReached, c.Updated))
		case c.State == stateParts:
			if s := a.swarmOf(ws, boards[c.Board], c); s.Bad != nil {
				l := line(c, s.badText(), s.Bad.Updated)
				l.Part = s.Bad.ID
				m.Broken = append(m.Broken, l)
			}
		case landedWhileAway(c, span):
			l := line(c, markLanded+short(c.Landing.Commit), c.Landing.At)
			l.Commit = c.Landing.Commit
			m.Landed = append(m.Landed, l)
		}
	}
	m.Settled = a.settledLines(ws, cards, line, span)
	oldest := func(x, y CardLine) int { return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.Number, y.Number)) }
	slices.SortFunc(m.Broken, oldest)
	slices.SortFunc(m.Landed, oldest)
	slices.SortFunc(m.Settled, oldest)
	m.LimitStood = a.limitStood(ws, span)
	return m
}

func (a *app) lastSettled(ws string, span *Span) map[string]Request {
	last := map[string]Request{}
	for _, r := range a.store.allRequests(ws) {
		if r.Kind != requestGate || r.Verdict == nil || !r.Verdict.ByFallback || r.GivenBack || r.Read {
			continue
		}
		if span != nil && (r.Verdict.At.Before(span.Since) || r.Verdict.At.After(span.Until)) {
			continue
		}
		if old, ok := last[r.Card]; !ok || r.Verdict.At.After(old.Verdict.At) {
			last[r.Card] = r
		}
	}
	return last
}

func (a *app) settledLines(ws string, cards map[string]Card, line func(Card, string, time.Time) CardLine, span *Span) []CardLine {
	out := []CardLine{}
	for id, r := range a.lastSettled(ws, span) {
		if c, ok := cards[id]; ok {
			b, _ := a.store.board(ws, c.Board)
			text := a.settledText(ws, b, r)
			if approvedMerge(b, r) {
				text += landingText(c)
			}
			out = append(out, line(c, text, r.Verdict.At))
		}
	}
	return out
}

func landingText(c Card) string {
	switch l := c.Landing; {
	case l == nil:
		return ""
	case l.Commit != "":
		return " · landed"
	case l.Asked:
		return " · landing now"
	case l.Go:
		return " · waits to land"
	}
	return ""
}

func verdictVerb(kind string) string {
	switch kind {
	case verdictApprove:
		return "approved"
	case verdictRevise:
		return "asked for a revision of"
	case verdictSendBack:
		return "sent back"
	}
	return kind
}

func landedWhileAway(c Card, span *Span) bool {
	l := c.Landing
	if l == nil || span == nil || !l.Gateless || l.Read || l.Commit == "" {
		return false
	}
	return !l.At.Before(span.Since) && !l.At.After(span.Until)
}

func (a *app) limitStood(ws string, span *Span) []LimitStood {
	window := Span{Since: a.now().Add(-stoodWindow), Until: a.now()}
	if span != nil {
		window = *span
	}
	byRuntime := map[string]*LimitStood{}
	for _, r := range a.store.stoods(ws) {
		if r.From.After(window.Until) || !r.To.IsZero() && r.To.Before(window.Since) {
			continue
		}
		g, ok := byRuntime[r.Runtime]
		if !ok {
			byRuntime[r.Runtime] = &LimitStood{Runtime: r.Runtime, Count: 1, From: r.From, To: r.To}
			continue
		}
		g.Count++
		if r.From.Before(g.From) {
			g.From = r.From
		}
		if g.To.IsZero() || r.To.IsZero() {
			g.To = time.Time{}
		} else if r.To.After(g.To) {
			g.To = r.To
		}
	}
	out := make([]LimitStood, 0, len(byRuntime))
	for _, g := range byRuntime {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(x, y LimitStood) int { return strings.Compare(x.Runtime, y.Runtime) })
	return out
}

func brokenCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args brokenArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyBroken
	}
	if !slices.Contains([]string{actMoreRounds, actByHand, actToAnalyst, actWontDo}, args.Act) {
		return nil, errActUnknown
	}
	if args.Rounds < 0 || args.Rounds > maxMoreRounds {
		return nil, errRoundsRange
	}
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	check := brokenCheck(args.Request)
	if err := check.run(c); err != nil {
		return nil, err
	}
	if parent, part := a.parentOf(ws, c); part && (args.Act == actByHand || args.Act == actToAnalyst) {
		return nil, partFollows(parent)
	}
	switch args.Act {
	case actMoreRounds:
		if stuckOnPR(c) {
			if err := a.retryPR(ctx, ws, c.ID); err != nil {
				return nil, err
			}
			c, _ = a.store.card(ws, c.ID)
			return a.withColumn(ws, c), nil
		}
		return a.moreRounds(ctx, ws, c.ID, cmp.Or(args.Rounds, 1), check)
	case actByHand:
		return a.byHand(ctx, ws, c, args.Request == "", check)
	case actToAnalyst:
		return a.toAnalyst(ctx, ws, c, check)
	}
	if args.Request != "" {
		if err := a.endCard(ctx, ws, c.ID, Ended{Why: backlogapi.WhyWontDo, By: userLocal, At: a.now()}, markWontDo, check); err != nil {
			return nil, err
		}
		c, _ = a.store.card(ws, c.ID)
		return a.withColumn(ws, c), nil
	}
	wontDo := true
	return cardSetCommand(a, ctx, cmd, cardSetArgs{Card: c.ID, WontDo: &wontDo})
}

type cardCheck func(Card) error

func (f cardCheck) run(c Card) error {
	if f == nil {
		return nil
	}
	return f(c)
}

func brokenCheck(request string) cardCheck {
	return func(c Card) error {
		switch {
		case request != "" && (c.State != stateCapReached || c.CapID != request):
			return errCapDecided
		case c.State != stateBlocked && c.State != stateCapReached:
			return errNotBroken
		}
		return nil
	}
}

func (a *app) moreRounds(ctx context.Context, ws, card string, rounds int, check cardCheck) (any, error) {
	c, _, err := a.store.mutateGate(ctx, ws, card, func(c *Card, put func(Request) Request) error {
		if err := check.run(*c); err != nil {
			return err
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		for _, m := range b.Moves {
			key := m.From + ">" + m.To
			if m.From == c.Step && m.Back && c.Loops[key] >= m.Cap {
				c.Loops[key] = max(0, c.Loops[key]-rounds)
			}
		}
		if c.Landing != nil {
			c.Landing.Refused, c.Landing.Asked, c.Landing.Waits, c.Landing.Fail = 0, false, "", nil
		}
		c.State, c.Why, c.Ask = stateQueued, "", ""
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: userLocal, Step: c.Step, Text: fmt.Sprintf("%s+%d", markMoreRounds, rounds)}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, c), nil
}

func (a *app) byHand(ctx context.Context, ws string, c Card, open bool, check cardCheck) (any, error) {
	if run, ok := a.lastRun(ws, c); ok && open {
		if _, err := a.exec.OpenSession(ctx, run, false); err != nil {
			fmt.Fprintf(os.Stderr, "factory: open the run of card #%d: %v\n", c.Number, err)
		}
	}
	updated, _, err := a.store.mutateGate(ctx, ws, c.ID, func(c *Card, put func(Request) Request) error {
		if err := check.run(*c); err != nil {
			return err
		}
		if _, held := a.store.claim(ws, c.ID); held {
			if err := a.store.dropClaimLocked(ctx, ws, c.ID); err != nil {
				return err
			}
		}
		c.State, c.Ask, c.Why = stateAsksYou, askByHand, ""
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, err := a.record(ctx, ws, updated, []Entry{{Kind: entryMark, By: userLocal, Step: updated.Step, Text: markByHand}}); err != nil {
		return nil, err
	}
	return a.withColumn(ws, updated), nil
}

func (a *app) toAnalyst(ctx context.Context, ws string, c Card, check cardCheck) (any, error) {
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	step, ok := backToAnalyst(b)
	if !ok {
		return nil, errNoAnalystStep
	}
	return a.moveByHand(ctx, ws, moveArgs{Card: c.ID, Step: step, Why: "sent back to the Analyst by hand"}, check)
}

func (a *app) lastRun(ws string, c Card) (string, bool) {
	if cl, ok := a.store.claim(ws, c.ID); ok {
		return cl.Run, true
	}
	runs := a.store.pastRuns(ws, c.ID)
	if len(runs) == 0 {
		return "", false
	}
	return runs[len(runs)-1].Run, true
}

func (a *app) settleDue(ctx context.Context, ws string, tips map[string]string) {
	if _, err := a.dueRequestsBy(ctx, ws, a.now(), a.store.awayOf(ws).On, a.limitedTargets(ws), tips); err != nil {
		fmt.Fprintf(os.Stderr, "factory: due requests of %s: %v\n", ws, err)
	}
}

func (s *store) mutateAway(ctx context.Context, ws string, fn func(*Away) error) (Away, error) {
	if err := s.ensure(ctx, ws); err != nil {
		return Away{}, err
	}
	defer s.lock(ws)()
	v := s.awayOf(ws)
	if err := fn(&v); err != nil {
		return Away{}, err
	}
	if err := s.h.StorageSet(ctx, awayKey(ws), v); err != nil {
		return Away{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].away = v
	return v, nil
}

func (s *store) awayOf(ws string) Away {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Away{}
	}
	return st.away
}

func (s *store) loadAway(ctx context.Context, ws string, st *workspaceState) error {
	if _, err := s.h.StorageGet(ctx, awayKey(ws), &st.away); err != nil {
		return fmt.Errorf("read away: %w", err)
	}
	if err := loadEach(ctx, s.h, stoodKey(ws, ""), func(r stood) { st.stood[r.Card] = r }); err != nil {
		return fmt.Errorf("stood: %w", err)
	}
	return nil
}

func (s *store) stoods(ws string) []stood {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	out := make([]stood, 0, len(st.stood))
	for _, r := range st.stood {
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y stood) int { return cmp.Or(x.From.Compare(y.From), strings.Compare(x.Card, y.Card)) })
	return out
}

func (s *store) standStartLocked(ctx context.Context, ws, card, runtime string, at time.Time) {
	s.mu.RLock()
	cur, ok := s.state[ws].stood[card]
	s.mu.RUnlock()
	if ok && cur.To.IsZero() {
		return
	}
	s.saveStoodLocked(ctx, ws, stood{Card: card, Runtime: runtime, From: at})
}

func (s *store) standEndLocked(ctx context.Context, ws, card string, at time.Time) {
	s.mu.RLock()
	cur, ok := s.state[ws].stood[card]
	s.mu.RUnlock()
	if !ok || !cur.To.IsZero() {
		return
	}
	cur.To = at
	s.saveStoodLocked(ctx, ws, cur)
}

func (s *store) saveStoodLocked(ctx context.Context, ws string, r stood) {
	if err := s.h.StorageSet(ctx, stoodKey(ws, r.Card), r); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the limit stop of card %s: %v\n", r.Card, err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state[ws].stood[r.Card] = r
}

func awayKey(ws string) string {
	return "away/" + ws
}

func stoodKey(ws, card string) string {
	return "stood/" + ws + "/" + card
}
