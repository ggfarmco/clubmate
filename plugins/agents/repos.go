package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"clubmate/pkg/pluginsdk"
)

const (
	repoFixFormat = "[Clubmate] %s failed and the user asks you to fix it.\n\n"
	repoFixTail   = "Where it failed:\n\n%s\n\n"
	repoFixRule   = "Fix it, then report with agents_task_report: ready, or failed with tail."
)

var (
	errRepoNotFailed = errors.New("this repo hasn't failed")
	errRepoNoChild   = errors.New("this repo has no open session to ask")
)

func (a *app) repoFixCommand(ctx context.Context, cmd pluginsdk.CommandRun, args repoLeaveArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errLandUser
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	a.landMu.Lock()
	defer a.landMu.Unlock()
	owner := a.handedTo(s)
	task := owner.snapshot().Task.clone()
	i := task.repoIndex(args.Repo)
	if i < 0 {
		return nil, errNotRepoChild
	}
	r := &task.Repos[i]
	switch {
	case r.State != landFailed:
		return nil, errRepoNotFailed
	case r.FixAsked:
		return nil, nil
	}
	kid := a.session(r.Session)
	if kid == nil || kid.snapshot().closed() {
		return nil, errRepoNoChild
	}
	fix := promptArgs{Text: r.fixText()}
	if err := fix.sign(ctx); err != nil {
		return nil, err
	}
	if err := a.submit(kid, &fix); err != nil {
		return nil, err
	}
	r.FixAsked = true
	owner.putTask(task)
	a.saveNow(ctx, owner)
	return nil, nil
}

func (r taskRepo) fixText() string {
	text := fmt.Sprintf(repoFixFormat, r.Name)
	if tail := strings.TrimSpace(r.Tail); tail != "" {
		text += fmt.Sprintf(repoFixTail, tail)
	}
	return text + repoFixRule
}

var reposActions = []string{actRepoFix, actRepoSession, actRepoCode, actRepoLeave}

func (a *app) reposAct(ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
	rec := s.snapshot()
	if rec.Task == nil {
		return nil
	}
	task := *rec.Task
	i := task.rowIndex(repoRowOf(node))
	if i < 0 {
		return nil
	}
	return a.repoAction(ctx, ev, ev.Action, s, task.Repos[i])
}

func repoRowOf(node string) string {
	parts := strings.Split(node, "/")
	if len(parts) <= reposRowPart {
		return ""
	}
	return parts[reposRowPart]
}

func (a *app) repoAction(ctx context.Context, ev pluginsdk.UIEvent, action string, s *session, r taskRepo) error {
	cmd := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID, Agent: ev.Agent, Caller: ev.Caller}
	args := repoLeaveArgs{Session: s.snapshot().ID, Repo: r.Path}
	switch action {
	case actRepoFix:
		_, err := a.repoFixCommand(ctx, cmd, args)
		return err
	case actRepoLeave:
		_, err := a.repoLeaveCommand(ctx, cmd, args)
		return err
	case actRepoSession:
		return a.show(ctx, ev, r.Session)
	case actRepoCode:
		return a.openRepoInCode(ctx, ev.WorkspaceID, r)
	}
	return nil
}

func (a *app) openRepoInCode(ctx context.Context, workspaceID string, r taskRepo) error {
	kid := a.session(r.Session)
	if kid == nil {
		return errRepoNoChild
	}
	return openNvim(ctx, a.host, workspaceID, kid.snapshot().Worktree)
}

func (a *app) repoKids(rec record) map[string]record {
	if rec.Task == nil {
		return nil
	}
	kids := map[string]record{}
	for _, r := range rec.Task.Repos {
		if kid := a.session(r.Session); kid != nil {
			kids[r.Session] = kid.snapshot()
		}
	}
	return kids
}
