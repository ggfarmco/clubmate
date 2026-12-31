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

	require.NoError(t, e.press(e.p.allowRefused, map[string]string{fieldJob: got.ID}))
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 0 }, 5*time.Second)
	_, err := e.begin(e.sessionToken(agt1), []string{argvGH, "pr", "list"}, "GH_TOKEN")
	assert.NoError(t, err)
}

func TestDismissTakesTheRowAndTheEntryAway(t *testing.T) {
	t.Parallel()
	e, n, token := newJobEnv(t)
	_, err := e.begin(token, []string{argvGH}, "GH_TOKEN")
	require.ErrorIs(t, err, errUnattended)
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 1 }, 5*time.Second)
	e.p.jobs.wake(true)
	require.NoError(t, e.press(e.p.dismissRefused, map[string]string{fieldJob: needID(nightlyJob, "GH_TOKEN")}))
	testutil.Eventually(t, func() bool { set, _ := n.last(); return len(set.Entries) == 0 }, 5*time.Second)
	assert.NotContains(t, e.tree(), "could not use")
	_, err = e.begin(token, []string{argvGH}, "GH_TOKEN")
	assert.ErrorIs(t, err, errUnattended)
}
