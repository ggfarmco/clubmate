package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

const (
	nvimInstancesTopic     = cmdid.EditorNvimInstances
	terminalInstancesTopic = cmdid.TerminalsInstances
	nvimStartCmd           = cmdid.EditorNvimStart
	terminalNewCmd         = cmdid.TerminalsNew
	terminalsSection       = "terminals"
	terminalList           = terminalsSection + ".list"
	nvimPane               = editorSection + ".pane"

	folderPrefix       = "folder."
	folderNvim         = folderPrefix + "nvim"
	folderTerminal     = folderPrefix + "terminal"
	folderTerminals    = folderPrefix + "terminals"
	folderNewSession   = folderPrefix + "newSession"
	folderCleanUp      = folderPrefix + "cleanUp"
	folderAddRepos     = folderPrefix + "addRepos"
	folderRemove       = folderPrefix + "remove"
	folderReveal       = folderPrefix + "reveal"
	folderSwitchBranch = folderPrefix + "switchBranch"
	folderNewWorktree  = folderPrefix + "newWorktree"
	folderAddFolder    = folderPrefix + "addFolder"
	folderManage       = folderPrefix + "manage"

	clientSwitchBranch = "switchBranch"
	clientNewWorktree  = "newWorktree"
	clientAddFolder    = "addFolder"
	clientManage       = "manageFolders"

	showNvimWord  = "Show nvim"
	startNvimWord = "Start nvim"
	removeWord    = "Remove from %s"
	addFolderWord = "Add folder"
	manageWord    = "Manage folders"
)

var manageEntry = sdui.MenuEntry{Action: folderManage, Label: manageWord, ClientAction: clientManage}

var errNoWorktree = errors.New("no worktree row")

type worktreeTools struct {
	mu        sync.Mutex
	nvim      map[string]map[string]string
	terminals map[string][]contract.TerminalInstance
}

func (t *worktreeTools) apply(topic string, payload json.RawMessage) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch topic {
	case nvimInstancesTopic:
		var ev tuihost.InstancesEvent
		if json.Unmarshal(payload, &ev) != nil || ev.Workspace == "" {
			return "", false
		}
		roots := map[string]string{}
		for _, in := range ev.Instances {
			roots[filepath.Clean(in.Root)] = in.State
		}
		if t.nvim == nil {
			t.nvim = map[string]map[string]string{}
		}
		t.nvim[ev.Workspace] = roots
		return ev.Workspace, true
	case terminalInstancesTopic:
		var ev contract.TerminalInstances
		if json.Unmarshal(payload, &ev) != nil || ev.Workspace == "" {
			return "", false
		}
		if t.terminals == nil {
			t.terminals = map[string][]contract.TerminalInstance{}
		}
		t.terminals[ev.Workspace] = ev.Instances
		return ev.Workspace, true
	}
	return "", false
}

func (t *worktreeTools) forget(workspaceID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.nvim, workspaceID)
	delete(t.terminals, workspaceID)
}

func (t *worktreeTools) of(workspaceID string) rowTools {
	t.mu.Lock()
	defer t.mu.Unlock()
	return rowTools{nvim: t.nvim[workspaceID], terminals: slices.Clone(t.terminals[workspaceID])}
}

type rowTools struct {
	nvim      map[string]string
	terminals []contract.TerminalInstance
	folders   []string
	byReal    map[string]string
	workspace string
	built     map[string][]sdui.MenuEntry
}

func (r rowTools) nvimRuns(root string) bool {
	state := r.nvim[filepath.Clean(root)]
	return state == tuihost.PhaseRunning || state == tuihost.PhaseStarting
}

func (r rowTools) liveTerminals(root string) []string {
	var out []string
	for _, t := range r.terminals {
		if !t.Exited && filepath.Clean(t.Root) == filepath.Clean(root) {
			out = append(out, "terminal:"+t.ID)
		}
	}
	return out
}

var folderMenuActions = []string{
	folderNvim, folderTerminal, folderTerminals, folderNewSession, folderReveal, folderCleanUp, folderAddRepos, folderRemove,
}

func (r rowTools) menu(root string) []sdui.MenuEntry {
	nvim := startNvimWord
	if r.nvimRuns(root) {
		nvim = showNvimWord
	}
	out := []sdui.MenuEntry{{Action: folderNvim, Label: nvim}, {Action: folderTerminal, Label: "Open terminal"}}
	if len(r.liveTerminals(root)) > 0 {
		out = append(out, sdui.MenuEntry{Action: folderTerminals, Label: "Terminals"})
	}
	out = append(out, sdui.MenuEntry{Action: folderNewSession, Label: "New session in worktree"})
	own := slices.Contains(r.folders, root)
	_, repo := gitrepo.RepoRoot(root)
	group := []sdui.MenuEntry{}
	if repo && own {
		group = append(group,
			sdui.MenuEntry{Action: folderSwitchBranch, Label: "Switch branch", ClientAction: clientSwitchBranch},
			sdui.MenuEntry{Action: folderNewWorktree, Label: "New worktree", ClientAction: clientNewWorktree})
	}
	if repo {
		group = append(group, sdui.MenuEntry{Action: folderCleanUp, Label: "Clean up worktrees"})
	} else if own {
		group = append(group, sdui.MenuEntry{Action: folderAddRepos, Label: "Add repos"})
	}
	if own {
		group = append(group, r.removeEntry())
	}
	if len(group) > 0 {
		group[0].Divider = true
		out = append(out, group...)
	}
	manage := manageEntry
	manage.Divider = true
	return append(out, manage, sdui.MenuEntry{Action: folderReveal, Label: "Reveal in Finder"})
}

