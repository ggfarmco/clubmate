package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/memoryfiles"
	"clubmate/plugins/agents/internal/selfrepo"
	"clubmate/plugins/internal/claudecli"
)

const (
	nightStartHour = 4
	nightWindow    = 4 * time.Hour
	nightTick      = time.Minute

	nightSessionLimit    = 30 * time.Minute
	nightLimit           = 60 * time.Minute
	nightSessionLimitEnv = "CLUBMATE_AGENTS_NIGHT_SESSION_LIMIT"
	nightLimitEnv        = "CLUBMATE_AGENTS_NIGHT_LIMIT"

	selfLastRunKey       = "self.lastRun"
	selfDigestedKey      = "self.digestedUntil"
	selfNightSessionsKey = "self.nightSessions"

	nightRoot       = "night"
	nightDigestDir  = "digest"
	nightTomorrow   = "tomorrow.md"
	tomorrowCap     = 3 << 10
	nightEndedEarly = "the night ended early: "
	gitExcludeFile  = "info/exclude"
)

var (
	errSelfOff      = errors.New("self-improvement is off")
	errNightBusy    = errors.New("a night is already running")
	errNightFailed  = errors.New("a night session failed")
	errNightLimit   = errors.New("a night session reached its time limit")
	errNightExpired = errors.New("the night reached its time limit")
	errNightQuit    = errors.New("the plugin is stopping")
	errNightRestart = errors.New("Clubmate restarted during the night")
	errNightApplied = errors.New("this night's changes are already applied; nothing would apply a new one")
)

type nightShiftCore interface {
	allSessions() []*session
	cancel(s *session, user bool, by stopper)
	closeIdle(ctx context.Context, s *session) bool
	closeSession(ctx context.Context, s *session, remove bool) *agentProc
	deleteTree(ctx context.Context, s *session) error
	digest(workspaceID string, since time.Time) string
	lookup(workspaceID, id string) (*session, error)
	nightNews(ctx context.Context, date, workspace, session string, changes int)
	refreshSettings(ctx context.Context)
	selfEnabled(ctx context.Context) bool
	session(id string) *session
	spawn(rec record, first promptArgs, ready *setup) (*session, error)
	statusWake() <-chan struct{}
}

type nightShift struct {
	core        nightShiftCore
	quit        chan struct{}
	host        *pluginsdk.Host
	self        *selfrepo.Store
	stateDir    string
	notes       *notifier
	declareMu   sync.Mutex
	nightMu     sync.Mutex
	nightStop   context.CancelCauseFunc
	nightStopMu sync.Mutex
}

type nightDay struct {
	pluginsdk.Workspace
	digest string
}

type nightLedger struct {
	Running  bool     `json:"running"`
	Sessions []string `json:"sessions"`
	Base     string   `json:"base,omitempty"`
	Date     string   `json:"date,omitempty"`
}

func nightDue(now, last time.Time) bool {
	return inNightWindow(now) && last.Before(nightStart(now))
}

func inNightWindow(now time.Time) bool {
	start := nightStart(now)
	return !now.Before(start) && now.Before(start.Add(nightWindow))
}

func nightStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), nightStartHour, 0, 0, 0, now.Location())
}

func (ns *nightShift) nightLoop() {
	ticker := time.NewTicker(nightTick)
	defer ticker.Stop()
	for {
		select {
		case <-ns.quit:
			return
		case now := <-ticker.C:
			ns.nightTick(now)
		}
	}
}

func (ns *nightShift) runNight(ctx context.Context) error {
	if err := ns.claimNight(ctx); err != nil {
		return err
	}
	defer ns.nightMu.Unlock()
	return ns.night(ctx)
}

func (ns *nightShift) nightRunCommand(ctx context.Context, _ pluginsdk.CommandRun) (any, error) {
	if err := ns.claimNight(ctx); err != nil {
		return nil, err
	}
	go func() {
		defer ns.nightMu.Unlock()
		if err := ns.night(pluginsdk.After(ctx)); err != nil {
			fmt.Fprintln(os.Stderr, "agents: night:", err)
		}
	}()
	return nil, nil
}

func (ns *nightShift) nightTick(now time.Time) {
	if !inNightWindow(now) {
		return
	}
	ctx, cancel := context.WithTimeout(ns.host.Own("run the night"), callTimeout)
	defer cancel()
	if !ns.core.selfEnabled(ctx) || !nightDue(now, ns.lastNight(ctx)) {
		return
	}
	if err := ns.runNight(ns.host.Own("run the night")); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night:", err)
	}
}

