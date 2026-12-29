package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/turntimes"
	"clubmate/plugins/internal/automation"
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
	limitLine        = "Stopped by the usage limit · resumes %s"
	limitPausedWord  = "Paused in Cron"
	limitPausedLine  = "Stopped by the usage limit · paused in Cron"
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
	quit      <-chan struct{}
	limitJobs limitJobs
}

type limitWait struct {
	At       time.Time `json:"at"`
	Reset    time.Time `json:"reset,omitzero"`
	Name     string    `json:"name,omitempty"`
	Since    time.Time `json:"since,omitzero"`
	Job      string    `json:"job,omitempty"`
	Attempts int       `json:"attempts,omitempty"`
	Fired    bool      `json:"fired,omitempty"`
	// Paused is set once the job was seen paused after the time passed. It stays when the job is deleted.
	Paused bool `json:"paused,omitempty"`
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

	Paused []automation.Span `json:"paused"`
}

// dueWait is a session with the wait it had when it was looked at. A wait that changed since is left alone.
type dueWait struct {
	s *session
	w *limitWait
}

func readLimit(f turnFailure, usage limits.State, now time.Time) (limits.Refusal, bool) {
	if f.kind != failureQuota {
		return limits.Refusal{}, false
	}
	r, ok := limits.ReadRefusal(f.title, now)
	if !ok {
		r.Reset = limits.RetryTime(f.title, now)
	}
	if !ok || !r.Reset.IsZero() {
		return r, !r.Reset.IsZero()
	}
	for _, w := range usage.Windows {
		at := time.Unix(w.ResetsAt, 0)
		if (w.Status == "rejected" || w.Used >= 100) && at.After(now) && at.After(r.Reset) {
			r.Reset = at
		}
	}
	return r, true
}

func (lw *limitWaits) limitUsage(agentID string) limits.State {
	if ag, ok := agent.Get(agentID); !ok || !agent.Can(ag).Usage {
		return limits.State{}
	}
	return lw.usage.Snapshot()
}

type limitPlan struct {
	prev   *limitWait
	wait   *limitWait
	stop   *turntimes.LimitStop
	giveUp bool
}

