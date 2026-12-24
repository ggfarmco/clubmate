package main

import (
	"context"
	"fmt"
	"os"
)

type dossierStep struct {
	name string
	run  func(ctx context.Context, ws string) (more bool, err error)
}

func (a *app) pokeDossier(ws string) {
	if a.pl == nil || a.pl.bg.Err() != nil {
		return
	}
	a.pl.dossiers.Go(ws, func() { a.dossierRun(a.pl.bg, ws) })
}

func (a *app) dossierRun(ctx context.Context, ws string) {
	if ctx.Err() != nil {
		return
	}
	if err := a.store.ensure(ctx, ws); err != nil {
		fmt.Fprintf(os.Stderr, "factory: documents and decisions of %s: %v\n", ws, err)
		return
	}
	steps := []dossierStep{
		{"copy the documents of open gates", a.gateCopies},
		{"read the user's answers", a.readAnswers},
		{"copy late documents", a.lateCopies},
		{"copy the documents of an old card", a.oldCard},
	}
	for work := true; work; {
		work = false
		var left []dossierStep
		for _, step := range steps {
			if ctx.Err() != nil {
				return
			}
			more, err := step.run(noWait(ctx), ws)
			if err != nil {
				fmt.Fprintf(os.Stderr, "factory: %s in %s: %v\n", step.name, ws, err)
				continue
			}
			left = append(left, step)
			work = work || more
		}
		steps = left
	}
}
