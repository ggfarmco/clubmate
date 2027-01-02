package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/gitrepo"
)

var errFullPath = errors.New("invalid_params: path must be a full path")

type versionArgs struct {
	Path  string `json:"path"`
	Exact bool   `json:"exact"`
}

func sumOf(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

// reviewed says that a document can have threads. A page of the wiki and a stored copy of a card have none: nobody edits them from here.
func (d *docs) reviewed(ctx context.Context, ws contract.Workspace, abs string) bool {
	return docext.Kind(abs) == docext.KindMarkdown && !d.keptCopy(ws.ID, abs) &&
		!slices.ContainsFunc(wikiDirs(ctx, ws), func(dir string) bool { return gitrepo.Within(abs, gitrepo.Canonical(dir)) })
}

// reviewOf is where the page finds its threads.
func (d *docs) reviewOf(ctx context.Context, ws contract.Workspace, abs string, src []byte) *sdui.ReviewOf {
	if !pluginsdk.May(ctx, contract.RightAgentPrompt) || !d.reviewed(ctx, ws, abs) {
		return nil
	}
	return &sdui.ReviewOf{Route: docsapi.RouteThreads, Path: abs, Sum: sumOf(src)}
}

// version reads a document. Exact is for a change of one file: it does not go on to the copy that a landing made, which is another file.
func (d *docs) version(ctx context.Context, workspaceID string, args versionArgs) (docsapi.Version, error) {
	path, allow := args.Path, (func(string) bool)(nil)
	if args.Exact {
		_, scope, err := d.exact(ctx, workspaceID, path)
		if err != nil {
			return docsapi.Version{}, err
		}
		allow = scope
	} else {
		o, err := d.named(ctx, workspaceID, sdui.Params{"path": path})
		if err != nil {
			return docsapi.Version{}, err
		}
		path, allow = o.path, o.allow
	}
	abs, src, err := load(path, allow)
	if err != nil {
		return docsapi.Version{}, err
	}
	return docsapi.Version{Path: abs, Sum: sumOf(src), Text: string(src)}, nil
}

// exact gives the scope for one file by its full path.
func (d *docs) exact(ctx context.Context, workspaceID, path string) (contract.Workspace, func(string) bool, error) {
	if !filepath.IsAbs(path) {
		return contract.Workspace{}, nil, errFullPath
	}
	ws, err := d.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return contract.Workspace{}, nil, err
	}
	return ws, d.scope(ctx, ws, lazySessions(ctx, d.h, ws.ID)), nil
}
