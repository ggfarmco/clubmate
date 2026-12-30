package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/agentsapi"
)

const (
	limitResumeCmd   = "agents.limit-resume"
	limitCancelCmd   = "agents.limit-cancel"
	cronAddCmd       = cmdid.CronAdd
	cronListCmd      = cmdid.CronList
	cronDeleteCmd    = cmdid.CronDelete
	limitJobName     = "Continue sessions after the usage limit"
	limitMargin      = 90 * time.Second
	limitDueSlack    = 5 * time.Second
	limitMarginEnv   = "CLUBMATE_AGENTS_LIMIT_MARGIN"
	limitMaxAttempts = 3
	limitLayout      = "15:04"
	limitDayLayout   = "Mon"
	limitText        = turntimes.LimitPrompt + ". Continue the task from where you stopped."
	limitNotice      = turntimes.LimitNotice + "; continuing at %s"
	limitGiveUp      = "Stopped by the usage limit again; stopped waiting"
	limitGiveUpHint  = "send a message to continue"
	limitNoJob       = "Stopped by the usage limit; could not schedule the continue"
	limitWord        = "resumes %s"
	limitLine        = "Stopped by the %s limit · resumes %s"
)

type limitWaitsCore interface {
	allSessions() []*session
	submitIdle(s *session, args promptArgs) bool
	workspaceSessions(workspaceID string) []*session
}

type limitWaits struct {
	core      limitWaitsCore
	usage     *limits.Tracker
	host      *pluginsdk.Host
	limitJobs limitJobs
}

type limitWait struct {
	At    time.Time `json:"at"`
	Reset time.Time `json:"reset,omitzero"`
	Name  string    `json:"name,omitempty"`
	// Window is the length of the used-up window, as 5h or 7d. A wait from before it was stored has none.
	Window   string    `json:"window,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Job      string    `json:"job,omitempty"`
	Attempts int       `json:"attempts,omitempty"`
	Fired    bool      `json:"fired,omitempty"`
	agentsapi.LimitOf
}

// dropLimitAccount changes a copy: the records of a session share one wait.
func (q *turnQueueSection) dropLimitAccount() {
	if q.LimitWait == nil {
		return
	}
	own := *q.LimitWait
	own.LimitOf = agentsapi.LimitOf{}
	q.LimitWait = &own
}

// readsAccounts reports whether the reply may name the account that a limit stopped: the owner, and a plugin, whose code reads it.
func readsAccounts(cmd pluginsdk.CommandRun) bool {
	plugin := cmp.Or(cmd.Through, cmd.Via)
	return composerOwner(cmd.By, cmd.IsOwner()) || !cmd.Agent && plugin != "" && plugin != pluginsdk.ViaCore && plugin != pluginsdk.ViaRemote
}

func hideAccounts(cmd pluginsdk.CommandRun, infos []sessionInfo) []sessionInfo {
	if readsAccounts(cmd) {
		return infos
	}
	for i := range infos {
		if rec := infos[i].record; rec != nil && rec.LimitWait != nil {
			own := *rec
			own.dropLimitAccount()
			infos[i].record = &own
		}
	}
	return infos
}

type limitJobs struct {
	mu   sync.Mutex
	byAt map[string]string
}

type limitResumeArgs struct {
	At string `json:"at"`
}

type limitJobArgs struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Args    string `json:"args"`
	At      string `json:"at"`
}

type cronJobRef struct {
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args"`
}

func (lw *limitWaits) planLimitWait(s *session, err error, stopped bool, turn int, at time.Time) limitPlan {
	rec := s.snapshot()
	f, typed := classifyFailure(err)
	if err == nil || !typed || stopped || rec.Night != "" {
		return limitPlan{prev: rec.LimitWait}
	}
	id := agentOf(rec).ID()
	refused := refusedTurn{agent: id, account: lw.usage.Account(id), modelID: rec.ModelID, model: rec.ModelName, quotas: lw.usage.Quotas(id)}
	return planLimit(limitFacts{failure: f, refused: refused, prev: rec.LimitWait, turn: turn, at: at, now: time.Now(), margin: envDelay(limitMarginEnv, limitMargin)})
}

