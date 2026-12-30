package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actHandoffAllow = "handoffAllow"
	actHandoffDeny  = "handoffDeny"

	handoffAskRequest = "handoff-ask:"
	handoffAskMessage = "Asks to go on with %s"
	handoffAskReply   = "The user must allow that %s reads this session. Go on with your work or end your turn: Clubmate tells you the answer."
	handoffAllowed    = "[Clubmate handoff] The user allowed the handoff of session %s. It continues in session %s."
	handoffDenied     = "[Clubmate handoff] The user did not allow the handoff to %s. Session %s goes on with its agent."
)

var errAskDecided = errors.New("this request is already decided")

// handoffAsk is the request of an agent to go on with another agent. Only the owner sees and answers it: the text of the session
// would go to another provider.
type handoffAsk struct {
	ID     string    `json:"id"`
	Agent  string    `json:"agent"`
	Model  string    `json:"model,omitempty"`
	Effort string    `json:"effort,omitempty"`
	Note   string    `json:"note,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	// Why is what stopped the handoff after the owner allowed it. The request still waits.
	Why string `json:"why,omitempty"`
}

// ownerRow puts on a row what the owner alone sees.
func ownerRow(info sessionInfo, rec record) sessionInfo {
	if !rec.asksOwner() {
		return info
	}
	info.HandoffAsk = rec.HandoffAsk
	return info
}

// handoffPending is the request in the words of a row, on the copy of the owner. The card on the session has the rest.
func (r record) handoffPending() *pendingSummary {
	if !r.ownerAsked {
		return nil
	}
	return &pendingSummary{Kind: pendingHandoff, Text: "Hand off to " + agentLabel(r.HandoffAsk.Agent) + "?", At: r.HandoffAsk.At, OnMac: true}
}

// asksOwner reports whether an agent waits for the owner to allow a handoff.
func (r record) asksOwner() bool {
	return r.HandoffAsk != nil && !r.closed()
}

// forReader puts the request on the copy that the owner reads, and it counts there as something that needs them.
func (r *record) forReader(owner bool, ask *handoffAsk) {
	if owner {
		r.HandoffAsk = ask
		r.ownerAsked = r.asksOwner()
	}
}

// copiesFor are the records as the reader sees them.
func copiesFor(owner bool, recs []*record) []*record {
	if !owner {
		return recs
	}
	out := slices.Clone(recs)
	for i, rec := range out {
		if rec.asksOwner() {
			own := *rec
			own.forReader(true, rec.HandoffAsk)
			out[i] = &own
		}
	}
	return out
}

// dropHandoffAsk ends the request of a session that closes. Nobody can answer it any more.
func (h *handoffSection) dropHandoffAsk() {
	h.HandoffAsk = nil
}

type handoffAsks struct {
	app *app
}

func handoffAsksPart(a *app) handoffAsks { return handoffAsks{app: a} }

// openAsk is the request on one session.
type openAsk struct {
	app *app
	of  *session
}

// needsOwner reports whether the call would send the session to another provider without a word of the owner.
func needsOwner(rec record, args handoffArgs, owner bool) bool {
	return !owner && args.Agent != "" && args.Agent != agentOf(rec).ID()
}

// put stores the request instead of a handoff. A second one takes the place of the first, with its own id.
func (h openAsk) put(ctx context.Context, args handoffArgs, by string) (handoffResult, error) {
	s := h.of
	rec := s.snapshot()
	if _, err := handedAgain(rec, handoffArgs{Agent: args.Agent}); err != nil {
		return handoffResult{}, err
	}
	if err := handoffRefused(rec); err != nil {
		return handoffResult{}, err
	}
	one := &handover{app: h.app, old: s}
	to, err := one.receiver(ctx, rec, args)
	if err != nil {
		return handoffResult{}, err
	}
	if err := one.signedIn(ctx, rec, to); err != nil {
		return handoffResult{}, err
	}
	note, _ := h.app.masks.Text(args.Note)
	ask := &handoffAsk{ID: rand.Text(), Agent: args.Agent, Model: args.Model, Effort: args.Effort, Note: note, By: by, At: time.Now().UTC()}
	s.mu.Lock()
	before := s.rec.HandoffAsk
	if s.rec.closed() || s.rec.handingOff() {
		s.mu.Unlock()
		return handoffResult{}, errHandedOff
	}
	s.rec.HandoffAsk = ask
	s.mu.Unlock()
	if err := h.app.notes.save(ctx, s); err != nil {
		s.mu.Lock()
		if s.rec.HandoffAsk == ask {
			s.rec.HandoffAsk = before
		}
		s.mu.Unlock()
		return handoffResult{}, fmt.Errorf("save the request: %w", err)
	}
	s.changed(changeStatus, true)
	return handoffResult{Asked: ask.ID, Text: fmt.Sprintf(handoffAskReply, agentLabel(args.Agent))}, nil
}

type handoffAnswerArgs struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Allow   bool   `json:"allow"`
}

func (h handoffAsks) answerCommand(ctx context.Context, cmd pluginsdk.CommandRun, args handoffAnswerArgs) (any, error) {
	if !composerOwner(cmd.By, cmd.IsOwner()) {
		return nil, errUserOnly
	}
	return h.answer(ctx, cmd.WorkspaceID, args)
}

func (h handoffAsks) add(host *pluginsdk.Host) {
	for _, route := range []string{routeSession, routeList, routeInbox, routeOpen} {
		host.On(route, actHandoffAllow, h.press)
		host.On(route, actHandoffDeny, h.press)
	}
}

func (h handoffAsks) press(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !composerOwner(ev.By, ev.IsOwner()) {
		return sdui.Result{}, errUserOnly
	}
	var args handoffAnswerArgs
	if err := json.Unmarshal(ev.Value, &args); err != nil {
		return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
	}
	args.Allow = ev.Action == actHandoffAllow
	_, err := h.answer(ctx, ev.WorkspaceID, args)
	return sdui.Result{}, err
}

// answer takes no workspace from the Inbox, which is a page of the whole computer. The first answer decides. The same "yes" again
// gives the same new session.
func (h handoffAsks) answer(ctx context.Context, workspaceID string, args handoffAnswerArgs) (handoffResult, error) {
	s := h.app.session(args.Session)
	if !agentsapi.Valid(args.Session) || args.ID == "" || s == nil || workspaceID != "" && s.snapshot().Workspace != workspaceID {
		return handoffResult{}, fmt.Errorf("%w: %s", errNoSession, args.Session)
	}
	rec := s.snapshot()
	ask := rec.HandoffAsk
	switch again := rec.HandoffRequest == args.ID && (rec.HandoffTo != "" || rec.handingOff()); {
	case args.Allow && again:
		ask = &handoffAsk{ID: args.ID}
	case ask == nil || ask.ID != args.ID || rec.closed():
		return handoffResult{}, errAskDecided
	}
	one := openAsk{app: h.app, of: s}
	if !args.Allow {
		return handoffResult{}, one.deny(ctx, ask)
	}
	over := &handover{app: h.app, old: s, ask: ask.ID}
	next, err := over.begin(ctx, handoffArgs{Session: args.Session, Note: ask.Note, Agent: ask.Agent, Model: ask.Model, Effort: ask.Effort, Request: ask.ID}, "")
	if next == nil {
		if err != nil {
			one.why(ask.ID, err)
		}
		return handoffResult{}, err
	}
	logError("start the next session", err)
	id := next.snapshot().ID
	one.tell(ask, fmt.Sprintf(handoffAllowed, rec.ID, id))
	return handoffResult{Session: id, Warning: over.warning}, nil
}

// why keeps the reason beside the request: a rule said no, so the owner can answer again later.
func (h openAsk) why(id string, err error) {
	s := h.of
	s.mu.Lock()
	kept := s.rec.HandoffAsk != nil && s.rec.HandoffAsk.ID == id
	if kept {
		ask := *s.rec.HandoffAsk
		ask.Why = upperFirst(err.Error())
		s.rec.HandoffAsk = &ask
	}
	s.mu.Unlock()
	if kept {
		s.changed(changeStatus, true)
	}
}

func (h openAsk) deny(ctx context.Context, ask *handoffAsk) error {
	s := h.of
	s.mu.Lock()
	if s.rec.HandoffAsk == nil || s.rec.HandoffAsk.ID != ask.ID {
		s.mu.Unlock()
		return errAskDecided
	}
	kept := s.rec.HandoffAsk
	s.rec.dropHandoffAsk()
	s.mu.Unlock()
	if err := h.app.notes.save(ctx, s); err != nil {
		s.mu.Lock()
		if s.rec.HandoffAsk == nil && !s.rec.closed() && !s.rec.handingOff() {
			s.rec.HandoffAsk = kept
		}
		s.mu.Unlock()
		return fmt.Errorf("save the answer: %w", err)
	}
	s.changed(changeStatus, true)
	h.tell(ask, fmt.Sprintf(handoffDenied, agentLabel(ask.Agent), s.snapshot().ID))
	return nil
}

// tell gives the answer once to the session that asked, or to the one that continues it.
func (h openAsk) tell(ask *handoffAsk, text string) {
	s := h.app.handedTo(h.app.session(ask.By))
	if s == nil {
		return
	}
	if err := h.app.submit(s, &promptArgs{ID: handoffAskRequest + ask.ID, Text: text, Notice: true}); !errors.Is(err, errClosed) {
		logError("tell the answer about a handoff", err)
	}
}
