package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
)

const (
	handoffPause    = 10 * time.Minute
	handoffPauseMax = 2 * time.Hour
	handoffDoubles  = 4

	percentSign = "%"
	percentMin  = 10
	percentMax  = 95
)

var (
	errHandoffRunning    = errors.New("stop the session's running turn before handing it off")
	errHandedOff         = errors.New("the session was already handed off")
	errReviewerHandoff   = errors.New("a gate reviewer can't be handed off: its verdict counts only from its own session")
	errCardHandoff       = errors.New("this session of a card is closed: the card goes on without it")
	errHandoffSubagents  = errors.New("the session's background subagents still work: hand it off when they finish")
	errHandoffUnfinished = errors.New("the handoff is not finished: the messages are saved, try it again")
	errHandoffOnlyModel  = errors.New("invalid_params: name the agent that has the model or the effort")
	errHandoffHeirGone   = errors.New("the new session was not saved, so this one goes on: hand it off again")
	errRestrictedHandoff = errors.New("this session can't be handed off: it was started with limits that a new session would not have")
)

// handoffRule says how full the context of a session gets before it hands itself off. The zero rule is "no choice yet".
type handoffRule struct {
	Tokens  int
	Percent int
	Never   bool
}

func parseHandoffLimit(value string) (handoffRule, bool) {
	if value == handoffOwn {
		return handoffRule{}, true
	}
	if value == handoffNever {
		return handoffRule{Never: true}, true
	}
	if text, ok := strings.CutSuffix(value, percentSign); ok {
		n, err := strconv.Atoi(text)
		return handoffRule{Percent: n}, err == nil && n >= percentMin && n <= percentMax
	}
	n, err := strconv.Atoi(strings.TrimSuffix(value, "k"))
	if err != nil || !strings.HasSuffix(value, "k") || !slices.Contains(handoffLimits, n*1000) {
		return handoffRule{}, false
	}
	return handoffRule{Tokens: n * 1000}, true
}

// of is the rule for the sessions of one agent. The agent has its own rule while the user made no choice. A number of tokens
// never goes over the percent of the window that the agent needs free.
func (r handoffRule) of(ag agent.Agent) handoffRule {
	own := handoffRule{Tokens: handoffLimit}
	if e, ok := ag.(agent.ContextEnd); ok {
		own.Tokens, own.Percent = e.ContextEnd()
	}
	switch {
	case r == handoffRule{}:
		return own
	case r.Tokens > 0:
		r.Percent = own.Percent
	}
	return r
}

// at is the number of tokens that ends a context of this size. Zero says that the rule can't tell, so nothing happens: no agent
// told the size of its window, or the user picked Never.
func (r handoffRule) at(window int) int {
	if r.Never {
		return 0
	}
	part := window * r.Percent / 100
	switch {
	case part <= 0:
		return r.Tokens
	case r.Tokens == 0:
		return part
	}
	return min(r.Tokens, part)
}

// words name the rule as the user knows it: the part that ends a context of this size first.
func (r handoffRule) words(window int) string {
	switch {
	case r.Never:
		return handoffNever
	case r.Tokens > 0 && r.at(window) == r.Tokens:
		return kTokens(r.Tokens)
	}
	return strconv.Itoa(r.Percent) + percentSign
}

func (r record) handingOff() bool {
	return r.Handing != "" && r.HandoffTo == ""
}

// handing marks the session before anything else changes: a start of the plugin finds the mark and finishes or undoes the handoff.
func (h *handoffSection) handing(heir, request string, asks []string) {
	h.Handing, h.HandoffRequest, h.HandingAsks, h.stuck = heir, cmp.Or(request, heir), asks, false
	h.dropHandoffAsk()
}

func (h *handoffSection) handed(done bool) {
	h.Handing, h.HandingAsks, h.stuck = "", nil, false
	if done {
		h.HandoffNotes = ""
	}
}

func (h *handoffSection) failed(now time.Time) {
	h.HandoffFails++
	h.HandoffFailedAt = now.UTC()
}

func (h handoffSection) pausedUntil() time.Time {
	if h.HandoffFails == 0 {
		return time.Time{}
	}
	return h.HandoffFailedAt.Add(min(handoffPause<<min(h.HandoffFails-1, handoffDoubles), handoffPauseMax))
}

func workingSubagents(subs map[string]*subagent) int {
	n := 0
	for _, sub := range subs {
		if sub.working() {
			n++
		}
	}
	return n
}

// againWay is what a call to hand off does with a session that has a handoff already.
type againWay int

const (
	handFirst  againWay = iota // no handoff: start one
	handFinish                 // the same one is on its way: finish it
	handDone                   // the same one is done: give its session
)

