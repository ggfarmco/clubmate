package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

const (
	sessionLookupTimeout = 3 * time.Second
	execCallTimeout      = 5 * time.Second
	worktreeWait         = 2 * time.Minute
	setupPause           = time.Second
	lockPause            = 100 * time.Millisecond
	gitBusyPause         = 500 * time.Millisecond
	diffTimeout          = 20 * time.Second
	changedTimeout       = 5 * time.Second
	measureTimeout       = 5 * time.Second
	measureFiles         = 200
	generatedHeader      = `^[^[:alnum:]]{0,8}Code generated .* DO NOT EDIT`
	putResultTimeout     = 10 * time.Second
	resultTimeout        = 45 * time.Second
	resultTTL            = 30 * time.Second
	gitWaitDelay         = 2 * time.Second
	verdictsRead         = 100
	modelsTTL            = 30 * time.Second
	patchLines           = 2000
	patchBytes           = 4 << 20

	execPrefix       = "exec/local/"
	execLimitPrefix  = "execlimit/"
	execLimitOf      = "execlimitof/"
	originPrefix     = "origin/"
	resultKey        = "result/"
	diffKey          = "diff:"
	factoryHome      = "factory"
	threadBlock      = "[Clubmate factory thread]"
	landText         = "[Clubmate factory] The final gate passed: run git_test, then git_land into %s."
	entryElicitation = "elicitation"
	entryAgent       = "agent"
	pendingQuestion  = "question"
	turnAsk          = "turn"
	statusError      = "error"
	acceptAction     = "accept"

	statusRunning   = "running"
	statusWaiting   = "waiting"
	statusIdle      = "idle"
	statusDone      = "done"
	gateReviewing   = "reviewing"
	gatePointLand   = "land"
	landRefusedText = "the session ended its turn without landing"
	landClosedText  = "the session closed before it landed"
	wordsFolderGone = "its folder %s is gone; run git worktree prune, then try again"
	landRefuseGrace = 45 * time.Second
	idleAfter       = 45 * time.Second
	replayTimeout   = 30 * time.Second
	topicGitLanded  = "git.landed"
	pluginSource    = "plugin:"
	closeRetryAfter = 30 * time.Second
	rowRetry        = 30 * time.Second
	rowRetryMax     = 5 * time.Minute
	maxHandoffs     = 64

	agentReady        = "ready"
	agentSignIn       = "sign in"
	agentSigningIn    = "signing in"
	agentSignInFailed = "failed"
	agentInstalling   = "installing"
	agentNotInstalled = "not installed"
)

var (
	errUnknownRun   = errors.New("unknown run")
	errCardSession  = errors.New("this session works on a card")
	errBaseGone     = errors.New("the branch is not on this Mac")
	errWorktreeGone = errors.New("its worktree is gone")
	errHandingOff   = errors.New("the session hands its work over to the next one now")
	errNoRepo       = errors.New("this workspace has no git repository")

	errStillSettingUp = errors.New("its folder is still being set up")
	errReadSlow       = errors.New("git did not answer in time")
	errManyFiles      = errors.New("it changes too many files")
	errNoQuestion     = errors.New("the session has no such question")
	errNeedsForm      = errors.New("one text can not answer this question; open its session in Agents and answer there")

	noSessionText = "unknown agent session"
)

var (
	spendChanges = []string{agentsapi.ChangeCreated, agentsapi.ChangeStatus, agentsapi.ChangeDeleted, agentsapi.ChangeUsage}
	agentStates  = map[string]string{
		agentSignIn:       runtimeSignIn,
		agentSignInFailed: runtimeSignIn,
		agentNotInstalled: runtimeInstall,
		agentInstalling:   runtimeReady,
		agentSigningIn:    runtimeReady,
	}
)

type sessionTitles interface {
	sessionTitle(ctx context.Context, ws, session string) string
}

type localHost interface {
	storage
	RunCommand(ctx context.Context, id, workspaceID string, args any, out any) error
	RunCommandFor(ctx context.Context, caller, id, workspaceID string, args any, out any) error
}

type gitRunner func(ctx context.Context, dir string, args ...string) ([]byte, error)

type runRecord struct {
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Card      string `json:"card"`
	Runtime   string `json:"runtime,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Handed says that Runtime, Model and Effort are those of the session that the run was handed to.
	Handed  bool `json:"handed,omitempty"`
	Started bool `json:"started,omitempty"`
	Gone    bool `json:"gone,omitempty"`
	Ended   bool `json:"ended,omitempty"`
	Landing bool `json:"landing,omitempty"`
	Busy    bool `json:"busy,omitempty"`

	Talk      bool      `json:"talk,omitempty"`
	TalkState string    `json:"talkState,omitempty"`
	TalkSince time.Time `json:"talkSince,omitzero"`
}

type runState struct {
	runRecord
	asking string
	quiet  bool
	heard  bool
	read   bool
	limit  *runtimeLimit
	queued string
	ended  time.Time
	doc    *agentsapi.AskWait
	idle   time.Time
	told   bool
	live   liveLine
	rests  bool
	people string

	turn     int
	retrying bool
	reading  bool
	pause    time.Duration
}

type runtimeLimit struct {
	Until  time.Time         `json:"until"`
	Limit  agentsapi.Limit   `json:"limit"`
	Since  time.Time         `json:"since,omitzero"`
	Served *agentsapi.Served `json:"served,omitempty"`
}

type cardRecord struct {
	Workspace string `json:"workspace,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Branch    string `json:"branch"`
	Worktree  string `json:"worktree"`
	Base      string `json:"base,omitempty"`
}

type resultEntry struct {
	at   time.Time
	said *StepResult
}

type modelsEntry struct {
	at       time.Time
	runtimes []RuntimeInfo
}

type localExecutor struct {
	h           localHost
	now         func() time.Time
	git         gitRunner
	refuseGrace time.Duration
	idleGrace   time.Duration
	onLine      func(ws, card, run string, gone bool)
	closeRetry  time.Duration
	rowRetry    time.Duration

	mu         sync.Mutex
	runs       map[string]*runState
	bySession  map[string]string
	cards      map[string]cardRecord
	diffs      map[string]DiffStat
	sessions   map[string]CardSession
	results    map[string]resultEntry
	bases      map[string]string
	refreshing map[string]bool
	reading    map[string]bool
	again      map[string]bool
	models     map[string]modelsEntry
	// limits is by runtimeLimit.key, accounts by runtime.
	limits       map[string]runtimeLimit
	accounts     map[string]string
	accountsSeen int
	locks        sync.Map

	modelsMu sync.Mutex

	queueMu sync.Mutex
	queue   []ExecEvent
	wake    chan struct{}
	out     chan ExecEvent
	stop    chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

var _ Executor = (*localExecutor)(nil)

func newLocalExecutor(h localHost, now func() time.Time) *localExecutor {
	e := &localExecutor{
		h:           h,
		now:         now,
		git:         runGit,
		refuseGrace: landRefuseGrace,
		idleGrace:   idleAfter,
		closeRetry:  closeRetryAfter,
		rowRetry:    rowRetry,
		runs:        map[string]*runState{},
		bySession:   map[string]string{},
		cards:       map[string]cardRecord{},
		diffs:       map[string]DiffStat{},
		sessions:    map[string]CardSession{},
		results:     map[string]resultEntry{},
		bases:       map[string]string{},
		refreshing:  map[string]bool{},
		reading:     map[string]bool{},
		again:       map[string]bool{},
		models:      map[string]modelsEntry{},
		limits:      map[string]runtimeLimit{},
		wake:        make(chan struct{}, 1),
		out:         make(chan ExecEvent),
		stop:        make(chan struct{}),
	}
	e.ctx, e.cancel = context.WithCancel(ownContext("the sessions of the cards run without a person"))
	e.wg.Add(1)
	go e.pump()
	return e
}

func (e *localExecutor) load(ctx context.Context) error {
	if err := e.loadLimits(ctx); err != nil {
		return err
	}
	keys, err := e.h.StorageList(ctx, execPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		parts := strings.Split(strings.TrimPrefix(key, execPrefix), "/")
		switch {
		case len(parts) == 3 && parts[1] == "run":
			var rec runRecord
			if ok, err := e.h.StorageGet(ctx, key, &rec); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			rec.Workspace = parts[0]
			e.addRun(parts[2], rec)
		case len(parts) == 2:
			var rec cardRecord
			if ok, err := e.h.StorageGet(ctx, key, &rec); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			rec.Workspace = parts[0]
			e.mu.Lock()
			e.cards[parts[1]] = rec
			e.mu.Unlock()
		}
	}
	return nil
}

func (e *localExecutor) loadLimits(ctx context.Context) error {
	keys, err := e.h.StorageList(ctx, execLimitPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var until time.Time
		if ok, err := e.h.StorageGet(ctx, key, &until); err != nil || !ok {
			if err != nil {
				return err
			}
			continue
		}
		name := strings.TrimPrefix(key, execLimitPrefix)
		var known runtimeLimit
		if ok, err := e.h.StorageGet(ctx, execLimitOf+name, &known); err != nil {
			return err
		} else if !ok || !known.Until.Equal(until) {
			runtime, quota, _ := strings.Cut(name, "/")
			known = runtimeLimit{Until: until, Limit: agentsapi.Limit{Runtime: runtime, LimitOf: agentsapi.LimitOf{Quota: quota}}}
		}
		e.mu.Lock()
		e.limits[name] = known
		e.mu.Unlock()
	}
	return nil
}

func (e *localExecutor) close() {
	e.cancel()
	close(e.stop)
	e.wg.Wait()
}

func (e *localExecutor) Events() <-chan ExecEvent {
	return e.out
}

func (e *localExecutor) StartStep(ctx context.Context, s StepStart) (Run, error) {
	if s.Run == "" || s.Workspace == "" || s.Card == "" && s.Title == "" {
		return Run{}, errors.New("invalid_params: a step needs a run, a workspace and a card or a title")
	}
	runtime := cmp.Or(s.Runtime, legacyRuntime)
	worktree, err := e.worktreeFor(ctx, s)
	if err != nil {
		return Run{}, err
	}
	rec := runRecord{Workspace: s.Workspace, Session: sessionOf(s.Run), Card: s.Card, Runtime: runtime}
	if s.Talk != nil {
		rec.Talk, rec.TalkState, rec.TalkSince = true, agentsapi.TalkWorking, e.now()
	}
	e.addRun(s.Run, rec)
	if known, _ := e.recordOf(s.Run); known.Session != rec.Session {
		return Run{ID: s.Run, Where: whereLocal}, nil
	}
	if err := e.h.StorageSet(ctx, execRunKey(s.Workspace, s.Run), rec); err != nil {
		return Run{}, err
	}
	ref := s.Ref
	ref.ID, ref.Step = s.Card, s.Step
	args := map[string]any{
		"session":    rec.Session,
		"prompt":     s.Prompt,
		"title":      cmp.Or(s.Title, stepTitle(ref)),
		"agent":      runtime,
		"background": true,
	}
	switch {
	case s.Talk != nil:
		args["discuss"] = map[string]any{"card": s.Talk}
	case s.Card != "":
		args["card"] = ref
	}
	for k, v := range map[string]string{"model": s.Model, "effort": s.Effort, "kind": s.Kind, "size": s.Size, "worktree": worktree, "handoff": s.Handoff} {
		if v != "" {
			args[k] = v
		}
	}
	if err := e.call(ctx, cmdid.AgentsNew, s.Workspace, args, nil); err != nil {
		return Run{}, fmt.Errorf("start the session: %w", err)
	}
	rec = e.update(s.Run, func(st *runState) { st.Started = true })
	if err := e.h.StorageSet(ctx, execRunKey(s.Workspace, s.Run), rec); err != nil {
		return Run{}, err
	}
	e.emit(ExecEvent{Kind: execStarted, Workspace: s.Workspace, Card: s.Card, Run: s.Run})
	return Run{ID: s.Run, Where: whereLocal}, nil
}

func (e *localExecutor) Deliver(ctx context.Context, d Delivery) error {
	if !d.Wake {
		return nil
	}
	rec, ok := e.recordOf(d.Run)
	if !ok {
		return errUnknownRun
	}
	args := map[string]string{"session": rec.Session, "text": threadBlock + "\n" + d.Text}
	if d.Key != "" {
		args["key"] = d.Key
	}
	return e.call(ctx, cmdid.AgentsPrompt, rec.Workspace, args, nil)
}

func (e *localExecutor) Reopen(ctx context.Context, run string) error {
	lock := e.lock("run:" + run)
	lock.Lock()
	defer lock.Unlock()
	rec, ok := e.recordOf(run)
	if !ok || rec.Gone {
		return errUnknownRun
	}
	row, at, err := e.current(ctx, run)
	switch {
	case err != nil:
		return fmt.Errorf("read the session: %w", err)
	case at == followWait:
		return errHandingOff
	case row.ID == "":
		return errUnknownRun
	}
	if row.Closed() {
		if err := e.call(ctx, cmdid.AgentsResume, rec.Workspace, map[string]string{"session": row.ID}, nil); err != nil {
			return err
		}
	}
	rec = e.update(run, func(st *runState) { st.Ended = false })
	if err := e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec); err != nil {
		return fmt.Errorf("save run: %w", err)
	}
	return nil
}

