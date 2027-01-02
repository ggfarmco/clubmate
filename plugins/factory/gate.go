package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	verdictApprove  = "approve"
	verdictRevise   = "revise"
	verdictSendBack = "sendBack"
	verdictAnswer   = "answer"
	verdictDropped  = "dropped"
	answerAsk       = "ask"

	markSkippedByAnalyst = "skipped by the Analyst"

	reviseKey = ">revise"
	reviseCap = 3
)

var (
	errUserGate          = errors.New("only the user decides this gate")
	errUserOnlyAnswer    = errors.New("only the user answers a gate here; a decider run answers with factory_verdict")
	errDeciderOnly       = errors.New("only a decider run answers with factory_verdict")
	errNotTheRun         = errors.New("only the run this request went to can answer it")
	errRequestNotFound   = errors.New("request not found")
	errRequestDecided    = errors.New("this request is already decided")
	errNoOpenGate        = errors.New("this card does not wait at a gate")
	errGateWaits         = errors.New("this card waits at its gate: the decider answers first")
	errNotesNeeded       = errors.New("invalid_params: notes are required")
	errSendBackNeedsStep = errors.New("invalid_params: sendBack needs step")
	errGateVerdict       = errors.New("invalid_params: a gate takes approve, revise or sendBack; close answers only the end check of an epic")
	errEndsChanged       = errors.New("what your approval does changed after the page showed it: look at the card again")
	errQuestionVerdict   = errors.New("invalid_params: a question takes answer")

	errSameAnswer = errors.New("the user gave this answer already")
)

type gateAnswerArgs struct {
	Seen    string `json:"seen,omitempty"`
	Card    string `json:"card"`
	Request string `json:"request,omitempty"`
	Verdict string `json:"verdict"`
	Step    string `json:"step"`
	Notes   string `json:"notes"`
	Shown   string `json:"shown,omitempty"`
	Run     string `json:"run"`
	NoteRev int    `json:"noteRev,omitempty"`
}

type verdictArgs struct {
	Request string `json:"request"`
	Verdict string `json:"verdict"`
	Step    string `json:"step"`
	Notes   string `json:"notes"`
}

type gateReply struct {
	Card    Card    `json:"card"`
	Request Request `json:"request"`
	Entries []Entry `json:"entries"`
}

func gateApplies(g Gate, c Card) bool {
	return len(g.When) == 0 || slices.ContainsFunc(g.When, func(w string) bool { return slices.Contains(c.Conditions, w) })
}

func (a *app) advance(ctx context.Context, ws, cardID, to string, by Address, why string) (Card, []Entry, error) {
	return a.advanceWith(ctx, ws, cardID, to, by, why, nil)
}

func (a *app) advanceWith(ctx context.Context, ws, cardID, to string, by Address, why string, prep func(*Card) ([]Entry, error)) (Card, []Entry, error) {
	now := a.now()
	var entries []Entry
	var opened *Request
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		entries, opened = nil, nil
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		m, ok := allowed(b, c.Step, to)
		if !ok {
			return ErrNotAllowed
		}
		if _, waits := a.store.waitingGate(ws, *c); waits {
			return errGateWaits
		}
		if prep != nil {
			pre, err := prep(c)
			if err != nil {
				return err
			}
			entries = pre
		}
		said := c.Now
		s, _ := stepOf(b, c.Step)
		if !m.Back && decidedGate(s) {
			if gateApplies(*s.Gate, *c) {
				r, marks := a.gateRequest(ws, c, b, s, by, now, put)
				opened, entries = &r, append(entries, marks...)
				c.State = gateState(r.To)
				return nil
			}
			entries = append(entries, Entry{Kind: entryMark, By: by, Step: c.Step, Text: skippedText(*s.Gate)})
		}
		e, err := moveCard(c, b, to, by, why)
		if err != nil {
			return err
		}
		c.keepNow(said, prep != nil)
		entries = append(entries, e)
		if e.Kind == entryMove {
			opened = a.enterFinal(c, b, by, now, put)
		}
		return nil
	})
	if err != nil {
		return Card{}, nil, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if err != nil {
		return c, stored, err
	}
	if opened != nil && !isCommittee(opened.To) {
		a.emitGateWaits(ctx, ws, *opened)
		a.pokeRisk(ws, c)
	}
	return c, stored, nil
}

