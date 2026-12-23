package main

import (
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

	askTwice = 10 * time.Second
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
	errGateVerdict       = errors.New("invalid_params: a gate takes approve, revise or sendBack")
	errEndsChanged       = errors.New("what your approval does changed after the page showed it: look at the card again")
	errQuestionVerdict   = errors.New("invalid_params: a question takes answer")

	errSameAnswer = errors.New("the user gave this answer already")
)

type gateAnswerArgs struct {
	Card    string `json:"card"`
	Request string `json:"request,omitempty"`
	Verdict string `json:"verdict"`
	Step    string `json:"step"`
	Notes   string `json:"notes"`
	Shown   string `json:"shown,omitempty"`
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
		if _, waits := a.waitingGate(ws, *c); waits {
			return errGateWaits
		}
		if prep != nil {
			pre, err := prep(c)
			if err != nil {
				return err
			}
			entries = pre
		}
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

func gateAnswerCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args gateAnswerArgs) (any, error) {
	if !isRelayedUser(cmd, args.Request) {
		return nil, errUserOnlyAnswer
	}
	if err := checkAnswer(args.Verdict, args.Step, args.Notes, []string{verdictApprove, verdictRevise, verdictSendBack, answerAsk}); err != nil {
		return nil, err
	}
	ws := cmd.WorkspaceID
	pick := func(c Card) (Request, error) {
		b, _ := a.store.board(ws, c.Board)
		if args.Shown != "" && args.Verdict == verdictApprove && onFinal(b, c) && args.Shown != a.endOf(ws, b, c).mark() {
			return Request{}, errEndsChanged
		}
		if args.Request != "" {
			return a.gateByID(ws, c, args.Request)
		}
		if r, ok := a.openGateOf(ws, c); ok {
			return r, nil
		}
		return Request{}, errNoOpenGate
	}
	if args.Verdict == answerAsk {
		return a.ask(ctx, ws, args.Card, pick, args.Notes)
	}
	verdict := func(Request) Verdict {
		return Verdict{Kind: args.Verdict, To: args.Step, Notes: args.Notes, By: userLocal, At: a.now()}
	}
	reply, err := a.settle(ctx, ws, args.Card, func(c Card) (Request, error) {
		r, err := pick(c)
		if errors.Is(err, errRequestDecided) && a.answeredSo(ws, args) {
			return Request{}, errSameAnswer
		}
		return r, err
	}, verdict)
	if errors.Is(err, errSameAnswer) {
		return a.standing(ws, args.Card, args.Request)
	}
	return reply, err
}

func (a *app) answeredSo(ws string, args gateAnswerArgs) bool {
	r, ok := a.store.request(ws, args.Request)
	if !ok || r.Verdict == nil {
		return false
	}
	v := r.Verdict
	return isUserAddress(v.By) && v.Kind == args.Verdict && v.To == args.Step && v.Notes == args.Notes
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
		case r.Kind == requestGate && isUserAddress(r.To):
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
	return a.settle(ctx, ws, first.Card, pick, verdict)
}

func (a *app) runOfCaller(ctx context.Context, cmd pluginsdk.CommandRun) (string, bool) {
	if a.runOf == nil || cmd.Caller == "" {
		return "", false
	}
	return a.runOf(ctx, cmd.WorkspaceID, cmd.Caller)
}

func (a *app) settle(ctx context.Context, ws, cardID string, pick func(Card) (Request, error), verdict func(Request) Verdict) (gateReply, error) {
	var entries []Entry
	var decided Request
	var opened *Request
	kept := false
	if c, ok := a.store.card(ws, cardID); ok {
		if b, ok := a.store.board(ws, c.Board); ok && onFinal(b, c) {
			a.nameRepo(ctx, ws, b, c)
		}
	}
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		opened, kept = nil, false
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
		if entries, err = applyVerdict(c, b, &r, v); err != nil {
			return err
		}
		if l := c.Landing; here && v.Kind == verdictApprove && l != nil && l.Go && !l.Asked && l.Ends == endsPR {
			kept = !l.ByUser
			a.bind(ws, b, c)
		}
		r.Read = r.Read || kept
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
	if err != nil {
		return gateReply{}, err
	}
	stored, err := a.finish(ctx, ws, c, entries)
	if err != nil {
		return gateReply{}, err
	}
	if kept {
		return gateReply{Card: a.withColumn(ws, c), Request: decided, Entries: stored}, a.tellReturned(ctx, ws, c, *opened, markOnlyYouOpen)
	}
	if opened != nil {
		a.emitGateWaits(ctx, ws, *opened)
		a.pokeRisk(ws, c)
	}
	return gateReply{Card: a.withColumn(ws, c), Request: decided, Entries: stored}, nil
}

