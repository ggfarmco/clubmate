package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/fifoenv"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const sampleEnv = `# database
DATABASE_URL="postgres://dummy:dummy-password@localhost/db"
PORT=3000

PRIVATE_KEY="-----BEGIN DUMMY-----\nabcdef\n-----END DUMMY-----"
CALLBACK=${HOST}/back
EMPTY=
`

func envRepo(t *testing.T, content string) (repo, path string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "shop")
	require.NoError(t, exec.Command("git", "init", "-q", repo).Run())
	repo, err := filepath.EvalSymlinks(repo)
	require.NoError(t, err)
	path = filepath.Join(repo, ".env")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o640))
	return repo, path
}

func (e *testEnv) importEnv(path string, more map[string]any, lines ...string) (importReply, error) {
	e.t.Helper()
	args := map[string]any{"path": path, "lines": lines}
	for k, v := range more {
		args[k] = v
	}
	var reply importReply
	err := e.user("secrets.import-env", args, &reply)
	return reply, err
}

func (e *testEnv) beginProfile(cwd, profile, dotenv string) (contract.SecretRun, error) {
	e.t.Helper()
	var run contract.SecretRun
	e.world(&world{terminals: []map[string]any{{"id": "ses_1", "caller": "tc_1"}}})
	token := e.token(viaTerminals, map[string]any{"kind": secretsapi.CallerTerminal, "id": "tc_1"})
	in := contract.SecretRunBegin{Token: token, Profile: profile, Dotenv: dotenv, Argv: []string{"npm", "run", "dev"}, Path: "/opt/bin/npm", Cwd: cwd}
	err := e.user("secrets.run-begin", in, &run)
	return run, err
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(raw)
}

func TestImportMakesSecretsAndAProfileAndShowsNoValue(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	repo, path := envRepo(t, sampleEnv)
	e.set("DATABASE_URL", "postgres://another-dummy")
	require.Error(t, e.agent("secrets.import-env", agt1, map[string]any{"path": path, "lines": []string{"PORT"}}, nil))

	reply, err := e.importEnv(path, map[string]any{"noMask": []string{"PORT"}, "gitignore": true}, "DATABASE_URL", "PORT", "PRIVATE_KEY")
	require.NoError(t, err)
	assert.Equal(t, importReply{
		Profile: "dev", Repo: repo, File: ".env",
		Vars:  []ProfileVar{{"DATABASE_URL", "DATABASE_URL_DEV"}, {"PORT", "PORT"}, {"PRIVATE_KEY", "PRIVATE_KEY"}},
		Stays: []stays{{"CALLBACK", whyVariable}, {"EMPTY", whyEmpty}},
	}, reply)
	assert.Equal(t, ".env\n", fileText(t, filepath.Join(repo, ".gitignore")))
	assert.NotContains(t, e.h.stored()+e.tree(), "dummy-password")
	assert.NotContains(t, e.p.droppedNames(), "PORT")

	e.restart()
	worktree := filepath.Join(filepath.Dir(repo), "tree")
	for _, args := range [][]string{{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", worktree}} {
		require.NoError(t, exec.Command("git", append([]string{"-C", repo}, args...)...).Run())
	}
	run, err := e.beginProfile(worktree, "dev", "")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"DATABASE_URL": "postgres://dummy:dummy-password@localhost/db", "PORT": "3000", "PRIVATE_KEY": "-----BEGIN DUMMY-----\nabcdef\n-----END DUMMY-----"}, run.Env)
	assert.Nil(t, run.Dotenv)
	assert.Len(t, run.Mask, 2)
	_, err = e.beginProfile(worktree, "prod", "")
	assert.ErrorContains(t, err, "shop has no profile prod, it has: dev")
	_, err = e.importEnv(path, nil, "CALLBACK")
	require.ErrorContains(t, err, whyVariable)
	require.NoError(t, os.WriteFile(path, []byte("X_1=1\n"), 0o600))
	_, err = e.importEnv(path, nil, "X_1")
	assert.ErrorContains(t, err, "shop has a profile dev. Pick another name")
}

func TestImportKeepsAllOtherBytes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	raw := "\ufeff# top\r\n\r\nexport TOKEN_A='one' # gone with it\r\n  B_KEEP = \xff \r\nKEY=\"a\r\nb\"\r\nLAST_ONE=x"
	_, path := envRepo(t, raw)
	reply, err := e.importEnv(path, nil, "TOKEN_A", "KEY")
	require.NoError(t, err)
	assert.False(t, reply.Deleted)
	assert.Equal(t, "\ufeff# top\r\n\r\n  B_KEEP = \xff \r\nLAST_ONE=x", fileText(t, path))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, entries, 2)
}

func TestImportWritesThroughASymlink(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	repo, real := envRepo(t, "TOKEN_A=one\nTOKEN_B=two\n")
	link := filepath.Join(repo, ".env.local")
	require.NoError(t, os.Symlink(".env", link))
	_, err := e.importEnv(link, nil, "TOKEN_A")
	require.NoError(t, err)
	assert.Equal(t, "TOKEN_B=two\n", fileText(t, real))
	reply, err := e.importEnv(link, map[string]any{"profile": "test"}, "TOKEN_B")
	require.NoError(t, err)
	assert.True(t, reply.Deleted)
	for _, path := range []string{link, real} {
		_, err := os.Lstat(path)
		assert.ErrorIs(t, err, os.ErrNotExist)
	}
}

func TestFailedImportKeepsTheFile(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	repo, path := envRepo(t, sampleEnv)
	values.onSave = func(name string, _ []byte) error {
		if strings.HasPrefix(name, "PRIVATE_KEY@") {
			return assert.AnError
		}
		return nil
	}
	_, err := e.importEnv(path, nil, "PORT", "PRIVATE_KEY")
	require.ErrorContains(t, err, "the Keychain did not save PRIVATE_KEY")
	assert.Equal(t, sampleEnv, fileText(t, path))
	assert.Empty(t, e.p.allProfiles())

	values.onSave = nil
	reply, err := e.importEnv(path, nil, "PORT", "PRIVATE_KEY")
	require.NoError(t, err)
	assert.Equal(t, []ProfileVar{{"PORT", "PORT"}, {"PRIVATE_KEY", "PRIVATE_KEY"}}, reply.Vars)

	require.NoError(t, os.Chmod(repo, 0o500))
	t.Cleanup(func() { _ = os.Chmod(repo, 0o700) })
	left := fileText(t, path)
	_, err = e.importEnv(path, map[string]any{"profile": "test"}, "DATABASE_URL")
	require.ErrorContains(t, err, "no profile was made")
	assert.Equal(t, left, fileText(t, path))
	assert.Len(t, e.p.allProfiles(), 1)
}

func TestImportStopsWhenTheStoreReturnsAnotherValue(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	_, path := envRepo(t, sampleEnv)
	values.onSave = func(name string, v []byte) error {
		if strings.HasPrefix(name, "PORT@") {
			copy(v, encodeValue([]byte("4000")))
		}
		return nil
	}
	_, err := e.importEnv(path, nil, "PORT")
	require.ErrorContains(t, err, "another value for PORT")
	assert.Equal(t, sampleEnv, fileText(t, path))
	assert.Empty(t, e.p.all())
}

func TestImportStopsWhenTheFileChanged(t *testing.T) {
	t.Parallel()
	values := newMemValues()
	e := newEnvWith(t, values)
	_, path := envRepo(t, sampleEnv)
	values.onSave = func(string, []byte) error { return os.WriteFile(path, []byte("PORT=1\n"), 0o600) }
	_, err := e.importEnv(path, nil, "PORT")
	require.ErrorIs(t, err, errFileChanged)
	assert.Equal(t, "PORT=1\n", fileText(t, path))
	assert.Empty(t, e.p.allProfiles())
}

func TestAProfileAsksWithOneCard(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := e.agents(agt1, agt2)
	repo, path := envRepo(t, sampleEnv)
	_, err := e.importEnv(path, nil, "DATABASE_URL", "PORT")
	require.NoError(t, err)
	e.setup = func(p *plugin) { p.askWait = 0 }
	e.restart()
	var dotenv string
	begin := func(session string) error {
		in := contract.SecretRunBegin{Token: e.sessionToken(session), Profile: "dev", Dotenv: dotenv, Argv: []string{"npm", "run", "dev"}, Path: "/opt/bin/npm", Cwd: repo}
		return e.run(pluginsdk.CommandRun{ID: "secrets.run-begin"}, in, nil)
	}
	require.ErrorIs(t, begin(agt1), errAsked)
	asked := e.waitAsks(f, 1)
	assert.Equal(t, "shop · dev", asked.Title)
	assert.True(t, strings.HasPrefix(asked.Text, "shop · dev, 2 values → npm run dev\n"), asked.Text)
	assert.Contains(t, asked.Text, "Values: DATABASE_URL, PORT")
	e.restart()
	e.answer(asked, secretsapi.AnswerSession)
	require.NoError(t, begin(agt1))
	assert.Equal(t, whySession, e.uses("PORT")[0].Why)

	require.ErrorIs(t, begin(agt2), errAsked)
	e.answer(f.asked()[len(f.asked())-1], secretsapi.AnswerDeny)
	require.ErrorIs(t, begin(agt2), errDenied)
	assert.Equal(t, decisionDenied, e.uses("PORT")[0].Decision)

	require.ErrorIs(t, begin(agt2), errAsked)
	e.answer(f.asked()[len(f.asked())-1], secretsapi.AnswerOnce)
	require.NoError(t, begin(agt2))
	dotenv = contract.DotenvFile
	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, begin(agt2), errAsked)
	assert.Contains(t, f.asked()[len(f.asked())-1].Text, "Any program on this Mac, also the agent, can read .env while it runs.")
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "PORT"}, nil))
	assert.Empty(t, e.p.openAsks())
}

func TestLeftoversAreRemovedAtStartButAUserFileIsNot(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	repo, path := envRepo(t, "TOKEN_A=dummy-one\n")
	_, err := e.importEnv(path, nil, "TOKEN_A")
	require.NoError(t, err)
	made := func(mode string, make func() fifoenv.ID) (contract.SecretRun, *os.File) {
		run, err := e.beginProfile(repo, "dev", mode)
		require.NoError(t, err)
		assert.Equal(t, contract.SecretDotenv{Path: path, Mode: mode, Content: []byte("TOKEN_A=dummy-one\n")}, *run.Dotenv)
		require.NoError(t, os.Mkdir(run.Dir, 0o700))
		lock, err := os.OpenFile(filepath.Join(run.Dir, contract.SecretRunLock), os.O_CREATE|os.O_EXCL|os.O_RDWR|syscall.O_EXLOCK, 0o600)
		require.NoError(t, err)
		if id := make(); id.Ino != 0 {
			token := e.token(viaTerminals, map[string]any{"kind": secretsapi.CallerTerminal, "id": "tc_1"})
			require.NoError(t, e.user("secrets.run-dotenv", contract.SecretRunDotenv{Token: token, Run: run.Run, Dev: id.Dev, Ino: id.Ino}, nil))
		}
		return run, lock
	}
	write := func(text string) func() fifoenv.ID {
		return func() fifoenv.ID {
			require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
			id, err := fifoenv.Identify(path)
			require.NoError(t, err)
			return id
		}
	}
	gone := func() {
		testutil.Eventually(t, func() bool { return !strings.Contains(e.h.stored(), leftoverPrefix) }, 5*time.Second)
	}

	_, lock := made(contract.DotenvFIFO, func() fifoenv.ID {
		id, err := fifoenv.Make(path)
		require.NoError(t, err)
		return id
	})
	e.restart()
	_, err = e.beginProfile(repo, "dev", contract.DotenvFIFO)
	require.ErrorContains(t, err, "exists already")
	require.NoError(t, lock.Close())
	e.restart()
	gone()
	assert.NoFileExists(t, path)

	_, lock = made(contract.DotenvFile, write("TOKEN_A=dummy-one\n"))
	require.NoError(t, lock.Close())
	e.restart()
	gone()
	assert.NoFileExists(t, path)

	_, lock = made(contract.DotenvFile, write("TOKEN_A=dummy-one\n"))
	mine := filepath.Join(repo, "mine")
	require.NoError(t, os.WriteFile(mine, []byte("MINE=1\n"), 0o600))
	require.NoError(t, os.Rename(mine, path))
	require.NoError(t, lock.Close())
	e.restart()
	gone()
	assert.Equal(t, "MINE=1\n", fileText(t, path))
}

func TestAReaderOutsideTheRunIsALeak(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	repo, path := envRepo(t, "TOKEN_A=dummy-one\n")
	_, err := e.importEnv(path, nil, "TOKEN_A")
	require.NoError(t, err)
	run, err := e.beginProfile(repo, "dev", contract.DotenvFIFO)
	require.NoError(t, err)
	token := e.token(viaTerminals, map[string]any{"kind": secretsapi.CallerTerminal, "id": "tc_1"})
	require.NoError(t, e.user("secrets.run-dotenv", contract.SecretRunDotenv{Token: token, Run: run.Run, Leak: true, Reader: "cat (process 7)"}, nil))
	assert.Equal(t, []string{modeLeak, "seen by cat (process 7) in the .env of a run"}, []string{e.uses("TOKEN_A")[0].Mode, e.uses("TOKEN_A")[0].Target})
	testutil.Eventually(t, func() bool { return len(e.h.noted()) == 1 }, 5*time.Second)
	assert.Contains(t, e.h.noted()[0]["message"], "cat (process 7) read the .env of shop · dev")
	assert.Error(t, e.user("secrets.run-dotenv", contract.SecretRunDotenv{Token: token, Run: "run_other", Leak: true}, nil))
}

func TestAnImportNeverTakesTheSettingsOfAStoredSecret(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, path := envRepo(t, "A_ONE=dummy-one-value\nB_TWO=dummy-two-value\nC_THREE=dummy-three\n")
	e.set("A_ONE", "dummy-one-value", map[string]any{"policy": policyAuto})
	e.set("B_TWO", "dummy-two-value", map[string]any{"noMask": true, "policy": policyEach})
	e.set("C_THREE", "dummy-three", map[string]any{"policy": policyEach})
	reply, err := e.importEnv(path, map[string]any{"policy": policyEach}, "A_ONE", "B_TWO", "C_THREE")
	require.NoError(t, err)
	assert.Equal(t, []ProfileVar{{"A_ONE", "A_ONE_DEV"}, {"B_TWO", "B_TWO_DEV"}, {"C_THREE", "C_THREE"}}, reply.Vars)
	assert.Equal(t, policyEach, e.p.secrets["A_ONE_DEV"].Policy)
	assert.False(t, e.p.secrets["B_TWO_DEV"].NoMask)
}

func TestAHookAnswersForAProfileWithTwoEqualStoredNames(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	repo, path := envRepo(t, "A_ONE=1\nB_TWO=2\n")
	_, err := e.importEnv(path, nil, "A_ONE", "B_TWO")
	require.NoError(t, err)
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "A_ONE", "env": "B_TWO"}, nil))
	e.hook(`{"decision":"deny"}`)
	_, err = e.beginProfile(repo, "dev", "")
	require.ErrorIs(t, err, errHookDenied)
}
