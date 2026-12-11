package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnInstallWithSessionsBeforeTheHintsGetsNone(t *testing.T) {
	kv := memStore{}
	var old firstRun
	require.NoError(t, old.load(t.Context(), kv, true))
	var fresh firstRun
	require.NoError(t, fresh.load(t.Context(), memStore{}, false))

	var reloaded firstRun
	require.NoError(t, reloaded.load(t.Context(), kv, false))
	assert.Equal(t, spentHints(), reloaded.get())
	assert.Equal(t, firstRunHints{}, fresh.get())
}
