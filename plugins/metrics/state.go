package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/metrics"
)

const (
	reportKey    = "report"
	closedAfter  = 2*time.Hour + 10*time.Minute
	retryAfter   = time.Hour
	mostPageID   = 128
	readyMessage = "The first report comes after the first full day of use."
)

var (
	errPath      = errors.New("path must be a Markdown page of the wiki, such as speed.md")
	errWorkspace = errors.New("no such workspace, or more than one has this name: see clubmate workspace list")
	errOff       = errors.New("the speed report is off")

	pagePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]*\.md$`)
	pageOpens   = regexp.MustCompile(`^[A-Za-z0-9_.:/-]+$`)
)

type reportArgs struct {
	Path      string `json:"path"`
	Workspace string `json:"workspace"`
}

type reportConfig struct {
	Workspace string                 `json:"workspace"`
	Path      string                 `json:"path"`
	PageID    string                 `json:"pageId,omitempty"`
	Through   string                 `json:"through,omitempty"`
	Error     string                 `json:"error,omitempty"`
	Updated   time.Time              `json:"updated,omitzero"`
	Actions   map[string]actionState `json:"actions,omitempty"`
	Starts    []string               `json:"starts,omitempty"`
}

type reportState struct {
	Page  string `json:"page,omitempty"`
	State string `json:"state"`
}

func (a *app) load(ctx context.Context, h host) error {
	a.h = h
	var cfg reportConfig
	found, err := h.StorageGet(ctx, reportKey, &cfg)
	if err != nil {
		return fmt.Errorf("load the report settings: %w", err)
	}
	if found {
		a.keep(&cfg)
	}
	return nil
}

func (a *app) keep(cfg *reportConfig) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.report = cfg
}

func (a *app) current() *reportConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.report == nil {
		return nil
	}
	cfg := *a.report
	cfg.Actions = maps.Clone(cfg.Actions)
	return &cfg
}

func (a *app) store(ctx context.Context, cfg *reportConfig) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := a.h.StorageSet(ctx, reportKey, cfg); err != nil {
		return fmt.Errorf("store the report settings: %w", err)
	}
	a.keep(cfg)
	return nil
}

func (a *app) setReport(ctx context.Context, args reportArgs) (any, error) {
	page := strings.TrimSpace(args.Path)
	if !pagePattern.MatchString(page) || path.Clean(page) != page {
		return nil, errPath
	}
	workspace, err := a.workspace(ctx, strings.TrimSpace(args.Workspace))
	if err != nil {
		return nil, err
	}
	defer a.changed()
	a.runMu.Lock()
	defer a.runMu.Unlock()
	old := a.current()
	moved := old == nil || old.Workspace != workspace || old.Path != page
	if moved {
		if err := a.store(ctx, &reportConfig{Workspace: workspace, Path: page}); err != nil {
			return nil, err
		}
	}
	a.retry = time.Time{}
	err = a.update(ctx)
	if err != nil && moved {
		return nil, errors.Join(err, a.putBack(ctx, old))
	}
	if err != nil {
		return nil, err
	}
	if moved && old != nil {
		a.release(ctx, old)
	}
	cfg := a.current()
	return reportState{Page: cfg.PageID, State: cmp.Or(map[bool]string{true: readyMessage}[cfg.PageID == ""], "The report is on. Clubmate updates it after each day of use.")}, nil
}

func (a *app) putBack(ctx context.Context, old *reportConfig) error {
	a.retry = time.Time{}
	if old != nil {
		return a.store(ctx, old)
	}
	return a.forget(ctx)
}

func (a *app) forget(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := a.h.StorageDelete(ctx, reportKey); err != nil {
		return fmt.Errorf("turn the report off: %w", err)
	}
	a.keep(nil)
	return nil
}

func (a *app) workspace(ctx context.Context, want string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	all, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return "", err
	}
	var named []string
	for _, w := range all {
		if w.ID == want {
			return w.ID, nil
		}
		if w.Name == want {
			named = append(named, w.ID)
		}
	}
	if want == "" || len(named) != 1 {
		return "", errWorkspace
	}
	return named[0], nil
}

func (a *app) endReport(ctx context.Context) error {
	defer a.changed()
	a.runMu.Lock()
	defer a.runMu.Unlock()
	cfg := a.current()
	if cfg == nil {
		return errOff
	}
	if err := a.forget(ctx); err != nil {
		return err
	}
	a.release(ctx, cfg)
	return nil
}

func (a *app) release(ctx context.Context, cfg *reportConfig) {
	if cfg.PageID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	logError("give the old page back", a.h.RunCommand(ctx, cmdid.WikiEndReport, cfg.Workspace, map[string]string{"id": cfg.PageID}, nil))
}

func (a *app) runReport(ctx context.Context) error {
	defer a.changed()
	a.runMu.Lock()
	defer a.runMu.Unlock()
	return a.update(ctx)
}

func (a *app) update(ctx context.Context) error {
	cfg := a.current()
	if cfg == nil || a.now().Before(a.retry) {
		return nil
	}
	through := closedDay(a.now())
	if cfg.Through > a.now().UTC().Format(metrics.DayFormat) {
		cfg.Through = through
		if err := a.store(ctx, cfg); err != nil {
			return err
		}
	}
	if cfg.Through < through {
		if err := a.write(ctx, cfg, through); err != nil {
			a.retry = a.now().Add(retryAfter)
			failed := a.current()
			failed.Error = err.Error()
			return errors.Join(err, a.store(ctx, failed))
		}
	}
	logError("tell about a slower action", a.tell(ctx))
	return nil
}

func closedDay(now time.Time) string {
	return dayBefore(now.UTC().Add(-closedAfter).Format(metrics.DayFormat))
}

func (a *app) write(ctx context.Context, cfg *reportConfig, through string) error {
	days, err := loadDays(a.dir, through)
	if err != nil {
		return fmt.Errorf("read the measured days: %w", err)
	}
	last := cfg.Actions
	fresh := slices.IndexFunc(days, func(d useDay) bool { return d.Day > cfg.Through })
	cfg.Through = through
	if fresh < 0 {
		return a.store(ctx, cfg)
	}
	cfg.Actions = advanceAll(last, days, fresh)
	macs, err := a.compareMacs(ctx, through)
	logError("read the speed of other Macs", err)
	r := newReport(days, cfg.Actions, macs)
	r.macsUnread = err != nil
	text, summary := r.page(), r.summary(last, cfg.Starts)
	cfg.Starts, cfg.Error, cfg.Updated = r.startVerdicts(), "", a.now().UTC()
	var page struct {
		ID string `json:"id"`
	}
	call, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	args := map[string]string{"id": cfg.PageID, "path": cfg.Path, "text": text, "summary": summary}
	if err := a.h.RunCommand(call, cmdid.WikiWriteReport, cfg.Workspace, args, &page); err != nil {
		return fmt.Errorf("write the page: %w", err)
	}
	cfg.PageID = page.ID
	return a.store(ctx, cfg)
}

func advanceAll(last map[string]actionState, days []useDay, fresh int) map[string]actionState {
	next := map[string]actionState{}
	for _, name := range followed() {
		s, all := last[name.Action], newSeries(name.Action, days)
		for n := fresh + 1; n <= len(days); n++ {
			s, _ = advance(s, all, n)
		}
		if s.Open != nil || s.Past != nil || len(s.Slow) > 0 {
			next[name.Action] = s
		}
	}
	return next
}