func (ns *nightShift) nightOff(ctx context.Context) error {
	if ctx.Err() != nil {
		return nightEnded(ctx)
	}
	if !ns.core.selfEnabled(ctx) {
		return errSelfOff
	}
	return nil
}

func (ns *nightShift) claimNight(ctx context.Context) error {
	if !ns.nightMu.TryLock() {
		return errNightBusy
	}
	if !ns.core.selfEnabled(ctx) {
		ns.nightMu.Unlock()
		return errSelfOff
	}
	return nil
}

func nightEnded(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), errSelfOff) {
		return errSelfOff
	}
	return errNightExpired
}

func (ns *nightShift) stopNight() {
	ns.nightStopMu.Lock()
	defer ns.nightStopMu.Unlock()
	if ns.nightStop != nil {
		ns.nightStop(errSelfOff)
	}
}

func (ns *nightShift) holdNightStop(stop context.CancelCauseFunc) {
	ns.nightStopMu.Lock()
	defer ns.nightStopMu.Unlock()
	ns.nightStop = stop
}

func (ns *nightShift) night(parent context.Context) error {
	stoppable, stop := context.WithCancelCause(parent)
	defer stop(nil)
	ns.holdNightStop(stop)
	defer ns.holdNightStop(nil)
	ctx, cancel := context.WithTimeout(stoppable, envDelay(nightLimitEnv, nightLimit))
	defer cancel()
	now := time.Now()
	if err := ns.host.StorageSet(ctx, selfLastRunKey, now); err != nil {
		return err
	}
	workspaces, err := ns.host.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	days := ns.nightDays(workspaces, ns.digestedUntil(ctx, now))
	if len(days) == 0 {
		return ns.host.StorageSet(ctx, selfDigestedKey, now)
	}
	date := now.Format(time.DateOnly)
	if err := ns.clearNight(ctx, date); err != nil {
		return err
	}
	var res nightResult
	workspace := nightHome(workspaces)
	host, err := ns.improve(ctx, workspace, days, &res)
	if err != nil {
		res.Skipped = append(res.Skipped, nightEndedEarly+oneLine(err.Error()))
	}
	if errors.Is(err, errNightQuit) {
		return err
	}
	closing := context.WithoutCancel(parent)
	ns.reportNight(closing, date, workspace, host, res, err)
	ns.nightOver(closing)
	if err != nil {
		return err
	}
	return ns.host.StorageSet(closing, selfDigestedKey, now)
}

func (ns *nightShift) improve(ctx context.Context, workspace string, days []nightDay, res *nightResult) (*session, error) {
	if err := ns.nightOff(ctx); err != nil {
		return nil, err
	}
	dir := ns.nightPath(nightImprove)
	recent, err := ns.self.Recent(ctx)
	if err == nil {
		err = ns.improveSandbox(ctx, dir, days)
	}
	if err != nil {
		ns.removeSandbox(dir)
		return nil, err
	}
	s, err := ns.nightTurn(ctx, nightSpec{Kind: nightImprove, Workspace: workspace, Dir: dir, Title: nightTitle, Prompt: fmt.Sprintf(improvePrompt, recent), System: nightSystem})
	if s != nil {
		res.Refused += s.snapshot().Refused
	}
	landing := context.WithoutCancel(ctx)
	if err == nil && !ns.core.selfEnabled(landing) {
		err = errSelfOff
	}
	if err != nil {
		ns.dropImprove(s, dir)
		return s, skipSlow(err, nightTitle, res)
	}
	res.Tomorrow = readTomorrow(dir)
	return s, ns.applyImprove(landing, dir, res)
}

func (ns *nightShift) applyImprove(ctx context.Context, dir string, res *nightResult) error {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	got, err := ns.self.Apply(ctx, dir)
	res.Applied = append(res.Applied, got)
	ns.addDiffs(ctx, got.Changes, res)
	return err
}

func (ns *nightShift) addDiffs(ctx context.Context, changes []selfChange, res *nightResult) {
	for _, c := range changes {
		diff, err := ns.self.ChangeDiff(ctx, c.ID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: night diff:", err)
			continue
		}
		if res.Diffs == nil {
			res.Diffs = map[string]string{}
		}
		res.Diffs[c.ID] = diff
	}
}

