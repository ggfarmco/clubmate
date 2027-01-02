package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/docthreads"
)

var errThreadPerson = errors.New("only a person uses the conversations of a document")

// threadPress is the value of each press but a question.
type threadPress struct {
	Thread  string `json:"thread"`
	Message string `json:"message"`
	Session string `json:"session"`
	// Person is the guest whose access ends.
	Person string `json:"person"`
	// Shown is the version on the page under a field that is open.
	Shown string `json:"shown"`
}

// threadAct is a press of a person on the threads of one document, or of a guest on one thread.
type threadAct struct {
	pluginsdk.UIEvent
	by, path, thread string
	press            threadPress
}

type threadFunc func(ctx context.Context, a threadAct) (sdui.Result, error)

// acts are the presses on a thread. Each goes through the node of the author and names its thread in the value, so the first question does not
// wait for the node of its own thread.
func (r threadRoutes) acts() map[string]threadFunc {
	acts := map[string]threadFunc{
		"ready": r.warm, "ask": r.ask, "invite": r.invite, "takeBack": r.takeBack, "retry": r.retry, "stop": r.stop, "delete": r.remove, "openSession": r.openAuthor,
		"resolve": r.resolve, "reopen": r.reopen, "seen": r.seen, "author": r.choose,
	}
	maps.Copy(acts, r.editActs())
	maps.Copy(acts, r.noteActs())
	return acts
}

// byPerson lets only a person press, on the page that the param place names.
func (r threadRoutes) byPerson(place string, act threadFunc) pluginsdk.ActionFunc {
	return func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if !pluginsdk.IsPerson(ctx) || !ev.IsPerson() {
			return sdui.Result{}, errThreadPerson
		}
		a := threadAct{UIEvent: ev, by: pluginsdk.AuthorOf(ctx), path: ev.Params[paramPath], thread: ev.Params[paramThread]}
		if ev.Params[place] == "" {
			return sdui.Result{}, pluginsdk.ErrGone
		}
		if len(ev.Value) > 0 {
			if err := json.Unmarshal(ev.Value, &a.press); err != nil {
				return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
			}
		}
		if err := r.ready(ctx); err != nil {
			return sdui.Result{}, err
		}
		res, err := act(ctx, a)
		var refused *docthreads.Refusal
		if errors.As(err, &refused) {
			err = pluginsdk.WithReason(refused.Code, refused)
		}
		return res, err
	}
}

func (r threadRoutes) warm(ctx context.Context, a threadAct) (sdui.Result, error) {
	if a.press.Shown != "" {
		if err := r.threads.Hold(ctx, a.WorkspaceID, a.by, a.path, a.press.Shown); err != nil {
			logError("keep the version under an open field", err)
		}
	}
	return sdui.Result{}, r.threads.Warm(ctx, a.WorkspaceID, a.path)
}

func (r threadRoutes) ask(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.take(ctx, r.threads.Ask)
}

func (r threadRoutes) invite(ctx context.Context, a threadAct) (sdui.Result, error) {
	return a.take(ctx, r.threads.Invite)
}

func (r threadRoutes) takeBack(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.TakeBack(ctx, a.WorkspaceID, a.by, a.press.Thread, a.press.Person)
}

// take reads what the person wrote and gives back how the client finds it in the screen.
func (a threadAct) take(ctx context.Context, give func(context.Context, docthreads.Question) error) (sdui.Result, error) {
	q := docthreads.Question{Workspace: a.WorkspaceID, By: a.by, Person: pluginsdk.AskedBy(ctx), Path: a.path}
	if err := a.read(&q); err != nil {
		return sdui.Result{}, err
	}
	if err := give(ctx, q); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"thread": q.Thread, "message": q.Message, "digest": q.Digest}}, nil
}

func (a threadAct) read(v any) error {
	if err := json.Unmarshal(a.Value, v); err != nil {
		return fmt.Errorf("%s value: %w", a.Action, err)
	}
	return nil
}

func (r threadRoutes) retry(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Retry(ctx, a.WorkspaceID, a.by, a.path, a.press.Thread, a.press.Message)
}

func (r threadRoutes) stop(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Stop(ctx, a.WorkspaceID, a.by, a.press.Thread, a.press.Message)
}

func (r threadRoutes) remove(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Delete(ctx, a.WorkspaceID, a.by, a.press.Thread)
}

func (r threadRoutes) openAuthor(ctx context.Context, a threadAct) (sdui.Result, error) {
	session, err := r.threads.Author(ctx, a.WorkspaceID, a.by, a.press.Thread)
	if err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeSession, Params: sdui.Params{paramSession: session}}}}, nil
}

func (r threadRoutes) resolve(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Resolve(ctx, a.WorkspaceID, a.by, a.press.Thread)
}

func (r threadRoutes) reopen(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Reopen(ctx, a.WorkspaceID, a.by, a.press.Thread)
}

func (r threadRoutes) seen(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Seen(ctx, a.WorkspaceID, a.by, a.press.Thread, a.press.Message)
}

// choose gives the document to another session, or only the thread that the press names.
func (r threadRoutes) choose(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.Choose(ctx, a.edit(ctx, ""), a.press.Session)
}
