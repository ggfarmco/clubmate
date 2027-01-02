package main

import (
	"context"
	"io"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/copyspend"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/agents/internal/masking"
	"clubmate/plugins/internal/docsapi"
)

const (
	docThreadsDir   = "docthreads"
	paramPath       = "path"
	threadAuthor    = "author"
	threadPrefix    = "t-"
	paramThread     = "thread"
	pictureRefStart = "blob:picture/"
)

// threadRoutes is the screen with the threads of a document, its presses and its pictures.
type threadRoutes struct {
	threads *docthreads.Service
	loaded  <-chan struct{}
	quit    <-chan struct{}
	// questions names who asks and what waits next, for the pages of guests.
	questions *asking.Questions
}

func (r threadRoutes) add(h *pluginsdk.Host) {
	h.Route(docsapi.RouteThreads, r.screen)
	h.Blob(docsapi.RouteThreads, r.picture)
	for name, act := range r.acts() {
		h.On(docsapi.RouteThreads, name, r.byPerson(paramPath, act))
	}
	r.addGuest(h)
	go r.begin(h)
}

// begin takes the threads back when the sessions are there.
func (r threadRoutes) begin(h *pluginsdk.Host) {
	select {
	case <-r.loaded:
		r.threads.Start(h.Own("take back the questions about documents"))
	case <-r.quit:
	}
}

// ready waits for the records of the sessions, since a thread names its author.
func (r threadRoutes) ready(ctx context.Context) error {
	select {
	case <-r.loaded:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// threadDocs reads a document with the rights of the person who asks.
type threadDocs struct{ host *pluginsdk.Host }

func (d threadDocs) Version(ctx context.Context, workspace, path string) (docthreads.Text, error) {
	return d.read(ctx, workspace, map[string]any{paramPath: path})
}

func (d threadDocs) Exact(ctx context.Context, workspace, path string) (docthreads.Text, error) {
	return d.read(ctx, workspace, map[string]any{paramPath: path, "exact": true})
}

func (d threadDocs) read(ctx context.Context, workspace string, args map[string]any) (docthreads.Text, error) {
	var v docsapi.Version
	err := d.host.RunCommand(ctx, cmdid.DocsVersion, workspace, args, &v)
	return docthreads.Text(v), err
}

func (d threadDocs) Restore(ctx context.Context, workspace, path, from, text string) (bool, string, error) {
	var r docsapi.RestoreReply
	err := d.host.RunCommand(ctx, cmdid.DocsRestore, workspace, docsapi.RestoreArgs{Path: path, From: from, Text: text}, &r)
	return r.Restored, r.Sum, err
}

// threadSpend puts the price of an answer on the author of the document.
type threadSpend struct {
	book  *copyspend.Book
	usage *limits.Tracker
}

func (t threadSpend) Report(ctx context.Context, workspace, author, thread, message string, from time.Time, total float64) (float64, error) {
	usd, err := t.book.Report(ctx, workspace, author, copyspend.Report{Copy: thread, Message: message, From: from, At: time.Now().UTC(), Total: harness.Cost{Amount: total}})
	if err == nil && usd > 0 {
		t.usage.Spend(author, usd)
	}
	return usd, err
}

func (t threadSpend) Workspaces(ctx context.Context) ([]string, error) { return t.book.Workspaces(ctx) }

func (t threadSpend) Forget(ctx context.Context, workspace string) error {
	return t.book.Forget(ctx, workspace)
}

// threadTeller hears which session showed a document last: it answers the questions about it.
type threadTeller struct{ threads *docthreads.Service }

func (t threadTeller) shown(ctx context.Context, workspace, path, session string) {
	logError("keep who showed a document", t.threads.Shown(ctx, docthreads.Shown{Workspace: workspace, Path: docFile(path), Session: session, At: time.Now().UTC()}))
}

// threadSpaces asks the core if a workspace is still there. Any other answer than "no such workspace" keeps its threads.
type threadSpaces struct{ host *pluginsdk.Host }

func (t threadSpaces) gone(ctx context.Context, workspace string) bool {
	_, err := t.host.GetWorkspace(ctx, workspace)
	return workspaceGone(err)
}

type threadMasks struct{ book *masking.Book }

func (m threadMasks) stream(w io.Writer) io.WriteCloser {
	if masker := m.book.Masker(); masker != nil {
		return masker.Writer(w)
	}
	return plainWriter{w}
}

func (m threadMasks) text(s string) string {
	out, _ := m.book.Text(s)
	return out
}

type plainWriter struct{ io.Writer }

func (plainWriter) Close() error { return nil }

// threadRedraw shows a change on each page of the document that is open.
type threadRedraw struct{ host *pluginsdk.Host }

// authors draws the open documents of a workspace again: a session that closed, opened again or went on in another one can be behind any of them.
func (t threadRedraw) authors(workspace string) {
	logError("show who is behind a document", t.host.Invalidate(t.host.Own("show who is behind a document"), workspace, docsapi.RouteThreads, nil))
}

func (t threadRedraw) changed(ctx context.Context, workspace, path string) {
	logError("show the threads of a document", t.host.Invalidate(ctx, workspace, docsapi.RouteThreads, sdui.Params{paramPath: path}))
}
