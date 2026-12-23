package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const maskedValue = "dummy-value-0123456789"

func TestMaskValuesGoOnlyToAgents(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("GH_TOKEN", maskedValue)
	e.set("PLAIN", "dummy-plain-0123456789", map[string]any{"noMask": true})
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "NOTARY", "kind": "reference", "target": "release", "allWorkspaces": true}, nil))

	var reply secretsapi.MaskValues
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.mask-values", Via: "agents"}, map[string]any{}, &reply))
	require.Len(t, reply.Values, 1)
	assert.Equal(t, "GH_TOKEN", reply.Values[0].Name)
	assert.Equal(t, maskedValue, string(reply.Values[0].Secret))
	for _, cmd := range []pluginsdk.CommandRun{{}, {Via: "memory"}, {Caller: agt1, Agent: true}, {Via: "agents", Agent: true}} {
		cmd.ID = "secrets.mask-values"
		require.ErrorIs(t, e.run(cmd, map[string]any{}, nil), errPluginOnly)
		cmd.ID = "secrets.leak-seen"
		require.ErrorIs(t, e.run(cmd, map[string]any{}, nil), errPluginOnly)
	}
}

func TestMaskTextIsForMemoryTheFactoryAndTheCore(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("GH_TOKEN", maskedValue)
	for _, cmd := range []pluginsdk.CommandRun{{}, {Via: "memory"}, {Via: "factory"}} {
		cmd.ID = "secrets.mask-text"
		var reply contract.MaskedText
		require.NoError(t, e.run(cmd, map[string]any{"text": "use " + maskedValue + "."}, &reply))
		assert.Equal(t, contract.MaskedText{Text: "use ‹GH_TOKEN›.", Names: []string{"GH_TOKEN"}, Values: 1}, reply)
	}
	require.ErrorIs(t, e.agent("secrets.mask-text", agt1, map[string]any{"text": "x"}, nil), errPluginOnly)
}

func TestMaskFileMasksAReportFileInPlace(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("GH_TOKEN", maskedValue)
	e.p.reportDir = filepath.Join(t.TempDir(), "diagnostics")
	dir := filepath.Join(e.p.reportDir, "report-1")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	write := func(dir, name, text string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		return path
	}
	mask := func(path string) (contract.MaskedFile, error) {
		var reply contract.MaskedFile
		err := e.user("secrets.mask-file", map[string]any{"path": path}, &reply)
		return reply, err
	}
	read := func(path string) string {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(raw)
	}
	pad := strings.Repeat("é", copyBuffer/2-4) + "x"

	text := write(dir, "core.log", pad+maskedValue+" end")
	reply, err := mask(text)
	require.NoError(t, err)
	want := pad + "‹GH_TOKEN› end"
	assert.Equal(t, contract.MaskedFile{Bytes: int64(len(want)), Names: []string{"GH_TOKEN"}}, reply)
	assert.True(t, want == read(text))

	binary := write(dir, "shot.png", "\xff\xfe"+maskedValue)
	reply, err = mask(binary)
	require.NoError(t, err)
	assert.Equal(t, contract.MaskedFile{Bytes: int64(len(maskedValue) + 2), Names: []string{"GH_TOKEN"}, Skipped: true}, reply)
	assert.Equal(t, "\xff\xfe"+maskedValue, read(binary))

	outside := write(t.TempDir(), "notes.txt", maskedValue)
	link := filepath.Join(dir, "link.txt")
	require.NoError(t, os.Symlink(outside, link))
	for _, path := range []string{outside, link, filepath.Join(dir, "..", "..", "x"), e.p.reportDir, "core.log"} {
		_, err := mask(path)
		require.ErrorIs(t, err, errReportFile, path)
	}
	assert.Equal(t, maskedValue, read(outside))
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, left, 3)
}

func TestLeakSeenIsRecordedOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("GH_TOKEN", maskedValue)
	e.set("CI_TOKEN", "ci_dummy_value_0123456789")
	seen := func(surface string, more ...string) {
		args := secretsapi.LeakArgs{Workspace: testWorkspace, Session: agt1, Title: "Fix CI", Surface: surface, Names: append([]string{"GH_TOKEN", "UNKNOWN"}, more...)}
		require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.leak-seen", Via: "agents"}, args, nil))
	}

	seen(secretsapi.SurfaceTranscript)
	seen(secretsapi.SurfaceTranscript)
	e.restart()
	seen(secretsapi.SurfaceTranscript)
	seen(secretsapi.SurfaceMessage, "CI_TOKEN")

	uses := e.uses("GH_TOKEN")
	require.Len(t, uses, 2)
	assert.Equal(t, Record{Session: agt1, SessionTitle: "Fix CI", Workspace: testWorkspace, Caller: callerSession, Secret: "GH_TOKEN", Mode: modeLeak, Target: "seen in the transcript, masked"}, withoutTime(uses[1]))
	testutil.Eventually(t, func() bool { return len(e.h.noted()) == 2 }, 5*time.Second)
	var messages []string
	for _, n := range e.h.noted() {
		messages = append(messages, n["message"].(string))
	}
	assert.ElementsMatch(t, []string{
		"The value of GH_TOKEN came up in the transcript. Clubmate stored and shows ‹GH_TOKEN› in its place.",
		"A stored value in your message was replaced with ‹CI_TOKEN›. If it is no secret, turn off Mask for ‹CI_TOKEN› in Settings › Secrets.",
	}, messages)
}

func TestALeakThatWasNotRecordedIsTriedAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("GH_TOKEN", maskedValue)
	seen := func() {
		args := secretsapi.LeakArgs{Workspace: testWorkspace, Session: agt1, Surface: secretsapi.SurfaceTranscript, Names: []string{"GH_TOKEN"}}
		_ = e.run(pluginsdk.CommandRun{ID: "secrets.leak-seen", Via: "agents"}, args, nil)
	}
	files, err := filepath.Glob(filepath.Join(e.p.auditDir, "*"+auditFileExt))
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.NoError(t, os.Chmod(files[0], 0o400))
	seen()
	require.NoError(t, os.Chmod(files[0], 0o600))

	seen()

	assert.Len(t, e.uses("GH_TOKEN"), 1)
}

func TestASlowValueHoldsNobodyElse(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	e.set("GH_TOKEN", maskedValue)
	_, whole := e.p.masker(t.Context())
	require.True(t, whole)
	e.set("SLOW", "dummy-slow-0123456789")
	gate, started := make(chan struct{}), make(chan struct{})
	t.Cleanup(sync.OnceFunc(func() { close(gate) }))
	values.hold = func(name string) {
		if strings.HasPrefix(name, "SLOW@") {
			started <- struct{}{}
			<-gate
		}
	}
	go e.p.masker(context.WithoutCancel(t.Context()))
	<-started

	s, _, err := e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	v, err := e.p.valueOf(t.Context(), s)
	require.NoError(t, err)
	assert.Equal(t, maskedValue, string(v))

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	m, whole := e.p.masker(ctx)
	assert.False(t, whole)
	assert.Equal(t, "‹GH_TOKEN›", m.String(maskedValue))
}
