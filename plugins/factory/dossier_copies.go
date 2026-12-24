package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/gitrepo"
)

const gateDocsTimeout = 2 * time.Second

var errNoFolders = errors.New("the folders of this workspace can't be read now: call it again")

type shownFiles struct {
	Step    string
	Run     string
	By      string
	Sources []dossier.Source
	Kept    []string
}

type gateReading struct {
	mu     sync.Mutex
	found  bool
	shown  shownFiles
	read   map[string]dossier.File
	copies []dossier.Copy
	done   bool
}

func originsOf(ctx context.Context, root string, paths []string) []dossier.Origin {
	why := ignoredBy(ctx, paths, nil)
	out := make([]dossier.Origin, 0, len(paths))
	for _, path := range paths {
		place, err := filepath.Rel(root, path)
		out = append(out, dossier.Origin{
			Path:    path,
			Place:   place,
			Ignored: why[path] == notIgnored || why[path] == notInRepo,
			Dotted:  hiddenBelow(path, []string{root}),
			Known:   err == nil && why[path] != notUnknown,
		})
	}
	return out
}

func (a *app) checkNamed(ctx context.Context, ws string, c Card, docs []dossier.Source) ([]dossier.Copy, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	roots, err := a.knownRoots(ctx, ws, c.ID)
	if err != nil {
		return nil, err
	}
	named := slices.Clone(docs)
	copies := a.dossiers.Folder(ws, allCards)
	for i, s := range named {
		if copies != "" && gitrepo.Within(s.Path, copies) {
			return nil, fmt.Errorf("invalid_params: docs[%d] %s: %w", i, s.Path, dossier.ErrOwnCopy)
		}
		d, ok := findDoc(s.Path, roots)
		if !ok {
			return nil, fmt.Errorf("invalid_params: docs[%d] %s: %w", i, s.Path, dossier.ErrNoFile)
		}
		named[i].Path, named[i].Title, named[i].Root = d.Path, d.Title, rootOf(d.Path, roots)
	}
	return a.dossiers.Copy(ctx, ws, c.ID, named, a.now())
}

func (a *app) knownRoots(ctx context.Context, ws, card string) ([]string, error) {
	roots := a.docRoots(ctx, ws, card)
	trees := 0
	if a.reviewTree != nil {
		if _, ok := a.reviewTree(card); ok {
			trees = 1
		}
	}
	if len(roots) == trees {
		return nil, errNoFolders
	}
	return roots, nil
}

func (a *app) shownFiles(ctx context.Context, ws string, c Card, step string) (shownFiles, error) {
	roots, err := a.knownRoots(ctx, ws, c.ID)
	if err != nil {
		return shownFiles{}, err
	}
	docs, post := a.docsOf(roots, ws, c, step)
	out := shownFiles{Step: cmp.Or(post.Step, step), Run: post.Run, By: string(post.By)}
	have := a.dossiers.Of(ws, c.ID)
	anyNamed := slices.ContainsFunc(docs, func(d shownDoc) bool { return d.named })
	for _, d := range docs {
		switch {
		case d.copied.ID != "":
			out.Kept = append(out.Kept, d.copied.ID)
		case d.named || d.attached || !anyNamed || have.Has(d.Path):
			out.Sources = append(out.Sources, dossier.Source{Path: d.Path, Title: d.Title, Root: rootOf(d.Path, roots)})
		}
	}
	return out, nil
}

func arrivedAt(entries []Entry, step string) time.Time {
	if at := arrivalAt(entries, step); at >= 0 {
		return entries[at].At
	}
	return time.Time{}
}

func (a *app) gateDocs(ctx context.Context, ws string, c Card, step string) *GateDocs {
	if r, ok := a.openGateOf(ws, c); !ok || r.Step != step {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, gateDocsTimeout)
	defer cancel()
	now := a.now()
	reading := &gateReading{read: map[string]dossier.File{}}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if err := a.readGate(ctx, ws, c, step, now, reading); err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "factory: copy the documents of card %s at its gate: %v\n", c.ID, err)
		}
	}()
	select {
	case <-ended:
	case <-ctx.Done():
	}
	reading.mu.Lock()
	defer reading.mu.Unlock()
	if !reading.found {
		return nil
	}
	shown := reading.shown
	if reading.done {
		docs, err := a.recordShown(ctx, ws, c.ID, shown, reading.copies, now)
		if err == nil {
			return docs
		}
		fmt.Fprintf(os.Stderr, "factory: store the documents of card %s at its gate: %v\n", c.ID, err)
	}
	return lateDocs(a.dossiers.Of(ws, c.ID), shown, reading.read)
}

func (a *app) readGate(ctx context.Context, ws string, c Card, step string, now time.Time, r *gateReading) error {
	shown, err := a.shownFiles(ctx, ws, c, step)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.shown, r.found = shown, true
	r.mu.Unlock()
	var read []dossier.File
	for _, s := range shown.Sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := dossier.Read(s)
		if err != nil {
			continue
		}
		read = append(read, f)
		r.mu.Lock()
		r.read[s.Path] = f
		r.mu.Unlock()
	}
	copies, err := a.dossiers.Keep(ctx, ws, c.ID, read, now)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.copies, r.done = copies, true
	return nil
}

