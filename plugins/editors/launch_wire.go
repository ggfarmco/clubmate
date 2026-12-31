package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
)

const (
	terminalsSection = "terminals"
	terminalPane     = terminalsSection + ".terminal"
	rootTopic        = "editors.root"
)

var nvimClient = filepath.Join("nvim", "start.lua")

type chooseArgs struct {
	For      string `json:"for"`
	Editor   string `json:"editor"`
	Command  string `json:"command"`
	Terminal *bool  `json:"terminal"`
}

type askArgs struct {
	For string `json:"for"`
}

type rootEvent struct {
	Workspace string `json:"workspace"`
	Folder    string `json:"folder"`
}

type launchDesk struct {
	h *pluginsdk.Host
}

type workspaceDesk struct {
	offerDesk
	links *links.Service
}

func launchPorts(h *pluginsdk.Host, linked *links.Service) launch.Ports {
	desk := launchDesk{h: h}
	return launch.Ports{
		Linked: linked, Terminals: desk, Programs: launch.Mac{}, Store: h,
		Offers: offerDesk{h: h}, Workspaces: workspaceDesk{offerDesk: offerDesk{h: h}, links: linked}, Agents: desk,
		Client: resource(nvimClient), NeovimWasOff: desk.neovimWasOff,
		RootMoved: func(ctx context.Context, workspace, folder string) error {
			_, err := h.Publish(ctx, rootTopic, rootEvent{Workspace: workspace, Folder: folder})
			return err
		},
		Notify: func(ctx context.Context, n contract.Notification) error { return h.Call(ctx, "notify.post", n, nil) },
		Changed: func(ctx context.Context) error {
			if err := h.Invalidate(ctx, "", routeSettings, nil); err != nil {
				return err
			}
			_, err := h.Publish(ctx, editorapi.TopicChanged, struct{}{})
			return err
		},
	}
}

func (a *app) launchCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdid.EditorsState:
		return handled(cmd, func(struct{}) (any, error) {
			st, err := a.launch.State(ctx)
			st.ToolCards = a.reviews.ToolCards()
			return st, err
		})
	case cmdid.EditorsChoose:
		return handled(cmd, func(args chooseArgs) (any, error) {
			return a.launch.Choose(ctx, launch.Choose{
				Workspace: cmd.WorkspaceID, For: args.For, Editor: args.Editor, Command: args.Command,
				Terminal: args.Terminal, Who: whoOf(cmd),
			})
		})
	case cmdid.EditorsAskAgent:
		return handled(cmd, func(args askArgs) (any, error) {
			return nil, a.launch.AskAgent(ctx, whoOf(cmd), cmd.WorkspaceID, args.For)
		})
	}
	return nil, false, nil
}

func (d launchDesk) On(ctx context.Context) (bool, error) {
	on, _, err := editorcall.PluginOn(ctx, d.h, terminalsSection)
	return on, err
}

func (d launchDesk) Hold() (string, bool) {
	path := resource("tools", "clubmate")
	return path, path != ""
}

func resource(parts ...string) string {
	path := filepath.Join(pluginsdk.ResourcesDir(), filepath.Join(parts...))
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || pluginsdk.ResourcesDir() == "" {
		return ""
	}
	return path
}

func (d launchDesk) New(ctx context.Context, t launch.Terminal) (string, error) {
	args := map[string]any{"command": t.Command, "title": t.Title, "quiet": t.Quiet, "once": t.Once, "editor": t.Editor}
	if t.Root != "" {
		args["root"] = t.Root
	}
	var started struct {
		ID string `json:"id"`
	}
	err := d.h.RunCommand(ctx, cmdid.TerminalsNew, t.Workspace, args, &started)
	return started.ID, err
}

func (d launchDesk) Close(ctx context.Context, workspace, id string) error {
	return d.h.RunCommand(ctx, cmdid.TerminalsClose, workspace, map[string]string{"sessionId": id}, nil)
}

func (d launchDesk) Rename(ctx context.Context, workspace, id, title string) error {
	return d.h.RunCommand(ctx, cmdid.TerminalsRename, workspace, map[string]string{"id": id, "title": title}, nil)
}

func (d launchDesk) Instances(ctx context.Context, workspace string) ([]contract.TerminalInstance, error) {
	var list []contract.TerminalInstance
	err := d.h.RunCommand(ctx, cmdid.TerminalsInstances, workspace, struct{}{}, &list)
	return list, err
}

func (d launchDesk) Show(ctx context.Context, workspace, id string) error {
	return openPlace(ctx, d.h, workspace, terminalPane, sdui.Params{"id": id})
}

func openPlace(ctx context.Context, h *pluginsdk.Host, workspace, route string, params sdui.Params) error {
	err := editorroot.OpenLocal(ctx, h, workspace, route, params)
	if errors.Is(err, pluginsdk.ErrNoApp) {
		pluginsdk.LogError("editors", "open "+route, err)
		return nil
	}
	return err
}

func (d launchDesk) Ask(ctx context.Context, workspace, title, prompt string) error {
	return agentcall.Ask(ctx, d.h, workspace, title, prompt, true)
}

func (d launchDesk) neovimWasOff(ctx context.Context) (bool, error) {
	var core struct {
		WasOff bool `json:"neovimWasOff"`
	}
	err := d.h.Call(ctx, "editor.state", struct{}{}, &core)
	return core.WasOff, err
}

func (d workspaceDesk) All(ctx context.Context) ([]contract.Workspace, error) {
	return d.h.ListWorkspaces(ctx)
}

func (d workspaceDesk) Get(ctx context.Context, workspace string) (contract.Workspace, error) {
	return d.h.GetWorkspace(ctx, workspace)
}

func (d workspaceDesk) Given(ctx context.Context, workspace, root string) (string, error) {
	p, err := d.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return "", err
	}
	return editorroot.Given(ctx, p, root)
}

func (d workspaceDesk) Locate(ctx context.Context, workspace, path string) (string, error) {
	p, err := d.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return "", err
	}
	return editorroot.WorkRoot(ctx, p, path, func(root string) bool {
		_, ok := d.links.Nvim(workspace, root, contract.EditorCanOpen)
		return ok
	}), nil
}

func (d workspaceDesk) Show(ctx context.Context, workspace string) error {
	return d.h.OpenWorkspace(ctx, workspace)
}
