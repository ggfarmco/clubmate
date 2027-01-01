package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/docsapi"
	"clubmate/plugins/internal/gitrepo"
)

func sumOf(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

// reviewOf is where the page finds its threads. A page of the wiki and a stored copy of a card have none: nobody edits them from here.
func (d *docs) reviewOf(ctx context.Context, ws contract.Workspace, abs string, src []byte) *sdui.ReviewOf {
	if docext.Kind(abs) != docext.KindMarkdown {
		return nil
	}
	if !pluginsdk.May(ctx, contract.RightAgentPrompt) || d.keptCopy(ws.ID, abs) {
		return nil
	}
	if slices.ContainsFunc(wikiDirs(ctx, ws), func(dir string) bool { return gitrepo.Within(abs, gitrepo.Canonical(dir)) }) {
		return nil
	}
	return &sdui.ReviewOf{Route: docsapi.RouteThreads, Path: abs, Sum: sumOf(src)}
}

func (d *docs) version(ctx context.Context, workspaceID, path string) (docsapi.Version, error) {
	o, err := d.named(ctx, workspaceID, sdui.Params{"path": path})
	if err != nil {
		return docsapi.Version{}, err
	}
	abs, src, err := load(o.path, o.allow)
	if err != nil {
		return docsapi.Version{}, err
	}
	return docsapi.Version{Path: abs, Sum: sumOf(src), Text: string(src)}, nil
}
