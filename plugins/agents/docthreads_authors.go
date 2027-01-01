package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/docthreads"
	"clubmate/plugins/agents/internal/eventlog"
)

const maxChoices = 50

// threadAuthors tells the threads about the sessions that stand behind a document.
type threadAuthors struct {
	list   func(workspaceID string) []record
	lookup func(workspaceID, id string) (*session, error)
	docs   func(ctx context.Context, cmd pluginsdk.CommandRun, args docsArgs) (any, error)
	host   *pluginsdk.Host
}

// Facts reads only the record, since each draw of the threads asks for them.
func (t threadAuthors) Facts(_ context.Context, workspace, id string) (docthreads.Author, bool, error) {
	s, err := t.lookup(workspace, id)
	if errors.Is(err, errNoSession) {
		return docthreads.Author{}, false, nil
	}
	if err != nil {
		return docthreads.Author{}, false, err
	}
	rec := s.snapshot()
	return answerer(rec), true, nil
}

func answerer(rec record) docthreads.Author {
	return docthreads.Author{
		Session: rec.ID, Title: rec.Title, Agent: rec.Agent, Source: rec.AgentSessionID, Closed: rec.closed(), At: rec.UpdatedAt,
		Copies: agent.Can(agentOf(rec)).Aside && rec.AgentSessionID != "",
	}
}

// Folder looks again for each opening: a landing removes the worktree, and the history of the author does not need it.
func (t threadAuthors) Folder(ctx context.Context, workspace, id string) (string, error) {
	s, err := t.lookup(workspace, id)
	if err != nil {
		return "", err
	}
	if tree := s.snapshot().Worktree; tree != "" {
		if _, err := os.Stat(tree); err == nil {
			return tree, nil
		}
	}
	_, root, err := workspaceRoot(ctx, t.host, workspace)
	return root, err
}

func (t threadAuthors) Writer(ctx context.Context, workspace, path string) (string, error) {
	out, err := t.docs(ctx, pluginsdk.CommandRun{WorkspaceID: workspace}, docsArgs{})
	if err != nil {
		return "", err
	}
	if res, ok := out.(docsResult); ok {
		for _, d := range res.Docs {
			if d.Path == path {
				return d.Session, nil
			}
		}
	}
	return "", nil
}

// Eligible is the list of "Choose session". It names no session that the person does not see in the list of sessions.
func (t threadAuthors) Eligible(_ context.Context, workspace string) ([]docthreads.Author, error) {
	var out []docthreads.Author
	for _, rec := range t.list(workspace) {
		if a := answerer(rec); a.Copies && !rec.isAside() && !rec.unlisted() {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b docthreads.Author) int { return b.At.Compare(a.At) })
	return out[:min(len(out), maxChoices)], nil
}

// threadJournals reads the logs of all sessions, one at a time.
type threadJournals struct{ dir string }

func (t threadJournals) List() ([]string, error) {
	entries, err := os.ReadDir(t.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	at := map[string]time.Time{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && filepath.Ext(e.Name()) == eventlog.Ext {
			at[filepath.Join(t.dir, e.Name())] = info.ModTime()
		}
	}
	return slices.SortedFunc(maps.Keys(at), func(a, b string) int { return at[b].Compare(at[a]) }), nil
}

func (threadJournals) Shown(path string, each func(docthreads.Shown)) error {
	mark := []byte(`"` + kindPresented + `"`)
	return newEventLog(path).Scan(func(line []byte) bool { return bytes.Contains(line, mark) }, func(e envelope) {
		var p presentedDoc
		if e.Kind == kindPresented && json.Unmarshal(e.Payload, &p) == nil && p.Path != "" {
			each(docthreads.Shown{Workspace: e.Workspace, Path: docFile(p.Path), Session: e.Session, At: e.TS})
		}
	})
}

// threadWindows knows the window of a model from the sessions that use it.
type threadWindows struct{ sessions func() []*session }

func (t threadWindows) of(agentID, model string) int {
	for _, s := range t.sessions() {
		s.mu.RLock()
		size := 0
		if s.rec.Agent == agentID && s.rec.ModelID == model && s.usage != nil {
			size = s.usage.Size
		}
		s.mu.RUnlock()
		if size > 0 {
			return size
		}
	}
	return 0
}