func (lw *limitWaits) planLimitWait(s *session, err error, stopped bool, turn int, at time.Time) limitPlan {
	rec := s.snapshot()
	plan := limitPlan{prev: rec.LimitWait}
	f, typed := classifyFailure(err)
	if err == nil || !typed || stopped || rec.Night != "" {
		return plan
	}
	r, ok := readLimit(f, lw.limitUsage(rec.Agent), time.Now())
	if !ok {
		return plan
	}
	if !r.Money {
		plan.stop = &turntimes.LimitStop{Turn: turn, At: at, Name: r.Name, Reset: r.Reset.UTC()}
	}
	if r.Reset.IsZero() {
		return plan
	}
	attempts := 1
	if plan.prev != nil && plan.prev.Fired {
		attempts = plan.prev.Attempts + 1
	}
	if attempts > limitMaxAttempts {
		plan.giveUp = true
		return plan
	}
	plan.wait = &limitWait{At: r.Reset.Add(envDelay(limitMarginEnv, limitMargin)), Reset: r.Reset, Name: r.Name, Since: at.UTC(), Attempts: attempts}
	if plan.stop != nil {
		plan.stop.Next = plan.wait.At.UTC()
	}
	return plan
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
		lw.moveWaits(workspace, []dueWait{{s, wait}}, now)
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
	want := limitJobTime(at)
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

// limitResumeCommand gets the time of the job that fired, so only its sessions go on, also while the job is paused: then the
// user pressed Run now. Without a time each due wait asks for its own job.
func (lw *limitWaits) limitResumeCommand(_ context.Context, cmd pluginsdk.CommandRun, args limitResumeArgs) (any, error) {
	now := time.Now()
	due := lw.dueWaits(cmd.WorkspaceID, now)
	if args.At == "" {
		n, err := lw.moveWaits(cmd.WorkspaceID, due, now)
		return map[string]int{"continued": n}, err
	}
	at, err := time.Parse(time.RFC3339, args.At)
	if err != nil {
		return nil, fmt.Errorf("at: %w", err)
	}
	due = slices.DeleteFunc(due, func(d dueWait) bool {
		return d.w.At.Unix() != at.Unix() || limitMoveOf(*d.w, limitFacts{Asked: true}, now) != limitGoOn
	})
	return map[string]int{"continued": lw.continueLimited(due)}, nil
}

func (lw *limitWaits) dueWaits(workspace string, now time.Time) []dueWait {
	var out []dueWait
	for _, s := range lw.core.workspaceSessions(workspace) {
		if w := s.snapshot().LimitWait; w != nil && limitMoveOf(*w, limitFacts{}, now) != limitNotDue {
			out = append(out, dueWait{s, w})
		}
	}
	return out
}

// moveWaits asks cron once for the jobs of the waits, then continues or holds each session by its own job.
func (lw *limitWaits) moveWaits(workspace string, due []dueWait, now time.Time) (int, error) {
	if len(due) == 0 {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(lw.host.Own("read the jobs of the limit waits"), callTimeout)
	defer cancel()
	jobs, err := lw.limitJobsIn(ctx, workspace)
	var run []dueWait
	for _, d := range due {
		job := limitJobOf(*d.w, jobs)
		switch limitMoveOf(*d.w, limitFacts{Job: job, Known: err == nil}, now) {
		case limitGoOn:
			run = append(run, d)
		case limitHeld:
			lw.holdWait(d, job)
		}
	}
	return lw.continueLimited(run), err
}

func (lw *limitWaits) holdWait(d dueWait, job *cronJobRef) {
	next := *d.w
	next.Paused = true
	if job != nil {
		next.Job = job.ID
	}
	if next == *d.w {
		return
	}
	d.s.mu.Lock()
	current := d.s.rec.LimitWait == d.w
	if current {
		d.s.rec.LimitWait = &next
	}
	d.s.mu.Unlock()
	if current {
		d.s.changed(changeStatus, true)
	}
}

func (lw *limitWaits) continueLimited(due []dueWait) int {
	n := 0
	for _, d := range due {
		s := d.s
		s.mu.Lock()
		if s.rec.LimitWait != d.w {
			s.mu.Unlock()
			continue
		}
		waiting := s.rec.Status == statusError && !s.rec.closed() && !s.running && !s.deleted
		if waiting {
			fired := *d.w
			fired.Fired, fired.Paused = true, false
			s.rec.LimitWait = &fired
		} else {
			s.rec.LimitWait = nil
		}
		s.mu.Unlock()
		s.changed(changeStatus, true)
		if !waiting {
			continue
		}
		if !lw.core.submitIdle(s, promptArgs{Text: limitText, Auto: true}) {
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

// watchLimitWaits looks at the waits at the start and then once a minute, so a wait also gets its state when its paused job never
// fires. While cron does not answer it asks again sooner. Only the first look asks for the waits that are held already.
func (lw *limitWaits) watchLimitWaits() {
	held, failures := true, 0
	for {
		if err := lw.reconcileLimitWaits(held); err != nil {
			failures++
			fmt.Fprintln(os.Stderr, "agents: limit job:", err)
		} else {
			held, failures = false, 0
		}
		select {
		case <-lw.quit:
			return
		case <-time.After(limitAskDelay(failures)):
		}
	}
}

func (lw *limitWaits) reconcileLimitWaits(held bool) error {
	now := time.Now()
	due := map[string][]dueWait{}
	var ahead []dueWait
	for _, s := range lw.core.allSessions() {
		rec := s.snapshot()
		w := rec.LimitWait
		switch {
		case w == nil || w.Fired || rec.closed() || w.Paused && !held:
		case limitMoveOf(*w, limitFacts{}, now) != limitNotDue:
			due[rec.Workspace] = append(due[rec.Workspace], dueWait{s, w})
		case w.Job == "":
			ahead = append(ahead, dueWait{s, w})
		}
	}
	var failed error
	for workspace, waits := range due {
		if _, err := lw.moveWaits(workspace, waits, now); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	for _, d := range ahead {
		job, err := lw.limitJob(d.s.snapshot().Workspace, d.w.At)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		d.s.mu.Lock()
		current := d.s.rec.LimitWait == d.w
		if current {
			next := *d.w
			next.Job = job
			d.s.rec.LimitWait = &next
		}
		d.s.mu.Unlock()
		if current {
			d.s.changed(changeUpdate, true)
		}
	}
	return failed
}

func limitBadge(w *limitWait) string {
	if w.Paused {
		return limitPausedWord
	}
	return fmt.Sprintf(limitWord, limitClock(w.At, time.Now()))
}

func (w *limitWait) line() string {
	if w.Paused {
		return limitPausedLine
	}
	return fmt.Sprintf(limitLine, limitClock(w.At, time.Now()))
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
