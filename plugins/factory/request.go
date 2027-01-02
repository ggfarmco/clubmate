package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/agentsapi"
)

const (
	requestGate     = "gate"
	requestQuestion = "question"

	markGivenBack = "given back"

	noFallbackTakenBack = "taken-back"
	noFallbackFailed    = "decider-failed"
)

var (
	errUserOnlyGiveBack  = errors.New("only the user can take a gate back")
	errNothingToGiveBack = errors.New("no gate of this card was decided by a fallback")
	errLandedRevert      = errors.New("the card landed: revert it")
)

type Request struct {
	ID            string        `json:"id"`
	Card          string        `json:"card"`
	Step          string        `json:"step"`
	Kind          string        `json:"kind"`
	From          Address       `json:"from,omitempty"`
	To            Address       `json:"to"`
	Decider       Address       `json:"decider,omitempty"`
	Ran           string        `json:"ran,omitempty"`
	Fallback      *Fallback     `json:"fallback,omitempty"`
	Created       time.Time     `json:"created"`
	Deadline      *time.Time    `json:"deadline,omitempty"`
	Paused        bool          `json:"paused,omitempty"`
	PausedLeft    time.Duration `json:"pausedLeft,omitempty"`
	WaitsForLimit bool          `json:"waitsForLimit,omitempty"`
	LimitBack     *time.Time    `json:"limitBack,omitempty"`
	Verdict       *Verdict      `json:"verdict,omitempty"`
	GivenBack     bool          `json:"givenBack,omitempty"`
	Read          bool          `json:"read,omitempty"`
	Run           string        `json:"run,omitempty"`
	ExecRequest   string        `json:"execRequest,omitempty"`
	DeciderRun    string        `json:"deciderRun,omitempty"`
	Started       bool          `json:"started,omitempty"`
	Ask           string        `json:"ask,omitempty"`
	Form          *Question     `json:"form,omitempty"`
	Doc           *AskedDoc     `json:"doc,omitempty"`
	StartFails    int           `json:"startFails,omitempty"`
	NoFallback    string        `json:"noFallback,omitempty"`
	Past          *PastDecision `json:"past,omitempty"`
	WaitsOn       []string      `json:"waitsOn,omitempty"`
	Discuss       *Discussion   `json:"discuss,omitempty"`
	Person        *personAsk    `json:"person,omitempty"`
	Cut           *Cut          `json:"cut,omitempty"`

	Ref        string         `json:"ref,omitempty"`
	Answer     *RequestAnswer `json:"answer,omitempty"`
	Docs       *GateDocs      `json:"docs,omitempty"`
	DocsAtOpen *GateDocs      `json:"docsAtOpen,omitempty"`

	// Ends is the merge setting when this last gate opened, so the page can say that it changed. An old request has none.
	Ends *string `json:"ends,omitempty"`
}

type RequestAnswer = agentsapi.Asked

type GateDocs struct {
	Versions []string  `json:"versions"`
	Late     []LateDoc `json:"late,omitempty"`
}

type LateDoc struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

type AskedDoc struct {
	State     string `json:"state"`
	Request   string `json:"request"`
	Title     string `json:"title,omitempty"`
	Questions int    `json:"questions,omitempty"`
	Answered  int    `json:"answered,omitempty"`
}

type Verdict struct {
	Kind       string    `json:"kind"`
	To         string    `json:"to,omitempty"`
	Notes      string    `json:"notes,omitempty"`
	By         Address   `json:"by"`
	At         time.Time `json:"at"`
	ByFallback bool      `json:"byFallback,omitempty"`
	Ran        string    `json:"ran,omitempty"`
	Send       string    `json:"send,omitempty"`
}

func (a *app) dueRequestsBy(ctx context.Context, ws string, now time.Time, limited func(Address) bool, tips map[string]string) ([]Request, error) {
	due, err := a.handOver(ctx, ws, now, limited, tips)
	for _, r := range due {
		a.emitGateWaits(ctx, ws, r)
	}
	return due, err
}

