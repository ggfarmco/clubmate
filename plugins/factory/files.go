package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"clubmate/plugins/factory/internal/dossier"
)

const filesTimeout = 30 * time.Second

// landedSpan names the commits that a landed card added to its branch. A pull request has none until git told how it was merged, so the list is never a part of the change.
func landedSpan(c Card) (dossier.Span, bool) {
	l := c.Landing
	if l == nil || l.Commit == "" {
		return dossier.Span{}, false
	}
	if c.PR == nil || c.PR.State != prMerged {
		return dossier.Span{Commit: l.Commit, Back: 1}, true
	}
	undo := c.PR.Undo
	if undo == nil || undo.Kind == undoNone || undo.Commit == "" {
		return dossier.Span{}, false
	}
	return dossier.Span{Commit: undo.Commit, Back: max(1, undo.Count)}, true
}

// landedFiles is the list of a landed card, also when its worktree is gone.
func (a *app) landedFiles(ws string, c Card) (dossier.FileList, bool) {
	span, ok := landedSpan(c)
	if !ok {
		return dossier.FileList{}, false
	}
	list, ok := a.dossiers.Files(ws, c.ID)
	return list, ok && list.Span == span
}

// warmFiles reads the stored list of a landed card for a page. A list that is missing comes from git later and the page is drawn again.
func (a *app) warmFiles(ctx context.Context, ws string, c Card) {
	if _, landed := landedSpan(c); !landed {
		return
	}
	logUI("load the changed files of "+c.ID, a.dossiers.LoadFiles(ctx, ws, c.ID))
	if _, kept := a.landedFiles(ws, c); !kept {
		a.keepFiles(ws, c.ID)
	}
}

// keepFiles stores the list of a landed card when it is not stored yet. A read that failed is tried again when the card opens.
func (a *app) keepFiles(ws, card string) {
	if a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	a.pl.files.Go(ws+"/"+card, func() {
		ctx, cancel := context.WithTimeout(a.pl.bg, filesTimeout)
		defer cancel()
		if err := a.readFiles(ctx, ws, card); err != nil {
			fmt.Fprintf(os.Stderr, "factory: list the changed files of card %s: %v\n", card, err)
		}
	})
}

func (a *app) readFiles(ctx context.Context, ws, card string) error {
	if err := a.dossiers.LoadFiles(ctx, ws, card); err != nil {
		return err
	}
	c, ok := a.store.card(ws, card)
	span, landed := landedSpan(c)
	if _, kept := a.landedFiles(ws, c); !ok || !landed || kept {
		return nil
	}
	b, _ := a.store.board(ws, liveBoard(c.Board))
	list, err := a.exec.CommitFiles(ctx, PRPlace{Workspace: ws, Repo: b.Repo}, span)
	if err != nil {
		return err
	}
	if _, ok := a.store.card(ws, card); !ok {
		return nil
	}
	if err := a.dossiers.KeepFiles(ctx, ws, card, list); err != nil {
		return err
	}
	a.touch(ws, c.ID, c.Board)
	return nil
}
