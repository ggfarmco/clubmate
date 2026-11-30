package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/agent/npm"
)

func TestAgentsCacheBuildsOncePerGenerationAndRoot(t *testing.T) {
	t.Parallel()
	var c agentsCache
	builds := 0
	build := func() []agentBase {
		builds++
		return []agentBase{{entry: catalogEntry{Agent: "claude"}}}
	}

	for range 3 {
		c.get("/r", [2]uint64{1, 1}, build)
	}
	assert.Equal(t, 1, builds)
	c.get("/r", [2]uint64{1, 2}, build)
	c.get("/other", [2]uint64{1, 2}, build)
	assert.Equal(t, 3, builds)
}

func TestAgentsCacheSkipsATransientBuild(t *testing.T) {
	t.Parallel()
	var c agentsCache
	builds := 0
	build := func() []agentBase {
		builds++
		return []agentBase{{entry: catalogEntry{Agent: "codex"}, transient: builds == 1}}
	}

	c.get("/r", [2]uint64{1, 1}, build)
	c.get("/r", [2]uint64{1, 1}, build)
	c.get("/r", [2]uint64{1, 1}, build)
	assert.Equal(t, 2, builds)
}

func TestAgentListSeesAnInstallThatFinished(t *testing.T) {
	t.Parallel()
	a := searchApp(t)
	a.catalog = newCatalog(a.stateDir)
	a.installing, a.signInFailed, a.browserAuth, a.auth = map[string]bool{}, map[string]string{}, map[string]context.CancelFunc{}, map[string]authCommand{}
	word := func() string {
		list, err := a.agentList(t.Context(), catalogArgs{})
		require.NoError(t, err)
		for _, e := range list.Agents {
			if e.Agent == codex.ID {
				return e.Word
			}
		}
		return ""
	}
	require.Equal(t, "install · about 400 MB", word())

	a.setInstalling(codex.ID, true)
	prefix := filepath.Join(a.stateDir, codex.Dir)
	pkg := filepath.Join(prefix, "node_modules", filepath.FromSlash(codex.Package))
	require.NoError(t, os.MkdirAll(pkg, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"version":"`+codex.Version+`"}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(prefix, npm.Marker), []byte(codex.Version), 0o600))
	assert.Equal(t, "installing…", word())
	a.setInstalling(codex.ID, false)

	assert.Empty(t, word())
}