func (ns *nightShift) improveSandbox(ctx context.Context, dir string, days []nightDay) error {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	if err := ns.self.Clone(ctx, dir); err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, d := range days {
		name := strings.ReplaceAll(d.Name, "/", "-")
		if name == "" || taken[name] {
			name += "-" + d.ID
		}
		taken[name] = true
		if err := files.Save(filepath.Join(dir, nightDigestDir, name+memoryfiles.Ext), []byte(d.digest)); err != nil {
			return err
		}
	}
	return excludeFromSandbox(dir, nightDigestDir, nightTomorrow)
}

func readTomorrow(dir string) string {
	data, size, err := readRegular(filepath.Join(dir, nightTomorrow), syscall.O_NOFOLLOW, tomorrowCap)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: night: unreadable", nightTomorrow, err)
		return ""
	}
	shown := strings.ToValidUTF8(string(data), "")
	text := strings.TrimSpace(shown)
	if text == "" {
		return ""
	}
	if cut := size - int64(len(data)); cut > 0 {
		text += fmt.Sprintf(reportCut, cut)
	}
	return text
}

func (ns *nightShift) nightTurn(ctx context.Context, spec nightSpec) (*session, error) {
	s, err := ns.spawnNight(spec)
	if s == nil {
		return nil, err
	}
	ns.noteNight(ctx, s)
	if err != nil {
		ns.sealNight(s)
		return s, err
	}
	return s, ns.awaitNight(ctx, s)
}

func (ns *nightShift) awaitNight(ctx context.Context, s *session) error {
	defer ns.sealNight(s)
	timer := time.NewTimer(envDelay(nightSessionLimitEnv, nightSessionLimit))
	defer timer.Stop()
	for {
		woken := ns.core.statusWake()
		r := s.waitResult(ctx)
		switch {
		case r.Status == statusError, r.Status == statusClosed:
			return fmt.Errorf("%w: %s", errNightFailed, r.Status+" "+r.Error)
		case r.Status == statusDone && r.StopReason == harness.StopCancelled:
			return fmt.Errorf("%w: %s", errNightFailed, harness.StopCancelled)
		case r.Status == statusDone:
			return nil
		}
		select {
		case <-woken:
		case <-timer.C:
			ns.core.cancel(s, true, stoppedByClubmate(stopViaNightLimit))
			return errNightLimit
		case <-ctx.Done():
			ns.core.cancel(s, true, stoppedByClubmate(stopViaNightEnded))
			return nightEnded(ctx)
		case <-ns.quit:
			return errNightQuit
		}
	}
}

func (ns *nightShift) sealNight(s *session) {
	ns.declareMu.Lock()
	defer ns.declareMu.Unlock()
	s.mu.Lock()
	s.rec.NightSealed = true
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (ns *nightShift) closeNight(s *session) {
	ctx, cancel := context.WithTimeout(ns.host.Own("close a night session"), callTimeout)
	defer cancel()
	if !ns.core.closeIdle(ctx, s) {
		ns.core.closeSession(ctx, s, false)
	}
}

func (ns *nightShift) dropImprove(s *session, dir string) {
	if s != nil {
		ns.closeNight(s)
	}
	ns.removeSandbox(dir)
}

func nightHome(workspaces []pluginsdk.Workspace) string {
	if i := slices.IndexFunc(workspaces, func(w pluginsdk.Workspace) bool { return w.Home }); i >= 0 {
		return workspaces[i].ID
	}
	return workspaces[0].ID
}

func (ns *nightShift) nightDays(workspaces []pluginsdk.Workspace, since time.Time) []nightDay {
	var days []nightDay
	for _, p := range workspaces {
		if digest := ns.core.digest(p.ID, since); digest != "" {
			days = append(days, nightDay{Workspace: p, digest: digest})
		}
	}
	return days
}

func (ns *nightShift) digestedUntil(ctx context.Context, now time.Time) time.Time {
	var until time.Time
	if _, err := ns.host.StorageGet(ctx, selfDigestedKey, &until); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night digest start:", err)
	}
	if until.IsZero() {
		return now.Add(-24 * time.Hour)
	}
	return until
}

func (ns *nightShift) lastNight(ctx context.Context) time.Time {
	var last time.Time
	if _, err := ns.host.StorageGet(ctx, selfLastRunKey, &last); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night last run:", err)
	}
	return last
}

