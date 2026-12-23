package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestLandingsAndReturnsMissedWhileThePluginWasOffAreReadLater(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	publish := func(plugin, topic string, payload any) {
		t.Helper()
		require.NoError(t, f.h.PluginCallResult(t, plugin, "bus.publish", map[string]any{"topic": topic, "payload": payload}, nil))
	}
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	publish("git", "git.landed", map[string]any{"workspace": workspace, "repo": repo, "commit": "c1", "subject": "fix(agents): the list keeps its place", "default": true})
	publish("git", "git.landed", map[string]any{"workspace": workspace, "repo": repo, "commit": "c2", "subject": "feat: a side branch"})
	publish("editor-nvim", "git.landed", map[string]any{"workspace": workspace, "repo": repo, "commit": "c3", "subject": "feat: not from git", "default": true})
	publish("remote", "remote.returned", map[string]any{"since": time.Now().Add(-time.Hour), "until": time.Now()})
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))

	stored := func(key string) (out map[string]any) {
		var got struct {
			Value any `json:"value"`
		}
		require.NoError(t, f.h.PluginCallResult(t, "agents", "storage.get", map[string]any{"key": key}, &got))
		out, _ = got.Value.(map[string]any)
		return out
	}
	testutil.Eventually(t, func() bool { return stored("news/" + workspace + "/land/c1")["title"] == "The list keeps its place" }, restartWait)
	first := stored("news/" + workspace + "/land/c1")

	f.restartPlugin(t, workspace)

	assert.Equal(t, first, stored("news/"+workspace+"/land/c1"))
	assert.Nil(t, stored("news/"+workspace+"/land/c2"))
	assert.Nil(t, stored("news/"+workspace+"/land/c3"))
}