const (
	askedPerson = "the person who was asked answers"
	readsRun    = "read the session of a run"
	closesRun   = "close the session of a run that is over"
	findsRepo   = "find the repo of a card"
	readsModels = "read the models of a step"
)

func (e *localExecutor) Answer(ctx context.Context, run, request string, reply Reply) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return errUnknownRun
	}
	if request == "" {
		return e.call(byRole(ctx, askedPerson), cmdid.AgentsAnswer, rec.Workspace, map[string]string{"session": rec.Session, "text": reply.Text}, nil)
	}
	answers := reply.Fields
	if len(answers) == 0 {
		q, err := e.question(ctx, rec, request)
		if err != nil {
			return err
		}
		if answers, err = q.textAnswers(reply.Text); err != nil {
			return err
		}
	}
	args := map[string]any{"session": rec.Session, "request": request, "action": acceptAction, "answers": answers}
	return e.call(byRole(ctx, askedPerson), cmdid.AgentsElicitation, rec.Workspace, args, nil)
}

func (e *localExecutor) AnswerOf(ctx context.Context, ws, ref string) (agentsapi.Asked, error) {
	var args agentsapi.AskedArgs
	if err := json.Unmarshal([]byte(ref), &args); err != nil {
		return agentsapi.Asked{}, fmt.Errorf("the reference of a question: %w", err)
	}
	var out agentsapi.Asked
	err := e.call(ctx, cmdid.AgentsAsked, ws, args, &out)
	return out, err
}

func (e *localExecutor) question(ctx context.Context, rec runRecord, request string) (*Question, error) {
	var reply struct {
		Entries  []transcriptEntry `json:"entries"`
		Prefills []cardPrefill     `json:"prefills"`
	}
	args := map[string]any{"session": rec.Session, "last": true, "slim": true, "compact": true}
	if err := e.callWithin(byRole(ctx, readsRun), sessionLookupTimeout, cmdid.AgentsTranscript, rec.Workspace, args, &reply); err != nil {
		return nil, fmt.Errorf("read the question: %w", err)
	}
	for _, en := range slices.Backward(reply.Entries) {
		switch {
		case request != "" && en.Kind == entryElicitation && en.ID == request && en.Elicitation != nil:
			return en.Elicitation.question().prefill(request, reply.Prefills), nil
		case request == "" && en.Kind == entryAgent && strings.TrimSpace(en.Text) != "":
			return &Question{Text: en.Text}, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errNoQuestion, request)
}

func (e *localExecutor) Land(ctx context.Context, run, into, more string) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return errUnknownRun
	}
	text := sections(fmt.Sprintf(landText, into), more)
	if err := e.call(ctx, cmdid.AgentsPrompt, rec.Workspace, map[string]any{"session": rec.Session, "text": text, "cardLand": true}, nil); err != nil {
		return err
	}
	rec = e.update(run, func(st *runState) { st.Landing, st.Busy, st.queued = true, false, "" })
	return e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec)
}

func (e *localExecutor) Stop(ctx context.Context, run string) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return nil
	}
	session := rec.Session
	for range maxHandoffs {
		err := e.call(byRole(ctx, closesRun), cmdid.AgentsClose, rec.Workspace, map[string]string{"session": session}, nil)
		if err != nil && !strings.Contains(err.Error(), noSessionText) {
			return err
		}
		row, found, err := e.row(ctx, rec.Workspace, session)
		if err != nil {
			return fmt.Errorf("read the session: %w", err)
		}
		switch followOf(row, found) {
		case followWait:
			return errHandingOff
		case followNext:
			session = row.HandoffTo
		default:
			return nil
		}
	}
	return errHandingOff
}

func (e *localExecutor) row(ctx context.Context, ws, session string) (agentsapi.Session, bool, error) {
	var rows []agentsapi.Session
	if err := e.callWithin(byRole(ctx, readsRun), sessionLookupTimeout, cmdid.AgentsSessions, ws, map[string]string{"session": session}, &rows); err != nil {
		return agentsapi.Session{}, false, err
	}
	i := slices.IndexFunc(rows, func(r agentsapi.Session) bool { return r.ID == session })
	if i < 0 {
		return agentsapi.Session{}, false, nil
	}
	return rows[i], true, nil
}

func (e *localExecutor) current(ctx context.Context, run string) (agentsapi.Session, following, error) {
	for range maxHandoffs {
		rec, _ := e.recordOf(run)
		row, found, err := e.row(ctx, rec.Workspace, rec.Session)
		if err != nil {
			return agentsapi.Session{}, followWait, err
		}
		at := followOf(row, found)
		switch {
		case at != followNext:
			return row, at, nil
		case rec.Ended && row.Closed():
			return row, followEnd, nil
		case rec.Ended:
			return row, followStay, nil
		}
		if err := e.goesTo(ctx, run, row); err != nil {
			return agentsapi.Session{}, followWait, err
		}
	}
	return agentsapi.Session{}, followWait, errHandingOff
}

func (e *localExecutor) goesTo(ctx context.Context, run string, from agentsapi.Session) error {
	rec, _ := e.recordOf(run)
	old, next := rec.Session, from.HandoffTo
	row, found, err := e.row(ctx, rec.Workspace, next)
	if err != nil {
		return fmt.Errorf("read the next session: %w", err)
	}
	if !found && from.Handing != "" {
		// The old session names it a moment before it is in the list.
		return errHandingOff
	}
	if rec.Session, rec.Handed = next, found; found {
		rec.Runtime, rec.Model, rec.Effort = cmp.Or(row.Agent, legacyRuntime), row.StartModel, row.StartEffort
	}
	if err := e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec); err != nil {
		return fmt.Errorf("save run: %w", err)
	}
	e.moveLine(run, func(liveLine) liveLine { return liveLine{} })
	e.mu.Lock()
	st := e.runs[run]
	st.Session, st.Handed, st.Runtime, st.Model, st.Effort = rec.Session, rec.Handed, rec.Runtime, rec.Model, rec.Effort
	// The limit stays in limits: it holds the model of the old session, which nobody waits for any more.
	st.limit = nil
	st.turn, st.quiet, st.read, st.queued, st.ended, st.retrying = 0, false, false, "", time.Time{}, false
	st.idle, st.told = time.Time{}, false
	if e.bySession[old] == run {
		delete(e.bySession, old)
	}
	e.bySession[next] = run
	e.mu.Unlock()
	e.emit(ExecEvent{Kind: execHanded, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	e.sessionLater(rec.Workspace, rec.Card)
	return nil
}

func (e *localExecutor) RunsOn(run string) (runsOn, bool) {
	rec, ok := e.recordOf(run)
	return runsOn{Session: rec.Session, Runtime: rec.Runtime, Model: rec.Model, Effort: rec.Effort, Handed: rec.Handed}, ok
}

func (e *localExecutor) HandsOver(ctx context.Context, run string) (bool, error) {
	lock := e.lock("run:" + run)
	lock.Lock()
	defer lock.Unlock()
	if _, ok := e.recordOf(run); !ok {
		return false, nil
	}
	_, at, err := e.current(ctx, run)
	if errors.Is(err, errHandingOff) {
		err = nil
	}
	return at == followWait, err
}

func (e *localExecutor) readAgain(run string) {
	var wait time.Duration
	e.update(run, func(st *runState) {
		if st.reading || st.Ended {
			return
		}
		st.reading = true
		st.pause = min(max(2*st.pause, e.rowRetry), rowRetryMax)
		wait = st.pause
	})
	if wait == 0 {
		return
	}
	e.after(wait, func() {
		rec := e.update(run, func(st *runState) { st.reading = false })
		if !rec.Ended {
			e.refresh(e.ctx, rec.Session)
		}
	})
}

func (e *localExecutor) CloseDone(ctx context.Context, run string) (bool, error) {
	rec, ok := e.recordOf(run)
	if !ok {
		return true, nil
	}
	var reply agentsapi.CloseReply
	err := e.call(byRole(ctx, closesRun), cmdid.AgentsClose, rec.Workspace, agentsapi.CloseArgs{Session: rec.Session, IfDone: true}, &reply)
	if err != nil && strings.Contains(err.Error(), noSessionText) {
		return true, nil
	}
	if reply.Closed {
		return true, err
	}
	var again bool
	e.update(run, func(st *runState) {
		again, st.retrying = !st.retrying, true
		st.asking, st.read = "", false
	})
	if again {
		e.after(e.closeRetry, func() {
			e.update(run, func(st *runState) { st.retrying = false })
			e.refresh(e.ctx, rec.Session)
		})
	}
	return false, err
}

func (e *localExecutor) Turn(run string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st, ok := e.runs[run]; ok {
		return st.turn
	}
	return 0
}

func (e *localExecutor) TurnOver(ctx context.Context, run string) (bool, error) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Started {
		return true, nil
	}
	if rec.Ended {
		e.Tell(ctx, run)
		return false, nil
	}
	row, at, err := e.current(ctx, run)
	switch {
	case err != nil:
		return false, err
	case at == followWait:
		return false, nil
	case at == followEnd || row.ID == "" || row.Closed():
		e.Tell(ctx, run)
		return false, nil
	}
	limited := row.LimitWait != nil && row.LimitWait.At.After(e.now())
	return (turnEnded(row) || row.Status == statusError) && len(row.Pending) == 0 && row.AskWait == nil && !limited, nil
}

func (e *localExecutor) CardSession(card string) (CardSession, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.sessions[card]
	return s, ok
}

func (e *localExecutor) RunsOf(card string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for run, st := range e.runs {
		if st.Card == card && !st.Gone {
			out = append(out, run)
		}
	}
	slices.Sort(out)
	return out
}

