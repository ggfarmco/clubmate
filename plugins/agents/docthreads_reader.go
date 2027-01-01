package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/runtime"
)

var (
	copyTools   = []string{"Read", "Grep", "Glob"}
	copyRefused = []string{"AskUserQuestion", "ExitPlanMode"}
	pastMarks   = [][]byte{[]byte(`"` + harness.UpdateUsage + `"`), []byte(`"configOptions"`)}
)

const pastLimit = 10 * time.Second

// readerStart starts the process that answers the questions of one workspace about its documents.
type readerStart struct {
	side       func(ctx context.Context, ag agent.Agent, root string, installing func(bool), events harness.Events) (harness.Conn, func(), error)
	installing func(agentID string) func(bool)
	host       *pluginsdk.Host
	stateDir   string
}

func (r readerStart) start(ctx context.Context, key runtime.ReaderKey, events harness.Events) (runtime.ServiceProcess, error) {
	_, root, err := workspaceRoot(ctx, r.host, key.Workspace)
	if workspaceGone(err) {
		// Only the copies of a deleted workspace are asked for now, and the agent needs a folder to delete them.
		root, err = r.stateDir, nil
	}
	if err != nil {
		return runtime.ServiceProcess{}, err
	}
	ag := routed(agentByID(key.Agent), "")
	conn, stop, err := r.side(ctx, ag, root, r.installing(ag.ID()), events)
	if err != nil {
		return runtime.ServiceProcess{}, err
	}
	return runtime.ServiceProcess{Conn: conn, Stop: stop}, nil
}

// threadReader is the docthreads.Reader over the processes of the copies.
type threadReader struct {
	readers *runtime.Readers
	lookup  func(workspaceID, id string) (*session, error)
	mask    func(text string) string
	// logPath is the log of a session.
	logPath func(id string) string
}

func (r threadReader) Warm(ctx context.Context, workspace, agentID string) error {
	return r.readers.Warm(ctx, runtime.ReaderKey{Workspace: workspace, Agent: agentID})
}

func (r threadReader) Open(ctx context.Context, c docthreads.Copy) (docthreads.Opened, error) {
	s, err := r.lookup(c.Workspace, c.Author)
	if err != nil {
		return docthreads.Opened{}, err
	}
	rec := s.snapshot()
	params := agentOf(rec).Session(copyInput(c))
	opened, err := r.readers.Open(ctx, runtime.Copy{
		Key: runtime.ReaderKey{Workspace: c.Workspace, Agent: c.Agent}, Source: c.Source, Thread: c.Thread, Cwd: c.Cwd, Start: params.Start,
		Past: func(ctx context.Context) (runtime.Past, error) {
			past := pastOf(ctx, r.logPath(rec.ID))
			past.Model, past.Effort = cmp.Or(past.Model, rec.ModelID, rec.StartModel), cmp.Or(past.Effort, rec.StartEffort)
			return past, nil
		},
	})
	return docthreads.Opened(opened), threadFault(err)
}

// threadFault puts the faults of a copy into the words of docthreads.
func threadFault(err error) error {
	switch {
	case errors.Is(err, harness.ErrNoSession):
		return errors.Join(docthreads.ErrNoHistory, err)
	case errors.Is(err, runtime.ErrCopyClosed):
		return errors.Join(docthreads.ErrCut, err)
	}
	return err
}

// pastOf reads from the log how a session worked last, also of a closed one. A log that takes too long tells nothing: the record knows the
// model, and only the size of the history stays unknown.
func pastOf(ctx context.Context, path string) runtime.Past {
	ctx, cancel := context.WithTimeout(ctx, pastLimit)
	defer cancel()
	found := make(chan runtime.Past, 1)
	go func() {
		var past runtime.Past
		err := newEventLog(path).Scan(func(line []byte) bool {
			return ctx.Err() == nil && slices.ContainsFunc(pastMarks, func(mark []byte) bool { return bytes.Contains(line, mark) })
		}, func(e envelope) { past = withEntry(past, e) })
		logError("read how the author of a document worked", err)
		found <- past
	}()
	select {
	case past := <-found:
		return past
	case <-ctx.Done():
		logError("read how the author of a document worked", ctx.Err())
		return runtime.Past{}
	}
}

