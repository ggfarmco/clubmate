package main_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const chatGPTLabel = "Sign in with ChatGPT"

func (f *fixture) waitAuthButton(t *testing.T, workspace, action, title string) {
	t.Helper()
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(buttonsWith(n, action), func(b sdui.Node) bool { return title == "" || b.Props["label"] == title })
	})
}

func (f *fixture) signedOutCodex(t *testing.T, authWait string) (string, string, string) {
	t.Helper()
	authFile := filepath.Join(t.TempDir(), "authed")
	*f = *startCodex(t, map[string]any{"authFile": authFile, "authWait": authWait})
	workspace := f.workspace(t, newRepo(t))
	session := f.newCodex(t, workspace)
	assert.Contains(t, f.waitStatus(t, workspace, session, "error").Error, chatGPTLabel)
	f.waitAuthButton(t, workspace, "signIn", chatGPTLabel)
	return workspace, session, authFile
}

func TestBrowserSignInCancel(t *testing.T) {
	t.Parallel()
	f := &fixture{}
	authWait := filepath.Join(t.TempDir(), "browser-done")
	workspace, session, _ := f.signedOutCodex(t, authWait)
	f.h.Event(t, workspace, "agents.main", session+"/signin", "signIn", nil)
	f.waitCall(t, "authenticate", func(fakeCall) bool { return true })
	f.waitAuthButton(t, workspace, "signInCancel", "")

	f.h.Event(t, workspace, "agents.main", session+"/signin/cancel", "signInCancel", nil)

	f.waitCall(t, "$/cancel_request", func(fakeCall) bool { return true })
	f.waitAuthButton(t, workspace, "signIn", chatGPTLabel)
	require.NoError(t, os.WriteFile(authWait, nil, 0o600))
	f.h.Event(t, workspace, "agents.main", session+"/signin", "signIn", nil)
	f.waitStatus(t, workspace, session, "idle")
	assert.Len(t, f.calls(t, "authenticate"), 2)
}

func TestBrowserSignInRestart(t *testing.T) {
	t.Parallel()
	f := &fixture{}
	workspace, session, _ := f.signedOutCodex(t, filepath.Join(t.TempDir(), "never"))
	f.h.Event(t, workspace, "agents.main", session+"/signin", "signIn", nil)
	f.waitCall(t, "authenticate", func(fakeCall) bool { return true })

	f.restartPlugin(t, workspace)

	f.waitAuthButton(t, workspace, "signIn", chatGPTLabel)
	got := f.session(t, workspace, session).Failure
	require.NotNil(t, got)
	require.Len(t, got.Actions, 1)
	assert.Equal(t, chatGPTLabel, got.Actions[0].Label)
}

func TestClosingTheSessionThatWaitsForSignInDropsSignIn(t *testing.T) {
	t.Parallel()
	f := &fixture{}
	workspace, session, _ := f.signedOutCodex(t, "")
	testutil.Eventually(t, func() bool { return f.models(t, workspace, "codex").State == "sign in" }, restartWait)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	testutil.Eventually(t, func() bool { return f.models(t, workspace, "codex").State == "ready" }, restartWait)
}