// handedAgain finds a repeat by its request. A call with no request and no choice finishes a handoff that stopped half way, since
// that is what its button is for.
func handedAgain(rec record, args handoffArgs) (againWay, error) {
	same := args.Request != "" && args.Request == rec.HandoffRequest
	switch {
	case rec.HandoffTo != "" && same:
		return handDone, nil
	case rec.HandoffTo != "":
		return handFirst, errHandedOff
	case rec.handingOff() && (same || rec.stuck && !args.chosen()):
		return handFinish, nil
	case rec.handingOff():
		return handFirst, errHandoffUnfinished
	}
	return handFirst, nil
}

// refusalCodes name for a client why handoffRefused said no. An error with no code is special to the kind of the session.
var refusalCodes = map[error]string{errHandoffRunning: "running", errHandedOff: "handedOff", errHandoffUnfinished: "notFinished", errCardHandoff: "closed"}

func handoffRefusal(rec record) agentsapi.Refusal {
	err := handoffRefused(rec)
	if err == nil {
		return agentsapi.Refusal{}
	}
	return agentsapi.Refusal{Code: cmp.Or(refusalCodes[err], "special"), Text: upperFirst(err.Error())}
}

func handoffRefused(rec record) error {
	switch {
	case rec.Night != "":
		return errNightHandoff
	case rec.isAside():
		return errAsideHandoff
	case gone(rec):
		return errors.New(goneText(rec))
	case rec.cardTalk() != nil:
		return errCardTalkHandoff
	case rec.discusses():
		return errDiscussHandoff
	case rec.GateFor != nil:
		return errReviewerHandoff
	case rec.restricted():
		return errRestrictedHandoff
	case rec.handingOff():
		return errHandoffUnfinished
	case turnActive(rec):
		return errHandoffRunning
	case rec.HandoffTo != "":
		return errHandedOff
	case rec.Card != nil && rec.closed():
		return errCardHandoff
	}
	return nil
}

func handoffLoses(rec record, queued, subagents int) bool {
	return subagents > 0 || rec.Held != nil || len(rec.Calls) > 0 || len(rec.AskDocs) > 0 || rec.askKeepsOpen(false) || rec.LimitWait != nil || queued > 0 || rec.asksOwner() ||
		rec.Card != nil && rec.Asks || len(rec.LandReviews) > 0 || len(rec.HubAsks) > 0 || rec.OpenCount > 0 || len(rec.Returned) > 0 || len(rec.Unsure) > 0
}

// receiver is what the handoff knows of the agent that goes on.
type receiver struct {
	ID    string
	Label string
	State runtime.State
	// SignedOut says that the agent told so when it was last asked, with no session that waits for a sign-in.
	SignedOut bool
	Gated     error // why the gates of the repo do not let it run
	Spent     bool  // a window of its quota is used up
	Window    string
	Resets    string
}

// under adds what is left of the quota that holds the model.
func (r receiver) under(quotas []agentsapi.Quota, account, model string, now time.Time) receiver {
	quota, _ := limits.Refused(quotas, r.ID, account, nonEmpty(model))
	r.Spent = limits.Spent(quota)
	if at := limits.ResetOf(quota, now); !at.IsZero() {
		r.Resets = limitClock(at, now)
	}
	r.Window = spentWindow(quota, now)
	return r
}

// spentWindow names the used-up window that opens last. It is empty when none is used up.
func spentWindow(q agentsapi.Quota, now time.Time) string {
	at, out := limits.ResetOf(q, now), ""
	for _, w := range q.Windows {
		if w.Near() == agentsapi.LevelExhausted && (out == "" || w.ResetsAt.Equal(at)) {
			out = w.Label
		}
	}
	return out
}

func errSignedOut(label string) error {
	return fmt.Errorf("%s is not signed in: start a session with %s and sign in there, then hand off", label, label)
}

// receives is the only rule of who may take a session over. A used-up quota is a warning: the next session waits for it.
func receives(r receiver) (warning string, err error) {
	switch r.State {
	case runtime.StateNoNode:
		return "", fmt.Errorf("%s needs Node.js: install it in Settings › Agents", r.Label)
	case runtime.StateAbsent, runtime.StateInstallFailed:
		return "", fmt.Errorf("%s is not installed: install it in Settings › Agents", r.Label)
	case runtime.StateInstalling:
		return "", fmt.Errorf("%s is installing: hand off when it is ready", r.Label)
	case runtime.StateSignIn, runtime.StateSignInFailed, runtime.StateSigningIn:
		return "", fmt.Errorf("%s needs you to sign in: open Settings › Agents", r.Label)
	}
	if r.SignedOut {
		return "", errSignedOut(r.Label)
	}
	if r.Gated != nil {
		return "", r.Gated
	}
	if !r.Spent {
		return "", nil
	}
	if r.Resets == "" {
		return r.Label + "’s limit is used up. The new session waits for it.", nil
	}
	return r.Label + "’s limit is used up. The new session waits until " + r.Resets + ".", nil
}

// heirAgent is the agent of the next session with the settings it starts with.
type heirAgent struct {
	ID, Model, Effort string
	Mode              string // the first turn waits for it; empty: the mode that a new session of the agent gets
}

