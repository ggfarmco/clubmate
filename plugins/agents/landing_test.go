package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

const landMarker = "[Clubmate] Land "

type landRepo struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	State   string `json:"state"`
	For     string `json:"for"`
	Session string `json:"session"`
	PR      string `json:"pr"`
	Tail    string `json:"tail"`
	Request string `json:"request"`
	Capped  bool   `json:"capped"`
}

type landTask struct {
	Task *struct {
		Slug  string     `json:"slug"`
		Repos []landRepo `json:"repos"`
	} `json:"task"`
	TaskSummary    string   `json:"taskSummary"`
	NeedsYou       bool     `json:"needsYou"`
	Pending        []string `json:"pending"`
	PendingSummary *struct {
		Kind  string `json:"kind"`
		Text  string `json:"text"`
		OnMac bool   `json:"onMac"`
	} `json:"pendingSummary"`
}

type reportResult struct {
	State string `json:"state"`
	Note  string `json:"note"`
}

type landing struct {
	f         *fixture
	workspace string
	owner     string
	repos     []string
	kids      []child
}

func (f *fixture) landing(t *testing.T, finish, slug string, orders ...int) *landing {
	t.Helper()
	first := newRepo(t)
	workspace := f.workspace(t, first)
	repos := []string{first}
	for range len(orders) - 1 {
		repo := newRepo(t)
		_, err := f.h.Svc.AddRepo(t.Context(), workspace, repo, contract.FolderMeta{})
		require.NoError(t, err)
		repos = append(repos, repo)
	}
	return f.startTask(t, workspace, finish, slug, repos, orders)
}

func (f *fixture) startTask(t *testing.T, workspace, finish, slug string, repos []string, orders []int) *landing {
	t.Helper()
	var out child
	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"finish": finish, "prompt": "plan"}, &out))
	f.waitStatus(t, workspace, out.Session, "done")
	l := &landing{f: f, workspace: workspace, owner: out.Session, repos: repos}
	declared := make([]map[string]any, 0, len(repos))
	for i, repo := range repos {
		declared = append(declared, map[string]any{"path": repo, "order": orders[i], "landsBy": "merge", "source": "its CLAUDE.md"})
	}
	require.NoError(t, f.declareTask(t, workspace, l.owner, slug, declared...))
	for _, repo := range repos {
		var kid child
		require.NoError(t, f.runFrom(t, workspace, l.owner, "agents.new", map[string]any{"kind": "feature", "size": "S", "repo": repo, "slug": slug, "prompt": "work"}, &kid))
		f.waitBranchChildDone(t, workspace, kid.Session)
		write(t, filepath.Join(kid.Worktree, slug+".go"), "change\n")
		git(t, kid.Worktree, "add", ".")
		git(t, kid.Worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "change")
		l.kids = append(l.kids, kid)
	}
	return l
}

func (l *landing) task(t *testing.T) landTask {
	t.Helper()
	var out []landTask
	require.NoError(t, l.f.run(t, l.workspace, "agents.sessions", map[string]any{"session": l.owner}, &out))
	require.Len(t, out, 1)
	return out[0]
}

func (l *landing) repo(t *testing.T, i int) landRepo {
	t.Helper()
	task := l.task(t)
	require.NotNil(t, task.Task)
	for _, r := range task.Task.Repos {
		if r.Path == l.repos[i] {
			return r
		}
	}
	require.Fail(t, "no such repo in the task")
	return landRepo{}
}

func (l *landing) waitState(t *testing.T, i int, state string) landRepo {
	t.Helper()
	return l.waitRepo(t, i, func(r landRepo) bool { return r.State == state })
}

func (l *landing) waitRepo(t *testing.T, i int, ok func(landRepo) bool) landRepo {
	t.Helper()
	var got landRepo
	testutil.Eventually(t, func() bool { got = l.repo(t, i); return ok(got) }, wait)
	return got
}

func (l *landing) report(t *testing.T, i int, state string, extra ...string) reportResult {
	t.Helper()
	args := map[string]any{"state": state}
	if len(extra) > 0 {
		args["pr"] = extra[0]
	}
	var out reportResult
	require.NoError(t, l.f.runFrom(t, l.workspace, l.kids[i].Session, "agents.task-report", args, &out))
	return out
}

func (l *landing) land(t *testing.T, i int) {
	t.Helper()
	before := l.f.landPrompts(t, l.kids[i].Session)
	l.report(t, i, "ready")
	testutil.Eventually(t, func() bool { return l.f.landPrompts(t, l.kids[i].Session) == before+1 }, wait)
}

func (l *landing) mergeInto(t *testing.T, i int) {
	t.Helper()
	repo := l.repos[i]
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "merge", "-q", "--no-ff", "-m", "land", "feat/"+l.f.slugOf(t, repo))
}

func (f *fixture) slugOf(t *testing.T, repo string) string {
	t.Helper()
	return strings.TrimPrefix(strings.Fields(git(t, repo, "branch", "--list", "feat/*", "--format=%(refname:short)"))[0], "feat/")
}

func (f *fixture) landPrompts(t *testing.T, session string) int {
	t.Helper()
	rec := f.sessionOf(t, session)
	if rec == nil || rec.AgentSessionID == "" {
		return 0
	}
	return len(f.promptsTo(t, rec.AgentSessionID, landMarker))
}

func (f *fixture) sessionOf(t *testing.T, id string) *record {
	t.Helper()
	for _, workspace := range f.workspaces(t) {
		var out []record
		require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": id}, &out))
		if len(out) == 1 {
			return &out[0]
		}
	}
	return nil
}

func (f *fixture) workspaces(t *testing.T) []string {
	t.Helper()
	out := make([]string, 0, len(f.subs))
	for workspace := range f.subs {
		out = append(out, workspace)
	}
	return out
}

func queuedLandPrompt(t *testing.T, f *fixture) *landing {
	t.Helper()
	l := f.landing(t, "ask", "pause", 1)
	l.report(t, 0, "ready")
	ready := l.waitState(t, 0, "ready")
	kid := l.kids[0].Session
	f.prompt(t, l.workspace, kid, "hold")
	agent := f.sessionOf(t, kid).AgentSessionID
	testutil.Eventually(t, func() bool { return len(f.promptsTo(t, agent, "hold")) > 0 }, wait)
	require.NoError(t, f.run(t, l.workspace, "agents.land-answer", map[string]any{"request": ready.Request, "action": "merge"}, nil))
	return l
}

func TestQueuedLandPromptIsSentAgainAfterARestart(t *testing.T) {
	t.Parallel()
	f := startGit(t, map[string]any{"resume": true, "prompt": []map[string]any{{"match": "hold", "wait": filepath.Join(t.TempDir(), "hold")}}})
	l := queuedLandPrompt(t, f)

	f.restartPlugin(t, l.workspace)

	testutil.Eventually(t, func() bool { return f.landPrompts(t, l.kids[0].Session) == 1 }, wait)
}