func withEntry(past runtime.Past, e envelope) runtime.Past {
	var p struct {
		harness.UpdateHeader
		harness.UsageUpdate
		harness.ConfigOptionUpdate
	}
	if e.AgentSession != "" || json.Unmarshal(e.Payload, &p) != nil {
		return past
	}
	if p.SessionUpdate == harness.UpdateUsage && p.Size > 0 {
		past.Used = p.Used
	}
	for _, o := range p.ConfigOptions {
		switch o.Category {
		case harness.CategoryModel:
			past.Model = runtime.RealModel(o, o.Current())
		case harness.CategoryThoughtLevel:
			past.Effort = o.Current()
		}
	}
	return past
}

// copyInput is the same for each copy of an author but for Reads, so that they share the cache of the agent. It has no MCP server and no
// id of a session, so a copy can do nothing in the name of its author.
func copyInput(c docthreads.Copy) agent.SessionInput {
	return agent.SessionInput{
		SystemText: docthreads.SystemText, Restricted: true, NoAdvisor: true, NoAutoMemory: true,
		DisallowedTools: copyRefused, Reads: c.Reads, Night: &agent.Night{Tools: copyTools},
	}
}

func (r threadReader) Ask(ctx context.Context, thread string, p docthreads.Prompt, on func(docthreads.Event)) (docthreads.End, error) {
	blocks := []harness.ContentBlock{{Type: "text", Text: p.Text}}
	for _, path := range p.Pictures {
		data, err := os.ReadFile(path)
		if err != nil {
			return docthreads.End{}, err
		}
		blocks = append(blocks, harness.ContentBlock{Type: attachImage, Data: base64.StdEncoding.EncodeToString(data), MimeType: http.DetectContentType(data)})
	}
	words := answerWords{on: on, mask: r.mask}
	ended, err := r.readers.Ask(ctx, thread, blocks, words.take)
	end := docthreads.End{Cut: ended.Cut(), Cancelled: ended.StopReason == harness.StopCancelled}
	if u := ended.Usage; u != nil {
		end.Usage = &docthreads.Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}
	}
	if end.Cut && !end.Cancelled {
		logError("answer a question about a document", err)
	}
	return end, threadFault(err)
}

func (r threadReader) Stop(ctx context.Context, thread string) error {
	return r.readers.Stop(ctx, thread)
}

func (r threadReader) Forget(ctx context.Context, workspace, agentID, thread string) error {
	return r.readers.Forget(ctx, runtime.ReaderKey{Workspace: workspace, Agent: agentID}, thread)
}

// answerWords turns the updates of a copy into the events of an answer.
type answerWords struct {
	on   func(docthreads.Event)
	mask func(text string) string
	// message is the last message of the agent: a tool call stands between two of them, and no update says where the break is.
	message string
	said    bool
}

func (w *answerWords) take(body json.RawMessage) {
	var u struct {
		harness.UpdateHeader
		harness.ContentChunk
		Title string        `json:"title"`
		Cost  *harness.Cost `json:"cost"`
	}
	// The content of a tool call has another shape than the one of a message.
	_ = json.Unmarshal(body, &u)
	switch {
	case u.SessionUpdate == harness.UpdateAgentMessageChunk && u.Content.Text != "":
		if w.said && u.MessageID != w.message {
			w.on(docthreads.Event{Kind: docthreads.EventText, Text: "\n\n"})
		}
		w.said, w.message = true, u.MessageID
		w.on(docthreads.Event{Kind: docthreads.EventText, Text: u.Content.Text})
	case (u.SessionUpdate == harness.UpdateToolCall || u.SessionUpdate == harness.UpdateToolCallUpdate) && u.Title != "":
		w.on(docthreads.Event{Kind: docthreads.EventActivity, Text: w.mask(u.Title)})
	case u.SessionUpdate == harness.UpdateUsage && u.Cost != nil:
		w.on(docthreads.Event{Kind: docthreads.EventTotal, Total: u.Cost.Amount})
	}
}