func (a *app) settleDue(ctx context.Context, ws string, tips map[string]string) {
	if _, err := a.dueRequestsBy(ctx, ws, a.now(), a.limitedTargets(ws), tips); err != nil {
		fmt.Fprintf(os.Stderr, "factory: due requests of %s: %v\n", ws, err)
	}
}

func giveBackCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlyGiveBack
	}
	ws := cmd.WorkspaceID
	now := a.now()
	var opened Request
	c, _, err := a.store.mutateGate(ctx, ws, args.Card, func(c *Card, put func(Request) Request) error {
		old, ok := a.store.lastByFallback(ws, c.ID, func(r Request) bool { return !r.GivenBack })
		if !ok {
			return errNothingToGiveBack
		}
		b, _ := a.store.board(ws, c.Board)
		asked := old
		asked.To = old.Decider
		if err := a.mayAnswer(ctx, ws, b, asked); err != nil {
			return err
		}
		if s, ok := stepOf(b, old.Step); ok && isFinal(s) && old.Verdict.Kind == verdictApprove {
			if c.State == stateDone && c.Landing != nil && c.Landing.Commit != "" {
				return errLandedRevert
			}
			if _, ok := a.store.finalYes(ws, *c); !ok {
				return errNothingToGiveBack
			}
			opened = a.returnToUser(ws, c, b, noFallbackTakenBack, now, put)
			return nil
		}
		human := userLocal
		if isPerson(old.Decider) {
			human = old.Decider
		}
		old.GivenBack = true
		old.Read = true
		put(old)
		opened = put(Request{
			Card:      c.ID,
			Step:      old.Step,
			Kind:      requestGate,
			From:      old.From,
			To:        human,
			Decider:   human,
			Created:   now,
			GivenBack: true,
			Past:      old.decided(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	stored, err := a.record(ctx, ws, c, []Entry{{Kind: entryMark, By: actorOf(ctx), Step: opened.Step, Text: markGivenBack}})
	if err != nil {
		return nil, err
	}
	a.emitGateWaits(ctx, ws, opened)
	return gateReply{Card: a.withColumn(ws, c), Request: opened, Entries: stored}, nil
}

func (a *app) handOver(ctx context.Context, ws string, now time.Time, limited func(Address) bool, tips map[string]string) ([]Request, error) {
	if err := a.store.ensure(ctx, ws); err != nil {
		return nil, err
	}
	defer a.store.lock(ws)()
	var changed, due []Request
	var stands []stoodMark
	for _, r := range a.store.allRequests(ws) {
		if r.Verdict != nil || r.Cut != nil || !a.store.cardOpen(ws, r.Card) {
			continue
		}
		if _, closing := a.store.closingOf(ws, r.Card); closing {
			continue
		}
		waited := r.WaitsForLimit
		dirty, kept := a.applyMerge(ws, &r, now, tips)
		if waited && !r.WaitsForLimit {
			stands = append(stands, stoodMark{card: r.Card})
		}
		if kept || r.Paused || r.Fallback == nil {
			if dirty {
				changed = append(changed, r)
			}
			continue
		}
		passed := r.Deadline != nil && !now.Before(*r.Deadline)
		held := limited(r.Fallback.To)
		var runtime string
		var back *time.Time
		if held {
			who, _ := a.participantOf(ws, r.Fallback.To)
			runtime = who.Runtime
			_, back = a.limitedFor(who.Runtime, who.Model)
		}
		switch {
		case !passed && r.WaitsForLimit && !held:
			r.WaitsForLimit, r.LimitBack, dirty = false, nil, true
			stands = append(stands, stoodMark{card: r.Card})
		case !passed && r.Deadline != nil:
			if !councils.SameTime(r.LimitBack, back) {
				r.LimitBack, dirty = back, true
			}
		case !passed:
		case held && !r.WaitsForLimit:
			r.WaitsForLimit, r.LimitBack, dirty = true, back, true
			stands = append(stands, stoodMark{card: r.Card, runtime: runtime, start: true})
		case held:
		default:
			stands = append(stands, stoodMark{card: r.Card})
			r.WaitsForLimit, r.LimitBack = false, nil
			r.To = r.Fallback.To
			r.Deadline = nil
			dirty = true
			due = append(due, r)
		}
		if dirty {
			changed = append(changed, r)
		}
	}
	if err := a.store.logHandOverLocked(ctx, ws, changed, now); err != nil {
		return nil, err
	}
	if err := a.store.writeRequests(ctx, ws, changed); err != nil {
		return nil, err
	}
	a.store.keepRequests(ws, changed)
	for _, m := range stands {
		if m.start {
			a.store.standStartLocked(ctx, ws, m.card, m.runtime, now)
			continue
		}
		a.store.standEndLocked(ctx, ws, m.card, now)
	}
	return due, nil
}

func (a *app) applyMerge(ws string, r *Request, now time.Time, tips map[string]string) (dirty, held bool) {
	c, _ := a.store.card(ws, r.Card)
	b, _ := a.store.board(ws, c.Board)
	s, ok := stepOf(b, c.Step)
	if !ok || !isFinal(s) {
		return false, false
	}
	if r.Step == s.ID {
		gate := *s.Gate
		if endsOf(b, c) == endsPR {
			gate.Fallback = nil
		}
		dirty = refit(r, gate, now)
	}
	if holdNow(b, c, tips).Kind == holdNone {
		return dirty, false
	}
	if r.WaitsForLimit {
		r.WaitsForLimit, r.LimitBack, dirty = false, nil, true
	}
	return dirty, true
}

func refit(r *Request, g Gate, now time.Time) bool {
	if r.Kind != requestGate || !isHuman(r.To) || r.GivenBack || r.NoFallback != "" {
		return false
	}
	if r.Fallback == nil && g.Fallback == nil || r.Fallback != nil && g.Fallback != nil && *r.Fallback == *g.Fallback {
		return false
	}
	r.WaitsForLimit, r.LimitBack = false, nil
	r.Fallback, r.Deadline, r.PausedLeft = nil, nil, 0
	if g.Fallback == nil {
		return true
	}
	next := *g.Fallback
	r.Fallback = &next
	if r.Paused {
		r.PausedLeft = next.After
		return true
	}
	deadline := now.Add(next.After)
	r.Deadline = &deadline
	return true
}

type stoodMark struct {
	card    string
	runtime string
	start   bool
}

func (s *store) cardOpen(ws, card string) bool {
	c, ok := s.card(ws, card)
	return ok && c.State != stateDone && c.State != stateWontDo
}

func (s *store) lastByFallback(ws, card string, keep func(Request) bool) (Request, bool) {
	for _, r := range slices.Backward(s.requestsOf(ws, card)) {
		if r.Kind == requestGate && r.Verdict != nil && r.Verdict.ByFallback && keep(r) {
			return r, true
		}
	}
	return Request{}, false
}

func (s *store) finalYes(ws string, c Card) (Request, bool) {
	l := c.Landing
	if l == nil || !l.Go || l.ByUser || l.Gateless || c.State == stateDone || c.State == stateWontDo {
		return Request{}, false
	}
	for _, r := range slices.Backward(s.requestsOf(ws, c.ID)) {
		if r.Kind == requestGate && r.Step == c.Step {
			return r, r.Verdict != nil && r.Verdict.ByFallback && r.Verdict.Kind == verdictApprove && !r.GivenBack
		}
	}
	return Request{}, false
}

func (a *app) returnToUser(ws string, c *Card, b Board, noFallback string, now time.Time, put func(Request) Request) Request {
	from := a.store.landBy(ws, *c, b)
	var past *PastDecision
	if old, ok := a.store.finalYes(ws, *c); ok {
		from, past = old.From, old.decided()
		old.Read, old.GivenBack = true, noFallback == noFallbackTakenBack
		put(old)
		c.Marks.DecidedForYou = a.store.decidedElsewhere(ws, c.ID, old.ID)
	}
	g := Gate{Decider: humanDecider(b, *c, c.Step)}
	if s, ok := stepOf(b, c.Step); ok && s.Gate != nil && noFallback == "" {
		g.Fallback = s.Gate.Fallback
	}
	r := openGate(*c, g, from, now)
	r.NoFallback, r.Past, r.Ends = noFallback, past, new(endsOf(b, *c))
	c.Landing, c.State, c.Ask, c.Why = nil, stateWaitsForApproval, "", ""
	return put(r)
}

func (s *store) decidedElsewhere(ws, card, request string) bool {
	return slices.ContainsFunc(s.requestsOf(ws, card), func(r Request) bool {
		return r.ID != request && r.Verdict != nil && r.Verdict.ByFallback && !r.GivenBack
	})
}

func (a *app) emitGateWaits(ctx context.Context, ws string, r Request) {
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return
	}
	a.emit(ctx, topicGateWaits, GateWaits{
		Workspace: ws,
		Card:      r.Card,
		Board:     c.Board,
		Step:      r.Step,
		Decider:   string(r.To),
		Deadline:  r.Deadline,
	})
}

func (s *store) request(ws, id string) (Request, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return Request{}, false
	}
	r, ok := st.requests[id]
	return r.clone(), ok
}

func (st *workspaceState) keepRequest(r Request) {
	if old, ok := st.requests[r.ID]; ok && old.Card != r.Card {
		delete(st.byCard[old.Card], r.ID)
	}
	st.requests[r.ID] = r
	if st.byCard[r.Card] == nil {
		st.byCard[r.Card] = map[string]bool{}
	}
	st.byCard[r.Card][r.ID] = true
}

// requestsOf leaves out the questions to people: they are no decision, so nothing that settles, closes or counts the requests of a card touches them.
func (s *store) requestsOf(ws, card string) []Request {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	var out []Request
	for id := range st.byCard[card] {
		if r := st.requests[id]; r.Kind != requestPerson {
			out = append(out, r.clone())
		}
	}
	slices.SortFunc(out, oldestFirst)
	return out
}

func (s *store) allRequests(ws string) []Request {
	return s.requestsWhere(ws, func(r Request) bool { return r.Kind != requestPerson })
}

// personAsks are the questions to people, of one card or of the whole workspace.
func (s *store) personAsks(ws, card string) []Request {
	return s.requestsWhere(ws, func(r Request) bool { return r.asksPerson() && (card == "" || r.Card == card) })
}

func (s *store) requestsWhere(ws string, keep func(Request) bool) []Request {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.state[ws]
	if st == nil {
		return nil
	}
	var out []Request
	for _, r := range st.requests {
		if keep(r) {
			out = append(out, r.clone())
		}
	}
	slices.SortFunc(out, oldestFirst)
	return out
}

func oldestFirst(x, y Request) int {
	return cmp.Or(x.Created.Compare(y.Created), cmp.Compare(x.ID, y.ID))
}

func (s *store) mutateGate(ctx context.Context, ws, cardID string, fn func(c *Card, put func(Request) Request) error) (Card, []Request, error) {
	if err := s.mayWrite(ctx, ws); err != nil {
		return Card{}, nil, err
	}
	defer s.lock(ws)()
	return s.mutateGateLocked(ctx, ws, cardID, fn)
}

// mutateGateLocked is mutateGate for a caller that holds the lock of the workspace, since it changes another card too.
func (s *store) mutateGateLocked(ctx context.Context, ws, cardID string, fn func(c *Card, put func(Request) Request) error) (Card, []Request, error) {
	c, ok := s.card(ws, cardID)
	if !ok {
		return Card{}, nil, errCardNotFound
	}
	if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
		return Card{}, nil, err
	}
	if c.Part != nil {
		return Card{}, nil, errPartHistory
	}
	var puts []Request
	put := func(r Request) Request {
		if r.ID == "" {
			r.ID = id.New("fr")
		}
		r.Card = cardID
		puts = append(puts, r.clone())
		return r
	}
	if err := fn(&c, put); err != nil {
		return Card{}, nil, err
	}
	if err := s.writeRequests(ctx, ws, puts); err != nil {
		return Card{}, nil, err
	}
	c.ID = cardID
	c.Updated = s.now()
	if err := s.putCardLocked(ctx, ws, &c, c.Updated, puts); err != nil {
		s.restoreRequests(ctx, ws, puts)
		return Card{}, nil, err
	}
	s.keepRequests(ws, puts)
	s.touched(ws, cardID, "")
	return c, puts, nil
}

func (s *store) changeRequest(ctx context.Context, ws string, r Request, set func(*Request) bool) error {
	if err := s.mayWrite(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	if c, ok := s.card(ws, r.Card); ok {
		if err := mayChange(ctx, c.Board, contract.RightBoardAct); err != nil {
			return err
		}
	}
	cur, ok := s.request(ws, r.ID)
	if !ok || !set(&cur) {
		return nil
	}
	if err := s.writeRequests(ctx, ws, []Request{cur}); err != nil {
		return err
	}
	s.keepRequests(ws, []Request{cur})
	return nil
}

func (s *store) writeRequests(ctx context.Context, ws string, rs []Request) error {
	for i, r := range rs {
		if err := s.h.StorageSet(ctx, reqKey(ws, r.ID), r); err != nil {
			s.restoreRequests(ctx, ws, rs[:i])
			return err
		}
	}
	return nil
}

func (s *store) restoreRequests(ctx context.Context, ws string, rs []Request) {
	for _, r := range rs {
		if old, ok := s.request(ws, r.ID); ok {
			_ = s.h.StorageSet(ctx, reqKey(ws, r.ID), old)
			continue
		}
		_ = s.h.StorageDelete(ctx, reqKey(ws, r.ID))
	}
}

func (s *store) keepRequests(ws string, rs []Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rs {
		s.state[ws].keepRequest(r.clone())
		s.touched(ws, r.Card, "")
	}
}

func (r Request) clone() Request {
	if r.Fallback != nil {
		fallback := *r.Fallback
		r.Fallback = &fallback
	}
	if r.Deadline != nil {
		at := *r.Deadline
		r.Deadline = &at
	}
	if r.LimitBack != nil {
		at := *r.LimitBack
		r.LimitBack = &at
	}
	if r.Verdict != nil {
		v := *r.Verdict
		r.Verdict = &v
	}
	r.WaitsOn = slices.Clone(r.WaitsOn)
	if r.Past != nil {
		past := *r.Past
		r.Past = &past
	}
	if r.Doc != nil {
		doc := *r.Doc
		r.Doc = &doc
	}
	if r.Answer != nil {
		answer := *r.Answer
		answer.Fields = slices.Clone(answer.Fields)
		for i := range answer.Fields {
			answer.Fields[i].Values = slices.Clone(answer.Fields[i].Values)
		}
		r.Answer = &answer
	}
	r.Docs, r.DocsAtOpen = r.Docs.clone(), r.DocsAtOpen.clone()
	if r.Discuss != nil {
		talk := *r.Discuss
		r.Discuss = &talk
	}
	if r.Person != nil {
		asked := *r.Person
		r.Person = &asked
	}
	if r.Cut != nil {
		cut := *r.Cut
		cut.Cards = cloneCut(cut.Cards)
		r.Cut = &cut
	}
	return r
}

func (d *GateDocs) clone() *GateDocs {
	if d == nil {
		return nil
	}
	return &GateDocs{Versions: slices.Clone(d.Versions), Late: slices.Clone(d.Late)}
}

func isUserAddress(a Address) bool {
	kind, _, err := ParseAddress(string(a))
	return err == nil && kind == addrUser
}