func (lw *limitWaits) settleLimitWait(s *session, plan limitPlan) {
	if plan.wait == nil && plan.prev != nil {
		lw.dropLimitWait(s, plan.prev)
	}
	s.mu.Lock()
	if plan.wait != nil {
		s.rec.LimitWait = plan.wait
	}
	if plan.stop != nil && !s.rec.closed() {
		s.noteLocked(turntimes.KindLimitStop, *plan.stop)
	}
	s.mu.Unlock()
	switch {
	case plan.giveUp:
		s.notice(limitGiveUp, limitGiveUpHint)
	case plan.wait != nil:
		s.notice(fmt.Sprintf(limitNotice, limitClock(plan.wait.At, time.Now())), "")
		go lw.scheduleLimitJob(s, plan.wait)
	}
}

func (lw *limitWaits) scheduleLimitJob(s *session, wait *limitWait) {
	workspace := s.snapshot().Workspace
	if now := time.Now(); !wait.At.After(now.Add(limitDueSlack)) {
		lw.continueLimited(workspace, now)
		return
	}
	job, err := lw.limitJob(workspace, wait.At)
	s.mu.Lock()
	current := s.rec.LimitWait == wait
	if current && err == nil {
		next := *wait
		next.Job = job
		s.rec.LimitWait = &next
	}
	if current && err != nil {
		s.rec.LimitWait = nil
		s.rec.giveUp()
		s.limitOverLocked(turntimes.WhyUnplanned)
	}
	s.mu.Unlock()
	if !current {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: limit job:", err)
		s.notice(limitNoJob, err.Error())
		s.changed(changeStatus, true)
		return
	}
	s.changed(changeUpdate, true)
}

func (lw *limitWaits) dropLimitWait(s *session, wait *limitWait) {
	s.mu.Lock()
	if s.rec.LimitWait == wait {
		s.rec.LimitWait = nil
	}
	s.mu.Unlock()
	if wait != nil && !wait.Fired && wait.Job != "" {
		go lw.releaseLimitJob(s.snapshot().Workspace, wait.Job)
	}
}

// takeLimitWait removes the wait of a session that another one continues. The write that names the next session removes it too.
func (q *turnQueueSection) takeLimitWait() *limitWait {
	w := q.LimitWait
	q.LimitWait = nil
	return w
}

// leaveLimitWait deletes the job of a wait that takeLimitWait removed.
func (lw *limitWaits) leaveLimitWait(workspace string, wait *limitWait) {
	if wait.pausing() && wait.Job != "" {
		go lw.releaseLimitJob(workspace, wait.Job)
	}
}

func (lw *limitWaits) limitJob(workspace string, at time.Time) (string, error) {
	key := workspace + "/" + strconv.FormatInt(at.Unix(), 10)
	j := &lw.limitJobs
	j.mu.Lock()
	defer j.mu.Unlock()
	ctx, cancel := context.WithTimeout(lw.host.Own("set the job of a limit wait"), callTimeout)
	defer cancel()
	jobs, err := lw.limitJobsIn(ctx, workspace)
	if err != nil {
		return "", err
	}
	if id, ok := j.byAt[key]; ok && slices.ContainsFunc(jobs, func(c cronJobRef) bool { return c.ID == id }) {
		return id, nil
	}
	want := at.UTC().Format(time.RFC3339)
	if i := slices.IndexFunc(jobs, func(c cronJobRef) bool { return limitJobAt(c) == want }); i >= 0 {
		j.remember(key, jobs[i].ID)
		return jobs[i].ID, nil
	}
	args, _ := json.Marshal(limitResumeArgs{At: want})
	var job cronJobRef
	if err := lw.host.RunCommand(ctx, cronAddCmd, workspace, limitJobArgs{Name: limitJobName, Command: limitResumeCmd, Args: string(args), At: want}, &job); err != nil {
		return "", err
	}
	j.remember(key, job.ID)
	return job.ID, nil
}

func (j *limitJobs) remember(key, id string) {
	if j.byAt == nil {
		j.byAt = map[string]string{}
	}
	j.byAt[key] = id
}

func (lw *limitWaits) limitJobsIn(ctx context.Context, workspace string) ([]cronJobRef, error) {
	var out struct {
		Jobs []cronJobRef `json:"jobs"`
	}
	if err := lw.host.RunCommand(ctx, cronListCmd, workspace, struct{}{}, &out); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(out.Jobs, func(c cronJobRef) bool { return c.Command != limitResumeCmd }), nil
}

func limitJobAt(c cronJobRef) string {
	var args limitResumeArgs
	_ = json.Unmarshal(c.Args, &args)
	return args.At
}

