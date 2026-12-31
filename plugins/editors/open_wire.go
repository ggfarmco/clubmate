package main

import (
	"bytes"
	"context"
	"encoding/json"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/editorapi"
)

const (
	cmdOpen      = "editors.open"
	cmdLocations = "editors.locations"
	cmdSelection = "editors.selection"
	cmdReload    = "editors.reload"
)

type locationsArgs struct {
	Title string            `json:"title"`
	Items []editorapi.Place `json:"items"`
	From  string            `json:"from"`
}

type openArgs struct {
	editorapi.OpenArgs
	Root string `json:"root"`
}

type strictLocations struct {
	locationsArgs
}

type offerDesk struct {
	h *pluginsdk.Host
}

type rootArgs struct {
	Root string `json:"root"`
}

func (a *app) openCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, bool, error) {
	switch cmd.ID {
	case cmdOpen:
		return handled(cmd, func(args openArgs) (any, error) {
			return answer(a.launch.Open(ctx, launch.Open{
				Workspace: cmd.WorkspaceID, Root: args.Root, Path: args.Path, Line: args.Line, Col: args.Col,
				From: args.From, Who: whoOf(cmd),
			}))
		})
	case cmdLocations:
		return handled(cmd, func(args strictLocations) (any, error) {
			return answer(a.launch.Locations(ctx, launch.Locations{
				Workspace: cmd.WorkspaceID, Title: args.Title, Items: args.Items, From: args.From, Who: whoOf(cmd),
			}))
		})
	case cmdSelection:
		return handled(cmd, func(args rootArgs) (any, error) { return a.links.Selection(ctx, cmd.WorkspaceID, args.Root) })
	case cmdReload:
		return handled(cmd, func(args rootArgs) (any, error) {
			a.launch.BranchSwitched(ctx, cmd.WorkspaceID, args.Root)
			return nil, a.links.Reload(ctx, cmd.WorkspaceID, args.Root)
		})
	case cmdid.EditorsGuardSwitch:
		return handled(cmd, func(args rootArgs) (any, error) { return nil, a.launch.GuardSwitch(ctx, cmd.WorkspaceID, args.Root) })
	}
	return nil, false, nil
}

func whoOf(cmd pluginsdk.CommandRun) launch.Who {
	return launch.Who{Via: cmd.Via, Caller: cmd.Caller, Agent: cmd.Agent, User: cmd.IsOwnerHere()}
}

func answer(r launch.Reply, err error) (any, error) {
	if err != nil || r == (launch.Reply{}) {
		return nil, err
	}
	return r, nil
}

func (a *strictLocations) UnmarshalJSON(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(&a.locationsArgs)
}

func (d offerDesk) Post(ctx context.Context, workspace string, r contract.OfferRequest) error {
	return d.h.RunCommand(ctx, contract.CommandAgentsOffer, workspace, r, nil)
}

func (d offerDesk) Folders(ctx context.Context, workspace string) ([]string, error) {
	p, err := d.h.GetWorkspace(ctx, workspace)
	return p.Paths(), err
}

func (d offerDesk) AgentWorktree(ctx context.Context, workspace, session string) (string, error) {
	sessions, err := agentcall.Sessions(ctx, d.h, workspace)
	if err != nil {
		return "", err
	}
	caller, _ := agentcall.Find(sessions, session)
	return caller.Worktree, nil
}