// keepNow puts back the sentence of the step that ends here. A move clears it, and only the end of a step has a new one.
func (c *Card) keepNow(said *NowLine, ended bool) {
	if ended {
		c.Now = said
	}
}

func gateAnswerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args gateAnswerArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyAnswer
	}
	if err := checkAnswer(args.Verdict, args.Step, args.Notes, []string{verdictApprove, verdictRevise, verdictSendBack, answerAsk, verdictClose}); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	pick := func(c Card) (r Request, err error) {
		b, _ := a.store.board(ws, c.Board)
		defer func() {
			if err == nil && args.Verdict != answerAsk {
				err = cmp.Or(a.mayAnswer(ctx, ws, b, r), r.sameTarget(c, b, args))
			}
		}()
		if args.Shown != "" && args.Verdict == verdictApprove && onFinal(b, c) && args.Shown != a.endOf(ws, b, c).mark() {
			return Request{}, errEndsChanged
		}
		if args.Request != "" {
			r, err := a.store.gateByID(ws, c, args.Request)
			if err != nil {
				return Request{}, err
			}
			if args.Seen != "" && args.Seen != gateStamp(b, c, r, a.endOf(ws, b, c).mark()) {
				return Request{}, errGateChanged
			}
			return r, takeNote(&r, args.NoteRev)
		}
		if r, ok := a.store.openGateOf(ws, c); ok {
			return r, takeNote(&r, args.NoteRev)
		}
		return Request{}, errNoOpenGate
	}
	if args.Verdict == answerAsk {
		return a.ask(ctx, ws, args.Card, madeBy(entryPrefix, cmd), pick, args.Notes, args.Run)
	}
	verdict := func(r Request) Verdict {
		v := Verdict{Kind: args.Verdict, To: args.Step, Notes: args.Notes, By: actorOf(ctx), At: a.now()}
		if v.Notes == "" && args.NoteRev > 0 && r.Discuss != nil {
			v.Notes = r.Discuss.Note
		}
		return v
	}
	reply, err := a.settle(ctx, ws, args.Card, actOf(cmd), func(c Card) (Request, error) {
		r, err := pick(c)
		if errors.Is(err, errRequestDecided) && a.store.answeredSo(ws, args) {
			return Request{}, errSameAnswer
		}
		return r, err
	}, verdict)
	if errors.Is(err, errSameAnswer) {
		return a.standing(ws, args.Card, args.Request)
	}
	if err == nil && reply.Request.Discuss != nil {
		a.settleTalks(ctx, ws)
	}
	return reply, err
}

func (s *store) answeredSo(ws string, args gateAnswerArgs) bool {
	r, ok := s.request(ws, args.Request)
	if !ok || r.Verdict == nil {
		return false
	}
	c, _ := s.card(ws, r.Card)
	b, _ := s.board(ws, c.Board)
	same := Verdict{Kind: args.Verdict, To: args.Step}.ownStep(b, r.Step)
	v := r.Verdict
	return isHuman(v.By) && v.Kind == same.Kind && v.To == same.To && (v.Notes == args.Notes || args.Notes == "" && args.NoteRev > 0)
}

func (a *app) standing(ws, card, request string) (gateReply, error) {
	c, ok := a.store.card(ws, card)
	if !ok {
		return gateReply{}, errCardNotFound
	}
	r, _ := a.store.request(ws, request)
	return gateReply{Card: a.withColumn(ws, c), Request: r, Entries: []Entry{}}, nil
}

func verdictCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args verdictArgs) (any, error) {
	if cmd.Caller == "" || !slices.Contains([]string{"", pluginsdk.ViaRemote, pluginsdk.ViaCore}, cmd.Via) {
		return nil, errDeciderOnly
	}
	if strings.TrimSpace(args.Notes) == "" {
		return nil, errNotesNeeded
	}
	if err := checkAnswer(args.Verdict, args.Step, args.Notes, []string{verdictApprove, verdictRevise, verdictSendBack, verdictAnswer}); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	first, ok := a.store.request(ws, args.Request)
	if !ok {
		return nil, errRequestNotFound
	}
	run, ok := a.runOfCaller(ctx, cmd)
	pick := func(Card) (Request, error) {
		r, _ := a.store.request(ws, args.Request)
		switch {
		case r.Kind == requestClose:
			return Request{}, errCloseRequest
		case r.Verdict != nil:
			return Request{}, errRequestDecided
		case r.Kind == requestGate && isHuman(r.To):
			return Request{}, errUserGate
		}
		want := r.Run
		if r.Kind == requestQuestion {
			want = r.DeciderRun
		}
		if !ok || want == "" || run != want {
			return Request{}, errNotTheRun
		}
		return r, nil
	}
	verdict := func(r Request) Verdict {
		return Verdict{
			Kind:       args.Verdict,
			To:         args.Step,
			Notes:      args.Notes,
			By:         r.To,
			At:         a.now(),
			ByFallback: r.Decider != "" && r.To != r.Decider,
			Ran:        r.Ran,
		}
	}
	if first.Kind == requestQuestion {
		return a.answerQuestion(ctx, ws, first, pick, verdict, args.Notes)
	}
	return a.settle(ctx, ws, first.Card, actOf(cmd), pick, verdict)
}

func (a *app) runOfCaller(ctx context.Context, cmd pluginsdk.CommandRun) (string, bool) {
	if a.runOf == nil || cmd.Caller == "" {
		return "", false
	}
	run, ok := a.runOf(ctx, cmd.WorkspaceID, cmd.Caller)
	if _, talks := a.exec.Talk(run); talks {
		return "", false
	}
	return run, ok
}

func (a *app) settle(ctx context.Context, ws, cardID, act string, pick func(Card) (Request, error), verdict func(Request) Verdict) (gateReply, error) {
	var entries []Entry
	var decided Request
	var opened *Request
	kept := false
	if reply, ok, err := a.settledBefore(ctx, ws, cardID, act); ok {
		return reply, err
	}
	if err := a.tl.load(ctx, ws, cardID); err != nil {
		return gateReply{}, err
	}
	been := stepsBeen(a.tl.list(ws, cardID, 0, a.tl.count(ws, cardID)))
	var docsOf string
	var docs *GateDocs
	if c, ok := a.store.card(ws, cardID); ok {
		if b, ok := a.store.board(ws, c.Board); ok && onFinal(b, c) {
			a.nameRepo(ctx, ws, b, c)
		}
		docsOf, docs = c.Step, a.gateDocs(ctx, ws, c, c.Step)
	}
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		opened, kept = nil, false
		if c.acts.state(act) != "" {
			return errActTwice
		}
		r, err := pick(*c)
		if err != nil {
			return err
		}
		b, ok := a.store.board(ws, c.Board)
		if !ok {
			return errBoardNotFound
		}
		v := verdict(r)
		step, state := c.Step, c.State
		here := r.Kind == requestGate && !r.GivenBack && r.Step == c.Step && onFinal(b, *c)
		if entries, err = a.store.answerGate(ws, c, b, &r, v, been); err != nil {
			return err
		}
		if l := c.Landing; here && v.Kind == verdictApprove && l != nil && l.Go && !l.Asked && l.Ends == endsPR {
			kept = !l.ByUser
			a.bind(ws, b, c)
		}
		c.acts, entries = c.acts.start(act, entries, a.now())
		r.Read = r.Read || kept
		if r.Kind == requestGate && r.Step == docsOf {
			r.Docs = docs
		}
		decided = put(r)
		if kept {
			again := a.askUser(ws, c, r, a.now(), put)
			opened = &again
			return nil
		}
		if c.Step != step || c.State != state {
			a.putClosingDropped(ws, c.ID, put, whyVerdictMoved)
		}
		if slices.ContainsFunc(entries, func(e Entry) bool { return e.Kind == entryMove && !e.Back && e.To == c.Step }) {
			opened = a.enterFinal(c, b, v.By, a.now(), put)
		}
		return nil
	})
	if errors.Is(err, errActTwice) {
		reply, _, err := a.settledBefore(ctx, ws, cardID, act)
		return reply, err
	}
	if err != nil {
		return gateReply{}, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if err != nil {
		return gateReply{}, err
	}
	a.actDone(ctx, ws, c.ID, act)
	if kept {
		return gateReply{Card: a.withColumn(ws, c), Request: decided, Entries: stored}, a.tellReturned(ctx, ws, c, *opened, markOnlyYouOpen)
	}
	a.closeAsks(ctx, ws, c.ID)
	if opened != nil {
		a.emitGateWaits(ctx, ws, *opened)
		a.pokeRisk(ws, c)
	}
	return gateReply{Card: a.withColumn(ws, c), Request: decided, Entries: stored}, nil
}

