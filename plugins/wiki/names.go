package main

import (
	"cmp"
	"context"
	"io/fs"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/gitrepo"
)

func (w *wiki) namesCmd(ctx context.Context, workspaceID string) (contract.Names, error) {
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return contract.Names{}, err
	}
	out := contract.Names{Items: []contract.Name{}}
	for _, p := range w.projects(ctx, ws) {
		s := Open(p, w.now)
		metas, err := s.loadMeta()
		if err != nil {
			return contract.Names{}, err
		}
		err = s.walk(func(page, abs string, info fs.FileInfo) {
			at := s.pageAt(page, abs, info, metas)
			folder, _, nested := strings.Cut(page, "/")
			if !nested {
				folder = ""
			}
			out.Items = append(out.Items, contract.Name{
				Activity: pageActivityID(pageID(p.Name, page)),
				Title:    cmp.Or(at.Title, page),
				State:    folder,
				At:       at.Updated.Unix(),
				Service:  at.Shadow,
				Path:     gitrepo.Canonical(abs),
			})
		})
		if err != nil {
			return contract.Names{}, err
		}
	}
	return out, nil
}