func (r rowTools) removeEntry() sdui.MenuEntry {
	return sdui.MenuEntry{Action: folderRemove, Label: fmt.Sprintf(removeWord, r.workspace), Destructive: true}
}

func isFolderAction(action string) bool {
	return strings.HasPrefix(action, folderPrefix)
}

func (a *app) rowTools(w pluginsdk.Workspace) rowTools {
	r := a.tools.of(w.ID)
	r.folders, r.workspace = w.Paths(), w.Name
	r.built = map[string][]sdui.MenuEntry{}
	return r
}

func (a *app) folderAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	id, err := treeItemID(ev)
	if err != nil {
		return err
	}
	root, ok := strings.CutPrefix(strings.TrimPrefix(id, mirrorPrefix), groupPrefix)
	if !ok || root == "" {
		return errNoWorktree
	}
	switch ev.Action {
	case folderNvim:
		if err := a.host.RunCommandFor(ctx, ev.Caller, nvimStartCmd, ev.WorkspaceID, map[string]string{"root": root}, nil); err != nil {
			return err
		}
		return openNvim(ctx, a.host, ev.WorkspaceID, root)
	case folderTerminal:
		return a.host.RunCommandFor(ctx, ev.Caller, terminalNewCmd, ev.WorkspaceID, map[string]string{"root": root}, nil)
	case folderTerminals:
		return editorroot.OpenLocal(ctx, a.host, ev.WorkspaceID, terminalList, sdui.Params{"root": root})
	case folderNewSession:
		if goesTo(ctx, routeNew, sdui.Params{"root": root}) {
			return nil
		}
		a.openPicker(ev.WorkspaceID, root)
		return nil
	case folderReveal:
		return exec.CommandContext(ctx, "/usr/bin/open", "-R", root).Run()
	}
	w, err := a.host.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return err
	}
	switch ev.Action {
	case folderCleanUp:
		folder, ok := folderIn(w, root)
		if !ok {
			folder = owningFolder(ctx, w.Paths(), root)
		}
		return a.openCleanupSheet(ctx, ev.WorkspaceID, folder)
	case folderAddRepos:
		if folder, ok := folderIn(w, root); ok {
			if goesTo(ctx, routeRepos, sdui.Params{"request": folder}) {
				return nil
			}
			a.openReposSheet(ctx, w, folder, false)
		}
		return nil
	case folderRemove:
		return a.openFolderSheet(ctx, ev.WorkspaceID, root)
	}
	return nil
}

func openNvim(ctx context.Context, h *pluginsdk.Host, workspaceID, root string) error {
	return editorroot.OpenLocal(ctx, h, workspaceID, nvimPane, sdui.Params{"root": root})
}

func owningFolder(ctx context.Context, folders []string, root string) string {
	_, common, err := gitrepo.Dirs(ctx, root)
	if err != nil {
		return ""
	}
	for _, folder := range folders {
		if _, own, err := gitrepo.Dirs(ctx, folder); err == nil && own == common {
			return folder
		}
	}
	return ""
}

// Menu values are explicit row ids. A folder submenu on a session row
// uses that session's worktree, even when another session is open.
var listMenuActions = slices.Concat([]string{
	actClose, actDelete, actArchive, actRestore, actHandoff, actShowSession, actStop, actNoReply, actNoReplyBack,
	actContext, actTimes, actOpenReview, actCloseReviews, actBackToCard, actAsideNext,
	actNotifyAll, actNotifyNeeds, actNotifyMuted, actRemoveRun, actGateDelete,
}, folderMenuActions)

func (a listRoutes) menu(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var zero sdui.Result
	if !personDevice(ev.IsPerson(), ev.By.Person, ev.By.Device) {
		return zero, errUserAction
	}
	id, err := treeItemID(ev)
	if err != nil || id == "" {
		return zero, pluginsdk.ErrGone
	}
	id = strings.TrimPrefix(id, mirrorPrefix)
	if isFolderAction(ev.Action) {
		w, err := a.host.GetWorkspace(ctx, ev.WorkspaceID)
		if err != nil {
			return zero, err
		}
		root, folder := strings.CutPrefix(id, groupPrefix)
		if !folder {
			s, err := a.chat.core.lookup(ev.WorkspaceID, id)
			if err != nil {
				return zero, pluginsdk.ErrGone
			}
			root = s.snapshot().Worktree
		}
		if _, ok := folderIn(w, root); !ok && !a.inFolders(ctx, w, root) {
			return zero, errNoWorktree
		}
		id = groupPrefix + root
	} else if ev.Action == actContext || ev.Action == actShowSession {
		if _, err := a.chat.core.lookup(ev.WorkspaceID, id); err != nil {
			return zero, pluginsdk.ErrGone
		}
		route := routeSession
		if ev.Action == actContext {
			route = routeContext
		}
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: route, Params: sdui.Params{paramSession: id}}}}, nil
	}
	ev.Value, _ = json.Marshal(id)
	to := &navTo{}
	reply, _, err := a.chat.core.press(context.WithValue(ctx, navKey{}, to), ev)
	a.chat.core.kick(ev.WorkspaceID)
	return sdui.Result{Value: reply, Nav: to.nav}, err
}
