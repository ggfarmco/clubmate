package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/hookrun"
)

const (
	eventsDir        = ".clubmate/hooks"
	eventCreated     = "worktree-created"
	eventRemoving    = "worktree-removing"
	eventProject     = "project-added"
	eventSession     = "session-started"
	eventTurn        = "turn-ended"
	eventLanded      = "branch-landed"
	localCommand     = cmdid.HooksRunLocal
	hooksPlugin      = "hooks"
	viaCore          = "core"
	runsPrefix       = "hookruns/"
	notifiedPrefix   = "hooknotified/"
	treeLocalLimit   = hookrun.TreeLocalLimit
	asyncLimit       = 10 * time.Minute
	storageWait      = 10 * time.Second
	statusOK         = "ok"
	statusFailed     = "failed"
	statusTimedOut   = "timed out"
	statusSkipped    = "skipped"
	stillRunningText = "the previous run on this event still runs"
	needsTrustTitle  = "Hook script skipped"
	failedTitle      = "Hook script failed"
	notifyKind       = "info"
	sourceAgents     = "plugin:agents"
	sourceGit        = "plugin:git"
	sourceCore       = "core"
	deniedText       = "denied by user"
)

var (
	eventIDs     = []string{eventCreated, eventRemoving, eventProject, eventSession, eventTurn, eventLanded}
	legacyEvents = map[string]string{setupScript: eventCreated, teardownScript: eventRemoving}
)

type hookEvent struct {
	id          string
	workspace   string
	path        string
	repo        string
	worktree    string
	branch      string
	session     string
	userStarted bool
}

type hookCaller struct {
	userStarted bool
	session     string
}

func (c hookCaller) event(id, workspaceID, repo, worktree, branch string) hookEvent {
	return hookEvent{id: id, workspace: workspaceID, repo: repo, worktree: worktree, branch: branch, session: c.session, userStarted: c.userStarted}
}

type lastRun struct {
	At     time.Time `json:"at"`
	Status string    `json:"status"`
	Tail   string    `json:"tail,omitempty"`
}

type localArgs struct {
	Workspace string            `json:"workspace"`
	Event     string            `json:"event"`
	Dir       string            `json:"dir"`
	Env       map[string]string `json:"env"`
}

type localResult struct {
	Ran    int    `json:"ran"`
	Failed string `json:"failed"`
}

type notifyRequest struct {
	WorkspaceID string `json:"workspaceId"`
	Title       string `json:"title"`
	Message     string `json:"message"`
	Kind        string `json:"kind"`
	Quiet       bool   `json:"quiet,omitempty"`
}

type eventGuard struct {
	mu      sync.Mutex
	running map[string]bool
}

func (g *eventGuard) claim(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running[key] {
		return false
	}
	if g.running == nil {
		g.running = map[string]bool{}
	}
	g.running[key] = true
	return true
}

func (g *eventGuard) release(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.running, key)
}

func eventScript(event string) string {
	return filepath.Join(eventsDir, event+".sh")
}

func realDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func eventScripts(dir string) map[string]string {
	out := map[string]string{}
	if !realDir(filepath.Join(dir, hooksDir)) || !realDir(filepath.Join(dir, eventsDir)) {
		return out
	}
	for _, id := range eventIDs {
		script := eventScript(id)
		if info, err := os.Lstat(filepath.Join(dir, script)); err == nil && info.Mode().IsRegular() {
			out[id] = script
		}
	}
	return out
}

func repoScripts(dir string) []string {
	var out []string
	for _, script := range []string{setupScript, teardownScript} {
		if _, err := os.Lstat(filepath.Join(dir, script)); err == nil {
			out = append(out, script)
		}
	}
	scripts := eventScripts(dir)
	for _, id := range eventIDs {
		if script, ok := scripts[id]; ok {
			out = append(out, script)
		}
	}
	return out
}

func (e hookEvent) env() map[string]string {
	return map[string]string{
		"CLUBMATE_HOOK_EVENT":     e.id,
		"CLUBMATE_HOOK_WORKSPACE": e.workspace,
		"CLUBMATE_HOOK_REPO":      e.repo,
		"CLUBMATE_HOOK_WORKTREE":  e.worktree,
		"CLUBMATE_HOOK_BRANCH":    e.branch,
		"CLUBMATE_HOOK_SESSION":   e.session,
	}
}

func (k hooks) runEvent(ctx context.Context, src, cwd string, ev hookEvent, localLimit time.Duration) (string, error) {
	script := eventScript(ev.id)
	k.env = ev.env()
	out, err := k.execute(ctx, src, cwd, script, ev.userStarted)
	if out.untrusted {
		k.notifyUntrusted(ctx, src, script)
	}
	k.record(ctx, script, out, err)
	var notes []string
	switch {
	case err != nil:
	case out.skipped != "":
		notes = append(notes, fmt.Sprintf("Skipped %s: %s", script, out.skipped))
	case out.ran && out.res.ExitCode != 0:
		err = scriptFailed(script, out.res)
	}
	if err != nil && ev.id == eventCreated {
		return strings.Join(notes, "\n"), err
	}
	failed, note := k.runLocal(ctx, ev, cwd, localLimit)
	if note != "" {
		notes = append(notes, note)
	}
	if failed != "" {
		err = errors.Join(err, errors.New(failed))
	}
	return strings.Join(notes, "\n"), err
}

