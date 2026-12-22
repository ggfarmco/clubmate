package main

import (
	"context"
	"path"
	"path/filepath"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/fileindex"
)

const fileLocal = "file/"

func (d *docs) namesCmd(ctx context.Context, h *pluginsdk.Host, workspaceID string) (contract.Names, error) {
	res, err := d.collect(ctx, h, workspaceID, listArgs{}, fileindex.MaxFiles)
	if err != nil {
		return contract.Names{}, err
	}
	out := contract.Names{Items: make([]contract.Name, 0, len(res.Docs))}
	for _, doc := range res.Docs {
		at, _ := time.Parse(time.RFC3339, doc.Modified)
		dir := path.Dir(doc.Rel)
		if dir == "." {
			dir = ""
		}
		out.Items = append(out.Items, contract.Name{
			Activity: contract.ActivityID(docsID, fileLocal+doc.Path),
			Title:    filepath.Base(doc.Path),
			State:    dir,
			At:       at.Unix(),
			Path:     doc.Path,
		})
	}
	return out, nil
}
