package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	scopeUser     = "user"
	repoPrefix    = "repo:"
	pathPrefix    = "path:"
	agentPrefix   = "agent:"
	lookupTimeout = 2 * time.Second

	maxSessionRepos = 1000
)

var (
	errWriteScope  = errors.New("you can write facts only in user, your repo or its paths; Factory notes go through factory_memory_note")
	errReadScope   = errors.New("you can read facts only in user, your repo and its paths")
	errGuestScope  = errors.New("you can read and write facts only in the repos of this workspace")
	errGuestRepo   = errors.New("this workspace has more than one repo or none: name one as repo:<path>")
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
	Guest     *guest
}

// guest is a person who is not the owner, also when an agent session acts for them. They know the facts of the repos of
// this workspace and nothing about the owner.
type guest struct {
	person string
	repos  []string
}

type sessionIn struct {
	workspace string
	session   string
}

func (c Caller) author() string {
	switch {
	case c.Guest != nil && c.Session == "":
		return c.Guest.person
	case c.User:
		return "user"
	case c.Session != "":
		return c.Session
	}
	return c.Plugin
}

func isGuest(cmd pluginsdk.CommandRun) bool {
	return cmd.By.Kind != "" && cmd.By.Person != contract.PersonOwner
}

func isUser(cmd pluginsdk.CommandRun) bool {
	return cmd.IsOwner() && !isGuest(cmd)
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
	if isGuest(cmd) {
		return a.guestCaller(ctx, cmd)
	}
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

func (a *app) guestCaller(ctx context.Context, cmd pluginsdk.CommandRun) (Caller, error) {
	ws, err := a.workspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return Caller{}, err
	}
	repos, err := a.reposOf(ctx, ws)
	if err != nil {
		return Caller{}, err
	}
	c := Caller{Workspace: cmd.WorkspaceID, Session: cmd.Caller, Plugin: cmd.Via, Guest: &guest{person: cmd.By.Person, repos: repos}}
	if cmd.Caller != "" {
		repo, err := a.sessionRepo(ctx, cmd.WorkspaceID, cmd.Caller)
		if err != nil {
			return Caller{}, err
		}
		if slices.Contains(repos, repo) {
			c.Repo = repo
		}
	}
	if c.Repo == "" && len(repos) == 1 {
		c.Repo = repos[0]
	}
	return c, nil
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
	if c.Guest != nil {
		// Never nil: no scopes at all means every fact.
		scopes := []string{}
		for _, repo := range c.Guest.repos {
			scopes = append(scopes, repoPrefix+repo, pathPrefix+repo+":*")
		}
		return scopes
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
	if c.Guest != nil {
		return slices.ContainsFunc(c.Guest.repos, func(repo string) bool { return inRepo(repo, scope) })
	}
	if scope == scopeUser {
		return true
	}
	if c.Repo == "" {
		return false
	}
	return inRepo(c.Repo, scope)
}

func inRepo(repo, scope string) bool {
	if scope == repoPrefix+repo {
		return true
	}
	of, glob, ok := pathScopeParts(scope)
	return ok && of == repo && validGlob(glob)
}

// withPaths adds the facts of the paths of a repo to the repo that the caller named.
func (c Caller) withPaths(scope string) []string {
	repo, ok := strings.CutPrefix(scope, repoPrefix)
	if ok && repo != "" && (c.Guest != nil || repo == c.Repo) {
		return []string{scope, pathPrefix + repo + ":*"}
	}
	return []string{scope}
}

func (c Caller) refusal(err error) error {
	if c.Guest != nil {
		return errGuestScope
	}
	return err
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
		if c.Guest != nil {
			return "", errGuestRepo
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