func (k hooks) runLocal(ctx context.Context, ev hookEvent, dir string, limit time.Duration) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out localResult
	err := k.h.RunCommand(ctx, localCommand, k.workspaceID, localArgs{Workspace: k.workspaceID, Event: ev.id, Dir: dir, Env: ev.env()}, &out)
	switch {
	case err == nil:
		return out.Failed, ""
	case strings.Contains(rpcMessage(err), errUnknownCommand.Error()):
		return "", ""
	}
	logError(localCommand, err)
	return "", "Couldn't run this Mac's hook scripts: " + rpcMessage(err)
}

func (k hooks) record(ctx context.Context, script string, out outcome, err error) {
	if err == nil && !out.ran && out.skipped == "" {
		return
	}
	last := lastRun{At: time.Now().UTC(), Status: statusOK, Tail: out.res.Tail}
	switch {
	case err != nil:
		last.Status, last.Tail = statusFailed, err.Error()
	case out.skipped != "":
		last.Status, last.Tail = statusSkipped, out.skipped
	case out.res.TimedOut:
		last.Status = statusTimedOut
	case out.res.ExitCode != 0:
		last.Status = statusFailed
	}
	k.store(ctx, k.runKey(script), last)
}

func (k hooks) store(ctx context.Context, key string, v any) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageWait)
	defer cancel()
	logError("store "+key, k.h.StorageSet(ctx, key, v))
}

func (k hooks) runKey(script string) string {
	return runsPrefix + k.repoHash() + "/" + strings.TrimSuffix(filepath.Base(script), ".sh")
}

func (k hooks) lastRun(ctx context.Context, script string) *lastRun {
	var last lastRun
	found, err := k.h.StorageGet(ctx, k.runKey(script), &last)
	logError("read "+k.runKey(script), err)
	if !found || err != nil {
		return nil
	}
	return &last
}

func (k hooks) notifyUntrusted(ctx context.Context, src, script string) {
	tree, _, err := readTree(filepath.Join(src, hooksDir))
	if err != nil {
		logError("read "+hooksDir, err)
		return
	}
	key := fmt.Sprintf("%s%s/%x", notifiedPrefix, k.repoHash(), tree)
	var sent bool
	if found, err := k.h.StorageGet(ctx, key, &sent); err != nil || found && sent {
		logError("read "+key, err)
		return
	}
	msg := fmt.Sprintf("%s in %s did not run: %s/ changed and needs trust. Allow it on the Hooks screen.", script, filepath.Base(k.primary), hooksDir)
	if k.notify(ctx, notifyRequest{Title: needsTrustTitle, Message: msg, Quiet: true}) {
		k.store(ctx, key, true)
	}
}

func (k hooks) notify(ctx context.Context, req notifyRequest) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageWait)
	defer cancel()
	req.WorkspaceID, req.Kind = k.workspaceID, notifyKind
	err := k.h.Call(ctx, "notify.post", req, nil)
	logError("notify", err)
	return err == nil
}

func scriptEventOf(ev pluginsdk.Event) (hookEvent, bool) {
	switch {
	case ev.Topic == agentsapi.TopicTurn && ev.Source == sourceAgents:
		var p agentsapi.Turn
		if !decodeEvent(ev, &p) || p.Worktree == "" {
			return hookEvent{}, false
		}
		return hookEvent{id: eventTurn, workspace: p.Workspace, path: p.Worktree, worktree: p.Worktree, session: p.Session}, true
	case ev.Topic == agentsapi.TopicSessionStarted && ev.Source == sourceAgents:
		var p agentsapi.SessionStarted
		if !decodeEvent(ev, &p) || p.Worktree == "" {
			return hookEvent{}, false
		}
		return hookEvent{id: eventSession, workspace: p.Workspace, path: p.Worktree, worktree: p.Worktree, session: p.Session, userStarted: p.ByUser}, true
	case ev.Topic == topicLanded && ev.Source == sourceGit:
		var p landedEvent
		if !decodeEvent(ev, &p) {
			return hookEvent{}, false
		}
		return hookEvent{id: eventLanded, workspace: p.Workspace, path: p.Repo, branch: p.Branch, session: p.Session}, true
	case ev.Topic == contract.TopicFolderAdded && ev.Source == sourceCore:
		var p contract.FolderAdded
		if !decodeEvent(ev, &p) {
			return hookEvent{}, false
		}
		return hookEvent{id: eventProject, workspace: p.Workspace, path: p.Path, session: p.AddedBy, userStarted: p.AddedBy == ""}, true
	}
	return hookEvent{}, false
}

