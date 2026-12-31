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
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	terminalInstancesTopic = cmdid.TerminalsInstances
	openWorktreeCmd        = cmdid.EditorsOpenWorktree
	terminalNewCmd         = cmdid.TerminalsNew
	terminalsSection       = "terminals"
	terminalList           = terminalsSection + ".list"

	folderPrefix       = "folder."
	folderNvim         = folderPrefix + "nvim"
	folderEditor       = folderPrefix + "editor"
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

	removeWord    = "Remove from %s"
	addFolderWord = "Add folder"
	manageWord    = "Manage folders"
)

var manageEntry = sdui.MenuEntry{Action: folderManage, Label: manageWord, ClientAction: clientManage}

var errNoWorktree = errors.New("no worktree row")

type worktreeTools struct {
	mu        sync.Mutex
	terminals map[string][]contract.TerminalInstance
}

func (t *worktreeTools) apply(payload json.RawMessage) (string, bool) {
	var ev contract.TerminalInstances
	if json.Unmarshal(payload, &ev) != nil || ev.Workspace == "" {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.terminals == nil {
		t.terminals = map[string][]contract.TerminalInstance{}
	}
	t.terminals[ev.Workspace] = ev.Instances
	return ev.Workspace, true
}

func (t *worktreeTools) forget(workspaceID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.terminals, workspaceID)
}

func (t *worktreeTools) of(workspaceID string) rowTools {
	t.mu.Lock()
	defer t.mu.Unlock()
	return rowTools{terminals: slices.Clone(t.terminals[workspaceID])}
}

type rowTools struct {
	editor    editorapi.State
	terminals []contract.TerminalInstance
	folders   []string
	byReal    map[string]string
	workspace string
	built     map[string][]sdui.MenuEntry
}

func (r rowTools) liveTerminals(root string) bool {
	return slices.ContainsFunc(r.terminals, func(t contract.TerminalInstance) bool {
		return !t.Exited && filepath.Clean(t.Root) == filepath.Clean(root)
	})
}

var folderMenuActions = []string{
	folderEditor, folderNvim, folderTerminal, folderTerminals, folderNewSession, folderReveal, folderCleanUp, folderAddRepos, folderRemove,
}

func (r rowTools) menu(root string) []sdui.MenuEntry {
	var out []sdui.MenuEntry
	if label, ok := r.editor.WorktreeLabel(); ok {
		out = append(out, sdui.MenuEntry{Action: folderEditor, Label: label, Help: r.editor.WorktreeHint()})
	}
	out = append(out, sdui.MenuEntry{Action: folderTerminal, Label: "Open terminal"})
	if r.liveTerminals(root) {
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
	r.folders, r.workspace, r.editor = w.Paths(), w.Name, a.editors.State()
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
	case folderEditor, folderNvim:
		return openWorktree(ctx, a.host, ev.Caller, ev.WorkspaceID, root, editorcall.From(ev))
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

type commandRunner interface {
	RunCommandFor(ctx context.Context, caller, id, workspaceID string, args, out any) error
}

func openWorktree(ctx context.Context, run commandRunner, caller, workspaceID, root, from string) error {
	return editorcall.Plain(run.RunCommandFor(ctx, caller, openWorktreeCmd, workspaceID, map[string]string{"root": root, "from": from}, nil))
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
