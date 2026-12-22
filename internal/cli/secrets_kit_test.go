package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

func runWith(t *testing.T, run contract.SecretRun, script string) (int, string, string) {
	t.Helper()
	root, err := os.MkdirTemp("", "kit")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(root) })
	run.Run, run.Dir = "run_1", filepath.Join(root, "d")
	call := func(_ context.Context, id string, _, out any) error {
		if id == cmdid.SecretsRunEnd {
			assert.NoDirExists(t, run.Dir)
			return nil
		}
		if out == nil {
			return nil
		}
		raw, err := json.Marshal(run)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, out)
	}
	var stdout, stderr bytes.Buffer
	r := secretsRun{call: call, token: "tok", secrets: []string{"X"}, stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr}
	code := r.do(t.Context(), []string{"/bin/sh", "-c", script})
	return code, stdout.String(), stderr.String()
}

func TestSSHRunGetsAnAgentSocketAndNoKeyInEnv(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(key, "dummy")
	require.NoError(t, err)
	text := strings.TrimSpace(string(pem.EncodeToMemory(block)))
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)

	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.sshCommand=nc'")

	code, stdout, stderr := runWith(t, contract.SecretRun{Env: map[string]string{"GIT_SSH_COMMAND": "/usr/bin/ssh"}, Keys: [][]byte{[]byte(text)}}, `ssh-add -L; env; echo "sock=$SSH_AUTH_SOCK"`)

	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stdout, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))))
	assert.NotContains(t, stdout, "PRIVATE KEY")
	assert.NotContains(t, stdout, "GIT_CONFIG_PARAMETERS")
	assert.Contains(t, stdout, "GIT_SSH_COMMAND=/usr/bin/ssh")
	_, sock, _ := strings.Cut(strings.TrimSpace(stdout), "sock=")
	testutil.Eventually(t, func() bool { _, err := os.Stat(sock); return os.IsNotExist(err) }, 5*time.Second)
}

func TestFileSecretIsAPathAndIsGoneAfterTheRun(t *testing.T) {
	run := contract.SecretRun{Env: map[string]string{}, Files: []contract.SecretFile{{Env: "ASC_KEY_PATH", Name: "AuthKey.p8", Content: []byte("dummy file text")}}, Mask: []contract.SecretMask{{Name: "ASC_KEY", Secret: []byte("dummy file text")}}}

	code, stdout, stderr := runWith(t, run, `stat -f %Lp "$ASC_KEY_PATH"; basename "$ASC_KEY_PATH"; cat "$ASC_KEY_PATH"; exit 3`)

	assert.Equal(t, 3, code, stderr)
	assert.Equal(t, "600\nAuthKey.p8\n‹ASC_KEY›", stdout)
}

func TestTheRunHoldsTheLockOfItsFolder(t *testing.T) {
	kit, err := openKit(t.Context(), contract.SecretRun{Dir: filepath.Join(t.TempDir(), "d"), Files: []contract.SecretFile{{Env: "A", Name: "a", Content: []byte("x")}}})
	require.NoError(t, err)
	other, err := os.Open(filepath.Join(kit.dir, contract.SecretRunLock))
	require.NoError(t, err)
	defer other.Close()

	assert.ErrorIs(t, syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
	kit.close()
	assert.NoError(t, syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	assert.NoDirExists(t, kit.dir)
}

func TestDotenvFileModeIs0600AndIsGoneAfterTheRun(t *testing.T) {
	for mode, want := range map[string]string{contract.DotenvFile: "Regular File 600\n", contract.DotenvFIFO: "Fifo File 600\n"} {
		path := filepath.Join(t.TempDir(), ".env")
		run := contract.SecretRun{Dotenv: &contract.SecretDotenv{Path: path, Mode: mode, Content: []byte("A=dummy value\n")}}

		code, stdout, stderr := runWith(t, run, "stat -f '%HT %Lp' '"+path+"'; cat '"+path+"'; cat '"+path+"'")

		assert.Zero(t, code, stderr)
		assert.Equal(t, want+"A=dummy value\nA=dummy value\n", stdout)
		assert.NoFileExists(t, path)
	}
}

func TestExistingDotenvIsNotTouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	require.NoError(t, os.WriteFile(path, []byte("MINE=1\n"), 0o644))
	for _, mode := range []string{contract.DotenvFile, contract.DotenvFIFO} {
		code, stdout, stderr := runWith(t, contract.SecretRun{Dotenv: &contract.SecretDotenv{Path: path, Mode: mode, Content: []byte("A=1\n")}}, "echo ran")

		assert.Equal(t, 1, code)
		assert.Empty(t, stdout)
		assert.Contains(t, stderr, "exists already")
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "MINE=1\n", string(raw))
}
