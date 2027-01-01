package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

const fakeSecurity = `#!/bin/sh
IFS= read -r line
if [ "${#line}" -gt 3500 ]; then
  printf 'security: bad line: %s\n' "$line" | tail -c 200 >&2
  exit 1
fi
eval "set -- $line"
verb=$1; shift
account=; value=
while [ $# -gt 0 ]; do
  case $1 in
    -a) account=$2; shift ;;
    -s|-l) shift ;;
    -w) [ "$verb" = add-generic-password ] && { value=$2; shift; } ;;
  esac
  shift
done
file="$ITEMS/$account"
if [ -f "$ITEMS.fail" ]; then case $verb$account in add*'#2') exit 1 ;; esac; fi
case $verb in
  add-generic-password) printf '%s' "$value" > "$file" ;;
  find-generic-password) [ -f "$file" ] || exit 44; cat "$file"; echo ;;
  delete-generic-password) [ -f "$file" ] || exit 44; rm "$file" ;;
esac
`

func fakeKeychain(t *testing.T) (keychainStore, string) {
	t.Helper()
	dir := t.TempDir()
	items := filepath.Join(dir, "items")
	require.NoError(t, os.MkdirAll(items, 0o700))
	bin := filepath.Join(dir, "security")
	require.NoError(t, os.WriteFile(bin, []byte(strings.ReplaceAll(fakeSecurity, "$ITEMS", items)), 0o700))
	return keychainStore{bin: bin, service: "Clubmate secrets (test)"}, items
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestSetIsUserOnly(t *testing.T) {
	for _, cmd := range []pluginsdk.CommandRun{
		{ID: "secrets.set", Agent: true, Caller: "agt_1"},
		{ID: "secrets.set", Caller: "agt_1"},
		{ID: "secrets.set", Via: "voice"},
		{ID: "secrets.set", Via: "remote"},
	} {
		e := newEnv(t)
		require.ErrorIs(t, e.run(cmd, setArgs("GH_TOKEN", "ghp_abcdefgh1234"), nil), errUserOnly)
		assert.NotContains(t, e.h.stored(), "GH_TOKEN")
	}
}

func TestLongValueRoundTripsAndAFailedSaveKeepsTheOldOne(t *testing.T) {
	store, items := fakeKeychain(t)
	e := newEnvWith(t, store)
	long := strings.Repeat("0123456789abcdef", maxValue/16)
	e.set("SSH_KEY", long)
	assert.Equal(t, long, e.value("SSH_KEY"))
	before := fileNames(t, items)
	require.Greater(t, len(before), 30)

	require.NoError(t, os.WriteFile(items+".fail", nil, 0o600))
	require.Error(t, e.user("secrets.set", setArgs("SSH_KEY", strings.Repeat("z", 9000)), nil))
	assert.Equal(t, long, e.value("SSH_KEY"))
	assert.Equal(t, before, fileNames(t, items))
}

func TestAFileKeepsEachByteAndATextRefusesBinary(t *testing.T) {
	e := newEnv(t)
	put := func(name, v string, more ...map[string]any) error {
		args := map[string]any{"name": name, "valueBytes": []byte(v)}
		for _, m := range more {
			maps.Copy(args, m)
		}
		return e.user("secrets.set", args, nil)
	}
	first := map[string]any{"kind": "file", "allWorkspaces": true}
	require.NoError(t, put("CERT_FILE", "0\x82\xff\x00\n", first))
	require.Equal(t, "0\x82\xff\x00\n", e.value("CERT_FILE"))
	require.NoError(t, put("CERT_FILE", "\xff\xfe\n\n"))
	require.Equal(t, "\xff\xfe\n\n", e.value("CERT_FILE"))

	e.set("TOKEN", "old-value")
	require.ErrorIs(t, put("TOKEN", "new\xff\n"), errNotText)
	require.Equal(t, "old-value", e.value("TOKEN"))
	require.NoError(t, put("TOKEN", "new-value\n"))
	require.Equal(t, "new-value", e.value("TOKEN"))
}
