package main

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"clubmate/pkg/contract"
)

var noticeWords = map[string][2]string{
	"session.switch.kept":    {"Switching sessions is slower", "Loaded session"},
	"session.switch.content": {"Switching sessions is slower", "Session content"},
	newSession:               {"Opening a new session is slower", "New session"},
	inputs:                   {"Clicks and keys are slower", "Click or key"},
}

func (a *app) tell(ctx context.Context) error {
	cfg := a.current()
	for _, action := range slices.Sorted(maps.Keys(cfg.Actions)) {
		s := cfg.Actions[action]
		if !s.due(action) {
			continue
		}
		if err := a.post(ctx, cfg, action, *s.Open); err != nil {
			return err
		}
		open := *s.Open
		open.Notified = true
		s.Open = &open
		cfg.Actions[action] = s
		if err := a.store(ctx, cfg); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) post(ctx context.Context, cfg *reportConfig, action string, f finding) error {
	words := noticeWords[action]
	what := words[1]
	if f.Quantile == tail {
		what += ", slowest 5%"
	}
	n := contract.Notification{WorkspaceID: cfg.Workspace, Title: words[0], Message: fmt.Sprintf("%s: %s → %s, since %s", what, ms(f.Before), ms(f.Now), a.since(cfg, action, f)), Kind: "info", Quiet: true}
	if len(cfg.PageID) <= mostPageID && pageOpens.MatchString(cfg.PageID) {
		n.Open = &contract.NotificationOpen{Section: "wiki", Page: cfg.PageID}
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := a.h.Call(ctx, "notify.post", n, nil); err != nil {
		return fmt.Errorf("notify about a slower action: %w", err)
	}
	return nil
}

func (a *app) since(cfg *reportConfig, action string, f finding) string {
	days, err := loadDays(a.dir, cfg.Through)
	if err != nil {
		return date(f.From)
	}
	if v, _, ok := (&report{days: days}).step(found{named: named{Action: action}, finding: f}); ok && f.Quantile == median {
		return v.version
	}
	return date(f.From)
}