func (a *app) settledBefore(ctx context.Context, ws, card, act string) (gateReply, bool, error) {
	c, entries, ok, err := a.repeated(ctx, ws, card, act)
	if !ok || err != nil {
		return gateReply{}, ok, err
	}
	reply := gateReply{Card: a.withColumn(ws, c), Entries: entries}
	for _, r := range a.store.requestsOf(ws, card) {
		if len(entries) > 0 && r.Verdict != nil && r.Step == entries[0].Step {
			reply.Request = r
		}
	}
	return reply, true, nil
}

func (a *app) ask(ctx context.Context, ws, cardID, post string, pick func(Card) (Request, error), notes, run string) (gateReply, error) {
	c, ok := a.store.card(ws, cardID)
	if !ok {
		return gateReply{}, errCardNotFound
	}
	if old, ok, err := a.postedBefore(ctx, ws, c, post, post); ok {
		if err != nil {
			return gateReply{}, err
		}
		r, _ := a.store.waitingGate(ws, c)
		return gateReply{Card: a.withColumn(ws, c), Request: r, Entries: []Entry{old.Entry}}, nil
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return gateReply{}, errBoardNotFound
	}
	r, err := pick(c)
	if err != nil {
		return gateReply{}, err
	}
	reply, err := a.postAtGate(ctx, ws, c, b, r, Entry{ID: post, Text: notes}, run, true)
	if err != nil {
		return gateReply{}, err
	}
	a.actDone(ctx, ws, cardID, post)
	c, _ = a.store.card(ws, cardID)
	r, _ = a.store.request(ws, r.ID)
	return gateReply{Card: a.withColumn(ws, c), Request: r, Entries: []Entry{reply.Entry}}, nil
}

// answerGate applies an answer under the lock of the workspace. A request about a list of cards has its own rule.
func (s *store) answerGate(ws string, c *Card, b Board, r *Request, v Verdict, been []string) ([]Entry, error) {
	if r.Cut != nil {
		return s.cutAnswered(ws, c, b, r, v)
	}
	return applyVerdict(c, b, r, v, been)
}