func (e *localExecutor) sessionLater(ws, card string) {
	if card == "" {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.oneAtATime("session:"+card, func() { e.readSession(ws, card) })
	}()
}

func (e *localExecutor) readSession(ws, card string) {
	var rows []agentsapi.Session
	if err := e.callWithin(e.ctx, sessionLookupTimeout, cmdid.AgentsSessions, ws, map[string]string{"card": card}, &rows); err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the sessions of card %s: %v\n", card, err)
		return
	}
	next, ok := cardSessionOf(rows)
	e.mu.Lock()
	next.Run = e.bySession[next.Session]
	prev := e.sessions[card]
	if ok {
		e.sessions[card] = next
	} else {
		delete(e.sessions, card)
	}
	e.mu.Unlock()
	if next != prev {
		e.emit(ExecEvent{Kind: execSession, Workspace: ws, Card: card})
	}
}

func cardSessionOf(rows []agentsapi.Session) (CardSession, bool) {
	i := slices.IndexFunc(rows, func(r agentsapi.Session) bool { return r.CardShown })
	if i < 0 {
		return CardSession{}, false
	}
	row := rows[i]
	out := CardSession{Session: row.ID, Status: row.Status, Needs: row.NeedsYou, More: -1}
	for _, r := range rows {
		if r.Status != agentsapi.StatusClosed {
			out.More++
		}
	}
	if row.NeedsYouSince != nil {
		out.Since = row.NeedsYouSince.UTC()
	}
	if row.PendingSummary != nil {
		out.Kind, out.Text, out.Subject = row.PendingSummary.Kind, row.PendingSummary.Text, row.PendingSummary.Subject
	}
	if row.Failure != nil {
		out.Failure = row.Failure.Line
	}
	if row.LimitWait != nil {
		out.Limit = row.LimitWait.At.UTC()
	}
	return out, true
}

func (e *localExecutor) TranscriptLink(run string) (Link, bool) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Started || rec.Gone {
		return Link{}, false
	}
	return Link{
		Session: rec.Session,
		Mac:     sdui.Action{Do: sdui.DoEvent, Action: actionRevealSession, Value: run},
		Phone:   sdui.Action{Do: sdui.DoEvent, Action: actionOpenSession, Value: run},
	}, true
}

func (e *localExecutor) OpenSession(ctx context.Context, run string, phone bool) (any, error) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Started || rec.Gone {
		return nil, errUnknownRun
	}
	if phone {
		return map[string]any{"open": map[string]string{"session": rec.Session}}, nil
	}
	return nil, e.call(ctx, cmdid.AgentsReveal, rec.Workspace, map[string]string{"session": rec.Session}, nil)
}

func (e *localExecutor) OpenTimes(ctx context.Context, ws, session string, phone bool) (any, error) {
	if phone {
		return map[string]any{"open": map[string]string{"section": cmdid.AgentsTimes, "page": timesPage + session}}, nil
	}
	return nil, e.call(ctx, cmdid.AgentsTimesOpen, ws, map[string]string{"session": session}, nil)
}

func (e *localExecutor) RunOf(session string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	run, ok := e.bySession[session]
	return run, ok
}

func (e *localExecutor) RunFor(ctx context.Context, ws, session string) (string, bool, error) {
	if run, ok := e.RunOf(session); ok {
		return run, true, nil
	}
	ctx, cancel := context.WithTimeout(ctx, sessionLookupTimeout)
	defer cancel()
	from := session
	for range maxHandoffs {
		row, found, err := e.row(ctx, ws, from)
		if err != nil {
			return "", false, fmt.Errorf("read session %s: %w", from, err)
		}
		if !found || row.HandoffFrom == "" {
			return "", false, nil
		}
		from = row.HandoffFrom
		if _, ok := e.RunOf(from); !ok {
			continue
		}
		_, err = e.follow(ctx, from)
		if run, ok := e.RunOf(session); ok {
			return run, true, nil
		}
		return "", false, err
	}
	return "", false, nil
}

func (e *localExecutor) Works(session, card string) bool {
	run, ok := e.RunOf(session)
	rec, _ := e.recordOf(run)
	return ok && rec.Card == card && !rec.Talk
}

func (e *localExecutor) Talk(run string) (TalkNow, bool) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Talk {
		return TalkNow{}, false
	}
	return TalkNow{Session: rec.Session, State: rec.TalkState, Since: rec.TalkSince, Started: rec.Started, Ended: rec.Ended}, true
}

func (e *localExecutor) SetTalk(ctx context.Context, run string, d agentsapi.CardDiscussion) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return errUnknownRun
	}
	return e.call(ctx, cmdid.AgentsDiscussionSet, rec.Workspace, map[string]any{"session": rec.Session, "card": d}, nil)
}

func (e *localExecutor) talkEvents(ctx context.Context, run string, row agentsapi.Session) {
	state, moved := talkState(row, e.now()), false
	rec := e.update(run, func(st *runState) {
		if moved = st.TalkState != state; moved {
			st.TalkState, st.TalkSince = state, e.now()
		}
	})
	if moved {
		e.saveRun(ctx, run, rec)
		e.emit(ExecEvent{Kind: execTalk, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
	e.limitEvents(ctx, run, row)
}

func (e *localExecutor) Worktree(card string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rec, ok := e.cards[card]
	return rec.Worktree, ok && rec.Worktree != ""
}

func (e *localExecutor) Capacity(runtime, model string) CapacityState {
	e.mu.Lock()
	defer e.mu.Unlock()
	last := e.limitLocked(runtime, model)
	if last == nil {
		return CapacityState{Free: true}
	}
	shown := last.Limit.Shown()
	return CapacityState{LimitUntil: &last.Until, Limit: &shown}
}

// limitLocked is the limit that holds the model longest.
func (e *localExecutor) limitLocked(runtime, model string) *runtimeLimit {
	model = runModel(model, e.defaultModelLocked(runtime))
	account := e.accounts[runtime]
	var last *runtimeLimit
	for _, l := range e.limitsLocked(runtime) {
		if l.holds(model, account) && (last == nil || l.Until.After(last.Until)) {
			last = &l
		}
	}
	return last
}

// limitsLocked are the limits of the runtime that are not over: the stored ones and those of the sessions that wait.
func (e *localExecutor) limitsLocked(runtime string) []runtimeLimit {
	now := e.now()
	var out []runtimeLimit
	for _, l := range e.limits {
		if l.Limit.Runtime == runtime && l.Until.After(now) && !l.over() {
			out = append(out, l)
		}
	}
	for _, st := range e.runs {
		if st.Runtime != runtime || st.Ended || st.limit == nil || !st.limit.Until.After(now) || st.limit.endedBy(e.limits[st.limit.key()].Served) {
			continue
		}
		out = append(out, *st.limit)
	}
	return out
}

// defaultModelLocked is the model that a run with no model of its own starts on, empty when nobody has said it yet.
func (e *localExecutor) defaultModelLocked(runtime string) string {
	var last modelsEntry
	model := ""
	for _, m := range e.models {
		if i := slices.IndexFunc(m.runtimes, func(r RuntimeInfo) bool { return r.Name == runtime && r.Default != "" }); i >= 0 && m.at.After(last.at) {
			last, model = m, m.runtimes[i].Default
		}
	}
	return model
}

func (e *localExecutor) Branches(ctx context.Context, ws, repo string) (BranchList, error) {
	repo, err := e.repoOf(ctx, ws, repo)
	if err != nil {
		return BranchList{}, err
	}
	local, remote, err := gitrepo.RecentBranches(ctx, repo)
	if err != nil {
		return BranchList{}, fmt.Errorf("list the branches: %w", err)
	}
	list := BranchList{Local: local}
	for _, name := range remote {
		if short, ok := strings.CutPrefix(name, originPrefix); ok {
			list.Origin = append(list.Origin, short)
		}
	}
	return list, nil
}

func (e *localExecutor) repoOf(ctx context.Context, ws, repo string) (string, error) {
	if repo != "" {
		return repo, nil
	}
	rows, err := e.worktrees(ctx, ws)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", errNoRepo
	}
	return rows[0].Repo, nil
}

func (e *localExecutor) worktrees(ctx context.Context, ws string) ([]worktreeRow, error) {
	var rows []worktreeRow
	if err := e.callGit(byRole(ctx, findsRepo), cmdid.GitWorktrees, ws, struct{}{}, &rows); err != nil {
		return nil, fmt.Errorf("list worktrees: %w", err)
	}
	return rows, nil
}

func (e *localExecutor) Diff(ctx context.Context, card, base string) (DiffStat, error) {
	e.mu.Lock()
	e.bases[card] = base
	stat, ok := e.diffs[card]
	ok = ok && stat.base == base
	rec, known := e.cards[card]
	e.mu.Unlock()
	if !known || rec.Worktree == "" {
		return DiffStat{}, errWorktreeGone
	}
	if ok {
		check, cancel := context.WithTimeout(ctx, diffTimeout)
		defer cancel()
		pair, err := e.diffPair(check, rec.Worktree, base)
		if err == nil && stat.samePair(pair) {
			return stat, nil
		}

	}
	e.diffLater(card)
	if stat.failed && ok {
		return DiffStat{}, errChangesUnavailable
	}
	return DiffStat{}, ErrNotReady
}

func (e *localExecutor) ReadDiff(ctx context.Context, card, base string) (DiffStat, error) {
	e.mu.Lock()
	e.bases[card] = base
	e.mu.Unlock()
	read := make(chan struct{})
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer close(read)
		e.diffOnce(card)
	}()
	select {
	case <-read:
	case <-ctx.Done():
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if stat, ok := e.diffs[card]; ok && stat.base == base && !stat.failed && ctx.Err() == nil {
		return stat, nil
	}
	return DiffStat{}, ErrNotReady
}

func (e *localExecutor) Changed(ctx context.Context, card, base string) (string, []string, error) {
	e.mu.Lock()
	rec := e.cards[card]
	e.mu.Unlock()
	if rec.Worktree == "" || rec.Branch == "" {
		return "", nil, errWorktreeGone
	}
	if _, err := os.Stat(rec.Worktree); err != nil {
		return "", nil, errWorktreeGone
	}
	ctx, cancel := context.WithTimeout(ctx, changedTimeout)
	defer cancel()
	out, err := e.git(ctx, rec.Worktree, "rev-parse", "--verify", "refs/heads/"+rec.Branch)
	if err != nil {
		return "", nil, slowRead(ctx, err)
	}
	tip := strings.TrimSpace(string(out))
	if out, err = e.git(ctx, rec.Worktree, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--end-of-options", sinceBase(cmp.Or(base, rec.Base), tip)); err != nil {
		return "", nil, slowRead(ctx, err)
	}
	if len(out) >= patchBytes {
		return "", nil, errManyFiles
	}
	return tip, slices.DeleteFunc(strings.Split(string(out), "\x00"), func(name string) bool { return name == "" }), nil
}

func slowRead(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", errReadSlow, err)
	}
	return err
}

func (e *localExecutor) PutResult(ctx context.Context, run string, words ResultWords) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return errUnknownRun
	}
	args := struct {
		Session string `json:"session"`
		ResultWords
	}{rec.Session, words}
	err := e.callWithin(ctx, putResultTimeout, cmdid.AgentsResult, rec.Workspace, args, nil)
	if refused, ok := pluginsdk.PluginErrorOf(err); ok {
		return fmt.Errorf("%w: %s", ErrResultRefused, refused.Message)
	}
	if err == nil {
		e.resultLater(run)
	}
	return err
}

