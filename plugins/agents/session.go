package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/eventlog"
	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/agentsapi"
)

type boundTurn struct {
	proc  *agentProc
	epoch int
}

type session struct {
	mu           recLock
	attachMu     sync.Mutex
	bound        boundTurn
	openMu       sync.Mutex
	saveMu       sync.Mutex
	rec          record
	holdOf       map[string]heldTurn
	pauses       *gatePauses
	trustOf      string
	cards        []string
	log          *eventLog
	loaded       bool
	unread       bool
	used         time.Time
	attached     time.Time
	deleted      bool
	changed      func(kind string, save bool)
	turned       func(agentsapi.Turn)
	timed        func()
	turnsOwed    []agentsapi.Turn
	moved        func()
	idled        func()
	costed       func()
	halting      func() bool
	resolved     func(kind, request string)
	requested    func(kind, request string)
	bounced      func()
	boardCard    func(el elicitation) bool
	holdCall     func(ctx context.Context, p *agentProc, request string, req harness.PermissionRequest) (harness.PermissionOutcome, bool)
	withdrawCall func(request string) bool
	began        func(session string)
	setup        *setup
	wantTasks    func()
	prefills     map[string]map[int]elicitPrefill

	chainTurn     int
	boardTurn     int
	askUI         *askSessionUI
	numbered      numbered
	tasksWanted   bool
	minor         int64
	replayingDocs bool
	replayAgain   bool
	droppingGone  atomic.Bool
	replayTurns   map[string]int

	spent spendLog

	results transcript.Keeper

	transcriptState
	runState
	hookState
	steerState
	maskState
}

type setup struct {
	done chan struct{}
	err  error
	args worktreeNewArgs
}

const (
	turnsOwedMax   = 16
	logBehindTitle = "The session log is behind"
	logBehindText  = "Clubmate could not write this session's log (%v). New events are kept and written when the disk accepts writes; if the plugin stops before that, they are lost on reload."
)

func newSession(rec record, log *eventLog, loaded bool, changed func(kind string, save bool)) *session {
	recordsRev.Add(1)
	return &session{
		rec:             rec,
		log:             log,
		loaded:          loaded,
		changed:         changed,
		transcriptState: transcriptState{index: map[string]int{}},
		runState:        runState{perms: map[string]*pendingPermission{}},
	}
}

func (s *session) owe(t agentsapi.Turn) {
	s.mu.Lock()
	s.turnsOwed = withOwed(s.turnsOwed, t)
	s.mu.Unlock()
}

func withOwed(owed []agentsapi.Turn, t agentsapi.Turn) []agentsapi.Turn {
	owed = append(owed, t)
	if over := len(owed) - turnsOwedMax; over > 0 {
		owed = slices.Clone(owed[over:])
	}
	return owed
}

func (s *session) paid(t agentsapi.Turn) {
	s.mu.Lock()
	if i := slices.Index(s.turnsOwed, t); i >= 0 {
		s.turnsOwed = slices.Delete(s.turnsOwed, i, i+1)
	}
	s.mu.Unlock()
}

func (s *session) snapshot() record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rec
}

func (s *session) lockLoaded() func() {
	s.mu.RLock()
	if s.loaded {
		s.used = time.Now()
		return s.mu.RUnlock
	}
	s.mu.RUnlock()
	s.mu.Lock()
	s.loadLocked()
	return s.mu.Unlock
}

func (s *session) loadLocked() {
	s.used = time.Now()
	if s.loaded {
		return
	}
	if s.unread {
		s.unloadLocked()
	}
	s.loaded, s.unread = true, false
	stamps := s.rec.loadStamps()
	if err := s.log.Replay(s.apply); err != nil {
		fmt.Fprintln(os.Stderr, "agents: replay log:", err)
		s.loaded, s.unread = false, true
		s.rec.setLoadStamps(stamps)
		return
	}
	s.stampDerivableLocked()
	s.askTasksLocked()
	reread := s.readAskAgainLocked()
	open := s.rec.OpenCount
	s.countOpen()
	indexed := s.indexDocsLocked()
	switch {
	case s.changed == nil:
	case s.rec.OpenCount != open || reread:
		go s.changed(changeStatus, true)
	case s.rec.loadStamps() != stamps || indexed:
		go s.changed(changeUpdate, true)
	}
}