func (a *app) ask(ctx context.Context, ws, cardID string, pick func(Card) (Request, error), notes string) (gateReply, error) {
	now := a.now()
	var asked Request
	c, _, err := a.store.mutateGate(ctx, ws, cardID, func(c *Card, put func(Request) Request) error {
		r, err := pick(*c)
		if err != nil {
			return err
		}
		if r.Asked != nil && r.Asked.Text == notes && now.Sub(r.Asked.At) < askTwice {
			asked = r
			return errSameAnswer
		}
		if r.Deadline != nil {
			r.PausedLeft = max(0, r.Deadline.Sub(now))
			r.Deadline = nil
			r.Paused = true
		}
		r.Asked = &Asked{Text: notes, At: now}
		asked = put(r)
		return nil
	})
	if errors.Is(err, errSameAnswer) {
		return a.standing(ws, cardID, asked.ID)
	}
	if err != nil {
		return gateReply{}, err
	}
	stored, err := a.record(ctx, ws, c, []Entry{{Kind: entryPost, By: userLocal, Step: asked.Step, Text: notes}})
	if err != nil {
		a.forgetAsked(ctx, ws, cardID, asked)
		return gateReply{}, err
	}
	return gateReply{Card: a.withColumn(ws, c), Request: asked, Entries: stored}, nil
}

func (a *app) forgetAsked(ctx context.Context, ws, card string, asked Request) {
	_, _, err := a.store.mutateGate(ctx, ws, card, func(_ *Card, put func(Request) Request) error {
		r, ok := a.store.request(ws, asked.ID)
		if !ok || r.Asked == nil || *r.Asked != *asked.Asked {
			return errRequestNotFound
		}
		r.Asked = nil
		put(r)
		return nil
	})
	if err != nil {
		logUI("forget a question that was not posted", err)
	}
}

func applyVerdict(c *Card, b Board, r *Request, v Verdict) ([]Entry, error) {
	entries := []Entry{{Kind: entryVerdict, By: v.By, Step: r.Step, Text: v.Kind, To: v.To, Why: v.Notes, ByFallback: v.ByFallback, Ran: v.Ran}}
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
	if c.ballot != nil && c.ballot.Request == r.ID {
		c.ballot.stop()
	}
	switch v.Kind {
	case verdictApprove:
		if waiting && approveFinal(c, b, r.Step, isUserAddress(v.By) && !v.ByFallback) {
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
		if !isUserAddress(v.By) {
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
		entries = append(entries, backTo(c, b, r.Step, v.By)...)
	case verdictSendBack:
		if m, ok := allowed(b, r.Step, v.To); !ok || !m.Back {
			return nil, fmt.Errorf("the board has no back move %s → %s", r.Step, v.To)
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
	r.Verdict = &v
	if v.ByFallback {
		c.Marks.DecidedForYou = true
	}
	return entries, nil
}

func backTo(c *Card, b Board, step string, by Address) []Entry {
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

func (a *app) dropGates(ws string, c Card, put func(Request) Request, now time.Time, why string) {
	for _, r := range a.store.requestsOf(ws, c.ID) {
		if r.Verdict == nil && !r.GivenBack {
			r.Verdict = &Verdict{Kind: verdictDropped, Notes: why, By: userLocal, At: now}
			put(r)
		}
	}
}

func (a *app) waitingGate(ws string, c Card) (Request, bool) {
	r, ok := a.openGateOf(ws, c)
	return r, ok && !r.GivenBack && r.Step == c.Step
}

func (a *app) gateByID(ws string, c Card, id string) (Request, error) {
	r, ok := a.store.request(ws, id)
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

func (a *app) openGateOf(ws string, c Card) (Request, bool) {
	var open []Request
	for _, r := range a.store.requestsOf(ws, c.ID) {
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
	if c.State == stateDone && slices.ContainsFunc(entries, func(e Entry) bool { return e.Kind == entryMove && e.To == c.Step }) {
		a.cardDone(ctx, ws, c, "", "", false)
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
	if isUserAddress(to) {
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