func (e *localExecutor) Result(_ context.Context, run string) (StepResult, error) {
	e.mu.Lock()
	entry := e.results[run]
	read := e.runs[run] != nil && !e.refreshing[resultKey+run] && e.now().Sub(entry.at) > resultTTL
	e.mu.Unlock()
	if read {
		e.resultLater(run)
	}
	if entry.said == nil {
		return StepResult{}, ErrNotReady
	}
	return *entry.said, nil
}

func (e *localExecutor) SetNeeds(ctx context.Context, ws string, needs []Need, noChat []string) error {
	entries := make([]agentsapi.NeedEntry, 0, len(needs))
	for _, n := range needs {
		entry := agentsapi.NeedEntry{ID: n.ID, To: n.To, Title: n.Title, Label: n.Label, Text: n.Text, Since: n.Since, Kind: n.Kind, FactoryRequest: n.Waits, Wait: n.Wait, Answered: n.Answered, Reply: n.Reply, Page: n.Page, Question: n.Question, Deadline: n.Deadline, DeadlineBy: n.DeadlineBy, Doc: n.Doc, Held: n.Held, Talk: n.Talk, Closing: n.Closing}
		if card := agentsapi.Card(n.Card); card.ID != "" {
			entry.Card = &card
		}
		if rec, ok := e.recordOf(n.Run); ok && !rec.Gone {
			entry.Session, entry.Request = rec.Session, n.Request
		}
		entries = append(entries, entry)
	}
	return e.call(ctx, cmdid.AgentsNeedsSet, ws, agentsapi.NeedsSet{Home: factoryHome, Entries: entries, NoChat: noChat}, nil)
}

func (e *localExecutor) Agents(ctx context.Context, ws string) (agentpick.Catalog, error) {
	return agentpick.Fetch(ctx, func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		var raw json.RawMessage
		err := e.call(ctx, agentpick.Command, ws, args, &raw)
		return raw, err
	}, "", "")
}

func (e *localExecutor) SetStops(ctx context.Context, ws string, stops []agentsapi.CardStop) error {
	return e.call(ctx, cmdid.AgentsStopsSet, ws, agentsapi.StopsSet{Stops: stops}, nil)
}

func (e *localExecutor) SetNews(ctx context.Context, ws string, news News) ([]agentsapi.NewsRead, error) {
	var out agentsapi.NewsSetResult
	set := agentsapi.NewsSet{Workspace: ws, Home: factoryHome, Entries: news.Entries, Notes: news.Notes, Stuck: news.Stuck, StuckPage: news.Page}
	err := e.call(ctx, cmdid.AgentsNewsSet, ws, set, &out)
	return out.Read, err
}

type modelsAgent struct {
	Agent   string        `json:"agent"`
	First   bool          `json:"isDefault"`
	Can     agentsapi.Can `json:"can"`
	State   string        `json:"state"`
	Word    string        `json:"word"`
	Blocked string        `json:"blocked"`
	Default string        `json:"default"`
	Models  []struct {
		Value string `json:"value"`
	} `json:"models"`
	Efforts []struct {
		Value string `json:"value"`
	} `json:"efforts"`
}

type modelsReply struct {
	Agents []modelsAgent `json:"agents"`
}

func (e *localExecutor) Runtimes(ctx context.Context, ws, repo string) []RuntimeInfo {
	key := ws + "\x00" + repo
	if infos, ok := e.cachedModels(key); ok {
		return infos
	}
	if !e.modelsMu.TryLock() {
		if infos, ok := e.staleModels(key); ok {
			return infos
		}
		e.modelsMu.Lock()
	}
	defer e.modelsMu.Unlock()
	if infos, ok := e.cachedModels(key); ok {
		return infos
	}
	args := map[string]string{}
	args["for"] = agentsapi.ModelsForJob
	if repo != "" {
		args["root"] = repo
	}
	var reply modelsReply
	if err := e.call(byRole(ctx, readsModels), cmdid.AgentsModels, ws, args, &reply); err != nil {
		fmt.Fprintf(os.Stderr, "factory: agent models: %v\n", err)
		return nil
	}
	infos := runtimesOf(reply)
	e.mu.Lock()
	e.models[key] = modelsEntry{at: e.now(), runtimes: infos}
	e.mu.Unlock()
	return slices.Clone(infos)
}

func (e *localExecutor) RuntimesNow(ws, repo string) ([]RuntimeInfo, bool) {
	key := ws + "\x00" + repo
	if infos, ok := e.cachedModels(key); ok {
		return infos, true
	}
	e.mu.Lock()
	reading := e.reading[key]
	e.reading[key] = true
	e.mu.Unlock()
	if !reading {
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.Runtimes(e.ctx, ws, repo)
			e.mu.Lock()
			delete(e.reading, key)
			e.mu.Unlock()
		}()
	}
	return e.staleModels(key)
}

type subscriber interface {
	Subscribe(ctx context.Context, pattern string, after int64) (string, error)
	ReadBus(ctx context.Context, pattern string, after, until int64) ([]contract.Event, error)
}

func (e *localExecutor) subscribe(ctx context.Context, s subscriber, after int64) error {
	for _, topic := range []string{agentsapi.TopicChanged, agentsapi.TopicTurn, agentsapi.TopicProgress, agentsapi.TopicLanded, topicGitLanded, agentsapi.TopicReady, agentsapi.TopicUsage, agentsapi.TopicSuccessor, agentsapi.TopicPluginAnswer, agentsapi.TopicPersonQuestion} {
		if _, err := s.Subscribe(ctx, topic, after); err != nil {
			return err
		}
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.readAccounts(e.ctx)
		e.replayLandings(e.ctx, s, after)
		e.resync(e.ctx)
	}()
	return nil
}

func fromOwner(ev contract.Event) bool {
	owner, _, _ := strings.Cut(ev.Topic, ".")
	return ev.Source == pluginSource+owner
}

func (e *localExecutor) busEvent(ctx context.Context, ev contract.Event) {
	if !fromOwner(ev) {
		return
	}
	switch ev.Topic {
	case agentsapi.TopicChanged:
		var c agentsapi.Changed
		if json.Unmarshal(ev.Payload, &c) != nil {
			return
		}
		if c.Kind == agentsapi.ChangeAway {
			e.emit(ExecEvent{Kind: execNewsRead, Workspace: c.Workspace})
			return
		}
		e.statusLine(c)
		e.refresh(ctx, c.Session)
	case agentsapi.TopicTurn:
		var t agentsapi.Turn
		if json.Unmarshal(ev.Payload, &t) == nil {
			e.served(ctx, t.Served)
			e.turnLine(t)
			e.refresh(ctx, t.Session)
			e.failed(ctx, t)
		}
	case agentsapi.TopicUsage:
		e.accountsMoved(ev.Payload)
	case agentsapi.TopicProgress:
		var p agentsapi.Progress
		if json.Unmarshal(ev.Payload, &p) == nil {
			e.heard(p)
		}
	case agentsapi.TopicLanded, topicGitLanded:
		if landing, ok := e.landingOf(ev); ok {
			e.landed(ctx, landing)
		}
	case agentsapi.TopicSuccessor:
		var s agentsapi.Successor
		if json.Unmarshal(ev.Payload, &s) == nil {
			e.refresh(ctx, s.Old)
		}
	case agentsapi.TopicPluginAnswer:
		var answer agentsapi.PluginAnswer
		if json.Unmarshal(ev.Payload, &answer) == nil {
			e.emit(ExecEvent{Kind: execAskAnswered, Workspace: answer.Workspace, Request: answer.Request})
		}
	case agentsapi.TopicPersonQuestion:
		var q agentsapi.Question
		if json.Unmarshal(ev.Payload, &q) == nil {
			e.personQuestion(q)
		}
	case agentsapi.TopicReady:
		e.emit(ExecEvent{Kind: execReady})
		e.readAccounts(ctx)
		e.resync(ctx)
	}
}

func (e *localExecutor) personQuestion(q agentsapi.Question) {
	ev := ExecEvent{Kind: execPerson, Workspace: q.Workspace, Card: q.About.Card, Questions: []agentsapi.Question{q}}
	if run, ok := e.RunOf(q.From.Session); ok {
		rec, _ := e.recordOf(run)
		ev.Card, ev.Run = cmp.Or(rec.Card, ev.Card), run
	}
	e.emit(ev)
}

func (e *localExecutor) heard(p agentsapi.Progress) {
	if p.Text == "" {
		return
	}
	run, ok := e.RunOf(p.Session)
	if !ok {
		return
	}
	phrase := livePhrase(p.Text)
	e.moveLine(run, func(l liveLine) liveLine { return l.heard(p.Turn, phrase) })
}

func (e *localExecutor) turnLine(t agentsapi.Turn) {
	run, ok := e.RunOf(t.Session)
	if !ok {
		return
	}
	e.moveLine(run, func(l liveLine) liveLine {
		switch t.Status {
		case statusWaiting:
			return l.waits(t.Turn)
		case statusRunning:
			return l.goesOn(t.Turn)
		}
		return l.ended(t.Turn)
	})
}

func (e *localExecutor) statusLine(c agentsapi.Changed) {
	run, ok := e.RunOf(c.Session)
	if !ok || c.Status == "" {
		return
	}
	e.moveLine(run, func(l liveLine) liveLine { return l.follows(c.Status == statusRunning) })
}

func (e *localExecutor) moveLine(run string, fn func(liveLine) liveLine) {
	var moved, gone bool
	rec := e.update(run, func(st *runState) {
		if st.Talk {
			return
		}
		next := fn(st.live)
		moved, gone = next.Text != st.live.Text, next.Text == ""
		st.live = next
	})
	if moved && e.onLine != nil {
		e.onLine(rec.Workspace, rec.Card, run, gone)
	}
}

func (e *localExecutor) lineOf(run string) liveLine {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.runs[run]
	if !ok {
		return liveLine{}
	}
	return st.live
}

func (e *localExecutor) LiveLine(run string) string {
	return e.lineOf(run).Text
}

func spendTouched(ev contract.Event) (ws string, all bool) {
	var at struct {
		Workspace string `json:"workspace"`
		Kind      string `json:"kind"`
	}
	switch ev.Topic {
	case agentsapi.TopicReady:
		return "", true
	case agentsapi.TopicTurn, agentsapi.TopicChanged:
		if json.Unmarshal(ev.Payload, &at) != nil {
			return "", false
		}
	}
	if ev.Topic == agentsapi.TopicTurn || slices.Contains(spendChanges, at.Kind) {
		return at.Workspace, false
	}
	return "", false
}

func fetchSpend(ctx context.Context, h hostCalls, ws string, have []agentsapi.SpendHave) (agentsapi.Spend, error) {
	var got agentsapi.Spend
	err := h.RunCommand(ctx, cmdid.AgentsSpend, ws, agentsapi.SpendArgs{Have: have}, &got)
	return got, err
}

func (e *localExecutor) landed(ctx context.Context, landing ExecEvent) {
	if landing.Run != "" {
		rec := e.update(landing.Run, func(st *runState) { st.Landing, st.Busy, st.queued = false, false, "" })
		e.saveRun(ctx, landing.Run, rec)
	}
	e.emit(landing)
	e.diffLater(landing.Card)
	e.renewResults(landing.Card)
}

