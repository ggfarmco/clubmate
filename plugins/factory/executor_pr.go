package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	openedNew     = "opened"
	openedUpdated = "updated"
	openedFound   = "found"
	openedNothing = "nothing"

	pushCallLimit   = 15 * time.Minute
	keyFormat       = "%H%x1f%an%x1f%ae%x1f%at%x1f%s"
	keyFields       = 5
	maxOwnCommits   = 500
	maxCommitsShown = 1000
)

var (
	errBaseOffline = errors.New("no connection to the remote")
	errNoRepo      = errors.New("the workspace has no git folder")
)

type PRPlace struct {
	Workspace string
	Repo      string
	Card      string
}

type PRAccess struct {
	Kind    string
	Host    string
	Path    string
	Account string
}

type PROpen struct {
	PRPlace
	Account string
	Origin  string
	PR      *PullRequest
	Base    string
	Title   string
	Body    string
	Draft   bool
	Still   func() error
}

type PROpened struct {
	PR   PullRequest
	How  string
	Head string
}

type pushError struct {
	Kind string
	Text string
}

func (a PRAccess) repo() string {
	if a.Host == "" {
		return ""
	}
	return a.Host + "/" + a.Path
}

func (e pushError) Error() string {
	return cmp.Or(e.Text, "git push failed")
}

