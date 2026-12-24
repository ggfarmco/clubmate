package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/plugins/factory/internal/dossier"
)

const allCards = ""

var cardFolder = regexp.MustCompile(`^card-(\d+)$`)

type oldDoc struct {
	version string
	changed time.Time
}

func (a *app) oldCard(ctx context.Context, ws string) (more bool, err error) {
	if a.dossiers.Of(ws, allCards).Filled {
		return false, nil
	}
	cards := slices.DeleteFunc(a.store.cardsAll(ws), func(c Card) bool { return a.dossiers.Of(ws, c.ID).Filled })
	slices.SortFunc(cards, func(x, y Card) int { return cmp.Or(y.Updated.Compare(x.Updated), cmp.Compare(x.ID, y.ID)) })
	var errs []error
	skipped := false
	for _, c := range cards {
		if a.store.mayWriteCard(ctx, ws, c.ID) != nil {
			skipped = true
			continue
		}
		err := a.fillCard(ctx, ws, c)
		if err == nil {
			return true, errors.Join(errs...)
		}
		if errors.Is(err, errNoFolders) {
			return false, nil
		}
		errs = append(errs, fmt.Errorf("card #%s: %w", cardNo(c), err))
		if ctx.Err() != nil || errors.Is(err, syscall.ENOSPC) {
			break
		}
	}
	if len(errs) > 0 || skipped {
		return false, errors.Join(errs...)
	}
	_, err = a.dossiers.Record(ctx, ws, allCards, dossier.Change{Filled: true})
	return false, err
}

func (a *app) fillCard(ctx context.Context, ws string, c Card) error {
	if err := a.tl.load(ctx, ws, c.ID); err != nil {
		return err
	}
	roots, err := a.knownRoots(ctx, ws, c.ID)
	if err != nil {
		return err
	}
	b, _ := a.store.board(ws, c.Board)
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	kept := map[string]oldDoc{}
	for _, step := range b.Steps {
		docs, post := docsAt(roots, entries, c.Attachments, step.ID)
		for _, d := range docs {
			if _, had := kept[d.Path]; had || ofAnotherCard(d.Path, c.Number) {
				continue
			}
			one, err := a.fillDoc(ctx, ws, c, d, post, roots)
			if err != nil {
				return err
			}
			kept[d.Path] = one
		}
	}
	if err := a.fillGates(ctx, ws, c, roots, entries, kept); err != nil {
		return err
	}
	_, err = a.dossiers.Record(ctx, ws, c.ID, dossier.Change{Filled: true})
	return err
}

func (a *app) fillDoc(ctx context.Context, ws string, c Card, d shownDoc, post Entry, roots []string) (oldDoc, error) {
	info, err := os.Stat(d.Path)
	if err != nil {
		return oldDoc{}, nil
	}
	out := oldDoc{changed: info.ModTime()}
	at := out.changed
	if post.At.After(at) {
		at = post.At
	}
	copies, err := a.dossiers.Copy(ctx, ws, c.ID, []dossier.Source{{Path: d.Path, Title: d.Title, Root: rootOf(d.Path, roots)}}, at)
	if err != nil {
		return oldDoc{}, err
	}
	docs, err := a.recordShown(ctx, ws, c.ID, shownFiles{Step: post.Step, Run: post.Run, By: string(post.By)}, copies, at)
	if err != nil {
		return oldDoc{}, err
	}
	if len(docs.Versions) > 0 {
		out.version = docs.Versions[0]
	}
	return out, nil
}

func (a *app) fillGates(ctx context.Context, ws string, c Card, roots []string, entries []Entry, kept map[string]oldDoc) error {
	for _, r := range a.store.requestsOf(ws, c.ID) {
		if r.Kind != requestGate || r.Docs != nil || r.Verdict == nil || r.Verdict.Kind == verdictDropped {
			continue
		}
		docs := &GateDocs{}
		shown, _ := docsAt(roots, entriesUntil(entries, r.Verdict.At), c.Attachments, r.Step)
		for _, d := range shown {
			if one := kept[d.Path]; one.version != "" && !one.changed.After(r.Verdict.At) {
				docs.add(one.version)
			}
		}
		if len(docs.Versions) == 0 {
			continue
		}
		err := a.store.changeRequest(ctx, ws, r, func(cur *Request) bool {
			if cur.Docs != nil {
				return false
			}
			cur.Docs = docs
			return true
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func ofAnotherCard(path string, number int) bool {
	return slices.ContainsFunc(strings.Split(filepath.Dir(path), string(filepath.Separator)), func(part string) bool {
		m := cardFolder.FindStringSubmatch(part)
		return m != nil && m[1] != strconv.Itoa(number)
	})
}