func (e *localExecutor) landingOf(ev contract.Event) (ExecEvent, bool) {
	out := ExecEvent{Kind: execLanded, At: ev.Time}
	var session string
	switch ev.Topic {
	case agentsapi.TopicLanded:
		var l agentsapi.Landed
		if json.Unmarshal(ev.Payload, &l) != nil || l.Card == nil {
			return ExecEvent{}, false
		}
		out.Workspace, out.Card, out.Commit, session = l.Workspace, l.Card.ID, l.Commit, l.Session
	case topicGitLanded:
		var l gitapi.Landed
		if json.Unmarshal(ev.Payload, &l) != nil {
			return ExecEvent{}, false
		}
		card, ok := e.landedOnGit(l)
		if !ok {
			return ExecEvent{}, false
		}
		out.Workspace, out.Card, out.Commit, session = l.Workspace, card, l.Commit, l.Session
	}
	out.Run, _ = e.RunOf(session)
	return out, true
}

func (e *localExecutor) landedOnGit(l gitapi.Landed) (string, bool) {
	run, _ := e.RunOf(l.Session)
	rec, _ := e.recordOf(run)
	e.mu.Lock()
	var cards []string
	for card, c := range e.cards {
		if c.Workspace == l.Workspace && c.Branch == l.Branch && cmp.Or(c.Base, defaultBase) == l.Into && (c.Repo == "" || c.Repo == l.Repo) {
			cards = append(cards, card)
		}
	}
	e.mu.Unlock()
	switch {
	case len(cards) == 1:
		return cards[0], true
	case len(cards) > 1 && slices.Contains(cards, rec.Card):
		return rec.Card, true
	case len(cards) > 1:
		slices.Sort(cards)
		fmt.Fprintf(os.Stderr, "factory: %s landed as %s and no session tells which card it is: %s\n", l.Branch, l.Commit, strings.Join(cards, ", "))
	}
	return "", false
}

func (e *localExecutor) replayLandings(ctx context.Context, s subscriber, until int64) {
	ctx, cancel := context.WithTimeout(ctx, replayTimeout)
	defer cancel()
	last := map[string]ExecEvent{}
	for _, topic := range []string{agentsapi.TopicLanded, topicGitLanded} {
		events, err := s.ReadBus(ctx, topic, 0, until)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: read the stored %s: %v\n", topic, err)
			continue
		}
		for _, ev := range events {
			if !fromOwner(ev) {
				continue
			}
			if landing, ok := e.landingOf(ev); ok && !landing.At.Before(last[landing.Card].At) {
				last[landing.Card] = landing
			}
		}
	}
	for _, card := range slices.Sorted(maps.Keys(last)) {
		e.emit(last[card])
	}
}

func (e *localExecutor) Adopt(ctx context.Context, ws, session, runtime string) (string, error) {
	lock := e.lock("adopt:" + session)
	lock.Lock()
	defer lock.Unlock()
	run, ok, err := e.RunFor(ctx, ws, session)
	if err != nil {
		return "", fmt.Errorf("find the run of the session: %w", err)
	}
	if ok {
		rec, _ := e.recordOf(run)
		if rec.Card != "" {
			return "", fmt.Errorf("%w: %s", errCardSession, session)
		}
		if !rec.Ended && !rec.Gone {
			return run, nil
		}
	}
	run = id.New("fs")
	rec := runRecord{Workspace: ws, Session: session, Runtime: cmp.Or(runtime, legacyRuntime), Started: true}
	if err := e.h.StorageSet(ctx, execRunKey(ws, run), rec); err != nil {
		return "", fmt.Errorf("save run: %w", err)
	}
	e.addRun(run, rec)
	return run, nil
}

func (e *localExecutor) AskUser(ctx context.Context, ws string, ask agentsapi.PluginAskArgs) (agentsapi.PluginAskReply, error) {
	var reply agentsapi.PluginAskReply
	err := e.call(ctx, cmdid.AgentsPluginAsk, ws, ask, &reply)
	return reply, err
}

func (e *localExecutor) ForgetAsk(ctx context.Context, ws, session, request string) error {
	return e.call(ctx, cmdid.AgentsPluginAskWithdraw, ws, agentsapi.PluginAskWithdraw{Session: session, Request: request}, nil)
}

func (e *localExecutor) AskPerson(ctx context.Context, ws string, ask agentsapi.AskPerson) (agentsapi.Question, error) {
	var q agentsapi.Question
	err := e.call(ctx, cmdid.AgentsQuestionAsk, ws, ask, &q)
	return q, err
}

func (e *localExecutor) WithdrawQuestion(ctx context.Context, ws string, ref agentsapi.QuestionRef) (agentsapi.Question, error) {
	var q agentsapi.Question
	err := e.call(ctx, cmdid.AgentsQuestionWithdraw, ws, ref, &q)
	return q, err
}

// Rests says that the session of the run is between two turns: it goes on only when something is sent to it.
func (e *localExecutor) Rests(run string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	st := e.runs[run]
	return st != nil && st.rests
}

func (e *localExecutor) Prompt(ctx context.Context, ws, session, text string) error {
	return e.call(ctx, cmdid.AgentsPrompt, ws, map[string]string{"session": session, "text": promptBlock + "\n" + text}, nil)
}

func (e *localExecutor) resync(ctx context.Context) {
	e.mu.Lock()
	sessions := make([]string, 0, len(e.runs))
	for _, st := range e.runs {
		if st.Started && !st.Ended {
			sessions = append(sessions, st.Session)
		}
	}
	e.mu.Unlock()
	for _, s := range sessions {
		e.refresh(ctx, s)
	}
}

