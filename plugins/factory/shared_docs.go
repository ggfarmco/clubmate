package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/gitrepo"
)

const (
	notIgnored  = "ignored"
	notHidden   = "hidden"
	notTooLarge = "too large"
	notStopped  = "stopped"
	notInRepo   = "not in a repo"
	notUnknown  = "unknown"
	notNewest   = "older"
)

type sharedDoc struct {
	Path  string
	Rel   string
	Not   string
	Wire  boardwire.Doc
	Files []sharedFile
}

type sharedFile struct {
	SHA256 string
	Size   int64
	Path   string
	Text   bool
}

func (a *app) sharedDocs(ctx context.Context, to outgoing, c Card, step string) ([]sharedDoc, error) {
	sh, who := to.share, to.who
	roots := a.docRoots(ctx, to.ws, c.ID)
	shown := a.stepDocs(ctx, to.ws, c, step)
	judge := judgeCopies(ctx, sh, slices.DeleteFunc(newestOf(a.dossierOf(to.ws, c.ID)), func(v dossier.Version) bool {
		return !slices.ContainsFunc(shown, func(d shownDoc) bool { return d.copied.ID == v.ID })
	}))
	titles := make([]string, len(shown))
	for i, d := range shown {
		titles[i] = d.Title
	}
	titles, err := who.hide(titles)
	if err != nil {
		return nil, err
	}
	out := make([]sharedDoc, 0, len(shown))
	images := make([][]string, 0, len(shown))
	var ask []string
	for i, d := range shown {
		if d.copied.ID != "" {
			doc, err := a.sharedCopy(to, judge, c.ID, d.copied)
			if err != nil {
				return nil, err
			}
			if doc.Not == "" {
				doc.Wire.Title = titles[i]
			}
			doc.Wire.Title = who.text(doc.Wire.Title)
			out, images = append(out, doc), append(images, nil)
			continue
		}
		doc := sharedDoc{Path: d.Path, Rel: d.Rel, Wire: boardwire.Doc{Title: who.text(titles[i]), Kind: docext.Kind(d.Path), Ext: strings.ToLower(filepath.Ext(d.Path))}}
		var pics []string
		if doc.Not = refusedDoc(d.Path, docext.MaxBytes, roots, sh); doc.Not == "" {
			ask = append(ask, d.Path)
			pics = slices.DeleteFunc(docImages(d.Path, rootOf(d.Path, roots)), func(path string) bool { return refusedDoc(path, docrender.MaxImage, roots, sh) != "" })
			ask = append(ask, pics...)
		}
		out = append(out, doc)
		images = append(images, pics)
	}
	why := ignoredBy(ctx, ask, sh.Folders)
	for i := range out {
		if shown[i].copied.ID != "" {
			continue
		}
		if out[i].Not == "" {
			out[i].Not = why[out[i].Path]
		}
		if out[i].Not == "" {
			pics := slices.DeleteFunc(images[i], func(path string) bool { return why[path] != "" })
			err := out[i].read(pics, who)
			if errors.Is(err, errNoMask) {
				return nil, err
			}
			if err != nil {
				out[i].Not = notUnknown
			}
		}
		if out[i].Not != "" {
			size := int64(0)
			if info, err := os.Stat(out[i].Path); err == nil {
				size = info.Size()
			}
			out[i].stayHere(who.text(filepath.Base(out[i].Path)), size)
		}
	}
	return out, nil
}

func (d *sharedDoc) stayHere(name string, size int64) {
	d.Files, d.Wire = nil, boardwire.Doc{Title: name, Kind: d.Wire.Kind, Ext: d.Wire.Ext, Not: d.Not}
	if d.Not == notTooLarge {
		d.Wire.Size = size
	}
}

