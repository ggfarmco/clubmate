package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorroot"
	"clubmate/plugins/internal/gitrepo"
)

const (
	nvimDetail   = "in its nvim"
	quickfixShow = "Show %d %s in the quickfix list"
	quickfixSeen = 2
)

type offeredResult struct {
	Offered bool `json:"offered"`
}

func agentCall(cmd pluginsdk.CommandRun) bool {
	return cmd.Agent || cmd.Caller != ""
}

func (a *app) offer(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, req contract.OfferRequest) error {
	req.Session = cmd.Caller
	return h.RunCommand(ctx, contract.CommandAgentsOffer, cmd.WorkspaceID, req, nil)
}

func (a *app) offerOpen(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args openArgs) (any, error) {
	if args.Path == "" {
		return nil, errNoPath
	}
	if strings.ContainsAny(args.Path, "\n\r") {
		return nil, errBadPath
	}
	caller := a.agentSession(ctx, h, cmd.WorkspaceID, cmd.Caller)
	path := args.Path
	if !filepath.IsAbs(path) {
		base := caller.Worktree
		if base == "" {
			e, err := a.host.Active(ctx, h, cmd.WorkspaceID)
			if e == nil || err != nil {
				return nil, errors.Join(err, errNoEditor)
			}
			base = e.Root
		}
		path = filepath.Join(base, path)
	}
	root, err := offerRoot(ctx, h, cmd.WorkspaceID, path, caller.Worktree)
	if err != nil {
		return nil, err
	}
	what := within(root, path)
	if args.Line > 0 {
		what += ":" + strconv.Itoa(args.Line)
	}
	_, err = os.Stat(path)
	return offeredResult{Offered: true}, a.offer(ctx, h, cmd, contract.OfferRequest{
		Tool: contract.OfferOpen, Label: "Open " + what, Detail: where(ctx, root, nvimDetail),
		Args: contract.OfferArgs{Root: root, Path: path, Line: args.Line, Col: args.Col, Exists: !errors.Is(err, fs.ErrNotExist)},
	})
}

func (a *app) offerQuickfix(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, args quickfixArgs) (any, error) {
	if err := validQuickfix(args); err != nil {
		return nil, err
	}
	caller := a.agentSession(ctx, h, cmd.WorkspaceID, cmd.Caller)
	root, err := offerRoot(ctx, h, cmd.WorkspaceID, args.Items[0].Path, caller.Worktree)
	if err != nil {
		return nil, err
	}
	title, items := capFiles(args)
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	noun := "places"
	if len(args.Items) == 1 {
		noun = "place"
	}
	var files []string
	for _, it := range items {
		if f := within(root, it.Path); len(files) < quickfixSeen && !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	return offeredResult{Offered: true}, a.offer(ctx, h, cmd, contract.OfferRequest{
		Tool: contract.OfferQuickfix, Label: fmt.Sprintf(quickfixShow, len(args.Items), noun), Detail: where(ctx, root, strings.Join(files, ", ")),
		Args: contract.OfferArgs{Root: root, Title: title, Items: raw},
	})
}

func (a *app) offerReview(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun, r *review, head string) error {
	a.reviewMu.Lock()
	files, comments, branch, id, root := len(r.Entries), len(r.openComments()), r.Branch, r.ID, r.Root
	a.reviewMu.Unlock()
	return a.offer(ctx, h, cmd, contract.OfferRequest{
		Tool: contract.OfferReview, Label: "Open the review of " + cmp.Or(head, branch, filepath.Base(root)),
		Detail: counted(files, "file") + " · " + counted(comments, "comment"),
		Args:   contract.OfferArgs{Root: root, Review: id},
	})
}

func counted(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return strconv.Itoa(n) + " " + noun
}

func offerRoot(ctx context.Context, h *pluginsdk.Host, workspaceID, path, fallback string) (string, error) {
	p, err := h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	if _, root := editorroot.Locate(ctx, p, path); root != "" {
		return root, nil
	}
	if fallback != "" {
		return fallback, nil
	}
	return editorroot.Home(p, "")
}

func within(root, path string) string {
	for _, base := range []string{root, gitrepo.Canonical(root)} {
		if rel, err := filepath.Rel(base, path); err == nil && filepath.IsLocal(rel) {
			return rel
		}
	}
	return path
}

func where(ctx context.Context, root, rest string) string {
	return cmp.Or(gitrepo.BranchAt(ctx, root), filepath.Base(root)) + " · " + rest
}
