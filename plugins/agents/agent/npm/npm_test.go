package npm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeNpm(t *testing.T, pkg Package) string {
	t.Helper()
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	script := `#!/bin/sh
echo run >> "` + calls + `"
dir="$3/node_modules/` + pkg.Name + `"
mkdir -p "$dir"
printf '{"version":"` + pkg.Version + `","bin":{"` + pkg.Bin + `":"dist/index.js"}}' > "$dir/package.json"
exit "${FAKE_NPM_EXIT:-0}"
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "npm"), []byte(script), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func npmRuns(t *testing.T, calls string) int {
	t.Helper()
	runs, err := os.ReadFile(calls)
	require.NoError(t, err)
	return strings.Count(string(runs), "run")
}

func TestInstallRetriesAfterInterruptedNpm(t *testing.T) {
	pkg := Package{Name: "@agentclientprotocol/claude-agent-acp", Version: "0.108.0", Bin: "claude-agent-acp", Label: "Claude"}
	calls := fakeNpm(t, pkg)
	prefix := filepath.Join(t.TempDir(), "claude-acp")
	var notes []bool
	note := func(on bool) { notes = append(notes, on) }

	t.Setenv("FAKE_NPM_EXIT", "1")
	_, err := Install(context.Background(), prefix, pkg, os.Environ(), note)
	require.Error(t, err)

	t.Setenv("FAKE_NPM_EXIT", "0")
	got, err := Install(context.Background(), prefix, pkg, os.Environ(), note)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(prefix, "node_modules", filepath.FromSlash(pkg.Name), "dist", "index.js"), got)

	_, err = Install(context.Background(), prefix, pkg, os.Environ(), note)
	require.NoError(t, err)
	assert.Equal(t, 2, npmRuns(t, calls))
	assert.Equal(t, []bool{true, false, true, false}, notes)
}

func TestInstallAgainWhenAnOverrideChanges(t *testing.T) {
	pkg := Package{Name: "@agentclientprotocol/claude-agent-acp", Version: "0.119.0", Bin: "claude-agent-acp", Label: "Claude"}
	calls := fakeNpm(t, pkg)
	prefix := filepath.Join(t.TempDir(), "claude-acp")
	install := func() {
		_, err := Install(context.Background(), prefix, pkg, os.Environ(), func(bool) {})
		require.NoError(t, err)
	}
	install()

	pkg.Overrides = map[string]string{"@anthropic-ai/claude-agent-sdk": "0.3.354"}
	assert.False(t, Installed(prefix, pkg))
	install()
	install()

	assert.Equal(t, 2, npmRuns(t, calls))
	root, err := os.ReadFile(filepath.Join(prefix, "package.json"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"overrides":{"@anthropic-ai/claude-agent-sdk":"0.3.354"}}`, string(root))
}
