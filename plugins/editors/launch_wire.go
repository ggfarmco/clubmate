package main

import (
	"context"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/tuihost"
)

const terminalsSection = "terminals"

type chooseArgs struct {
	For      string `json:"for"`
	Editor   string `json:"editor"`
	Command  string `json:"command"`
	Terminal *bool  `json:"terminal"`
}

type askArgs struct {
	For string `json:"for"`
}

type launchDesk struct {
	h *pluginsdk.Host
}

type workspaceDesk struct {
	offerDesk
	editor hosted
}

func launchPorts(h *pluginsdk.Host, linked *links.Service, editor hosted) launch.Ports {
	desk := launchDesk{h: h}
	return launch.Ports{
		Linked: linked, Hosted: editor, Terminals: desk, Programs: launch.Mac{}, Store: h,
		Offers: offerDesk{h: h}, Workspaces: workspaceDesk{offerDesk: offerDesk{h: h}, editor: editor}, Agents: desk,
		Changed: func(ctx context.Context, now launch.Settings) error {
			if err := renderSettings(ctx, h, now); err != nil {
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
	path := tuihost.Bundled("tools/clubmate")
	return path, path != ""
}

func (d launchDesk) New(ctx context.Context, t launch.Terminal) (string, error) {
	args := map[string]any{"command": t.Command, "title": t.Title, "quiet": t.Quiet, "once": t.Once}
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
	return d.h.FocusNode(ctx, workspace, terminalsSection, terminalsSection+".main", id)
}

func (d launchDesk) Ask(ctx context.Context, workspace, title, prompt string) error {
	return agentcall.Ask(ctx, d.h, workspace, title, prompt, true)
}

func (d workspaceDesk) Shown(ctx context.Context, workspace string) (string, error) {
	if root := d.editor.shown(ctx, workspace); root != "" {
		return root, nil
	}
	p, err := d.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return "", err
	}
	return editorroot.Home(p, "")
}

func (d workspaceDesk) Locate(ctx context.Context, workspace, path string) (string, error) {
	p, err := d.h.GetWorkspace(ctx, workspace)
	if err != nil {
		return "", err
	}
	_, root := editorroot.Locate(ctx, p, path)
	return root, nil
}

func (d workspaceDesk) Front(ctx context.Context) (string, bool) {
	front, err := d.h.Presence(ctx)
	if err != nil || len(front) == 0 {
		return "", false
	}
	return front[0], true
}
