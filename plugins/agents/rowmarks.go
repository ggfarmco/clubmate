package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/cmdid"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

const (
	nvimInstancesTopic     = cmdid.EditorNvimInstances
	terminalInstancesTopic = cmdid.TerminalsInstances
	nvimStartCmd           = cmdid.EditorNvimStart
	terminalNewCmd         = cmdid.TerminalsNew
	terminalsSection       = "terminals"
	terminalListSlot       = terminalsSection + ".list"
	editorMainSlot         = editorSection + ".main"

	markNvim      = "nvim"
	markTerminals = "terminals"
	nvimMarkIcon  = "chevron.left.forwardslash.chevron.right"
	termMarkIcon  = "apple.terminal"

	actMarkNvim        = "mark.nvim"
	actMarkTerminals   = "mark.terminals"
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

	clientSwitchBranch = "switchBranch"
	clientNewWorktree  = "newWorktree"
	clientAddFolder    = "addFolder"

	showNvimWord  = "Show nvim"
	startNvimWord = "Start nvim"
	removeWord    = "Remove from %s…"
	addFolderWord = "Add a folder to %s…"
)

var errNoWorktree = errors.New("no worktree row")

type terminalInstance struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Root    string `json:"root"`
	Session string `json:"session"`
	Exited  bool   `json:"exited"`
}

type terminalsEvent struct {
	Workspace string             `json:"workspace"`
	Instances []terminalInstance `json:"instances"`
}

type worktreeTools struct {
	mu        sync.Mutex
	nvim      map[string]map[string]string
	terminals map[string][]terminalInstance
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
		var ev terminalsEvent
		if json.Unmarshal(payload, &ev) != nil || ev.Workspace == "" {
			return "", false
		}
		if t.terminals == nil {
			t.terminals = map[string][]terminalInstance{}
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
	terminals []terminalInstance
	screen    contract.UIScreen
	folders   []string
	workspace string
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

func activityOfItem(item string) string {
	if root, ok := strings.CutPrefix(item, contract.ScreenNvim); ok {
		return contract.ActivityID(editorSection, root)
	}
	if id, ok := strings.CutPrefix(item, "terminal:"); ok {
		return contract.ActivityID(terminalsSection, id)
	}
	return ""
}

func (r rowTools) viewTone(items []string) string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id := activityOfItem(item); id != "" {
			ids = append(ids, id)
		}
	}
	switch {
	case r.screen.ViewsKeys != "" && slices.Contains(ids, r.screen.ViewsKeys):
		return sdui.MarkKeys
	case slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(r.screen.Views, id) }):
		return sdui.MarkFront
	case slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(r.screen.ViewsBehind, id) }):
		return sdui.MarkFull
	}
	return sdui.MarkQuiet
}

func (r rowTools) tone(items ...string) string {
	if r.screen.HasViews() {
		return r.viewTone(items)
	}
	switch {
	case r.screen.Keys != "" && slices.Contains(items, r.screen.Keys):
		return sdui.MarkKeys
	case slices.ContainsFunc(items, func(item string) bool { return slices.Contains(r.screen.OnScreen, item) }):
		return sdui.MarkFront
	case slices.ContainsFunc(items, func(item string) bool { return slices.Contains(r.screen.Behind, item) }):
		return sdui.MarkFull
	}
	return sdui.MarkQuiet
}

func (r rowTools) marks(root string) []sdui.RowMark {
	nvim := sdui.RowMark{ID: markNvim, Icon: nvimMarkIcon, State: sdui.MarkStart, Action: actMarkNvim, Label: startNvimWord}
	if r.nvimRuns(root) {
		nvim.State, nvim.Label = r.tone("nvim:"+filepath.Clean(root)), showNvimWord
	}
	out := []sdui.RowMark{nvim}
	if live := r.liveTerminals(root); len(live) > 0 {
		out = append(out, sdui.RowMark{ID: markTerminals, Icon: termMarkIcon, Text: strconv.Itoa(len(live)), State: r.tone(live...), Action: actMarkTerminals, Label: "Terminals"})
	}
	return out
}

func (r rowTools) menu(root string) []sdui.MenuEntry {
	nvim := startNvimWord
	if r.nvimRuns(root) {
		nvim = showNvimWord
	}
	out := []sdui.MenuEntry{{Action: folderNvim, Label: nvim}, {Action: folderTerminal, Label: "Open terminal"}}
	if len(r.liveTerminals(root)) > 0 {
		out = append(out, sdui.MenuEntry{Action: folderTerminals, Label: "Terminals…"})
	}
	out = append(out, sdui.MenuEntry{Action: folderNewSession, Label: "New session in…"})
	own := slices.Contains(r.folders, root)
	_, repo := gitrepo.RepoRoot(root)
	group := []sdui.MenuEntry{}
	if repo && own {
		group = append(group,
			sdui.MenuEntry{Action: folderSwitchBranch, Label: "Switch branch…", ClientAction: clientSwitchBranch},
			sdui.MenuEntry{Action: folderNewWorktree, Label: "New worktree…", ClientAction: clientNewWorktree})
	}
	if repo {
		group = append(group, sdui.MenuEntry{Action: folderCleanUp, Label: "Clean up worktrees…"})
	} else if own {
		group = append(group, sdui.MenuEntry{Action: folderAddRepos, Label: "Add repos…"})
	}
	if own {
		group = append(group,
			sdui.MenuEntry{Action: folderAddFolder, Label: fmt.Sprintf(addFolderWord, r.workspace), ClientAction: clientAddFolder},
			r.removeEntry())
	}
	if len(group) > 0 {
		group[0].Divider = true
		out = append(out, group...)
	}
	return append(out, sdui.MenuEntry{Action: folderReveal, Label: "Reveal in Finder", Divider: true})
}

func (r rowTools) removeEntry() sdui.MenuEntry {
	return sdui.MenuEntry{Action: folderRemove, Label: fmt.Sprintf(removeWord, r.workspace), Destructive: true}
}

func isFolderAction(action string) bool {
	return strings.HasPrefix(action, folderPrefix) || action == actMarkNvim || action == actMarkTerminals
}

func (a *app) rowTools(w pluginsdk.Workspace) rowTools {
	r := a.tools.of(w.ID)
	r.folders, r.workspace = w.Paths(), w.Name
	r.screen = a.shownScreen(w.ID)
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
	case actMarkNvim, folderNvim:
		if err := a.host.RunCommandFor(ctx, ev.Caller, nvimStartCmd, ev.WorkspaceID, map[string]string{"root": root}, nil); err != nil {
			return err
		}
		return a.host.FocusRoot(ctx, ev.WorkspaceID, editorSection, editorMainSlot, "", root)
	case folderTerminal:
		return a.host.RunCommandFor(ctx, ev.Caller, terminalNewCmd, ev.WorkspaceID, map[string]string{"root": root}, nil)
	case actMarkTerminals, folderTerminals:
		return a.host.FocusRoot(ctx, ev.WorkspaceID, terminalsSection, terminalListSlot, "", root)
	case folderNewSession:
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
			a.openReposSheet(w, folder, false)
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
