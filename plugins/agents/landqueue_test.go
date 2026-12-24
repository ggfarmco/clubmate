package main_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/landgate"
)

const turnText = "Your turn to land into main"

type queueSetup struct {
	f         *fixture
	repo      string
	workspace string
}

type queueLander struct {
	id       string
	worktree string
	branch   string
}

type queueView struct {
	ID       string           `json:"id"`
	Repo     string           `json:"repo"`
	Into     string           `json:"into"`
	NeedsYou bool             `json:"needsYou"`
	Entries  []queueEntryView `json:"entries"`
}

type queueEntryView struct {
	ID      string   `json:"id"`
	Session string   `json:"session"`
	Title   string   `json:"title"`
	Source  string   `json:"source"`
	Mode    string   `json:"mode"`
	State   string   `json:"state"`
	Place   int      `json:"place"`
	Files   []string `json:"files"`
	Why     string   `json:"why"`
	Skips   int      `json:"skips"`
	Marks   []struct {
		ID string `json:"id"`
	} `json:"marks"`
	NeedsYou bool `json:"needsYou"`
}

func startQueue(t *testing.T, gated bool, env ...string) queueSetup {
	t.Helper()
	return startQueueWith(t, gated, nil, env...)
}

func startQueueWith(t *testing.T, gated bool, steps func(repo string) []map[string]any, env ...string) queueSetup {
	t.Helper()
	return startQueueIn(t, gated, steps, nil, env...)
}

