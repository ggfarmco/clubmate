package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/docthreads"
)

// noteActs are the presses on what a person keeps for themselves: notes, and how far they read.
func (r threadRoutes) noteActs() map[string]threadFunc {
	return map[string]threadFunc{"note": r.note, "noteEdit": r.noteEdit, "sendNotes": r.sendNotes, "reviewed": r.reviewed}
}

func (r threadRoutes) note(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.take(ctx, r.threads.Note)
}

func (r threadRoutes) noteEdit(ctx context.Context, a threadAct) (sdui.Result, error) {
	var c docthreads.NoteChange
	if err := a.read(&c); err != nil {
		return sdui.Result{}, err
	}
	if err := r.threads.EditNote(ctx, a.WorkspaceID, a.by, c); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"thread": c.Thread, "message": c.Message, "digest": c.Digest}}, nil
}

func (r threadRoutes) sendNotes(ctx context.Context, a threadAct) (sdui.Result, error) {
	var n docthreads.Sending
	if err := a.read(&n); err != nil {
		return sdui.Result{}, err
	}
	n.Person = pluginsdk.AskedBy(ctx)
	return sdui.Result{}, r.threads.SendNotes(ctx, a.WorkspaceID, a.by, a.path, n)
}

// cancelNotes is cancelEdit with the id of a batch.
func (r threadRoutes) cancelNotes(ctx context.Context, a threadAct, batch string) error {
	return r.threads.CancelNotes(ctx, a.WorkspaceID, a.by, batch)
}

func (r threadRoutes) reviewed(ctx context.Context, a threadAct) (sdui.Result, error) {
	var m docthreads.Marks
	if err := a.read(&m); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{}, r.threads.Review(ctx, a.WorkspaceID, a.by, a.path, m)
}