func (a *app) scriptEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.Event) bool {
	e, ok := scriptEventOf(ev)
	if ok {
		go a.runScriptEvent(context.WithoutCancel(ctx), h, e)
	}
	return ok
}

func (a *app) runScriptEvent(ctx context.Context, h *pluginsdk.Host, e hookEvent) {
	ctx, cancel := context.WithTimeout(ctx, asyncLimit)
	defer cancel()
	f, tree, err := eventFolder(ctx, h, e.workspace, e.path)
	if err != nil || f == nil || tree != nil && f.GateTree(*tree) {
		logError(e.id+" hook of "+e.path, err)
		return
	}
	if target := gitrepo.Canonical(e.path); e.worktree != "" && tree != nil && target != tree.Real && target != f.Mapped(*tree) {
		return
	}
	home := f.Trees[0].Path
	e.repo, e.path = f.Repo, home
	if tree != nil {
		e.path, e.worktree = tree.Path, tree.Path
		if e.branch == "" {
			e.branch = tree.Branch
		}
	}
	k := hooks{h: h, workspaceID: e.workspace, primary: home}
	key := k.repoHash() + "/" + e.id
	if !a.events.claim(key) {
		k.record(ctx, eventScript(e.id), outcome{skipped: stillRunningText}, nil)
		return
	}
	defer a.events.release(key)
	if _, err := k.runEvent(ctx, home, e.path, e, asyncLimit); err != nil {
		k.notify(ctx, notifyRequest{Title: failedTitle, Message: fmt.Sprintf("%s in %s: %s", e.id, filepath.Base(home), err)})
	}
}

func eventFolder(ctx context.Context, h *pluginsdk.Host, workspaceID, path string) (*folder, *gitrepo.Worktree, error) {
	target := gitrepo.Canonical(path)
	var found *folder
	var tree *gitrepo.Worktree
	err := eachFolder(ctx, h, workspaceID, func(f *folder) error {
		if f.Repo == path {
			found, tree = f, gitrepo.Longest(f.Trees, target)
			return errStopWalk
		}
		if t := gitrepo.Longest(f.Trees, target); found == nil && t != nil {
			found, tree = f, t
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopWalk) {
		return nil, nil, err
	}
	return found, tree, nil
}

var (
	errStopWalk = errors.New("stop")
	errNoRepo   = errors.New("repo is required")
)

type hookScript struct {
	Event   string   `json:"event"`
	Path    string   `json:"path"`
	Legacy  bool     `json:"legacy"`
	Trusted bool     `json:"trusted"`
	LastRun *lastRun `json:"lastRun"`
}

type hooksState struct {
	Repo       string       `json:"repo"`
	NeedsTrust bool         `json:"needsTrust"`
	Changed    []string     `json:"changed"`
	Scripts    []hookScript `json:"scripts"`
}

func readHooksState(ctx context.Context, h *pluginsdk.Host, workspaceID, repo string) (hooksState, error) {
	if repo == "" {
		return hooksState{}, errNoRepo
	}
	f, err := gitFolder(ctx, h, workspaceID, repo)
	if err != nil {
		return hooksState{}, err
	}
	home := f.Trees[0].Path
	k := hooks{h: h, workspaceID: workspaceID, primary: home}
	out := hooksState{Repo: f.Repo, Changed: []string{}, Scripts: []hookScript{}}
	for _, script := range repoScripts(home) {
		event, legacy := legacyEvents[script]
		if !legacy {
			event = strings.TrimSuffix(filepath.Base(script), ".sh")
		}
		row := hookScript{Event: event, Path: script, Legacy: legacy, Trusted: k.trusted(ctx, home, script), LastRun: k.lastRun(ctx, script)}
		if !row.Trusted {
			out.NeedsTrust = true
			out.Changed = append(out.Changed, script)
		}
		out.Scripts = append(out.Scripts, row)
	}
	return out, nil
}

func allowHooks(ctx context.Context, h *pluginsdk.Host, workspaceID, repo string) (bool, error) {
	if repo == "" {
		return false, errNoRepo
	}
	f, err := gitFolder(ctx, h, workspaceID, repo)
	if err != nil {
		return false, err
	}
	home := f.Trees[0].Path
	if len(repoScripts(home)) == 0 {
		return false, fmt.Errorf("%s has no scripts in %s/", f.Repo, hooksDir)
	}
	reviewed, entries, err := readTree(filepath.Join(home, hooksDir))
	if err != nil {
		return false, err
	}
	args := map[string]string{
		"repo":   pathTail(home),
		"trusts": fmt.Sprintf("all of %s/ (%d entries, shown below)", hooksDir, len(entries)),
	}
	k := hooks{h: h, workspaceID: workspaceID, primary: home}
	if err := h.Approve(ctx, workspaceID, "Allow "+hooksDir+"/ scripts", hooksCommand, args, reviewAll(entries)); err != nil {
		if rpcMessage(err) == deniedText {
			return false, nil
		}
		return false, err
	}
	if err := k.allowAll(ctx, home, reviewed); err != nil {
		return false, err
	}
	return true, nil
}