func (e *localExecutor) dirOf(ctx context.Context, at PRPlace) (string, error) {
	if at.Card != "" {
		if path, ok := e.Worktree(at.Card); ok {
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
	}
	if at.Repo != "" {
		return at.Repo, nil
	}
	var rows []worktreeRow
	if err := e.call(ctx, cmdid.GitWorktrees, at.Workspace, struct{}{}, &rows); err != nil {
		return "", fmt.Errorf("list worktrees: %w", err)
	}
	if len(rows) == 0 {
		return "", errNoRepo
	}
	return rows[0].Path, nil
}

func (e *localExecutor) forgeAt(ctx context.Context, at PRPlace) (forge, repoRef, error) {
	dir, err := e.dirOf(ctx, at)
	if err != nil {
		return nil, repoRef{}, err
	}
	return detectForge(ctx, dir)
}

func (e *localExecutor) Access(ctx context.Context, at PRPlace) (PRAccess, error) {
	f, ref, err := e.forgeAt(ctx, at)
	out := PRAccess{Kind: ref.Kind, Host: ref.Host, Path: ref.Path}
	if err != nil {
		return out, err
	}
	who, err := f.Access(ctx, ref)
	out.Account = who.Account
	if err == nil && !who.CanPush {
		err = forgeError{Kind: failNoAccess, Host: ref.Host, Tool: toolOf(ref.Kind), Account: who.Account}
	}
	return out, err
}

func (e *localExecutor) ReadPR(ctx context.Context, at PRPlace, p PullRequest) (forgePR, error) {
	dir, err := e.dirOf(ctx, at)
	if err != nil {
		return forgePR{}, err
	}
	f, ref, err := detectForge(ctx, dir)
	if err != nil {
		return forgePR{}, err
	}
	if err := ref.sameRepo(p.Repo); err != nil {
		return forgePR{}, err
	}
	return f.Read(ctx, ref, p.Number)
}

func (e *localExecutor) OpenPR(ctx context.Context, o PROpen) (PROpened, error) {
	e.mu.Lock()
	rec := e.cards[o.Card]
	e.mu.Unlock()
	if rec.Worktree == "" {
		return PROpened{}, errWorktreeGone
	}
	f, ref, err := detectForge(ctx, rec.Worktree)
	if err != nil {
		return PROpened{}, err
	}
	if err := boundOrigin(ctx, rec.Worktree, ref, o); err != nil {
		return PROpened{}, err
	}
	who, err := f.Access(ctx, ref)
	switch {
	case err != nil:
		return PROpened{}, err
	case who.Account != o.Account:
		return PROpened{}, forgeError{Kind: failAccount, Host: ref.Host, Tool: toolOf(ref.Kind), Account: who.Account, Detail: o.Account}
	case !who.CanPush:
		return PROpened{}, forgeError{Kind: failNoAccess, Host: ref.Host, Tool: toolOf(ref.Kind), Account: who.Account}
	}
	out := PROpened{PR: PullRequest{Kind: ref.Kind, Host: ref.Host, Repo: ref.full(), Account: who.Account}}
	if o.PR != nil {
		read, err := f.Read(ctx, ref, o.PR.Number)
		if err != nil {
			return PROpened{}, err
		}
		out.PR.forgePR = read
		if read.State != prOpen {
			out.How = openedNothing
			return out, nil
		}
		if read.Base != o.Base {
			return PROpened{}, forgeError{Kind: failBase, Host: ref.Host, Account: read.Base, Detail: o.Base}
		}
	}
	tip, err := e.git(ctx, rec.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return PROpened{}, err
	}
	out.Head = strings.TrimSpace(string(tip))
	if err := o.Still(); err != nil {
		return PROpened{}, err
	}
	var pushed gitapi.Pushed
	args := map[string]string{"path": rec.Worktree, "branch": rec.Branch, "tip": out.Head, "into": o.Base}
	if err := e.callWithin(ctx, pushCallLimit, cmdid.GitPushBranch, rec.Workspace, args, &pushed); err != nil {
		return PROpened{}, err
	}
	if pushed.Kind != "" {
		return PROpened{}, pushFailed(pushed, ref, who.Account)
	}
	if o.PR != nil {
		out.How = openedUpdated
		if read, err := f.Read(ctx, ref, o.PR.Number); err == nil {
			out.PR.forgePR = read
		}
		return out, nil
	}
	if err := o.Still(); err != nil {
		return PROpened{}, err
	}
	number, how, err := createOnce(ctx, f, ref, forgeNew{Head: rec.Branch, Base: o.Base, Title: o.Title, Body: o.Body, Draft: o.Draft})
	if err != nil {
		return PROpened{}, err
	}
	out.How = how
	read, err := f.Read(ctx, ref, number)
	if err != nil {
		read = forgePR{Number: number, URL: ref.pull(number), State: prOpen, Title: cleanLine(o.Title, maxForgeTitle), Head: out.Head, Base: o.Base, Draft: o.Draft}
	}
	out.PR.forgePR = read
	return out, nil
}

func boundOrigin(ctx context.Context, dir string, ref repoRef, o PROpen) error {
	want := o.Origin
	if o.PR != nil {
		want = o.PR.Repo
	}
	if err := ref.sameRepo(want); err != nil {
		return err
	}
	raw, err := runGit(ctx, dir, "remote", "get-url", "--push", "--all", remoteOrigin)
	if err != nil {
		return fmt.Errorf("read where origin pushes to: %w", err)
	}
	for line := range strings.Lines(string(raw)) {
		host, path, ok := parseRemote(line)
		to := repoRef{Host: host, Path: path}
		if !ok || to.sameRepo(ref.full()) != nil && (repoRef{Host: sshHost(ctx, line, host), Path: path}).sameRepo(ref.full()) != nil {
			return forgeError{Kind: failMoved, Host: ref.Host, Account: "another repo for a push", Detail: ref.full()}
		}
	}
	return nil
}

func createOnce(ctx context.Context, f forge, ref repoRef, n forgeNew) (int, string, error) {
	number, ok, err := f.Find(ctx, ref, n.Head, n.Base)
	if err != nil || ok {
		return number, openedFound, err
	}
	number, err = f.Create(ctx, ref, n)
	if err == nil {
		return number, openedNew, nil
	}
	if found, ok, again := f.Find(context.WithoutCancel(ctx), ref, n.Head, n.Base); again == nil && ok {
		return found, openedNew, nil
	}
	return 0, "", err
}

func pushFailed(p gitapi.Pushed, ref repoRef, account string) error {
	fail := forgeError{Host: ref.Host, Tool: "git", Account: account, Detail: p.Text}
	switch p.Kind {
	case gitapi.PushNoAccess:
		fail.Kind = failNoAccess
	case gitapi.GitSignedOut:
		fail.Kind = failSignedOut
	case gitapi.GitOffline:
		fail.Kind = failOffline
	default:
		return pushError{Kind: p.Kind, Text: p.Text}
	}
	return fail
}

func (e *localExecutor) AskPR(ctx context.Context, run, text string) error {
	rec, ok := e.recordOf(run)
	if !ok {
		return errUnknownRun
	}
	if text != "" {
		if err := e.call(ctx, cmdid.AgentsPrompt, rec.Workspace, map[string]any{"session": rec.Session, "text": text}, nil); err != nil {
			return err
		}
	}
	rec = e.update(run, func(st *runState) { st.Landing, st.Busy, st.queued = true, false, "" })
	return e.h.StorageSet(ctx, execRunKey(rec.Workspace, run), rec)
}

func (e *localExecutor) Asked(run string) bool {
	rec, ok := e.recordOf(run)
	return ok && rec.Landing && !rec.Ended
}

func (e *localExecutor) Unpushed(ctx context.Context, at PRPlace, base string) (int, error) {
	dir, err := e.dirOf(ctx, at)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	remote, local := "refs/remotes/"+remoteOrigin+"/"+base, "refs/heads/"+base
	if at.Card == "" {
		if err := gitrepo.Fetch(ctx, dir, remoteOrigin, base); err != nil {
			return 0, err
		}
		return e.count(ctx, dir, remote+".."+local)
	}
	all, err := e.count(ctx, dir, remote+"..HEAD")
	if err != nil || all == 0 {
		return 0, err
	}
	own, err := e.count(ctx, dir, "HEAD", "^"+remote, "^"+local)
	return all - own, err
}

func (e *localExecutor) count(ctx context.Context, dir string, revs ...string) (int, error) {
	out, err := e.git(ctx, dir, append(append([]string{"rev-list", "--count", "--max-count=" + strconv.Itoa(maxCommitsShown)}, revs...), "--")...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

func (e *localExecutor) Undo(ctx context.Context, at PRPlace, p PullRequest) (Undo, error) {
	dir, err := e.dirOf(ctx, at)
	if err != nil {
		return Undo{}, err
	}
	pull := fmt.Sprintf("refs/pull/%d/head", p.Number)
	if p.Kind == forgeGitLab {
		pull = fmt.Sprintf("refs/merge-requests/%d/head", p.Number)
	}
	if err := gitrepo.Fetch(ctx, dir, remoteOrigin, p.Base, pull); err != nil {
		return Undo{}, fetchFailed(ctx, p.Host, err)
	}
	ctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	shape, err := e.shapeOf(ctx, dir, p)
	if err != nil {
		return Undo{}, err
	}
	return undoOf(shape), nil
}

func fetchFailed(ctx context.Context, host string, err error) error {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && ctx.Err() == nil {
		return failureOf("git", host, string(exit.Stderr), exit.ExitCode())
	}
	return forgeError{Kind: failSlow, Host: host, Tool: "git"}
}

func (e *localExecutor) shapeOf(ctx context.Context, dir string, p PullRequest) (mergeShape, error) {
	if p.Commit == "" || p.Head == "" {
		return mergeShape{}, nil
	}
	out, err := e.git(ctx, dir, "rev-list", "--parents", "--max-count=1", p.Commit, "--")
	if err != nil {
		return mergeShape{}, err
	}
	m := mergeShape{Commit: p.Commit, Parents: len(strings.Fields(string(out))) - 1}
	if m.Parents != 1 {
		return m, nil
	}
	if m.Own, err = e.commitKeys(ctx, dir, "--no-merges", p.Head, "^"+p.Commit); err != nil || len(m.Own) == 0 || len(m.Own) >= maxOwnCommits {
		m.Own = nil
		return m, err
	}
	if m.Top, err = e.commitKeys(ctx, dir, "--first-parent", "--max-count="+strconv.Itoa(len(m.Own)), p.Commit); err != nil {
		return m, err
	}
	if p.BaseTip == "" {
		return m, nil
	}
	m.Fresh, err = e.count(ctx, dir, "--no-merges", p.Commit, "^"+p.Commit+"~"+strconv.Itoa(len(m.Own)), "^"+p.BaseTip)
	if err != nil {
		m.Fresh = 0
	}
	return m, nil
}

func (e *localExecutor) commitKeys(ctx context.Context, dir string, revs ...string) ([]commitKey, error) {
	out, err := e.git(ctx, dir, append(append([]string{"log", "--max-count=" + strconv.Itoa(maxOwnCommits), "--format=" + keyFormat}, revs...), "--")...)
	if err != nil {
		return nil, err
	}
	var keys []commitKey
	for line := range strings.Lines(string(out)) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), "\x1f", keyFields)
		if len(f) == keyFields {
			keys = append(keys, commitKey{Hash: f[0], Author: f[1], Email: f[2], At: f[3], Subject: f[4]})
		}
	}
	return keys, nil
}

