package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestQuizAnswerRefusesARelayedCall(t *testing.T) {
	t.Parallel()
	a := &app{registry: newRegistry()}
	_, err := a.quizAnswerCommand(t.Context(), pluginsdk.CommandRun{Via: "graphs"}, quizAct{Session: "agt_1"})
	assert.ErrorIs(t, err, errUserOnly)
}

func TestLedgerCacheForgetsAGoneFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tour.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"concepts":[{"id":"c1","title":"One"}]}`), 0o600))
	_, ok := readLedger(path)
	require.True(t, ok)

	require.NoError(t, os.Remove(path))
	_, ok = readLedger(path)

	assert.False(t, ok)
	ledgers.mu.Lock()
	defer ledgers.mu.Unlock()
	assert.NotContains(t, ledgers.items, path)
}
