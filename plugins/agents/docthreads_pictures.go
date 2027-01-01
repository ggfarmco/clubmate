package main

import (
	"context"
	"path/filepath"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/imaging"
	"clubmate/plugins/internal/gitrepo"
)

// threadPictures brings pictures into the folder of a thread: the uploads of a question and the files that an answer names.
type threadPictures struct{ host *pluginsdk.Host }

// Take finds the uploads of the person in ctx, since each person and each device has uploads of its own.
func (t threadPictures) Take(ctx context.Context, dir string, refs []string) ([]docthreads.Picture, error) {
	by, _ := pluginsdk.SubjectFrom(ctx)
	out := make([]docthreads.Picture, 0, len(refs))
	for _, ref := range refs {
		path, err := t.host.Uploaded(ctx, by, ref)
		if err != nil {
			return nil, err
		}
		data, _, err := imaging.PrepareUpload(path)
		if err != nil {
			return nil, err
		}
		p, err := keepPicture(dir, "", data)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Collect copies the first pictures that an answer names. A later change of such a file does not change the answer.
func (threadPictures) Collect(_ context.Context, dir string, c docthreads.Copy, text string) []docthreads.Picture {
	roots := append([]string{c.Cwd}, c.Reads...)
	var out []docthreads.Picture
	add := func(target string) {
		if len(out) == imaging.Max {
			return
		}
		path, ok := readableImage(target, roots)
		if !ok {
			return
		}
		data, _, err := imaging.Prepare(path)
		if err != nil {
			return
		}
		p, err := keepPicture(dir, filepath.Base(path), data)
		if err != nil {
			logError("keep a picture of an answer", err)
			return
		}
		if !slices.ContainsFunc(out, func(o docthreads.Picture) bool { return o.Sum == p.Sum }) {
			out = append(out, p)
		}
	}
	eachTarget(text, add, func(string) {}, add)
	return out
}

// readableImage finds a picture by a name from an answer. The file itself, and not only a link to it, must be in a folder that the copy may read.
func readableImage(target string, roots []string) (string, bool) {
	for _, root := range roots {
		path, ok := resolveImage(target, root)
		if !ok {
			continue
		}
		resolved := gitrepo.Canonical(path)
		if slices.ContainsFunc(roots, func(r string) bool { return r != "" && gitrepo.Within(resolved, gitrepo.Canonical(r)) }) {
			return path, true
		}
	}
	return "", false
}

func keepPicture(dir, name string, data []byte) (docthreads.Picture, error) {
	path, p, err := docthreads.KeepPicture(dir, name, data)
	if err != nil {
		return p, err
	}
	size := imaging.Ref(path, "")
	p.Width, p.Height = size.Width, size.Height
	return p, nil
}