func (e *localExecutor) DropBranch(ctx context.Context, at PRPlace, p PullRequest) (*LeftWork, error) {
	e.mu.Lock()
	rec, ok := e.cards[at.Card]
	e.mu.Unlock()
	if !ok || rec.Worktree == "" {
		return nil, nil
	}
	if _, err := os.Stat(rec.Worktree); err != nil {
		return nil, nil
	}
	left := &LeftWork{Path: rec.Worktree}
	read, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	head, err := e.git(read, rec.Worktree, "rev-parse", "--verify", "refs/heads/"+rec.Branch)
	if err != nil {
		return left, err
	}
	tip := strings.TrimSpace(string(head))
	status, err := e.git(read, rec.Worktree, "status", "--porcelain")
	if err != nil {
		return left, err
	}
	_, ancestor := e.git(read, rec.Worktree, "merge-base", "--is-ancestor", tip, p.Head)
	if !mayDrop(p, ancestor == nil, strings.TrimSpace(string(status)) != "") {
		if ancestor != nil {
			left.Commits, err = e.count(read, rec.Worktree, tip, "^"+p.Head)
		}
		return left, err
	}
	repo, err := e.git(read, rec.Worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return left, err
	}
	folder := at.Repo
	if folder == "" {
		folder = strings.TrimSuffix(strings.TrimSpace(string(repo)), "/.git")
	}
	if err := e.removeWorktree(ctx, rec.Workspace, folder, rec.Worktree); err != nil {
		return left, err
	}
	return nil, e.call(ctx, cmdid.GitBranchDelete, rec.Workspace, map[string]any{"repo": folder, "branch": rec.Branch, "tip": tip, "merged": true}, nil)
}

func (e *localExecutor) removeWorktree(ctx context.Context, ws, repo, path string) error {
	var op struct {
		ID string `json:"id"`
	}
	if err := e.call(ctx, cmdid.GitWorktreeRemove, ws, map[string]string{"repo": repo, "path": path}, &op); err != nil {
		return err
	}
	_, err := e.awaitOp(ctx, ws, op.ID)
	return err
}

func toolOf(kind string) string {
	if kind == forgeGitLab {
		return toolGitLab
	}
	return toolGitHub
}
