package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/docthreads"
)

// editPress is the value of a press on an edit of a thread. Each press reads only its own fields.
type editPress struct {
	Edit string `json:"edit"`
	// Next is the id of a request that takes the place of Edit.
	Next  string           `json:"next"`
	Shown string           `json:"shown"`
	Place docthreads.Place `json:"place"`
}

// editActs are the presses on a request for a change.
func (r threadRoutes) editActs() map[string]threadFunc {
	return map[string]threadFunc{
		"fix": r.fix, "retryEdit": r.retryEdit, "undo": r.undo, "cancelEdit": r.cancelEdit, "accept": r.accept, "place": r.place, "original": r.original,
	}
}

func (r threadRoutes) fix(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.take(ctx, r.threads.Fix)
}

// edit is the press as the threads take it.
func (a threadAct) edit(ctx context.Context, id string) docthreads.Press {
	return docthreads.Press{Workspace: a.WorkspaceID, By: a.by, Person: pluginsdk.AskedBy(ctx), Path: a.path, Thread: a.press.Thread, Edit: id}
}

func (r threadRoutes) retryEdit(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.onEdit(func(p editPress) error {
		return r.threads.RetryEdit(ctx, a.edit(ctx, p.Edit), p.Next, p.Shown)
	})
}

func (r threadRoutes) undo(ctx context.Context, a threadAct) (sdui.Result, error) {
	sum := ""
	res, err := a.onEdit(func(p editPress) (err error) {
		sum, err = r.threads.Undo(ctx, a.edit(ctx, p.Edit))
		return err
	})
	if err != nil {
		return sdui.Result{}, err
	}
	// The page waits for this version. Without a sum the file did not change.
	res.Value = map[string]string{"sum": sum}
	return res, nil
}

func (r threadRoutes) cancelEdit(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.onEdit(func(p editPress) error {
		if docthreads.IsBatch(p.Edit) {
			return r.cancelNotes(ctx, a, p.Edit)
		}
		return r.threads.Cancel(ctx, a.edit(ctx, p.Edit))
	})
}

func (r threadRoutes) accept(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.onEdit(func(p editPress) error { return r.threads.Accept(ctx, a.edit(ctx, p.Edit)) })
}

func (r threadRoutes) place(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.onEdit(func(p editPress) error {
		return r.threads.Replace(ctx, a.edit(ctx, p.Edit), p.Place, p.Shown)
	})
}

func (a threadAct) onEdit(do func(p editPress) error) (sdui.Result, error) {
	var p editPress
	if err := a.read(&p); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, do(p)
}

func (r threadRoutes) original(ctx context.Context, a threadAct) (sdui.Result, error) {
	html, sum, err := r.threads.Original(ctx, a.WorkspaceID, a.by, a.press.Thread)
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"html": html, "sum": sum}}, nil
}
