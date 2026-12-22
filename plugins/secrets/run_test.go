package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

func (e *testEnv) broker(script string) *agentsFake {
	e.t.Helper()
	f := e.agents(agt1)
	cli := filepath.Join(e.t.TempDir(), "clubmate")
	require.NoError(e.t, os.WriteFile(cli, []byte("#!/bin/sh\n[ -n \"$(head -c 1 <&3 | od -An -tx1)\" ] || exit 77\n"+script), 0o755))
	e.p.cli = cli
	e.p.environ = func() []string {
		return []string{"PATH=/usr/bin:/bin", "GH_TOKEN=exported", "AWS_PROFILE=exported", "GIT_CONFIG_COUNT=9", "KEEP=yes"}
	}
	dir := e.t.TempDir()
	e.h.on("agents.session-env", func(_ string, raw json.RawMessage) (any, error) {
		return secretsapi.SessionEnv{Drop: []string{"AWS_PROFILE"}, Set: map[string]string{"GIT_CONFIG_COUNT": "1", agentSessionEnv: agt1}, Dir: dir}, nil
	})
	return f
}

func (e *testEnv) runTool(args map[string]any) (runReply, error) {
	e.t.Helper()
	var out runReply
	err := e.agent("secrets.run", agt1, args, &out)
	return out, err
}

func TestSecretsRunGivesTheProgramTheEnvOfTheSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.broker(`echo "$@"; env; exit 3`)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")

	out, err := e.runTool(map[string]any{"secrets": []string{"GH_TOKEN"}, "command": []string{argvGH, "pr", "list"}, "timeout": 5})

	require.NoError(t, err)
	assert.Equal(t, 3, out.Exit)
	lines := strings.Split(out.Output, "\n")
	assert.Equal(t, "secrets run --wait-fd 3 --timeout 5s --secret GH_TOKEN -- gh pr list", lines[0])
	assert.NotContains(t, out.Output, "exported")
	assert.Subset(t, lines, []string{"GIT_CONFIG_COUNT=1", agentSessionEnv + "=" + agt1, "KEEP=yes"})
	var token string
	for _, l := range lines {
		if v, ok := strings.CutPrefix(l, contract.SecretsCallerEnv+"="); ok {
			token = v
		}
	}
	_, err = e.p.resolve(t.Context(), token)
	require.NoError(t, err, "the program gets a caller token of the session")
	assert.Equal(t, []string{agt1}, e.h.hosted, "the core counts the program as this agent, not as the user")
}

func TestSecretsRunKeepsTheStartAndTheEndOfALongOutput(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.broker(`echo first; head -c 200000 /dev/zero | tr '\0' x; echo; echo last`)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")

	out, err := e.runTool(map[string]any{"secrets": []string{"GH_TOKEN"}, "command": []string{argvGH}})

	require.NoError(t, err)
	assert.True(t, out.Truncated)
	assert.True(t, strings.HasPrefix(out.Output, "first\n"))
	assert.True(t, strings.HasSuffix(out.Output, "last\n"))
	assert.Less(t, len(out.Output), maxOutput+100)
}

func TestSecretsRunMasksOtherValuesBeforeItCuts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const other = "other-dummy-value-0123456789"
	e.broker(`head -c ` + strconv.Itoa(maxOutput/2-10) + ` /dev/zero | tr '\0' x; printf ` + other + `; head -c 200000 /dev/zero | tr '\0' y; printf '\377'`)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	e.set("OTHER_TOKEN", other)

	out, err := e.runTool(map[string]any{"secrets": []string{"GH_TOKEN"}, "command": []string{argvGH}})

	require.NoError(t, err)
	assert.Contains(t, out.Output, "xxx‹OTHER")
	assert.NotContains(t, out.Output, other[:8])
	assert.True(t, out.Truncated)
	assert.True(t, out.Replaced)
	assert.Equal(t, modeLeak, e.uses("OTHER_TOKEN")[0].Mode)
}

func TestSecretsRunRefuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.broker(`echo started`)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	good := map[string]any{"secrets": []string{"GH_TOKEN"}, "command": []string{argvGH}}

	_, err := e.runTool(map[string]any{"command": []string{argvGH}})
	require.ErrorIs(t, err, errNeedSecret)
	_, err = e.runTool(map[string]any{"secrets": []string{"GH_TOKEN"}, "command": []string{argvGH}, "timeout": 601})
	require.ErrorIs(t, err, errRunTimeout)
	require.ErrorIs(t, e.user("secrets.run", good, nil), errAgentSession)

	e.h.on("agents.session-env", func(string, json.RawMessage) (any, error) { return nil, assert.AnError })
	_, err = e.runTool(good)
	require.ErrorIs(t, err, errNoSessionEnv)

	e.broker(`echo started`)
	e.h.mu.Lock()
	e.h.noProcs = true
	e.h.mu.Unlock()
	_, err = e.runTool(good)
	require.ErrorIs(t, err, errNoStart, "no program runs as the user when the core does not know it")

	f = e.broker(`echo started`)
	f.mu.Lock()
	f.lineages[agt1] = secretsapi.Lineage{Workspace: testWorkspace, Chain: []string{agt1}, Sandboxed: true}
	f.mu.Unlock()
	_, err = e.runTool(good)
	require.ErrorIs(t, err, errSandboxed)
}

func TestTheEndOfARunIsRecordedAlsoAfterARestart(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.agents(agt1, agt2)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789", map[string]any{"policy": "auto"})
	token := e.sessionToken(agt1)
	run, err := e.begin(token, []string{argvGH, "pr", "list"}, "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"GH_TOKEN": "ghp_dummy_value_0123456789"}, run.Env)
	e.restart()

	end := contract.SecretRunEnd{Token: e.sessionToken(agt2), Run: run.Run, Exit: 4, DurationMS: 1200}
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-end"}, end, nil), errNoRun)
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-end", Via: viaTerminals}, end, nil), errPluginOnly)
	end.Token = token
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.run-end"}, end, nil))

	uses := e.uses("GH_TOKEN")
	require.Len(t, uses, 1)
	assert.Equal(t, "exit 4", uses[0].Result)
	assert.Equal(t, int64(1200), uses[0].DurationMS)
	assert.Empty(t, keysWith(e.h.keys(), runPrefix))
}

func TestDeletingASecretDropsItsGrants(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	call := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")
	e.answer(e.waitAsks(f, 1), secretsapi.AnswerSession)
	require.NoError(t, done(t, call))

	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "GH_TOKEN"}, nil))
	e.set("GH_TOKEN", "ghp_other_value_0123456789")
	next := e.beginAsync(e.sessionToken(agt1), []string{argvGH}, "GH_TOKEN")

	ask := e.waitAsks(f, 2)
	e.answer(ask, secretsapi.AnswerDeny)
	require.ErrorIs(t, done(t, next), errDenied)
}

func TestSecretsRunStopsAStuckCommand(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.broker(`trap 'echo stopped; exit 9' TERM; touch ready; while :; do sleep 0.05; done`)
	e.set("GH_TOKEN", "ghp_dummy_value_0123456789")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	out, err := e.p.runCLI(ctx, agt1, secretsapi.Lineage{Workspace: testWorkspace}, runArgs{Secrets: []string{"GH_TOKEN"}, Command: []string{argvGH}, Timeout: 1}, os.Environ(), dir)

	require.NoError(t, err)
	assert.Equal(t, 9, out.Exit)
	assert.Equal(t, "stopped\n", out.Output)
}