func (s *session) stampRecLocked() {
	if s.loaded {
		s.rec.setLoadStamps(loadStamps{turns: s.turn, modeLabel: modeWord(s.rec.Agent, s.rec.Mode, s.modes), unprompted: !s.prompted})
	}
}

func (s *session) actor() string {
	return "agent:" + s.rec.Agent
}

func (s *session) recordLocked(actor, kind string, payload any) {
	s.loadLocked()
	s.recordTurnLocked(s.turn, actor, kind, payload)
}

func (s *session) recordQuietly(kind string, payload any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.rec.UpdatedAt
	s.recordLocked(actorClubmate, kind, payload)
	s.rec.UpdatedAt = at
}

func (s *session) recordTurnLocked(turn int, actor, kind string, payload any) {
	s.loadLocked()
	raw, ok := payload.(json.RawMessage)
	if !ok {
		var err error
		if raw, err = json.Marshal(payload); err != nil {
			return
		}
	}
	if len(s.streams) > 0 {
		s.breakTextLocked("", kind, eventlog.UpdateOf(raw))
	}
	e := s.envelope(actor, kind, raw)
	e.Turn = turn
	s.writeLocked(e)
	if (kind == kindTurnEnd || kind == kindClose) && s.timed != nil {
		s.timed()
	}
	s.askTasksLocked()
	if err := s.log.LagFirst(); err != nil {
		s.recordTurnLocked(turn, actorClubmate, kindUpdate, noticeUpdate{SessionUpdate: harness.UpdateNotice, Title: logBehindTitle, Description: fmt.Sprintf(logBehindText, err)})
	}
}

func (s *session) noteLocked(kind string, payload any) {
	s.loadLocked()
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.log.Write(envelope{Workspace: s.rec.Workspace, Worktree: s.rec.Worktree, Session: s.rec.ID, ParentSession: s.rec.ParentSession, Turn: s.turn, Actor: actorClubmate, TS: time.Now().UTC(), Kind: kind, Payload: raw})
	if s.timed != nil && !s.workingLocked() {
		s.timed()
	}
}

func (s *session) envelope(actor, kind string, payload json.RawMessage) envelope {
	now := time.Now().UTC()
	s.rec.UpdatedAt = now
	return envelope{Workspace: s.rec.Workspace, Worktree: s.rec.Worktree, Session: s.rec.ID, ParentSession: s.rec.ParentSession, Turn: s.turn, Actor: actor, TS: now, Kind: kind, Payload: payload}
}

func (s *session) setStatusLocked(status, errText string) {
	switch {
	case status != statusClosed:
		s.rec.ClosedStatus = ""
	case !s.rec.closed():
		s.rec.ClosedStatus = s.rec.Status
		if s.rec.discusses() {
			s.rec.Discuss = s.rec.Discuss.ended()
		}
	}
	s.rec.Status = status
	if status != statusRunning && status != statusWaiting {
		if h := s.rec.Held; status == statusError && h != nil && h.holding() {
			s.rec.HeldGate = h.Gate
		}
		s.rec.Held = nil
		s.rec.PermAskedAt = nil
	}
	s.rec.AutoClosed = false
	s.rec.Review = false
	s.rec.Error = errText
	s.rec.dropQuestion()
	if status == statusDone {
		notes := s.rec.Card != nil && notesTurn(s.entries) == s.turn
		if text := lastQuestion(s.entries, slices.ContainsFunc(s.opens, hasOpen)); text != "" && !notes && !s.rec.quiet() {
			s.rec.askInText(text, questionID(s.turn, s.entries), cmp.Or(s.lastEnd, time.Now().UTC()))
		}
		s.rec.MayAsk = s.mayAskLocked()
	}
	s.rec.UpdatedAt = time.Now().UTC()
}

func (s *session) restoreWaitingLocked() bool {
	last := s.turnInfo(s.turn)
	alone := len(s.queue) == 0 && (last.Ended || last.failed)
	updated := s.rec.UpdatedAt
	s.settleLocked()
	if alone {
		s.prior, s.rec.UpdatedAt = restoredPrior(*last), updated
	}
	return alone
}