func startQueueIn(t *testing.T, gated bool, steps func(repo string) []map[string]any, plugins []string, env ...string) queueSetup {
	t.Helper()
	repo := newRepo(t)
	script := []map[string]any{{"match": "Clubmate land review", "wait": filepath.Join(t.TempDir(), "release")}}
	if steps != nil {
		script = append(script, steps(repo)...)
	}
	f := startEnv(t, env, map[string]any{"resume": true, "prompt": script}, append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json")}, plugins...)...)
	q := queueSetup{f: f, repo: repo, workspace: f.workspace(t, repo)}
	if gated {
		require.NoError(t, f.run(t, q.workspace, "agents.gate-add", map[string]any{"repo": repo}, nil))
	}
	return q
}

func (q queueSetup) lander(t *testing.T, title, file string) queueLander {
	t.Helper()
	return q.landerWith(t, title, file, title+"\n", "merge")
}

func (q queueSetup) landerWith(t *testing.T, title, file, content, finish string) queueLander {
	t.Helper()
	branch := strings.ToLower(title)
	var kid child
	require.NoError(t, q.f.run(t, q.workspace, "agents.new", map[string]any{"title": title, "branch": branch, "prompt": "work", "finish": finish}, &kid))
	q.f.waitBranchChildDone(t, q.workspace, kid.Session)
	write(t, filepath.Join(kid.Worktree, file), content)
	git(t, kid.Worktree, "add", ".")
	git(t, kid.Worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "work on "+file)
	return queueLander{id: kid.Session, worktree: kid.Worktree, branch: branch}
}

func (q queueSetup) land(t *testing.T, l queueLander) error {
	t.Helper()
	return q.f.runAs(t, q.workspace, l.id, "git.land", map[string]any{"path": l.worktree, "message": "feat: " + l.branch}, nil)
}

func (q queueSetup) handOff(t *testing.T, l queueLander) queueLander {
	t.Helper()
	q.f.waitBranchChildDone(t, q.workspace, l.id)
	var next struct{ Session string }
	require.NoError(t, q.f.run(t, q.workspace, "agents.handoff", map[string]any{"session": l.id}, &next))
	l.id = next.Session
	return l
}

func (q queueSetup) queue(t *testing.T) queueView {
	t.Helper()
	var out struct {
		Queues []queueView `json:"queues"`
	}
	require.NoError(t, q.f.run(t, q.workspace, "agents.land-queue", map[string]any{}, &out))
	if len(out.Queues) == 0 {
		return queueView{}
	}
	return out.Queues[0]
}

func (q queueSetup) order(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, e := range q.queue(t).Entries {
		out = append(out, e.Session)
	}
	return out
}

func (q queueSetup) turns(t *testing.T, l queueLander) []string {
	t.Helper()
	agent := q.f.session(t, q.workspace, l.id).AgentSessionID
	if agent == "" {
		return nil
	}
	return slices.DeleteFunc(q.f.promptsTo(t, agent, turnText), func(text string) bool { return strings.HasPrefix(text, "[Clubmate handoff]") })
}

func (q queueSetup) waitTurn(t *testing.T, l queueLander) string {
	t.Helper()
	head := git(t, q.repo, "rev-parse", "main")
	testutil.Eventually(t, func() bool {
		turns := q.turns(t, l)
		return len(turns) == 1 && strings.Contains(turns[0], "Its head is now "+head)
	}, wait)
	return head
}

func (q queueSetup) stage(t *testing.T, file string) {
	t.Helper()
	write(t, filepath.Join(q.repo, file), file+"\n")
	git(t, q.repo, "add", file)
}

func (q queueSetup) mark(t *testing.T) string {
	t.Helper()
	common, err := filepath.EvalSymlinks(filepath.Join(q.repo, ".git"))
	require.NoError(t, err)
	return filepath.Join(landgate.QueueDir(filepath.Join(q.f.h.Dirs.PluginState("agents"), "githooks"), common), "refs", "heads", "main")
}

func TestQueueSurvivesRestart(t *testing.T) {
	t.Parallel()
	q := startQueue(t, false, "CLUBMATE_AGENTS_QUEUE_LOOP=50ms")
	h, a, b, c := q.lander(t, "H", "h.go"), q.lander(t, "A", "x.go"), q.lander(t, "B", "y.go"), q.lander(t, "C", "z.go")
	q.stage(t, "s.go")
	require.ErrorContains(t, q.land(t, h), "staged changes")
	for _, l := range []queueLander{a, b, c} {
		require.ErrorContains(t, q.land(t, l), "queued")
	}
	git(t, q.repo, "reset", "-q")
	require.NoError(t, q.land(t, h))
	q.waitTurn(t, a)
	a, b = q.handOff(t, a), q.handOff(t, b)
	q.waitTurn(t, a)
	before := q.queue(t).Entries

	q.f.restartPlugin(t, q.workspace)

	assert.Equal(t, before, q.queue(t).Entries)
	assert.FileExists(t, q.mark(t))
	testutil.Never(t, func() bool { return len(q.turns(t, a)) > 1 }, time.Second)
	assert.Equal(t, []string{a.id, b.id, c.id}, q.order(t))
	require.NoError(t, q.land(t, a))
	q.waitTurn(t, b)
}

func TestTheTurnOfABusySessionSurvivesARestart(t *testing.T) {
	t.Parallel()
	release := filepath.Join(t.TempDir(), "busy")
	q := startQueueWith(t, false, func(string) []map[string]any {
		return []map[string]any{{"match": "stay busy", "wait": release}}
	})
	h, a, b := q.lander(t, "H", "h.go"), q.lander(t, "A", "x.go"), q.lander(t, "B", "y.go")
	q.stage(t, "s.go")
	for _, l := range []queueLander{h, a, b} {
		require.Error(t, q.land(t, l))
	}
	git(t, q.repo, "reset", "-q")
	for _, l := range []queueLander{a, b} {
		require.NoError(t, q.f.run(t, q.workspace, "agents.prompt", map[string]any{"session": l.id, "text": "stay busy"}, nil))
	}
	require.NoError(t, q.land(t, h))
	view := q.queue(t)
	require.Equal(t, a.id, view.Entries[0].Session)
	require.NoError(t, q.f.run(t, q.workspace, "agents.land-queue-skip", map[string]any{"queue": view.ID, "entry": view.Entries[0].ID}, nil))
	require.Equal(t, []string{b.id, a.id}, q.order(t))

	q.f.restartPlugin(t, q.workspace)
	write(t, release, "")

	q.waitTurn(t, b)
	testutil.Never(t, func() bool { return len(q.turns(t, a)) > 0 }, time.Second)
}