func (ns *nightShift) clearNight(ctx context.Context, date string) error {
	ledger, ok := ns.ledger(ctx)
	if !ok {
		return errors.New("night: read ledger")
	}
	for _, id := range ledger.Sessions {
		s := ns.core.session(id)
		if s == nil {
			continue
		}
		if err := ns.core.deleteTree(ctx, s); err != nil {
			fmt.Fprintln(os.Stderr, "agents: delete night session:", err)
		}
	}
	if err := ns.removeNightDir(); err != nil {
		return err
	}
	base, err := ns.self.Head(ctx)
	if err != nil {
		return err
	}
	return ns.host.StorageSet(ctx, selfNightSessionsKey, nightLedger{Running: true, Base: base, Date: date})
}

func (ns *nightShift) noteNight(ctx context.Context, s *session) {
	ledger, ok := ns.ledger(ctx)
	if !ok {
		return
	}
	ledger.Sessions = append(ledger.Sessions, s.snapshot().ID)
	if err := ns.host.StorageSet(ctx, selfNightSessionsKey, ledger); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night sessions:", err)
	}
}

func (ns *nightShift) nightOver(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	ledger, ok := ns.ledger(ctx)
	if !ok {
		return
	}
	ledger.Running = false
	if err := ns.host.StorageSet(ctx, selfNightSessionsKey, ledger); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night sessions:", err)
	}
}

func (ns *nightShift) reapNight(ctx context.Context) {
	ledger, _ := ns.ledger(ctx)
	if !ledger.Running {
		return
	}
	var ids []string
	refused := 0
	for _, s := range ns.nightSessions() {
		ns.core.closeSession(ctx, s, false)
		ids = append(ids, s.snapshot().ID)
		refused += s.snapshot().Refused
	}
	if err := ns.removeNightDir(); err != nil {
		fmt.Fprintln(os.Stderr, "agents: remove night sandboxes:", err)
	}
	if err := ns.host.StorageSet(ctx, selfNightSessionsKey, nightLedger{Sessions: ids}); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night sessions:", err)
	}
	ns.reportRestart(ctx, ledger, refused)
}

func (ns *nightShift) nightSessions() []*session {
	return slices.DeleteFunc(ns.core.allSessions(), func(s *session) bool { return s.snapshot().Night == "" })
}

func (ns *nightShift) ledger(ctx context.Context) (nightLedger, bool) {
	var ledger nightLedger
	if _, err := ns.host.StorageGet(ctx, selfNightSessionsKey, &ledger); err != nil {
		fmt.Fprintln(os.Stderr, "agents: night sessions:", err)
		return nightLedger{}, false
	}
	return ledger, true
}

func (ns *nightShift) nightPath(parts ...string) string {
	return filepath.Join(append([]string{ns.stateDir, nightRoot}, parts...)...)
}

func skipSlow(err error, name string, res *nightResult) error {
	if !errors.Is(err, errNightLimit) {
		return err
	}
	res.Skipped = append(res.Skipped, name+": "+errNightLimit.Error())
	return nil
}

func excludeFromSandbox(dir string, names ...string) error {
	var lines strings.Builder
	for _, name := range names {
		lines.WriteString("/" + name + "\n")
	}
	return files.Save(filepath.Join(selfrepo.SandboxGitDir(dir), gitExcludeFile), []byte(lines.String()))
}

func (ns *nightShift) removeSandbox(dir string) {
	err := errors.Join(os.RemoveAll(dir), os.RemoveAll(selfrepo.SandboxGitDir(dir)))
	for _, logs := range ns.nightLogs(dir) {
		err = errors.Join(err, os.RemoveAll(logs))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: remove sandbox:", err)
	}
}

func (ns *nightShift) removeNightDir() error {
	entries, err := os.ReadDir(ns.nightPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && filepath.Ext(entry.Name()) != selfrepo.GitDirName {
			ns.removeSandbox(ns.nightPath(entry.Name()))
		}
	}
	return os.RemoveAll(ns.nightPath())
}

func (ns *nightShift) nightLogs(sandbox string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agents: night logs:", err)
		return nil
	}
	root := ns.nightPath()
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		real = root
	}
	return nightLogDirs(home, root, real, sandbox)
}

func nightLogDirs(home, root, realRoot, sandbox string) []string {
	rel, err := filepath.Rel(root, sandbox)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	projects := filepath.Join(home, ".claude", "projects")
	var dirs []string
	for _, path := range []string{filepath.Join(root, rel), filepath.Join(realRoot, rel)} {
		dir := filepath.Join(projects, claudecli.ProjectDir(path))
		if filepath.Dir(dir) == projects {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}
