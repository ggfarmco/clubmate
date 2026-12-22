package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const nightlyJob = secretsapi.JobCron + "cj_1"

type needsFake struct {
	mu   sync.Mutex
	sent []agentsapi.NeedsSet
}

func (n *needsFake) last() (agentsapi.NeedsSet, int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.sent) == 0 {
		return agentsapi.NeedsSet{}, 0
	}
	return n.sent[len(n.sent)-1], len(n.sent)
}

func newJobEnv(t *testing.T) (*testEnv, *needsFake, string) {
	t.Helper()
	e := newEnv(t)
	n := &needsFake{}
	e.h.on("agents.needs-set", func(workspace string, raw json.RawMessage) (any, error) {
		var in agentsapi.NeedsSet
		require.NoError(t, json.Unmarshal(raw, &in))
		in.Workspace = workspace
		n.mu.Lock()
		defer n.mu.Unlock()
		n.sent = append(n.sent, in)
		return nil, nil
	})
	e.h.on("cron.list", func(workspace string, _ json.RawMessage) (any, error) {
		if workspace != testWorkspace {
			return map[string]any{"jobs": []any{}}, nil
		}
		return map[string]any{"jobs": []map[string]string{{"id": "cj_1", "name": "Nightly release", "command": "agents.new"}, {"id": "cj_2", "name": "Shell job", "command": "terminals.run"}}}, nil
	})
	f := e.agents(agt1)
	f.lineages[agt1] = secretsapi.Lineage{Workspace: testWorkspace, Chain: []string{agt1}, Job: nightlyJob}
	e.set("GH_TOKEN", pastedValue)
	e.p.jobs.wake(true)
	return e, n, e.sessionToken(agt1)
}

func TestUnattendedUseWithAStandingGrantPasses(t *testing.T) {
	t.Parallel()
	e, _, token := newJobEnv(t)
	e.shows("Allow a job…")
	require.NoError(t, e.ui(actJobForm, "allowJob", map[string]any{"open": true}))
	assert.NotContains(t, e.tree(), "Shell job")
	require.NoError(t, e.ui(actAllowJob, "allowJob/form", map[string]any{fieldJob: nightlyJob, fieldSecret: "GH_TOKEN"}))
	e.shows("Jobs with a grant")

	run, err := e.begin(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, pastedValue, run.Env["GH_TOKEN"])
	assert.Equal(t, "grant of the job “Nightly release”", e.uses("GH_TOKEN")[0].Why)

	require.NoError(t, e.ui(actRemoveJob, "removeJob/"+needID(nightlyJob, "GH_TOKEN"), nil))
	_, err = e.begin(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	assert.ErrorIs(t, err, errUnattended)
}

func TestUnattendedRefusalSetsANeedsYouEntry(t *testing.T) {
	t.Parallel()
	e, n, token := newJobEnv(t)
	for range 2 {
		_, err := e.begin(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
		require.ErrorIs(t, err, errUnattended)
	}
	entry := func(sent int) agentsapi.NeedEntry {
		t.Helper()
		testutil.Eventually(t, func() bool {
			set, at := n.last()
			return at > sent && len(set.Entries) == 1 && strings.HasPrefix(set.Entries[0].Title, "Nightly release")
		}, 5*time.Second)
		set, _ := n.last()
		assert.Equal(t, testWorkspace, set.Workspace)
		assert.Equal(t, "secrets", set.Home)
		return set.Entries[0]
	}
	got := entry(0)
	assert.Regexp(t, `^sec_[0-9a-f]{16}$`, got.ID)
	assert.Equal(t, "Nightly release needs GH_TOKEN", got.Title)
	assert.Equal(t, "Answer on the Mac · It needs a grant for this job", got.Text)
	assert.Equal(t, "secrets", got.Settings)
	e.shows("Nightly release could not use GH_TOKEN")

	_, sent := n.last()
	e.p.busEvent(t.Context(), pluginsdk.Event{Topic: agentsapi.TopicReady, Source: "plugin:agents"})
	assert.Equal(t, got, entry(sent))

	_, sent = n.last()
	e.restart()
	assert.Equal(t, got.ID, entry(sent).ID)

	require.NoError(t, e.ui(actAllowRefused, "allowRefused/"+got.ID, nil))
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 0 }, 5*time.Second)
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH, "pr", "list"}, "GH_TOKEN")
	assert.NoError(t, err)
}