func (e *localExecutor) Tell(ctx context.Context, run string) {
	rec, ok := e.recordOf(run)
	if !ok || !rec.Started {
		return
	}
	event := func(kind string) {
		e.emit(ExecEvent{Kind: kind, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
	switch {
	case rec.Ended:
		event(execEnded)
		return
	case rec.Talk:
		e.refresh(ctx, rec.Session)
		event(execTalk)
		return
	}
	e.update(run, func(st *runState) {
		st.asking, st.read, st.limit, st.queued, st.idle, st.told = "", false, nil, "", time.Time{}, false
	})
	if !e.refresh(ctx, rec.Session) {
		return
	}
	var asks, limited bool
	e.update(run, func(st *runState) { asks, limited = st.asking != "", st.limit != nil })
	if !asks {
		event(execAnswered)
	}
	if !limited {
		event(execLimitOver)
	}
}

func turnEnded(r agentsapi.Session) bool {
	return r.Status == statusIdle || r.Status == statusDone
}

func gateWaits(r agentsapi.Session) bool {
	return r.Landing != nil && (r.Landing.Verdict == gateReviewing || r.Landing.Asking)
}

func (e *localExecutor) refresh(ctx context.Context, session string) (open bool) {
	open, err := e.follow(ctx, session)
	if err != nil && !errors.Is(err, errHandingOff) {
		fmt.Fprintf(os.Stderr, "factory: read session %s: %v\n", session, err)
	}
	return open
}

func (e *localExecutor) follow(ctx context.Context, session string) (open bool, err error) {
	run, ok := e.RunOf(session)
	if !ok {
		return false, nil
	}
	rec, _ := e.recordOf(run)
	e.sessionLater(rec.Workspace, rec.Card)
	lock := e.lock("run:" + run)
	lock.Lock()
	defer lock.Unlock()
	line := e.lineOf(run)
	row, at, err := e.current(ctx, run)
	if at == followWait {
		e.readAgain(run)
		return false, cmp.Or(err, errHandingOff)
	}
	rec = e.update(run, func(st *runState) { st.pause = 0 })
	if row.ID == "" {
		if rec.Started && !rec.Gone {
			e.end(ctx, run, true)
		}
		return false, nil
	}
	if turnEnded(row) || row.Closed() {
		e.renewResult(run)
	}
	if at == followEnd {
		if !rec.Ended {
			e.end(ctx, run, false)
		}
		return false, nil
	}
	if rec.Talk {
		e.talkEvents(ctx, run, row)
		return true, nil
	}
	e.update(run, func(st *runState) { st.turn = row.Turns })
	e.docEvent(run, row)
	works := row.Status == statusRunning && (row.LimitWait == nil || !row.LimitWait.At.After(e.now()))
	e.moveLine(run, func(l liveLine) liveLine {
		switch {
		case l != line:
			return l
		case works:
			return l.worksIn(row.Turns)
		}
		return l.waits(0)
	})
	e.peopleEvent(run, row)
	e.askEvents(ctx, run, row)
	e.limitEvents(ctx, run, row)
	e.landEvents(ctx, run, row)
	return true, nil
}

func (e *localExecutor) failed(ctx context.Context, t agentsapi.Turn) {
	if t.Status != statusError || t.Continues || t.Stopped {
		return
	}
	run, ok := e.RunOf(t.Session)
	if !ok && t.HandoffFrom != "" {
		var err error
		if run, ok, err = e.RunFor(ctx, t.Workspace, t.Session); err != nil {
			fmt.Fprintf(os.Stderr, "factory: find the run of session %s that failed: %v\n", t.Session, err)
		}
	}
	if !ok {
		return
	}
	rec, _ := e.recordOf(run)
	if rec.Ended {
		return
	}
	text := "the session failed"
	if row, _, err := e.row(ctx, rec.Workspace, t.Session); err == nil && row.Failure != nil && row.Failure.Line != "" {
		text = row.Failure.Line
	}
	e.emit(ExecEvent{Kind: execFailed, Workspace: rec.Workspace, Card: rec.Card, Run: run, Session: t.Session, Text: text})
}

func (e *localExecutor) end(ctx context.Context, run string, gone bool) {
	e.moveLine(run, func(l liveLine) liveLine { return l.waits(0) })
	var landing, doc bool
	rec := e.update(run, func(st *runState) {
		landing, doc = st.Landing, st.doc != nil
		st.doc = nil
		st.Ended, st.Gone, st.limit, st.asking, st.Landing, st.Busy = true, st.Gone || gone, nil, "", false, false
	})
	if err := e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save run %s: %v\n", run, err)
	}
	if landing {
		e.emit(ExecEvent{Kind: execFailed, Workspace: rec.Workspace, Card: rec.Card, Run: run, Text: landClosedText})
	}
	if doc {
		e.emit(ExecEvent{Kind: execDoc, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
	e.emit(ExecEvent{Kind: execEnded, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	e.diffLater(rec.Card)
}

func (e *localExecutor) askEvents(ctx context.Context, run string, row agentsapi.Session) {
	var key, request, text string
	var doc *agentsapi.AskWait
	switch {
	case row.PendingSummary != nil && row.PendingSummary.Kind == pendingQuestion:
		request = ""
		if len(row.Pending) > 0 {
			request = row.Pending[0]
		}
		key, text = cmp.Or(request, turnAsk), row.PendingSummary.Text
	case row.AskWait != nil && row.AskWait.State == agentsapi.AskWaitWriting:
		doc = row.AskWait
	case row.AskWait != nil:
		doc, request, text = row.AskWait, row.AskWait.Request, askWaitText(row)
		key = askDocKey(*doc, row)
	case row.Asks:
		key, text = turnAsk, row.Question
	}
	quiet := key == "" && row.Status == statusDone
	var prev string
	var read, told, heard bool
	rec := e.update(run, func(st *runState) {
		prev, st.asking = st.asking, key
		heard, st.heard = st.heard, st.heard || key != "" || row.Status == statusRunning
		told, st.quiet = st.quiet, quiet
		st.read = st.read && key == prev
		read = st.read
	})
	e.idleEvent(run, row, key != "")
	var form *Question
	if key != "" && !read && doc == nil {
		var err error
		if form, err = e.question(ctx, rec, request); err != nil {
			fmt.Fprintf(os.Stderr, "factory: the question of run %s: %v\n", run, err)
		} else {
			e.update(run, func(st *runState) { st.read = true })
		}
	}
	switch {
	case key != "" && (key != prev || form != nil):
		ev := ExecEvent{Kind: execAsks, Workspace: rec.Workspace, Card: rec.Card, Run: run, Request: request, Text: text, Form: form, Doc: doc, Turn: row.Turns}
		ev.Ref = refOf(ev, row)
		e.emit(ev)
	case key == "" && (prev != "" || doc != nil && !heard):
		e.emit(ExecEvent{Kind: execAnswered, Workspace: rec.Workspace, Card: rec.Card, Run: run, Doc: doc})
	case quiet && !told:
		e.emit(ExecEvent{Kind: execQuiet, Workspace: rec.Workspace, Card: rec.Card, Run: run, Turn: row.Turns})
	case key == "" && !heard && row.Status == statusRunning:
		e.emit(ExecEvent{Kind: execAskGone, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
}

// peopleEvent tells which people the session waits for. The card waits for them only between two turns, so a change of that is told too.
func (e *localExecutor) peopleEvent(run string, row agentsapi.Session) {
	ids, open := make([]string, 0, len(row.AskedPeople)), make([]agentsapi.Question, 0, len(row.AskedPeople))
	for _, p := range row.AskedPeople {
		ids = append(ids, p.Question)
		open = append(open, agentsapi.Question{Handle: p.Handle, Question: contract.Question{
			ID: p.Question, From: contract.QuestionFrom{Session: row.ID}, To: p.Person, Text: p.Text, State: agentsapi.QuestionOpen, At: p.Since,
		}})
	}
	slices.Sort(ids)
	now, rests, changed := strings.Join(ids, " "), turnEnded(row), false
	rec := e.update(run, func(st *runState) {
		changed = st.people != now || now != "" && st.rests != rests
		st.people, st.rests = now, rests
	})
	if changed {
		e.emit(ExecEvent{Kind: execPeople, Workspace: rec.Workspace, Card: rec.Card, Run: run, Questions: open})
	}
}

func (e *localExecutor) idleEvent(run string, row agentsapi.Session, asks bool) {
	var later, told bool
	grace := e.idleGrace
	rec := e.update(run, func(st *runState) {
		if row.Status != statusIdle || asks || !st.Started || st.Landing || st.limit != nil {
			st.idle, st.told = time.Time{}, false
			return
		}
		switch {
		case st.told:
		case st.idle.IsZero():
			st.idle, later = e.now(), true
		case e.now().Sub(st.idle) >= grace:
			st.told, told = true, true
		}
	})
	if later {
		e.refreshAfter(row.ID, grace)
	}
	if told {
		e.emit(ExecEvent{Kind: execIdle, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
}

func (e *localExecutor) saveRun(ctx context.Context, run string, rec runRecord) {
	if err := e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec); err != nil {
		fmt.Fprintf(os.Stderr, "factory: save run %s: %v\n", run, err)
	}
}

func (e *localExecutor) landEvents(ctx context.Context, run string, row agentsapi.Session) {
	key := ""
	if row.LandQueue != nil {
		key = strings.TrimSpace(row.LandQueue.State + " " + row.LandQueue.Why)
	}
	var landing, refused, dirty, later bool
	var prev string
	grace := e.refuseGrace
	rec := e.update(run, func(st *runState) {
		landing = st.Landing
		if !landing {
			return
		}
		prev, st.queued = st.queued, key
		ended := st.ended
		st.ended = time.Time{}
		switch {
		case row.Status == statusRunning:
			dirty, st.Busy = !st.Busy, true
		case !turnEnded(row) || !st.Busy || key != "" || gateWaits(row):
		case ended.IsZero():
			st.ended, later = e.now(), true
		case e.now().Sub(ended) < grace:
			st.ended = ended
		default:
			refused, dirty = true, true
			st.Landing, st.Busy = false, false
		}
	})
	if dirty {
		e.saveRun(ctx, run, rec)
	}
	if later {
		e.refreshAfter(row.ID, grace)
	}
	switch {
	case !landing:
	case refused:
		e.emit(ExecEvent{Kind: execLandRefused, Workspace: rec.Workspace, Card: rec.Card, Run: run, Text: landRefusedText})
	case key != "" && key != prev:
		e.emit(ExecEvent{Kind: execLandWaits, Workspace: rec.Workspace, Card: rec.Card, Run: run, Text: key})
	}
}

func (e *localExecutor) limitEvents(ctx context.Context, run string, row agentsapi.Session) {
	rec, _ := e.recordOf(run)
	runtime := cmp.Or(rec.Runtime, legacyRuntime)
	var next, prev *runtimeLimit
	if w := row.LimitWait; w != nil && w.At.After(e.now()) {
		next = &runtimeLimit{Until: w.At, Limit: agentsapi.Limit{Runtime: runtime, Name: w.Name, Reset: w.Reset, LimitOf: w.LimitOf}, Since: w.Since}
	}
	e.update(run, func(st *runState) { prev, st.limit = st.limit, next })
	switch {
	case next != nil && (prev == nil || !prev.same(*next)):
		if prev != nil && next.replaces(*prev) {
			e.dropLimit(ctx, *prev)
		}
		e.storeLimit(ctx, *next)
		shown := next.Limit.Shown()
		e.emit(ExecEvent{Kind: execLimit, Workspace: rec.Workspace, Card: rec.Card, Run: run, Session: row.ID, Until: &next.Until, Limit: &shown})
	case next == nil && prev != nil:
		e.dropLimit(ctx, *prev)
		e.emit(ExecEvent{Kind: execLimitOver, Workspace: rec.Workspace, Card: rec.Card, Run: run, Session: row.ID})
	}
}

func (e *localExecutor) limitLock(runtime string) *sync.Mutex { return e.lock("limit:" + runtime) }

func (e *localExecutor) storeLimit(ctx context.Context, next runtimeLimit) {
	lock := e.limitLock(next.Limit.Runtime)
	lock.Lock()
	defer lock.Unlock()
	key := next.key()
	e.mu.Lock()
	old, had := e.limits[key]
	if had && old.keeps(next) {
		e.mu.Unlock()
		return
	}
	next.Served = old.Served
	e.limits[key] = next
	e.mu.Unlock()
	e.saveLimit(ctx, key, &next)
}

func (e *localExecutor) dropLimit(ctx context.Context, gone runtimeLimit) {
	lock := e.limitLock(gone.Limit.Runtime)
	lock.Lock()
	defer lock.Unlock()
	key := gone.key()
	e.mu.Lock()
	old, had := e.limits[key]
	if !had || old.over() {
		e.mu.Unlock()
		return
	}
	delete(e.limits, key)
	e.mu.Unlock()
	e.saveLimit(ctx, key, nil)
}

func (e *localExecutor) served(ctx context.Context, by *agentsapi.Served) {
	if by == nil {
		return
	}
	lock := e.limitLock(by.Runtime)
	lock.Lock()
	defer lock.Unlock()
	ended := map[string]runtimeLimit{}
	e.mu.Lock()
	for _, l := range e.limitsLocked(by.Runtime) {
		if known, ok := ended[l.key()]; l.endedBy(by) && (!ok || l.Until.After(known.Until)) {
			l.Served = by
			ended[l.key()] = l
		}
	}
	maps.Copy(e.limits, ended)
	e.mu.Unlock()
	for key, l := range ended {
		e.saveLimit(ctx, key, &l)
	}
}

func (e *localExecutor) saveLimit(ctx context.Context, key string, next *runtimeLimit) {
	var err error
	if next == nil {
		err = errors.Join(e.h.StorageDelete(ctx, execLimitPrefix+key), e.h.StorageDelete(ctx, execLimitOf+key))
	} else {
		err = errors.Join(e.h.StorageSet(ctx, execLimitOf+key, *next), e.h.StorageSet(ctx, execLimitPrefix+key, next.Until))
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: save the limit of %s: %v\n", key, err)
	}
}

// readAccounts asks which account each runtime is signed in to. An event that came meanwhile is newer than the answer.
func (e *localExecutor) readAccounts(ctx context.Context) {
	e.mu.Lock()
	seen := e.accountsSeen
	e.mu.Unlock()
	var usage agentsapi.Usage
	if err := e.call(ctx, agentsapi.TopicUsage, "", nil, &usage); err != nil {
		fmt.Fprintf(os.Stderr, "factory: read the accounts of the agents: %v\n", err)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.accountsSeen == seen {
		e.accounts = usage.Accounts
	}
}

func (e *localExecutor) accountsMoved(raw json.RawMessage) {
	var usage agentsapi.Usage
	if json.Unmarshal(raw, &usage) != nil || usage.Accounts == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.accountsSeen++
	e.accounts = usage.Accounts
}

type worktreeRow struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Branch string `json:"branch"`

	SettingUp bool `json:"settingUp"`
}

type goneBase struct{ branch string }

func (g goneBase) Error() string {
	return fmt.Sprintf(whyNoBranch, g.branch)
}

func (g goneBase) Unwrap() error {
	return errBaseGone
}

type notOpened struct {
	branch string
	err    error
}

func (n notOpened) Error() string {
	return fmt.Sprintf(whyNotOpened, n.branch, n.err)
}

func (n notOpened) Unwrap() error {
	return n.err
}

type gitRefusal struct{ err error }

func (g gitRefusal) Error() string {
	return automation.ErrorWords(g.err.Error())
}

func (g gitRefusal) Unwrap() error {
	return g.err
}

func (e *localExecutor) worktreeFor(ctx context.Context, s StepStart) (string, error) {
	if s.Branch == "" {
		return s.Worktree, nil
	}
	lock := e.lock("card:" + s.Card)
	lock.Lock()
	defer lock.Unlock()
	if path, ok := e.Worktree(s.Card); ok {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
	}
	row, err := e.treeOf(ctx, s.Workspace, s.Repo, s.Branch)
	if err != nil {
		return "", err
	}
	path, repo := row.Path, row.Repo
	if path == "" {
		if path, repo, err = e.newWorktree(ctx, s); err != nil {
			return "", err
		}
	}
	rec := cardRecord{Workspace: s.Workspace, Repo: repo, Branch: s.Branch, Worktree: path, Base: s.Base}
	if s.Remote != "" {
		rec.Base = remoteOrigin + "/" + s.Remote
	}
	if err := e.h.StorageSet(ctx, execCardKey(s.Workspace, s.Card), rec); err != nil {
		return "", err
	}
	e.mu.Lock()
	e.cards[s.Card] = rec
	e.mu.Unlock()
	return path, nil
}

func (e *localExecutor) newWorktree(ctx context.Context, s StepStart) (string, string, error) {
	repo, err := e.repoOf(ctx, s.Workspace, s.Repo)
	if err != nil {
		return "", "", err
	}
	args := map[string]any{"repo": repo, "branch": s.Branch, "switch": false}
	switch {
	case s.Under.Card != "":
		if args["from"], err = e.treeAbove(ctx, s); err != nil {
			return "", "", fmt.Errorf("the branch of the card: %w", err)
		}
	case s.Remote != "":
		row, err := e.treeOf(ctx, s.Workspace, repo, cmp.Or(s.Base, s.Remote))
		if err != nil {
			return "", "", err
		}
		if args["from"] = row.Path; row.Path == "" {
			delete(args, "from")
			args["base"] = "local"
		}
	case s.Base != "":
		place, err := e.OpenBase(ctx, s.Workspace, repo, s.Base)
		if err != nil {
			return "", "", err
		}
		args["from"] = place.Path
	default:
		args["base"] = "local"
	}
	if s.Remote != "" {
		args["remote"] = s.Remote
	}
	path, err := e.changeWorktree(ctx, cmdid.GitWorktreeNew, s.Workspace, args)
	if err != nil {
		return "", "", fmt.Errorf("make the worktree: %w", err)
	}
	return path, repo, nil
}

func (e *localExecutor) treeAbove(ctx context.Context, s StepStart) (string, error) {
	row, err := e.treeOf(ctx, s.Workspace, s.Repo, s.Under.Branch)
	if err != nil || row.Path != "" {
		return row.Path, err
	}
	return e.worktreeFor(ctx, StepStart{Workspace: s.Workspace, Repo: s.Repo, Card: s.Under.Card, Branch: s.Under.Branch, Base: s.Under.Base, Remote: s.Under.Remote})
}

func (e *localExecutor) OpenBase(ctx context.Context, ws, repo, base string) (Place, error) {
	repo, err := e.repoOf(ctx, ws, repo)
	if err != nil {
		return Place{}, notOpened{branch: base, err: err}
	}
	unlock, err := e.lockWithin(ctx, "base:"+ws+"\x00"+repo+"\x00"+base)
	if err != nil {
		return Place{}, notOpened{branch: base, err: err}
	}
	defer unlock()
	row, err := e.treeOf(ctx, ws, repo, base)
	if err != nil {
		return Place{}, notOpened{branch: base, err: err}
	}
	place := Place{Branch: base, Path: row.Path, Docs: repo}
	if place.Path != "" {
		return place, nil
	}
	local, _, err := gitrepo.RecentBranches(ctx, repo)
	if err != nil {
		return Place{}, notOpened{branch: base, err: err}
	}
	if !slices.Contains(local, base) {
		return Place{}, goneBase{branch: base}
	}
	args := map[string]any{"repo": repo, "branch": base, "switch": false, "base": gitapi.BaseNone}
	if place.Path, err = e.changeWorktree(ctx, cmdid.GitWorktreeNew, ws, args); err != nil {
		return Place{}, notOpened{branch: base, err: err}
	}
	return place, nil
}

func (e *localExecutor) treeOf(ctx context.Context, ws, repo, branch string) (worktreeRow, error) {
	ctx, cancel := context.WithTimeout(ctx, worktreeWait)
	defer cancel()
	for {
		rows, err := e.worktrees(ctx, ws)
		if err != nil {
			return worktreeRow{}, err
		}
		i := slices.IndexFunc(rows, func(r worktreeRow) bool { return r.Branch == branch && (repo == "" || r.Repo == repo) })
		switch {
		case i < 0:
			return worktreeRow{}, nil
		case !rows[i].SettingUp:
			if _, err := os.Stat(rows[i].Path); errors.Is(err, fs.ErrNotExist) {
				return worktreeRow{}, fmt.Errorf(wordsFolderGone, rows[i].Path)
			}
			return rows[i], nil
		}
		if err := sleepIn(ctx, setupPause); err != nil {
			return worktreeRow{}, errStillSettingUp
		}
	}
}

func (e *localExecutor) lockWithin(ctx context.Context, key string) (func(), error) {
	lock := e.lock(key)
	for !lock.TryLock() {
		if err := sleepIn(ctx, lockPause); err != nil {
			return nil, errStillSettingUp
		}
	}
	return lock.Unlock, nil
}

func sleepIn(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (e *localExecutor) changeWorktree(ctx context.Context, id, ws string, args any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, worktreeWait)
	defer cancel()
	for {
		var op struct {
			ID string `json:"id"`
		}
		err := e.callGit(ctx, id, ws, args, &op)
		if err == nil {
			return e.awaitOp(ctx, ws, op.ID)
		}
		if !strings.Contains(err.Error(), gitrepo.ErrBusy.Error()) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", err
		case <-time.After(gitBusyPause):
		}
	}
}

func (e *localExecutor) awaitOp(ctx context.Context, ws, id string) (string, error) {
	for {
		var st struct {
			Done  bool   `json:"done"`
			Error string `json:"error"`
			Path  string `json:"path"`
			Kind  string `json:"kind"`
		}
		if err := e.callGit(ctx, cmdid.GitWorktreeOpStatus, ws, map[string]string{"id": id}, &st); err != nil {
			return "", err
		}
		switch {
		case st.Done && st.Kind == gitapi.GitOffline:
			return "", fmt.Errorf("%w: %s", errBaseOffline, st.Error)
		case st.Done && st.Error != "":
			return "", gitRefusal{errors.New(st.Error)}
		case st.Done:
			return st.Path, nil
		}
	}
}

func (e *localExecutor) RemoveWorktree(ctx context.Context, card string) error {
	e.mu.Lock()
	rec, ok := e.cards[card]
	e.mu.Unlock()
	if !ok {
		return nil
	}
	var rows []worktreeRow
	if err := e.callGit(ctx, cmdid.GitWorktrees, rec.Workspace, struct{}{}, &rows); err != nil {
		return fmt.Errorf("list worktrees: %w", err)
	}
	if !slices.ContainsFunc(rows, func(r worktreeRow) bool { return r.Path == rec.Worktree && r.Branch == rec.Branch }) {
		return nil
	}
	args := map[string]string{"path": rec.Worktree}
	if rec.Repo != "" {
		args["repo"] = rec.Repo
	}
	if _, err := e.changeWorktree(ctx, cmdid.GitWorktreeRemove, rec.Workspace, args); err != nil {
		return fmt.Errorf("%s: %w", rec.Worktree, err)
	}
	return nil
}

func (e *localExecutor) refreshAfter(session string, d time.Duration) {
	e.after(d, func() { e.refresh(e.ctx, session) })
}

func (e *localExecutor) after(d time.Duration, fn func()) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		select {
		case <-e.stop:
		case <-time.After(d):
			fn()
		}
	}()
}

func (e *localExecutor) diffLater(card string) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.oneAtATime(card, func() { e.diffOnce(card) })
	}()
}

func (e *localExecutor) Measure(ctx context.Context, card, commit string) (Measure, error) {
	e.mu.Lock()
	rec, ok := e.cards[card]
	e.mu.Unlock()
	if !ok || rec.Worktree == "" {
		return Measure{}, errors.New("the card has no worktree")
	}
	ctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()
	m := Measure{Tip: commit}
	span := []string{commit + "^", commit}
	if commit == "" {
		tip, err := e.git(ctx, rec.Worktree, "rev-parse", "HEAD")
		if err != nil {
			return Measure{}, err
		}
		m.Tip = strings.TrimSpace(string(tip))
		span = []string{sinceBase(rec.Base, m.Tip)}
	}
	raw, err := e.git(ctx, rec.Worktree, append([]string{"diff", "--numstat", "-z", "--no-renames", "--no-ext-diff", "--end-of-options"}, span...)...)
	if err != nil {
		return Measure{}, err
	}
	if len(raw) >= patchBytes {
		return Measure{}, errors.New("the diff has too many files")
	}
	added := map[string]int{}
	var code []string
	for row := range strings.SplitSeq(string(raw), "\x00") {
		cols := strings.SplitN(row, "\t", 3)
		if len(cols) != 3 {
			continue
		}
		m.Files = append(m.Files, cols[2])
		if n, err := strconv.Atoi(cols[0]); err == nil && n > 0 && codeFile(cols[2]) {
			added[cols[2]] = n
			code = append(code, cols[2])
		}
	}
	for some := range slices.Chunk(code, measureFiles) {
		args := append([]string{"--literal-pathspecs", "grep", "-lzE", generatedHeader, m.Tip, "--"}, some...)
		out, err := e.git(ctx, rec.Worktree, args...)
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return Measure{}, err
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			delete(added, strings.TrimPrefix(name, m.Tip+":"))
		}
	}
	for _, n := range added {
		m.Lines += n
	}
	return m, nil
}

func (e *localExecutor) resultLater(run string) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.oneAtATime(resultKey+run, func() { e.resultOnce(run) })
	}()
}

func (e *localExecutor) renewResult(run string) {
	e.mu.Lock()
	_, known := e.results[run]
	e.mu.Unlock()
	if known {
		e.resultLater(run)
	}
}

func (e *localExecutor) renewResults(card string) {
	e.mu.Lock()
	var runs []string
	for run := range e.results {
		if st := e.runs[run]; st != nil && st.Card == card {
			runs = append(runs, run)
		}
	}
	e.mu.Unlock()
	for _, run := range runs {
		e.resultLater(run)
	}
}

func (e *localExecutor) resultOnce(run string) {
	rec, ok := e.recordOf(run)
	if !ok {
		return
	}
	var reply struct {
		Result struct {
			Changed string   `json:"changed"`
			Check   []string `json:"check"`
			NotDone []string `json:"notDone"`
		} `json:"result"`
		Node *sdui.Node `json:"node"`
	}
	args := map[string]any{"session": rec.Session, "gate": true}
	if err := e.callWithin(e.ctx, resultTimeout, cmdid.AgentsResultGet, rec.Workspace, args, &reply); err != nil {
		fmt.Fprintf(os.Stderr, "factory: result of run %s: %v\n", run, err)
		return
	}
	entry := resultEntry{at: e.now()}
	if reply.Result.Changed != "" {
		entry.said = &StepResult{Changed: reply.Result.Changed, Check: reply.Result.Check, NotDone: reply.Result.NotDone, Shots: shotsIn(reply.Node)}
	}
	e.mu.Lock()
	same := reflect.DeepEqual(e.results[run].said, entry.said)
	e.results[run] = entry
	e.mu.Unlock()
	if !same {
		e.emit(ExecEvent{Kind: execResult, Workspace: rec.Workspace, Card: rec.Card, Run: run})
	}
}

// shotsIn are the screenshots in the page of a result, drawn by Agents, which keeps the files.
func shotsIn(n *sdui.Node) []sdui.Node {
	if n == nil {
		return nil
	}
	if n.Type == "shots" {
		return []sdui.Node{*n}
	}
	var out []sdui.Node
	for i := range n.Children {
		out = append(out, shotsIn(&n.Children[i])...)
	}
	return out
}

func (e *localExecutor) oneAtATime(key string, read func()) {
	e.mu.Lock()
	if e.refreshing[key] {
		e.again[key] = true
		e.mu.Unlock()
		return
	}
	e.refreshing[key] = true
	e.mu.Unlock()
	for {
		read()
		e.mu.Lock()
		again := e.again[key]
		delete(e.again, key)
		if !again {
			delete(e.refreshing, key)
		}
		e.mu.Unlock()
		if !again {
			return
		}
	}
}

func (e *localExecutor) diffOnce(card string) {
	one := e.lock(diffKey + card)
	one.Lock()
	defer one.Unlock()
	e.mu.Lock()
	rec, ok := e.cards[card]
	cached := e.diffs[card]
	base := cmp.Or(e.bases[card], rec.Base, defaultBase)
	e.mu.Unlock()
	if !ok || rec.Worktree == "" {
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, diffTimeout)
	defer cancel()
	stat, err := e.diffPair(ctx, rec.Worktree, base)
	if err == nil && cached.samePair(stat) {
		return
	}
	if err == nil {
		err = e.fillDiff(ctx, rec.Worktree, &stat)
	}
	if err == nil {
		again, check := e.diffPair(ctx, rec.Worktree, base)
		if check != nil || !stat.samePair(again) {
			e.mu.Lock()
			delete(e.diffs, card)
			e.mu.Unlock()
			e.emit(ExecEvent{Kind: execDiff, Workspace: rec.Workspace, Card: card})
			return
		}
	}
	if err != nil {
		stat = DiffStat{base: base, failed: true}
	}
	e.mu.Lock()
	if e.cards[card] != rec || cmp.Or(e.bases[card], rec.Base, defaultBase) != base || stat.failed && cached.failed && cached.base == base {
		e.mu.Unlock()
		return
	}
	e.diffs[card] = stat
	e.mu.Unlock()
	e.emit(ExecEvent{Kind: execDiff, Workspace: rec.Workspace, Card: card})
	if err == nil {
		e.renewResults(card)
	}
}

func (e *localExecutor) diffPair(ctx context.Context, dir, base string) (DiffStat, error) {
	raw, err := e.git(ctx, dir, "rev-parse", "--revs-only", "--end-of-options", baseRef(base)+"^{commit}", "HEAD^{commit}")
	if err != nil {
		return DiffStat{}, err
	}
	refs := strings.Fields(string(raw))
	if len(refs) != 2 {
		return DiffStat{}, errChangesUnavailable
	}
	return DiffStat{base: base, ResolvedBase: refs[0], Tip: refs[1]}, nil
}

func (d DiffStat) samePair(other DiffStat) bool {
	return d.base == other.base && d.Tip != "" && d.ResolvedBase != "" && d.Tip == other.Tip && d.ResolvedBase == other.ResolvedBase
}

func (e *localExecutor) fillDiff(ctx context.Context, dir string, d *DiffStat) error {
	span := d.ResolvedBase + "..." + d.Tip
	list, err := e.diffFiles(ctx, dir, span)
	if err != nil {
		return err
	}
	d.List, d.Files, d.Added, d.Removed = list, list.Files, list.Added, list.Removed
	return e.fillPatch(ctx, dir, d)
}

// FileDiff is the patch of one file of the change that d names. A late file of a large change has its own limit then.
func (e *localExecutor) FileDiff(ctx context.Context, card string, d DiffStat, f dossier.FileRow) (DiffStat, error) {
	e.mu.Lock()
	rec := e.cards[card]
	e.mu.Unlock()
	if rec.Worktree == "" {
		return DiffStat{}, errWorktreeGone
	}
	ctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	paths := []string{f.Path}
	if f.Old != "" {
		paths = append(paths, f.Old)
	}
	one := DiffStat{ResolvedBase: d.ResolvedBase, Tip: d.Tip, Files: 1, Added: f.Added, Removed: f.Removed}
	err := e.fillPatch(ctx, rec.Worktree, &one, paths...)
	return one, err
}

func (e *localExecutor) fillPatch(ctx context.Context, dir string, d *DiffStat, paths ...string) error {
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", d.ResolvedBase + "..." + d.Tip, "--"}
	patch, err := e.git(ctx, dir, append(args, paths...)...)
	if err != nil {
		return err
	}
	d.Truncated = len(patch) > patchBytes || bytes.Count(bytes.TrimSuffix(patch, []byte("\n")), []byte("\n")) >= patchLines
	d.Patch = firstLines(string(patch[:min(len(patch), patchBytes)]), patchLines)
	return nil
}

func (e *localExecutor) diffFiles(ctx context.Context, dir string, span ...string) (dossier.FileList, error) {
	raw, err := e.git(ctx, dir, append([]string{"diff", "--raw", "--numstat", "-z", "--no-ext-diff", "--no-textconv", "--end-of-options"}, span...)...)
	if err != nil {
		return dossier.FileList{}, err
	}
	if len(raw) > patchBytes {
		return dossier.FileList{}, errors.New("the diff has too many files")
	}
	return dossier.ParseFiles(raw)
}

// CommitFiles reads a landing from its two ends with one diff, so a file that several of its commits changed is one row.
func (e *localExecutor) CommitFiles(ctx context.Context, at PRPlace, span dossier.Span) (dossier.FileList, error) {
	dir, err := e.dirOf(ctx, at)
	if err != nil {
		return dossier.FileList{}, err
	}
	list, err := e.diffFiles(ctx, dir, fmt.Sprintf("%s~%d", span.Commit, span.Back), span.Commit)
	list.Span = span
	return list, err
}

func sinceBase(base, tip string) string {
	return baseRef(base) + "..." + tip
}

func baseRef(base string) string {
	if name, ok := strings.CutPrefix(base, originPrefix); ok {
		return "refs/remotes/" + originPrefix + name
	}
	return "refs/heads/" + cmp.Or(base, defaultBase)
}

func (e *localExecutor) sessionTitle(ctx context.Context, ws, session string) string {
	row, _, err := e.row(ctx, ws, session)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: title of session %s: %v\n", session, err)
	}
	return strings.TrimSpace(row.Title)
}

func (e *localExecutor) call(ctx context.Context, id, ws string, args, out any) error {
	return e.callWithin(ctx, execCallTimeout, id, ws, args, out)
}

func (e *localExecutor) callGit(ctx context.Context, id, ws string, args, out any) error {
	if err := e.call(ctx, id, ws, args, out); err != nil {
		return gitRefusal{err}
	}
	return nil
}

func (e *localExecutor) callWithin(ctx context.Context, d time.Duration, id, ws string, args, out any) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return e.h.RunCommand(ctx, id, ws, args, out)
}

func (e *localExecutor) Findings(ctx context.Context, ws string, runs []string) ([]dayretro.Finding, error) {
	owner := make(map[string]string, len(runs))
	for _, run := range runs {
		owner[sessionOf(run)] = run
	}
	var list struct {
		Gates []struct {
			ID    string `json:"id"`
			Point string `json:"point"`
		} `json:"gates"`
	}
	if err := e.callWithin(ctx, execCallTimeout, cmdid.AgentsGates, ws, struct{}{}, &list); err != nil {
		return nil, fmt.Errorf("the gates: %w", err)
	}
	var out []dayretro.Finding
	for _, g := range list.Gates {
		if cmp.Or(g.Point, gatePointLand) != gatePointLand {
			continue
		}
		var got struct {
			Verdicts []struct {
				landgate.Verdict
				Lander string `json:"lander"`
			} `json:"verdicts"`
		}
		if err := e.callWithin(ctx, execCallTimeout, cmdid.AgentsGateVerdicts, ws, map[string]any{"id": g.ID, "limit": verdictsRead}, &got); err != nil {
			return nil, fmt.Errorf("the verdicts of the gate %s: %w", g.ID, err)
		}
		for _, v := range got.Verdicts {
			run, ok := owner[v.Lander]
			if later, known := e.RunOf(v.Lander); !ok && known && slices.Contains(runs, later) {
				run, ok = later, true
			}
			if ok {
				v.Gate = g.ID
				out = append(out, dayretro.Finding{Run: run, At: v.At, Verdict: new(v.Verdict)})
			}
		}
	}
	return out, nil
}

func (e *localExecutor) lock(key string) *sync.Mutex {
	l, _ := e.locks.LoadOrStore(key, &sync.Mutex{})
	return l.(*sync.Mutex)
}

func (e *localExecutor) addRun(run string, rec runRecord) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st, ok := e.runs[run]; ok {
		st.Runtime = cmp.Or(rec.Runtime, st.Runtime)
		return
	}
	e.runs[run] = &runState{runRecord: rec}
	if last, ok := e.runs[e.bySession[rec.Session]]; !ok || last.Ended || last.Gone {
		e.bySession[rec.Session] = run
	}
}

func (e *localExecutor) update(run string, fn func(*runState)) runRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.runs[run]
	if !ok {
		return runRecord{}
	}
	fn(st)
	return st.runRecord
}

