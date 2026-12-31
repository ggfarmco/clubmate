package main

import (
	"testing"

	"clubmate/pkg/pluginsdk"

	"github.com/stretchr/testify/require"
)

func TestColdGateIsNotGone(t *testing.T) {
	gates := []gateConfig{{ID: "white", Repo: "primary"}, {ID: "pink", Repo: "other"}}
	_, err := filterWorkspaceGates(gates, nil, "white", true)
	require.Error(t, err)
	require.NotErrorIs(t, err, pluginsdk.ErrGone)
	_, err = filterWorkspaceGates(gates, nil, "deleted", true)
	require.NoError(t, err)
	repos := []gateRepo{{Path: "worktree", Primary: "primary"}}
	rows, err := filterWorkspaceGates(gates, repos, "white", true)
	require.NoError(t, err)
	require.Equal(t, gates[:1], rows)
	rows, err = filterWorkspaceGates(gates, repos, "pink", false)
	require.NoError(t, err)
	require.Equal(t, gates[:1], rows)
}