func (d *sharedDoc) read(images []string, who scrubber) error {
	base := filepath.Dir(d.Path)
	for _, img := range images {
		for !gitrepo.Within(img, base) && base != filepath.Dir(base) {
			base = filepath.Dir(base)
		}
	}
	file, err := readShared(d.Path, true, who)
	if err != nil {
		return err
	}
	place, err := filepath.Rel(base, d.Path)
	if err != nil {
		return err
	}
	if err := boardwire.CheckPlace(place); err != nil {
		return err
	}
	d.Wire.Place, d.Wire.SHA256, d.Wire.Size = place, file.SHA256, file.Size
	d.Files = []sharedFile{file}
	for _, img := range images {
		pic, err := readShared(img, strings.EqualFold(filepath.Ext(img), ".svg"), who)
		if errors.Is(err, errNoMask) {
			return err
		}
		if err != nil {
			continue
		}
		place, err := filepath.Rel(base, img)
		if err != nil || boardwire.CheckPlace(place) != nil {
			continue
		}
		d.Files = append(d.Files, pic)
		d.Wire.Images = append(d.Wire.Images, boardwire.DocImage{Place: place, SHA256: pic.SHA256, Size: pic.Size})
	}
	return nil
}

func (f sharedFile) bytes(who scrubber) ([]byte, error) {
	limit := docrender.MaxImage
	if f.Text {
		limit = docext.MaxBytes
	}
	in, err := os.Open(f.Path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	raw, err := io.ReadAll(io.LimitReader(in, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Base(f.Path), limit)
	}
	if f.Text {
		hidden, err := who.hide([]string{string(raw)})
		if err != nil {
			return nil, err
		}
		raw = []byte(who.text(hidden[0]))
	}
	return raw, nil
}

func readShared(path string, text bool, who scrubber) (sharedFile, error) {
	f := sharedFile{Path: path, Text: text}
	raw, err := f.bytes(who)
	if err != nil {
		return sharedFile{}, err
	}
	sum := sha256.Sum256(raw)
	f.SHA256, f.Size = hex.EncodeToString(sum[:]), int64(len(raw))
	return f, nil
}

func refusedDoc(path string, limit int64, roots []string, sh boardShare) string {
	info, err := os.Stat(path)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return notUnknown
	case slices.ContainsFunc(sh.Hidden, func(dir string) bool { return withinFold(path, dir) }):
		return notStopped
	case hiddenBelow(path, roots):
		return notHidden
	case info.Size() > limit:
		return notTooLarge
	}
	return ""
}

func hiddenBelow(path string, roots []string) bool {
	rel := strings.TrimPrefix(strings.TrimPrefix(path, rootOf(path, roots)), "/")
	rel = strings.TrimPrefix(rel, treesDir)
	return slices.ContainsFunc(strings.Split(rel, "/"), func(part string) bool { return strings.HasPrefix(part, ".") })
}

func rootOf(path string, roots []string) string {
	root := ""
	for _, r := range roots {
		if gitrepo.Within(path, r) && len(r) > len(root) {
			root = r
		}
	}
	return root
}

func withinFold(path, dir string) bool {
	return gitrepo.Within(strings.ToLower(path), strings.ToLower(dir))
}

func docImages(path, root string) []string {
	if docext.Kind(path) != docext.KindMarkdown {
		return nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return docrender.Images(src, path, func(abs string) bool { return root != "" && gitrepo.Within(abs, root) })
}

func ignoredBy(ctx context.Context, paths, open []string) map[string]string {
	why := map[string]string{}
	groups := map[string][]string{}
	above := map[string][]string{}
	for _, path := range paths {
		if slices.ContainsFunc(open, func(dir string) bool { return gitrepo.Within(path, dir) }) {
			continue
		}
		top, ok := gitrepo.RepoRoot(filepath.Dir(path))
		if !ok {
			why[path] = notInRepo
			continue
		}
		if _, known := above[top]; !known {
			above[top] = reposAbove(top)
		}
		for _, repo := range above[top] {
			groups[repo] = append(groups[repo], path)
		}
	}
	for top, group := range groups {
		ignored, err := gitrepo.Ignored(ctx, top, group)
		for _, path := range group {
			switch {
			case err != nil:
				why[path] = notUnknown
			case ignored[path]:
				why[path] = notIgnored
			}
		}
	}
	return why
}

func reposAbove(top string) []string {
	out := []string{top}
	for at := top; ; {
		main := gitrepo.MainRoot(at)
		next, ok := gitrepo.RepoRoot(filepath.Dir(at))
		if !ok {
			return out
		}
		if next != main {
			out = append(out, next)
		}
		at = next
	}
}