// agentTo picks the agent that goes on. Another agent has other models, so what the old session had picked does not go with it.
func agentTo(rec record, args handoffArgs, model, effort string) (heirAgent, error) {
	current := agentOf(rec).ID()
	switch {
	case args.Agent == "" && (args.Model != "" || args.Effort != ""):
		return heirAgent{}, errHandoffOnlyModel
	case args.Agent == "" || args.Agent == current:
		// A new session would take the mode of its parent or of the folder, and either can be wider than the one of this session.
		return heirAgent{ID: rec.Agent, Model: cmp.Or(args.Model, model), Effort: cmp.Or(args.Effort, effort), Mode: cmp.Or(rec.Mode, rec.FirstMode)}, nil
	}
	return heirAgent{ID: args.Agent, Model: args.Model, Effort: args.Effort}, nil
}

// onlyMode is the mode without which a new thread of the session does not start, with the reason when the agent does not offer it.
// It is empty when the session can start in another one. For the next session of a handoff it is the freedom of the one before.
func (r record) onlyMode(modes *harness.ModeState) (mode string, missing error) {
	switch {
	case r.quiet():
		return r.pinnedMode(), errQuietAgent
	case r.HandoffFrom != "" && r.FirstMode != "" && !staysNarrow(agentOf(r), modes, r.FirstMode):
		return r.FirstMode, fmt.Errorf("the session does not start: the agent does not offer the mode %q of the session before", r.FirstMode)
	}
	return "", nil
}

// staysNarrow says that the agent does not offer the mode, as with another model, and starts in one with no more freedom. An agent with no modes has nothing to set.
func staysNarrow(ag agent.Agent, modes *harness.ModeState, mode string) bool {
	if modes == nil {
		// It works in one way only.
		return true
	}
	if slices.ContainsFunc(modes.AvailableModes, func(m harness.Mode) bool { return m.ID == mode }) {
		return false
	}
	now := agent.BreadthOf(ag, modes.CurrentModeID)
	return now != 0 && now <= agent.BreadthOf(ag, mode)
}

func heirOf(old record, chain string, to heirAgent) record {
	var next record
	next.Workspace, next.Worktree, next.RepoPath, next.Agent = old.Workspace, old.Worktree, old.RepoPath, to.ID
	next.StartModel, next.StartEffort, next.FirstMode = to.Model, to.Effort, to.Mode
	next.Title, next.TitleSet, next.TitleAsks = old.Title, old.TitleSet, old.TitleAsks

	if old.ClientStart != nil && old.ClientStart.From != "" {
		next.ClientStart = &startIdentity{From: old.ClientStart.From, Title: old.ClientStart.Title}
	}
	next.HandoffFrom, next.Chain = old.ID, chain
	next.ParentSession, next.StartedBy, next.StartedByPerson = old.ParentSession, old.StartedBy, old.StartedByPerson
	next.Root, next.Fork = cmp.Or(old.Root, old.ID), old.Fork
	next.Run, next.CronJob, next.Trigger, next.Job = old.Run, old.CronJob, old.Trigger, old.Job
	next.Card, next.CardLand = old.Card, old.CardLand
	next.Exp, next.Prompts, next.PromptArms = old.Exp, old.Prompts, old.PromptArms

	if to.ID != old.Agent && old.Exp != nil {
		// The arm is a model of the agent before.
		next.Exp = &expTag{Kind: old.Exp.Kind, KindBy: old.Exp.KindBy, Size: old.Exp.Size}
	}

	next.Finish, next.Handoff, next.Notify = old.Finish, old.Handoff, old.Notify
	next.AFK, next.AFKBy, next.AfkConnected = old.AFK, old.AFKBy, slices.Clone(old.AfkConnected)

	next.AskDeclined = slices.Clone(old.AskDeclined)

	next.Bases = slices.Clone(old.Bases)
	next.GateSince, next.GateAt = old.GateSince, old.GateAt

	next.Task, next.ConnectRequests = old.Task, old.ConnectRequests
	next.HubSeen, next.HubPrior, next.HubMissed = maps.Clone(old.HubSeen), hubPriorOf(old), slices.Clone(old.HubMissed)
	return next
}

// apartHeirs takes out the sessions of handoffs that stopped before the old one named them. They are no sessions yet: the handoff
// finishes them. One that no handoff waits for never began, and its old session goes on.
func apartHeirs(recs []record) (live, orphans []record) {
	byID := make(map[string]*record, len(recs))
	for i := range recs {
		byID[recs[i].ID] = &recs[i]
	}
	for _, rec := range recs {
		old := byID[rec.HandoffFrom]
		switch {
		case old == nil || old.HandoffTo == rec.ID:
			live = append(live, rec)
		case old.handingOff() && old.Handing == rec.ID:
		case rec.Turns == 0 && rec.AgentSessionID == "" && rec.Status == statusIdle && hasPrompt(rec.Queue, briefID(rec.ID)):
			orphans = append(orphans, rec)
		default:
			live = append(live, rec)
		}
	}
	return live, orphans
}
