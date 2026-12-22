package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

type fakeBroker struct {
	ids []string
	end contract.SecretRunEnd
}

func (f *fakeBroker) call(_ context.Context, id string, args, out any) error {
	f.ids = append(f.ids, id)
	if id == cmdid.SecretsRunEnd {
		f.end = args.(contract.SecretRunEnd)
		return nil
	}
	raw, err := json.Marshal(contract.SecretRun{Run: "run_1", Env: map[string]string{"GH_TOKEN": "ghp_dummy_value_0123456789"}, Mask: []contract.SecretMask{{Name: "GH_TOKEN", Secret: []byte("ghp_dummy_value_0123456789")}}})
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func runSecrets(t *testing.T, token string, timeout time.Duration, argv ...string) (*fakeBroker, int, string, string) {
	t.Helper()
	f := &fakeBroker{}
	var stdout, stderr bytes.Buffer
	r := secretsRun{call: f.call, token: token, secrets: []string{"GH_TOKEN"}, timeout: timeout, stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr}
	return f, r.do(t.Context(), argv), stdout.String(), stderr.String()
}

func TestSecretsRunWithoutCallerExits2(t *testing.T) {
	f, code, _, stderr := runSecrets(t, "", 0, "printenv", "GH_TOKEN")

	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, noCallerText)
	assert.Empty(t, f.ids)
}

func TestSecretsRunMasksAndKeepsTheExitCode(t *testing.T) {
	script := filepath.Join(t.TempDir(), "tool")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nprintenv GH_TOKEN\nprintenv GH_TOKEN >&2\nexit 7\n"), 0o755))

	f, code, stdout, stderr := runSecrets(t, "tok", 0, script)

	assert.Equal(t, 7, code)
	assert.Equal(t, "‹GH_TOKEN›\n", stdout)
	assert.Equal(t, "‹GH_TOKEN›\n", stderr)
	assert.Equal(t, []string{cmdid.SecretsRunBegin, cmdid.SecretsRunEnd}, f.ids)
	assert.Equal(t, "run_1", f.end.Run)
	assert.Equal(t, 7, f.end.Exit)
}

func TestSecretsRunOfAMissingProgramAsksForNothing(t *testing.T) {
	f, code, _, _ := runSecrets(t, "tok", 0, "no-such-program-here")

	assert.Equal(t, 127, code)
	assert.Empty(t, f.ids)
}

func TestSecretsRunStopsTheWholeGroupAfterTheTimeout(t *testing.T) {
	started := time.Now()

	f, code, _, _ := runSecrets(t, "tok", 200*time.Millisecond, "/bin/sh", "-c", "sleep 30 & sleep 30")

	assert.Equal(t, 124, code)
	assert.Equal(t, 124, f.end.Exit)
	assert.Less(t, time.Since(started), testutil.Timeout(10*time.Second))
}

func TestReleasedNeedsTheByte(t *testing.T) {
	for _, tt := range []struct {
		send string
		want bool
	}{{"\x01", true}, {"", false}} {
		r, w, err := os.Pipe()
		require.NoError(t, err)
		fd, err := syscall.Dup(int(r.Fd()))
		require.NoError(t, err)
		require.NoError(t, r.Close())
		_, err = w.WriteString(tt.send)
		require.NoError(t, err)
		require.NoError(t, w.Close())

		assert.Equal(t, tt.want, released(fd))
	}
}

func TestSecretsSignSendsStdinAndPrintsTheReply(t *testing.T) {
	var sent contract.SecretSign
	var stdout, stderr bytes.Buffer
	s := secretsSign{token: "tok", key: "HL_BOT", format: "eip191", stdin: strings.NewReader(`"hi"`), stdout: &stdout, stderr: &stderr}
	s.call = func(_ context.Context, id string, args, out any) error {
		require.Equal(t, cmdid.SecretsSign, id)
		sent = args.(contract.SecretSign)
		*out.(*json.RawMessage) = json.RawMessage(`{"signature":"0x01"}`)
		return nil
	}

	assert.Zero(t, s.do(t.Context()))
	assert.Equal(t, contract.SecretSign{Token: "tok", Key: "HL_BOT", Format: "eip191", Payload: `"hi"`}, sent)
	assert.Equal(t, "{\"signature\":\"0x01\"}\n", stdout.String())

	s.token = ""
	assert.Equal(t, exitNoCaller, s.do(t.Context()))
}

func TestSecretsCallSaysWhatToDoAfterAPluginRestart(t *testing.T) {
	gone := &rpc.RemoteError{Code: contract.CodePluginUnavailable, Message: "connection is closed"}
	refused := &rpc.RemoteError{Code: contract.CodePluginError, Message: "refused"}

	require.ErrorIs(t, restarted(gone), errRestarted)
	assert.Equal(t, error(refused), restarted(refused))
}