func applyVerdict(c *Card, b Board, r *Request, v Verdict, been []string) ([]Entry, error) {
	v = v.ownStep(b, r.Step)
	entries := []Entry{verdictEntry(*r, v)}
	if r.Kind == requestQuestion {
		if v.Kind != verdictAnswer {
			return nil, errQuestionVerdict
		}
		r.Verdict = &v
		if v.ByFallback {
			c.Marks.DecidedForYou = true
		}
		return entries, nil
	}
	waiting := !r.GivenBack && c.Step == r.Step
	byUser := isHuman(v.By) && !v.ByFallback
	if c.ballot != nil && c.ballot.Request == r.ID {
		c.ballot.stop()
	}
	switch v.Kind {
	case verdictApprove:
		if waiting && approveFinal(c, b, r.Step, byUser) {
			break
		}
		if waiting {
			next, ok := mainNext(b, r.Step)
			if !ok {
				return nil, ErrNotAllowed
			}
			c.State = stateQueued
			e, err := moveCard(c, b, next, v.By, "")
			if err != nil {
				return nil, err
			}
			entries = append(entries, e)
		}
	case verdictRevise:
		to, err := reviseStep(b, r.Step)
		if err != nil {
			return nil, err
		}
		if to != r.Step {
			entries[0].To = to
		}
		if byUser && waiting {
			entries = append(entries, returnCard(c, b, to, v.By)...)
			break
		}
		if !isHuman(v.By) {
			if c.Loops[r.Step+reviseKey] >= reviseCap {
				c.State = stateCapReached
				entries = append(entries, Entry{Kind: entryMark, By: v.By, Step: r.Step, Text: markCapReached})
				break
			}
			if c.Loops == nil {
				c.Loops = map[string]int{}
			}
			c.Loops[r.Step+reviseKey]++
		}
		entries = append(entries, backTo(c, b, to, v.By)...)
	case verdictSendBack:
		if byUser {
			if !mayReturn(b, r.Step, v.To, true, been) {
				return nil, errNoReturn(r.Step, v.To)
			}
			if waiting {
				entries = append(entries, returnCard(c, b, v.To, v.By)...)
				break
			}
			entries = append(entries, backTo(c, b, v.To, v.By)...)
			break
		}
		if m, ok := allowed(b, r.Step, v.To); !ok || !m.Back {
			return nil, errNoReturn(r.Step, v.To)
		}
		if !waiting {
			entries = append(entries, backTo(c, b, v.To, v.By)...)
			break
		}
		e, err := moveCard(c, b, v.To, v.By, "")
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	default:
		return nil, errGateVerdict
	}
	if g := c.YesGone; g != nil && byUser && waiting && v.Kind != verdictApprove && g.From == r.Step {
		c.YesGone = nil
	}
	r.Verdict = &v
	if v.ByFallback {
		c.Marks.DecidedForYou = true
	}
	return entries, nil
}

func verdictEntry(r Request, v Verdict) Entry {
	e := Entry{Kind: entryVerdict, By: v.By, Step: r.Step, Text: v.Kind, To: v.To, Why: v.Notes, ByFallback: v.ByFallback, Ran: v.Ran, Send: v.Send}
	if r.Discuss != nil && r.Discuss.Used {
		e.Talk = r.Discuss.Run
	}
	return e
}

func (v Verdict) ownStep(b Board, step string) Verdict {
	if to, err := reviseStep(b, step); err == nil && to == step && v.Kind == verdictSendBack && v.To == step {
		v.Kind, v.To = verdictRevise, ""
	}
	return v
}

func backTo(c *Card, b Board, step string, by Address) []Entry {
	c.Now = nil
	c.movedBy(by)
	if c.Step == step {
		c.State = stateQueued
		c.Ask = ""
		dropUncommittedLanding(c)
		return nil
	}
	e := Entry{Kind: entryMove, By: by, From: c.Step, To: step, Back: true}
	enter(c, b, step)
	return []Entry{e}
}

func (s *store) dropGates(ws string, c Card, put func(Request) Request, now time.Time, why string) {
	for _, r := range s.requestsOf(ws, c.ID) {
		if r.Verdict == nil && !r.GivenBack {
			r.Verdict = &Verdict{Kind: verdictDropped, Notes: why, By: userLocal, At: now}
			put(r)
		}
	}
}

func (s *store) waitingGate(ws string, c Card) (Request, bool) {
	r, ok := s.openGateOf(ws, c)
	return r, ok && !r.GivenBack && r.Step == c.Step
}

