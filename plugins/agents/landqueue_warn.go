package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/toolgate"
)

const (
	queueEditFormat = "[Clubmate landing queue] %s is in the queued landing of \"%s\" (%s) into %s. An edit here makes it wait for your change and may make it rebase. Prefer to make this change in your own worktree."
	queueToldMax    = 200
)

type editedCall struct {
	id    string
	paths []string
	dir   string
}

func (l *landQueues) hasRepo(primary string) bool {
	if primary == "" {
		return false
	}
	return slices.ContainsFunc(l.all(), func(q landQueue) bool { return q.Repo == primary })
}

func (l *landQueues) any() bool {
	return l.live.Load()
}

func (l *landQueues) repos() []string {
	var repos []string
	for _, q := range l.all() {
		if q.Repo != "" && !slices.Contains(repos, q.Repo) {
			repos = append(repos, q.Repo)
		}
	}
	return repos
}

func (s *session) editedCallLocked(agentSession, kind string, payload json.RawMessage) *editedCall {
	if agentSession != "" || kind != harness.UpdateToolCall && kind != harness.UpdateToolCallUpdate {
		return nil
	}
	hooked := s.hookDir != "" && !isSlotDir(s.hookDir) && hookable(s.rec)
	queued := hooked && (s.queuedLand == nil || s.queuedLand())
	if !queued && (s.memoryPush == nil || !s.memoryPush()) {
		return nil
	}
	var u struct {
		ID string `json:"toolCallId"`
	}
	if json.Unmarshal(payload, &u) != nil || !toolgate.SafeID(u.ID) {
		return nil
	}
	en := s.toolEntryLocked(agentSession, u.ID)
	if en == nil {
		return nil
	}
	paths := editTargets(en.Tool)
	if len(paths) == 0 {
		return nil
	}
	dir := ""
	if hooked {
		dir = s.hookDir
	}
	return &editedCall{id: u.ID, paths: paths, dir: dir}
}

func editTargets(tool map[string]json.RawMessage) []string {
	f, _, _ := parseTool(tool)
	if f.Status == toolFailed || !slices.Contains(editKinds, f.Kind) {
		return nil
	}
	var out []string
	for _, l := range f.Locations {
		out = append(out, l.Path)
	}
	for _, c := range f.Content {
		if c.Type == "diff" {
			out = append(out, c.Path)
		}
	}
	for _, key := range []string{"file_path", "notebook_path"} {
		if p, ok := f.RawInput[key].(string); ok {
			out = append(out, p)
		}
	}
	out = slices.DeleteFunc(out, func(p string) bool { return p == "" })
	slices.Sort(out)
	return slices.Compact(out)
}

func (a *app) warnEdit(s *session, c editedCall) {
	if !a.queues.any() || c.dir == "" {
		return
	}
	ctx := a.host.Own("warn about a file in the land queue")
	s.warnMu.Lock()
	defer s.warnMu.Unlock()
	notes, keys := a.queuedFileNotes(ctx, s.snapshot(), c.paths)
	if len(notes) == 0 {
		return
	}
	path := filepath.Join(c.dir, toolHookFindings, c.id+toolgate.QueueSuffix)
	text := strings.Join(notes, "\n\n")
	if old, err := os.ReadFile(path); err == nil && len(old) > 0 {
		text = string(old) + "\n\n" + text
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		logError("write a queue note", err)
		return
	}
	if err := files.Save(path, []byte(text)); err != nil {
		logError("write a queue note", err)
		return
	}
	a.markQueueTold(ctx, s, a.queues.all(), keys)
}

func (a *app) queuedFileNotes(_ context.Context, rec record, files []string) ([]string, []string) {
	queues := a.queues.all()
	if len(queues) == 0 || len(files) == 0 {
		return nil, nil
	}
	roots := make([]string, len(queues))
	for i, q := range queues {
		roots[i] = gitrepo.Canonical(q.Target)
	}
	var edits []editedFile
	for _, file := range files {
		if e, ok := editedIn(rec.Worktree, file); ok {
			edits = append(edits, e)
		}
	}
	found := editNotes(queues, roots, rec.ID, rec.QueueTold, edits)
	var notes, keys []string
	for _, n := range found {
		title := a.entryTitles([]queueEntry{n.entry})[0]
		notes = append(notes, fmt.Sprintf(queueEditFormat, n.file, title, entryWhat(n.entry), n.into))
		keys = append(keys, n.key)
	}
	return notes, keys
}

func editedIn(worktree, file string) (editedFile, bool) {
	abs := file
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(worktree, abs)
	}
	abs = gitrepo.Canonical(abs)
	root, ok := gitrepo.RepoRoot(filepath.Dir(abs))
	if !ok {
		return editedFile{}, false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return editedFile{}, false
	}
	return editedFile{root: root, rel: filepath.ToSlash(rel)}, true
}

func (a *app) markQueueTold(ctx context.Context, s *session, queues []landQueue, keys []string) {
	if len(keys) == 0 {
		return
	}
	live := map[string]bool{}
	for _, q := range queues {
		for _, e := range q.Entries {
			live[e.ID] = true
		}
	}
	s.mu.Lock()
	all := append(slices.Clone(s.rec.QueueTold), keys...)
	all = slices.DeleteFunc(all, func(key string) bool {
		parts := strings.Split(key, queueToldSep)
		return !live[parts[len(parts)-1]]
	})
	if len(all) > queueToldMax {
		all = all[len(all)-queueToldMax:]
	}
	s.rec.QueueTold = all
	s.mu.Unlock()
	a.notes.persist(ctx, s)
}