func (e *localExecutor) recordOf(run string) (runRecord, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.runs[run]
	if !ok {
		return runRecord{}, false
	}
	return st.runRecord, true
}

func (e *localExecutor) cachedModels(key string) ([]RuntimeInfo, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, ok := e.models[key]
	if !ok || e.now().Sub(m.at) > modelsTTL {
		return nil, false
	}
	return slices.Clone(m.runtimes), true
}

func (e *localExecutor) staleModels(key string) ([]RuntimeInfo, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, ok := e.models[key]
	return slices.Clone(m.runtimes), ok
}

func (e *localExecutor) emit(ev ExecEvent) {
	if rec, _ := e.recordOf(ev.Run); rec.Talk {
		var ok bool
		if ev, ok = ev.ofTalk(); !ok {
			return
		}
	}
	if ev.At.IsZero() {
		ev.At = e.now()
	}
	e.queueMu.Lock()
	e.queue = append(e.queue, ev)
	e.queueMu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *localExecutor) pump() {
	defer e.wg.Done()
	for {
		ev, ok := e.next()
		if !ok {
			return
		}
		select {
		case e.out <- ev:
		case <-e.stop:
			return
		}
	}
}

func (e *localExecutor) next() (ExecEvent, bool) {
	for {
		e.queueMu.Lock()
		if len(e.queue) > 0 {
			ev := e.queue[0]
			e.queue = e.queue[1:]
			e.queueMu.Unlock()
			return ev, true
		}
		e.queueMu.Unlock()
		select {
		case <-e.wake:
		case <-e.stop:
			return ExecEvent{}, false
		}
	}
}

