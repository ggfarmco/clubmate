package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func (e *testEnv) readSheet(path string) string {
	e.t.Helper()
	require.NoError(e.t, e.ui(actImportEnv, "importEnv", nil))
	id := e.sheet()
	testutil.Eventually(e.t, func() bool {
		e.p.view.mu.Lock()
		defer e.p.view.mu.Unlock()
		return e.p.view.sheet.imp.looked
	}, 5*time.Second)
	require.NoError(e.t, e.ui(actReadEnv, id, map[string]any{fieldEnvFile: otherFile, fieldEnvPath: path}))
	return id
}

func TestImportSheetFindsFilesAndImportsTheTickedLines(t *testing.T) {
	e := newEnv(t)
	repo, path := envRepo(t, sampleEnv)
	for _, name := range []string{".env.example", "node_modules/.env", "web/.env.local"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte("A_B=1\n"), 0o600))
	}
	e.h.mu.Lock()
	e.h.spaces = []pluginsdk.Workspace{{ID: testWorkspace, Name: "shop", Folders: []contract.Folder{{Path: repo}}}}
	e.h.mu.Unlock()
	e.set("PORT", "8080")
	id := e.readSheet("/no/such/.env")
	e.shows("No file at /no/such/.env.")
	e.shows("Found in your workspaces: 2 files.")
	assert.Contains(t, e.tree(), `"shop/web/.env.local"`)

	require.NoError(t, e.ui(actReadEnv, id, map[string]any{fieldEnvFile: path}))
	e.shows("Import shop/.env")
	e.shows("plain setting · name taken, saved as PORT_DEV")
	e.shows("has a variable, stays in the file")
	e.shows("empty, stays in the file")
	e.node()
	require.NoError(t, e.ui(actTickEnv, linePrefix+"0", false))
	e.shows(`"stays in the file"`)

	save := func(values map[string]any) { require.NoError(t, e.ui(actSaveEnv, id, values)) }
	save(map[string]any{linePrefix + "1": false, linePrefix + "2": false})
	e.shows("Tick at least one line.")
	save(map[string]any{linePrefix + "1": true, linePrefix + "2": true, fieldProfile: "no space"})
	e.shows("Use letters, digits, - and _")
	require.NoError(t, os.WriteFile(path, []byte(sampleEnv+"MORE=1\n"), 0o600))
	save(map[string]any{fieldProfile: "dev"})
	e.shows("The file changed since it was read.")
	e.shows(`"MORE"`)
	assert.Empty(t, e.p.allProfiles())
	save(map[string]any{linePrefix + strconv.Itoa(5): false})
	e.shows("shop · dev is ready with 2 values. 4 lines left in the file.")
	e.shows("2 values · served as .env")
	assert.Equal(t, []ProfileVar{{"PORT", "PORT_DEV"}, {"PRIVATE_KEY", "PRIVATE_KEY"}}, e.p.allProfiles()[0].Vars)
	assert.True(t, e.p.secrets["PORT_DEV"].NoMask)
	assert.False(t, e.p.secrets["PRIVATE_KEY"].NoMask)
	for _, value := range []string{"dummy-password", "BEGIN DUMMY", "3000"} {
		assert.NotContains(t, e.tree(), value)
	}

	require.NoError(t, e.ui(actOpenProfile, "profiles", e.p.allProfiles()[0].key()))
	e.shows("PORT → PORT_DEV")
	e.node()
	require.NoError(t, e.ui(actDeleteProfile, e.sheet()+"/delete", nil))
	assert.Empty(t, e.p.allProfiles())
	assert.NotContains(t, e.tree(), ".env profiles")
}

func TestDeleteIsNotOfferedWhileAVariableStays(t *testing.T) {
	e := newEnv(t)
	repo, path := envRepo(t, "A_ONE=1\nB_TWO=$A_ONE\n")
	require.NoError(t, exec.Command("sh", "-c", "echo .env > '"+repo+"/.gitignore'").Run())
	e.readSheet(path)
	e.shows(`"Take the lines out of .env"`)
	assert.NotContains(t, e.tree(), "to .gitignore")

	require.NoError(t, os.WriteFile(path, []byte("A_ONE=1\n"), 0o600))
	e.readSheet(path)
	e.shows("Take the lines out of .env; delete it when empty")
}

func TestPlainSettingsComeWithMaskOff(t *testing.T) {
	t.Parallel()
	for line, plain := range map[string]bool{
		"PORT=3000": true, "DEBUG=true": true, "NODE_ENV=development": true, "API_URL=https://api.example.com/v1": true,
		"DB=postgres://u:p@h/db": false, "HOOK=https://hooks.example.com/services/T0000000000000000000": false, "URL=https://x.example/?token=1": false,
		"ACCOUNT=123456789012": false, "PIN=1234": false, "NAME=something": false,
	} {
		assert.Equal(t, plain, parseDotenv([]byte(line))[0].plain(), line)
	}
}