func (lw *limitWaits) releaseLimitJob(workspace, job string) {
	for _, s := range lw.core.workspaceSessions(workspace) {
		if w := s.snapshot().LimitWait; w != nil && w.Job == job && !w.Fired {
			return
		}
	}
	ctx, cancel := context.WithTimeout(lw.host.Own("delete the job of a limit wait"), callTimeout)
	defer cancel()
	if err := lw.host.RunCommand(ctx, cronDeleteCmd, workspace, map[string]string{"id": job}, nil); err != nil {
		fmt.Fprintln(os.Stderr, "agents: delete limit job:", err)
	}
}

func (lw *limitWaits) limitResumeCommand(_ context.Context, cmd pluginsdk.CommandRun, _ limitResumeArgs) (any, error) {
	return map[string]int{"continued": lw.continueLimited(cmd.WorkspaceID, time.Now())}, nil
}

func (lw *limitWaits) continueLimited(workspace string, now time.Time) int {
	n := 0
	for _, s := range lw.core.workspaceSessions(workspace) {
		s.mu.Lock()
		if s.rec.handingOff() || s.rec.HandoffTo != "" {
			s.mu.Unlock()
			continue
		}
		w := s.rec.LimitWait
		step := w.dueStep(s.rec.restsOnLimit(s.running || s.deleted), now)
		switch step {
		case limitStays:
		case limitDrops:
			s.rec.LimitWait = nil
		case limitContinues:
			fired := *w
			fired.Fired = true
			s.rec.LimitWait = &fired
		}
		s.mu.Unlock()
		if step == limitStays {
			continue
		}
		s.changed(changeStatus, true)
		if step == limitDrops {
			continue
		}
		if !lw.core.submitIdle(s, promptArgs{Text: limitText}) {
			lw.dropLimitWait(s, s.snapshot().LimitWait)
			s.stopWaiting(turntimes.WhyUnplanned)
			s.changed(changeStatus, true)
			continue
		}
		n++
	}
	return n
}

func (lw *limitWaits) limitCancelCommand(_ context.Context, _ pluginsdk.CommandRun, s *session) (any, error) {
	lw.cancelLimitWait(s)
	return nil, nil
}

func (lw *limitWaits) cancelLimitWait(s *session) {
	w := s.snapshot().LimitWait
	if w == nil {
		return
	}
	lw.dropLimitWait(s, w)
	s.stopWaiting(turntimes.WhyCancelled)
	s.changed(changeStatus, true)
}

func (s *session) stopWaiting(why string) {
	s.mu.Lock()
	s.rec.giveUp()
	s.limitOverLocked(why)
	s.mu.Unlock()
}

func (s *session) limitOverLocked(why string) {
	s.loadLocked()
	s.noteLocked(turntimes.KindLimitOver, turntimes.LimitOver{Turn: s.turn, Why: why})
}

func (lw *limitWaits) reconcileLimitWaits() {
	now := time.Now()
	due := map[string]bool{}
	ahead := map[string][]*session{}
	for _, s := range lw.core.allSessions() {
		rec := s.snapshot()
		switch {
		case !rec.LimitWait.pausing() || rec.closed():
		case rec.LimitWait.dueStep(true, now) == limitContinues:
			due[rec.Workspace] = true
		default:
			ahead[rec.Workspace] = append(ahead[rec.Workspace], s)
		}
	}
	for workspace := range due {
		lw.continueLimited(workspace, now)
	}
	for workspace, list := range ahead {
		for _, s := range list {
			w := s.snapshot().LimitWait
			if w == nil || w.Job != "" {
				continue
			}
			job, err := lw.limitJob(workspace, w.At)
			if err != nil {
				fmt.Fprintln(os.Stderr, "agents: limit job:", err)
				continue
			}
			s.mu.Lock()
			if s.rec.LimitWait == w {
				next := *w
				next.Job = job
				s.rec.LimitWait = &next
			}
			s.mu.Unlock()
			s.changed(changeUpdate, true)
		}
	}
}

func limitBadge(w *limitWait) string {
	return fmt.Sprintf(limitWord, limitClock(w.At, time.Now()))
}

func limitClock(at, now time.Time) string {
	if at.Sub(now) < 24*time.Hour {
		return at.Local().Format(limitLayout)
	}
	return at.Local().Format(limitDayLayout)
}

func (w *limitWait) pausing() bool {
	return w != nil && !w.Fired
}