// acceptOf is the gate that the page of a card asks about. A live vote and a stuck card with a returned gate ask something else first, so there the gate shows only after the user chose to decide it.
func (a *app) acceptOf(ws string, c Card) (Request, bool) {
	chosen := ""
	if a.visit != nil {
		chosen = a.visit.Decides
	}
	r, waits := a.store.waitingGate(ws, c)
	if c.State == stateWaitsForApproval || waits && chosen == r.ID && c.ballot != nil && c.live(c.ballot) {
		return r, waits
	}
	r, ok := a.givenBackGate(ws, c)
	if ok && stopped(c.State) {
		return r, chosen == r.ID
	}
	return r, ok
}

func (s *store) gateByID(ws string, c Card, id string) (Request, error) {
	r, ok := s.request(ws, id)
	switch {
	case !ok:
		return Request{}, errRequestNotFound
	case r.Card != c.ID || r.Kind != requestGate:
		return Request{}, errNoOpenGate
	case r.Verdict != nil:
		return Request{}, errRequestDecided
	case !r.GivenBack && r.Step != c.Step:
		return Request{}, errNoOpenGate
	}
	return r, nil
}

func (s *store) openGateOf(ws string, c Card) (Request, bool) {
	var open []Request
	for _, r := range s.requestsOf(ws, c.ID) {
		if r.Kind == requestGate && r.Verdict == nil {
			open = append(open, r)
		}
	}
	if i := slices.IndexFunc(open, func(r Request) bool { return !r.GivenBack && r.Step == c.Step }); i >= 0 {
		return open[i], true
	}
	if len(open) == 0 {
		return Request{}, false
	}
	return open[len(open)-1], true
}

func (a *app) finish(ctx context.Context, ws string, c Card, entries []Entry) ([]Entry, error) {
	stored, err := a.record(ctx, ws, c, entries)
	if err != nil {
		return stored, err
	}
	if c.Epic != nil && closed(c.State) {
		return stored, a.epicEnded(pluginsdk.AsPlugin(ctx, "an epic that ends frees the cards that wait for it"), ws, c)
	}
	if c.State == stateDone && slices.ContainsFunc(entries, func(e Entry) bool { return e.Kind == entryMove && e.To == c.Step }) {
		a.cardDone(pluginsdk.AsPlugin(ctx, "a done card frees the cards and the task that wait for it"), ws, c, "", false)
	}
	return stored, nil
}

func openGate(c Card, g Gate, by Address, now time.Time) Request {
	r := Request{Card: c.ID, Step: c.Step, Kind: requestGate, From: by, To: g.Decider, Decider: g.Decider, Created: now}
	if g.Fallback != nil {
		fallback := *g.Fallback
		deadline := now.Add(fallback.After)
		r.Fallback = &fallback
		r.Deadline = &deadline
	}
	return r
}

func gateState(to Address) string {
	if isHuman(to) {
		return stateWaitsForApproval
	}
	return stateWorking
}

func decidedGate(s Step) bool {
	return s.Gate != nil && s.Gate.Decider != "" && !s.Gate.Final
}

func skippedText(g Gate) string {
	return markSkippedByAnalyst + ": no " + strings.Join(g.When, " or ")
}

func mainNext(b Board, step string) (string, bool) {
	for _, m := range b.Moves {
		if m.From == step && !m.Back {
			return m.To, true
		}
	}
	return "", false
}

func checkAnswer(verdict, step, notes string, kinds []string) error {
	switch {
	case !slices.Contains(kinds, verdict):
		return fmt.Errorf("invalid_params: verdict must be one of %s", strings.Join(kinds, ", "))
	case verdict == verdictSendBack && step == "":
		return errSendBackNeedsStep
	case verdict == answerAsk && strings.TrimSpace(notes) == "":
		return errNotesNeeded
	case len([]rune(notes)) > maxText:
		return fmt.Errorf("invalid_params: notes are longer than %d characters", maxText)
	}
	return nil
}
