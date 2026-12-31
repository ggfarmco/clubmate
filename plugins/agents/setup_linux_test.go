package main

import (
	"context"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLinuxGitSetup(t *testing.T) {
	if git, err := exec.LookPath("git"); err == nil && git == systemGit {
		version, ok := gitVersion(t.Context())
		require.True(t, ok)
		require.NotEmpty(t, version)
	}
	p := setupProbe{git: func(context.Context) (string, bool) { return "", false }, node: func(context.Context) (string, string) { return "", "" }, brew: func() string { return "" }}
	st := p.run(t.Context(), true)
	require.True(t, st.gitMissing)
	require.Nil(t, st.gitFix)
}
