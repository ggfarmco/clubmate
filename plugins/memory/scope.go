package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	scopeUser     = "user"
	repoPrefix    = "repo:"
	pathPrefix    = "path:"
	agentPrefix   = "agent:"
	lookupTimeout = 2 * time.Second

	maxSessionRepos = 1000

	viaRemote = "remote"
	viaCore   = "core"
)

var (
	errWriteScope  = errors.New("you can write facts only in user, your repo or its paths; Factory notes go through factory_memory_note")
	errReadScope   = errors.New("you can read facts only in user, your repo and its paths")
	errUserOnly    = errors.New("only the user may run this command")
	errPluginOnly  = errors.New("only the agents or factory plugin may run this command")
	errEngineFiles = errors.New("memory.engine is files in this workspace: this tool is off, use your memory files (MEMORY.md)")

	errOtherWorkspace = errors.New("your session is not in the workspace this call names: call again without workspace")
)

type Caller struct {
	Workspace string
	Session   string
	Repo      string
	User      bool
	Plugin    string
}

type sessionIn struct {
	workspace string
	session   string
}

func (c Caller) author() string {
	switch {
	case c.User:
		return "user"
	case c.Session != "":
		return c.Session
	}
	return c.Plugin
}

func isUser(cmd pluginsdk.CommandRun) bool {
	switch cmd.Via {
	case "", viaRemote, viaCore:
		return cmd.Caller == "" && !cmd.Agent
	}
	return false
}

func pluginCaller(cmd pluginsdk.CommandRun, plugins ...string) bool {
	for _, p := range plugins {
		if cmd.Via == p && !cmd.Agent {
			return true
		}
	}
	return false
}

func (a *app) callerOf(ctx context.Context, cmd pluginsdk.CommandRun) (Caller, error) {
	if isUser(cmd) {
		return Caller{Workspace: cmd.WorkspaceID, User: true}, nil
	}
	if cmd.Caller == "" {
		return Caller{Workspace: cmd.WorkspaceID, Plugin: cmd.Via}, nil
	}
	repo, err := a.sessionRepo(ctx, cmd.WorkspaceID, cmd.Caller)
	if err != nil {
		return Caller{}, err
	}
	return Caller{Workspace: cmd.WorkspaceID, Session: cmd.Caller, Repo: repo, Plugin: cmd.Via}, nil
}

func (a *app) sessionRepo(ctx context.Context, workspaceID, session string) (string, error) {
	key := sessionIn{workspace: workspaceID, session: session}
	a.mu.Lock()
	repo, ok := a.worktrees[key]
	a.mu.Unlock()
	if ok {
		return repo, nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	var rows []struct {
		ID       string `json:"id"`
		Worktree string `json:"worktree"`
	}
	if err := a.h.RunCommand(ctx, cmdid.AgentsSessions, workspaceID, map[string]string{"session": session}, &rows); err != nil {
		return "", fmt.Errorf("find your session's worktree: %w", err)
	}
	worktree, found := "", false
	for _, r := range rows {
		if r.ID == session {
			worktree, found = r.Worktree, true
		}
	}
	if !found {
		return "", errOtherWorkspace
	}
	repo = ""
	if worktree != "" {
		var err error
		if repo, err = a.repoOf(ctx, worktree); err != nil {
			return "", fmt.Errorf("find your session's repo: %w", err)
		}
	}
	a.mu.Lock()
	if len(a.worktrees) >= maxSessionRepos {
		clear(a.worktrees)
	}
	a.worktrees[key] = repo
	a.mu.Unlock()
	return repo, nil
}

func readScopes(c Caller) []string {
	if c.User {
		return nil
	}
	if c.Repo == "" {
		return []string{scopeUser}
	}
	return []string{scopeUser, repoPrefix + c.Repo, pathPrefix + c.Repo + ":*"}
}

func (c Caller) mayRead(scope string) bool {
	if c.User {
		return true
	}
	if scope == scopeUser {
		return true
	}
	if c.Repo == "" {
		return false
	}
	if scope == repoPrefix+c.Repo {
		return true
	}
	repo, glob, ok := pathScopeParts(scope)
	return ok && repo == c.Repo && validGlob(glob)
}

func (c Caller) mayWrite(scope string) bool {
	if c.User {
		return true
	}
	return c.mayRead(scope)
}

func (c Caller) resolveScope(s string) (string, error) {
	switch {
	case s == "":
		if c.Repo != "" {
			return repoPrefix + c.Repo, nil
		}
		return scopeUser, nil
	case s == scopeUser:
		return s, nil
	case s == "repo":
		if c.Repo == "" {
			return "", errors.New("scope repo: your session has no repo")
		}
		return repoPrefix + c.Repo, nil
	case strings.HasPrefix(s, repoPrefix):
		if len(s) == len(repoPrefix) {
			return "", fmt.Errorf("scope %q names no repo", s)
		}
		return s, nil
	case strings.HasPrefix(s, agentPrefix):
		if len(s) == len(agentPrefix) {
			return "", fmt.Errorf("scope %q names no agent", s)
		}
		return s, nil
	case strings.HasPrefix(s, pathPrefix):
		rest := s[len(pathPrefix):]
		if strings.HasPrefix(rest, "/") {
			repo, glob, ok := strings.Cut(rest, ":")
			if !ok || repo == "" || glob == "" {
				return "", fmt.Errorf("scope %q: want path:<glob> or path:<repo>:<glob>", s)
			}
			return s, nil
		}
		if rest == "" {
			return "", fmt.Errorf("scope %q names no glob", s)
		}
		if c.Repo == "" {
			return "", errors.New("scope path: your session has no repo")
		}
		return pathPrefix + c.Repo + ":" + rest, nil
	}
	return "", fmt.Errorf("unknown scope %q: want user, repo, path:<glob>, repo:<path> or path:<repo>:<glob>", s)
}

func pathScopeParts(scope string) (repo, glob string, ok bool) {
	rest, found := strings.CutPrefix(scope, pathPrefix)
	if !found {
		return "", "", false
	}
	return strings.Cut(rest, ":")
}

func primaryRepo(ctx context.Context, worktree string) (string, error) {
	f, err := gitrepo.OpenFolder(ctx, worktree)
	switch {
	case errors.Is(err, gitrepo.ErrNotRepo):
		return "", nil
	case err != nil:
		return "", err
	case len(f.Trees) == 0:
		return "", nil
	}
	return f.Trees[0].Real, nil
}
