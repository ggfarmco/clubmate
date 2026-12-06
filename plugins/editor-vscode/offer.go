package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const vscodeDetail = "in VS Code"

type offeredResult struct {
	Offered bool `json:"offered"`
}

func (a *app) offerOpen(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args openArgs) (any, error) {
	if args.Path == "" {
		return nil, errNoPath
	}
	if strings.ContainsAny(args.Path, "\n\r") {
		return nil, errBadPath
	}
	p, err := h.GetWorkspace(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	var worktree string
	if sessions, err := agentcall.Sessions(ctx, h, cmd.WorkspaceID); err == nil {
		if s, ok := agentcall.Find(sessions, cmd.Caller); ok {
			worktree = s.Worktree
		}
	}
	path := args.Path
	if !filepath.IsAbs(path) {
		base := worktree
		if base == "" {
			if base, err = editorroot.Home(p, ""); err != nil {
				return nil, err
			}
		}
		path = filepath.Join(base, path)
	}
	root := worktree
	if _, located := editorroot.Locate(ctx, p, path); located != "" {
		root = located
	}
	if root == "" {
		if root, err = editorroot.Home(p, ""); err != nil {
			return nil, err
		}
	}
	what := path
	if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
		what = rel
	}
	if args.Line > 0 {
		what += ":" + strconv.Itoa(args.Line)
	}
	_, err = os.Stat(path)
	branch := gitrepo.BranchAt(ctx, root)
	if branch == "" {
		branch = filepath.Base(root)
	}
	req := contract.OfferRequest{
		Session: cmd.Caller, Tool: contract.OfferOpen, Label: "Open " + what, Detail: branch + " · " + vscodeDetail,
		Args: contract.OfferArgs{Root: root, Path: path, Line: args.Line, Col: args.Col, Exists: !errors.Is(err, fs.ErrNotExist), Section: h.PluginID(), Slot: mainSlot},
	}
	return offeredResult{Offered: true}, h.RunCommand(ctx, contract.CommandAgentsOffer, cmd.WorkspaceID, req, nil)
}