func lateDocs(have dossier.Dossier, shown shownFiles, read map[string]dossier.File) *GateDocs {
	out := &GateDocs{Versions: append([]string{}, shown.Kept...)}
	for _, s := range shown.Sources {
		f := read[s.Path]
		if v, ok := have.Holds(dossier.Copy{Tree: f.Tree, Size: f.Size, Origin: dossier.Origin{Path: s.Path}}); ok && f.Tree != "" {
			out.add(v.ID)
			continue
		}
		out.Late = append(out.Late, LateDoc{Path: s.Path, Hash: f.Tree})
	}
	return out
}

func (d *GateDocs) add(ids ...string) {
	for _, id := range ids {
		if !slices.Contains(d.Versions, id) {
			d.Versions = append(d.Versions, id)
		}
	}
}

func (a *app) recordShown(ctx context.Context, ws, card string, shown shownFiles, copies []dossier.Copy, at time.Time) (*GateDocs, error) {
	done, err := a.dossiers.Record(ctx, ws, card, dossier.Change{Step: shown.Step, Run: shown.Run, By: shown.By, At: at, Copies: copies})
	if err != nil && !errors.Is(err, dossier.ErrFull) {
		return nil, err
	}
	a.touch(ws, card, "")
	a.touchFeeds(ws, card, "")
	docs := &GateDocs{Versions: append([]string{}, shown.Kept...)}
	docs.add(done.Versions...)
	return docs, nil
}

func (a *app) gateCopies(ctx context.Context, ws string) (more bool, err error) {
	var errs []error
	open := func(r Request) bool { return r.Kind == requestGate && r.Verdict == nil && r.DocsAtOpen == nil }
	for _, r := range a.store.requestsWhere(ws, open) {
		if ctx.Err() != nil {
			break
		}
		if a.store.mayWriteCard(ctx, ws, r.Card) != nil {
			continue
		}
		if err := a.copyAtOpen(ctx, ws, r); err != nil && !errors.Is(err, errNoFolders) {
			errs = append(errs, fmt.Errorf("card %s: %w", r.Card, err))
		}
	}
	return false, errors.Join(errs...)
}

func (a *app) copyAtOpen(ctx context.Context, ws string, r Request) error {
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return nil
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	now := a.now()
	shown, err := a.shownFiles(ctx, ws, c, r.Step)
	if err != nil {
		return err
	}
	copies, err := a.dossiers.Copy(ctx, ws, c.ID, shown.Sources, now)
	if err != nil {
		return err
	}
	docs, err := a.recordShown(ctx, ws, c.ID, shown, copies, now)
	if err != nil {
		return err
	}
	return a.store.changeRequest(ctx, ws, r, func(cur *Request) bool {
		if cur.Verdict != nil || cur.DocsAtOpen != nil {
			return false
		}
		cur.DocsAtOpen = docs
		return true
	})
}

func (a *app) lateCopies(ctx context.Context, ws string) (more bool, err error) {
	var errs []error
	late := func(r Request) bool {
		return r.Verdict != nil && r.Docs != nil && slices.ContainsFunc(r.Docs.Late, LateDoc.waits)
	}
	for _, r := range a.store.requestsWhere(ws, late) {
		if ctx.Err() != nil {
			break
		}
		if a.store.mayWriteCard(ctx, ws, r.Card) != nil {
			continue
		}
		if err := a.copyLate(ctx, ws, r); err != nil && !errors.Is(err, errNoFolders) {
			errs = append(errs, fmt.Errorf("card %s: %w", r.Card, err))
		}
	}
	return false, errors.Join(errs...)
}

func (d LateDoc) waits() bool {
	return d.Hash != ""
}

func (a *app) copyLate(ctx context.Context, ws string, r Request) error {
	c, ok := a.store.card(ws, r.Card)
	if !ok {
		return nil
	}
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	roots, err := a.knownRoots(ctx, ws, c.ID)
	if err != nil {
		return err
	}
	_, post := docsAt(roots, entriesUntil(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)), r.Verdict.At), nil, r.Step)
	docs := &GateDocs{Versions: r.Docs.Versions}
	for _, late := range r.Docs.Late {
		d, ok := findDoc(late.Path, roots)
		if !ok || !late.waits() {
			docs.Late = append(docs.Late, LateDoc{Path: late.Path})
			continue
		}
		f, err := dossier.Read(dossier.Source{Path: d.Path, Title: d.Title, Root: rootOf(d.Path, roots)})
		if err != nil || f.Tree != late.Hash {
			docs.Late = append(docs.Late, LateDoc{Path: late.Path})
			continue
		}
		copies, err := a.dossiers.Keep(ctx, ws, c.ID, []dossier.File{f}, r.Verdict.At)
		if err != nil {
			return err
		}
		kept, err := a.recordShown(ctx, ws, c.ID, shownFiles{Step: cmp.Or(post.Step, r.Step), Run: post.Run, By: string(post.By)}, copies, r.Verdict.At)
		if err != nil {
			return err
		}
		docs.add(kept.Versions...)
	}
	return a.store.changeRequest(ctx, ws, r, func(cur *Request) bool {
		cur.Docs = docs
		return true
	})
}

func entriesUntil(entries []Entry, at time.Time) []Entry {
	return slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.At.After(at) })
}

func (a *app) dropDossier(ctx context.Context, ws, card string) {
	if err := a.dossiers.Drop(ctx, ws, card); err != nil {
		fmt.Fprintf(os.Stderr, "factory: drop the documents and decisions of card %s: %v\n", card, err)
	}
}