func runtimesOf(reply modelsReply) []RuntimeInfo {
	infos := make([]RuntimeInfo, 0, len(reply.Agents))
	for _, a := range reply.Agents {
		info := RuntimeInfo{Name: a.Agent, Usable: true, State: runtimeReady, Default: a.Default, First: a.First, Refused: a.Can.Actions}
		for _, m := range a.Models {
			info.Models = append(info.Models, m.Value)
		}
		for _, ef := range a.Efforts {
			info.Efforts = append(info.Efforts, ef.Value)
		}
		switch {
		case a.Blocked != "":
			info.Usable, info.State, info.Why = false, runtimeHard, a.Blocked
		case a.State != "" && a.State != agentReady:
			info.Usable, info.State, info.Why = false, cmp.Or(agentStates[a.State], runtimeReady), cmp.Or(a.Word, a.State)
		}
		infos = append(infos, info)
	}
	return infos
}

func sessionOf(run string) string {
	sum := sha256.Sum256([]byte(run))
	return agentsapi.IDPrefix + "_" + hex.EncodeToString(sum[:8])
}

func stepTitle(ref CardRef) string {
	switch {
	case ref.Part > 0:
		return fmt.Sprintf("#%d.%d %s", ref.Number, ref.Part, ref.Role)
	case ref.Number > 0:
		return "#" + strconv.Itoa(ref.Number) + " " + ref.Role
	}
	return ref.Role
}

func execRunKey(ws, run string) string {
	return execPrefix + ws + "/run/" + run
}

func execCardKey(ws, card string) string {
	return execPrefix + ws + "/" + card
}

func firstLines(s string, n int) string {
	idx := 0
	for range n {
		i := strings.IndexByte(s[idx:], '\n')
		if i < 0 {
			return s
		}
		idx += i + 1
	}
	return strings.Clone(s[:idx])
}

type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	out, said, err := runTool(ctx, "", append(os.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0"), "", "git", append([]string{"-c", "core.fsmonitor=false", "-C", dir}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, said)
	}
	return out, nil
}

func runTool(ctx context.Context, dir string, env []string, stdin, name string, args ...string) ([]byte, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = gitWaitDelay
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, stderr := &cappedBuffer{max: patchBytes + 1}, &cappedBuffer{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = out, stderr
	err := cmd.Run()
	return out.buf.Bytes(), strings.TrimSpace(stderr.buf.String()), err
}