func restoredPrior(last turnInfo) string {
	if last.failed && last.StopReason != harness.StopCancelled {
		return statusError
	}
	return statusDone
}

func (s *session) settleLocked() bool {
	switch {
	case s.rec.closed():
	case len(s.perms) > 0:
		if s.rec.Status != statusWaiting {
			s.prior = s.rec.Status
		}
		s.setStatusLocked(statusWaiting, "")
	case s.busyLocked():
		s.setStatusLocked(statusRunning, "")
	case s.rec.Status != statusWaiting:
	case s.rec.Held != nil:
		s.setStatusLocked(statusRunning, "")
		return true
	case s.ending != nil:
		s.setStatusLocked(statusRunning, "")
		return true
	default:
		s.setStatusLocked(cmpStatus(s.prior), "")
	}
	return false
}

func (s *session) settings() (string, map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	values := make(map[string]string, len(s.configs))
	for _, o := range s.configs {
		values[o.ID] = o.Current()
	}
	return s.rec.Mode, values
}

func (s *session) picked() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if len(s.configs) == 0 {
		return s.rec.StartModel, s.rec.StartEffort
	}
	return configCurrent(s.configs, harness.CategoryModel), configCurrent(s.configs, harness.CategoryThoughtLevel)
}

func (s *session) askedInTurn() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.asked
}

func (s *session) detached() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.proc == nil
}

func (s *session) turnStart() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.started
}

func (s *session) turnActive(turn int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.turn == turn && (s.workingLocked() || s.rec.Held != nil)
}

func (s *session) currentTurn() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.turn
}

func newSetup(args worktreeNewArgs) *setup {
	return &setup{done: make(chan struct{}), args: args}
}

func (u *setup) finish(err error) {
	u.err = err
	close(u.done)
}

func (u *setup) wait() error {
	if u == nil {
		return nil
	}
	<-u.done
	return u.err
}

func (u *setup) pending() bool {
	if u == nil {
		return false
	}
	select {
	case <-u.done:
		return false
	default:
		return true
	}
}

func (s *session) worktreeGone() bool {
	s.mu.RLock()
	path := s.rec.Worktree
	skip := s.rec.closed() || path == "" || s.setup.pending() || s.setup.failed()
	s.mu.RUnlock()
	if skip {
		return false
	}
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func (s *session) settingUp() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.setup.pending()
}

func (u *setup) failed() bool {
	if u == nil {
		return false
	}
	select {
	case <-u.done:
		return u.err != nil
	default:
		return false
	}
}

func (s *session) readAskAgainLocked() bool {
	if s.rec.Status != statusDone || !s.rec.Asks || !slices.ContainsFunc(s.entries, func(en *entry) bool { return en.Kind == entryAgent }) {
		return false
	}
	question := lastQuestion(s.entries, slices.ContainsFunc(s.opens, hasOpen))
	if question == s.rec.Question {
		return false
	}
	s.rec.Question, s.rec.Asks = question, question != ""
	return true
}

func (a *app) readAsksAgain() {
	for _, s := range a.allSessions() {
		if rec := s.snapshot(); rec.Status == statusDone && rec.Asks {
			s.lockLoaded()()
		}
	}
}

func lastQuestion(entries []*entry, itemsOpen bool) string {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind != entryAgent {
			continue
		}
		text := strings.TrimRight(withoutInsight(entries[i].Text), " \t\r\n*_`")
		if !strings.HasSuffix(text, "?") {
			return userStep(text, itemsOpen)
		}
		text = text[strings.LastIndex(text, "\n")+1:]
		start := 0
		for _, sep := range []string{". ", "! ", "? "} {
			if j := strings.LastIndex(text[:len(text)-1], sep); j >= 0 {
				start = max(start, j+len(sep))
			}
		}
		return clipRunes(strings.TrimLeft(text[start:], " \t*_`#>-"), summaryRunes)
	}
	return ""
}

func cmpStatus(prior string) string {
	if prior == "" || prior == statusRunning || prior == statusWaiting {
		return statusDone
	}
	return prior
}