func TestARefusalStoredRightAfterAJobReadGetsItsName(t *testing.T) {
	t.Parallel()
	e, n, _ := newJobEnv(t)
	e.p.readJobs(t.Context(), true)
	k := jobSecret{Job: nightlyJob, Secret: "GH_TOKEN"}
	require.NoError(t, e.p.noteRefused(t.Context(), jobUse{jobSecret: k, Workspace: testWorkspace, At: e.p.now()}))
	e.p.jobs.wake(false)
	testutil.Eventually(t, func() bool {
		set, _ := n.last()
		return len(set.Entries) == 1 && set.Entries[0].Title == "Nightly release needs GH_TOKEN"
	}, 2*time.Second)
	e.shows("Nightly release could not use GH_TOKEN")
}

func TestATestRunOfAJobIsUnattended(t *testing.T) {
	t.Parallel()
	e, n, _ := newJobEnv(t)
	f := e.agents(agt1)
	e.world(&world{testRuns: []string{"tr_1"}})
	e.set("CI_TOKEN", "ci_dummy_value_0123456789", map[string]any{"policy": policyAuto})
	token := e.token("git", map[string]any{"kind": "test", "id": "tr_1", "unattended": true})
	e.h.mu.Lock()
	e.h.spaces = []pluginsdk.Workspace{{ID: testWorkspace, Name: "shop"}}
	e.h.mu.Unlock()
	e.restart()

	_, err := e.begin(token, []string{argvGH}, "CI_TOKEN")
	require.NoError(t, err)
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errUnattended)
	assert.Empty(t, f.asked())
	assert.Equal(t, whyNoGrant, e.uses("GH_TOKEN")[0].Why)
	testutil.Eventually(t, func() bool {
		set, _ := n.last()
		return len(set.Entries) == 1 && set.Entries[0].Title == "A test run of a job needs GH_TOKEN"
	}, 5*time.Second)

	h := e.hook(`{"decision":"ask"}`)
	e.h.approve = func(map[string]any) error { assert.Fail(t, "nobody is there for a dialog"); return nil }
	_, err = e.begin(token, []string{argvGH}, "CI_TOKEN")
	require.ErrorIs(t, err, errHookDenied)
	assert.Equal(t, secretsapi.JobTest, h.got(secretsapi.HookRequested)[0].Caller.Job)
	h.says(`{"decision":"defer"}`)

	e.shows("A test run of a job in shop could not use GH_TOKEN")
	e.shows("Allow for test runs of jobs")
	require.NoError(t, e.ui(actAllowRefused, "allowRefused/"+needID("test@"+testWorkspace, "GH_TOKEN"), nil))
	e.shows(`"A test run of a job in shop"`)
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	byUser := e.token("git", map[string]any{"kind": "test", "id": "tr_2"})
	_, err = e.begin(byUser, []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, whyUserTest, e.uses("GH_TOKEN")[0].Why)
}

func TestDismissTakesTheRowAndTheEntryAway(t *testing.T) {
	t.Parallel()
	e, n, token := newJobEnv(t)
	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errUnattended)
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 1 }, 5*time.Second)
	e.p.jobs.wake(true)
	require.NoError(t, e.ui(actDismiss, "dismiss/"+needID(nightlyJob, "GH_TOKEN"), nil))
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 0 }, 5*time.Second)
	assert.NotContains(t, e.tree(), "could not use")
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	assert.ErrorIs(t, err, errUnattended)
}

func TestStandingGrantSurvivesRestart(t *testing.T) {
	t.Parallel()
	e, _, _ := newJobEnv(t)
	e.shows("Allow a job…")
	require.NoError(t, e.ui(actAllowJob, "allowJob/form", map[string]any{fieldJob: nightlyJob, fieldSecret: "GH_TOKEN"}))
	e.restart()
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	require.NoError(t, err)

	require.NoError(t, e.h.StorageDelete(t.Context(), secretPrefix+"GH_TOKEN"))
	e.restart()
	e.set("GH_TOKEN", pastedValue)
	_, err = e.begin(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	assert.ErrorIs(t, err, errUnattended)
}

func TestAGraphGrantStaysInItsWorkspace(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "graph:nightly@ws_1", jobKey(secretsapi.JobGraph+"nightly", "ws_1"))
	assert.Equal(t, "night@ws_1", jobKey(secretsapi.JobNight, "ws_1"))
	assert.Equal(t, nightlyJob, jobKey(nightlyJob, "ws_1"))
	assert.Empty(t, jobKey(secretsapi.JobGraph, "ws_1"))
}
