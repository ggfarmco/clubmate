package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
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

func TestSetStoresMetadataAndValueApart(t *testing.T) {
	const value = "ghp_abcdefgh1234"
	e := newEnvWith(t, fileStore{dir: t.TempDir()})
	e.set("GH_TOKEN", value)

	var raw json.RawMessage
	require.NoError(t, e.agent("secrets.list", "agt_1", map[string]any{}, &raw))
	var list []map[string]any
	require.NoError(t, json.Unmarshal(raw, &list))
	require.Len(t, list, 1)
	assert.Equal(t, "GH_TOKEN", list[0]["name"])
	assert.Equal(t, "env", list[0]["kind"])
	assert.Equal(t, "session", list[0]["policy"])
	assert.Equal(t, false, list[0]["short"])
	assert.NotContains(t, string(raw), value)
	assert.NotContains(t, e.h.stored(), value)

	e.restart()
	assert.Equal(t, value, e.value("GH_TOKEN"))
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

func TestSetRefusesBadArgsBeforeWriting(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
	}{
		{"name", setArgs("gh-token", "ghp_abcdefgh1234")},
		{"empty scope list", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"allWorkspaces": false, "scope": []string{}})},
		{"no scope", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"allWorkspaces": false})},
		{"unknown workspace", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"allWorkspaces": false, "scope": []string{"ws_9"}})},
		{"no value", setArgs("GH_TOKEN", "")},
		{"too long", setArgs("GH_TOKEN", strings.Repeat("a", maxValue+1))},
		{"env of the system", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"env": "PATH"})},
		{"policy", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"policy": "never"})},
		{"kind of a later task", setArgs("GH_TOKEN", "ghp_abcdefgh1234", map[string]any{"kind": "nothing"})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values := newMemValues()
			e := newEnvWith(t, values)
			require.Error(t, e.user("secrets.set", tt.args, nil))
			assert.Empty(t, e.h.keys())
			assert.Empty(t, values.names())
		})
	}
}

func TestErrorsNeverHoldTheValue(t *testing.T) {
	const value = "ghp_abcdefgh1234"
	values := newMemValues()
	values.onSave = func(_ string, v []byte) error { return fmt.Errorf("cannot store %q", v) }
	e := newEnvWith(t, values)
	err := e.user("secrets.set", setArgs("GH_TOKEN", value), nil)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), value)
	assert.NotContains(t, err.Error(), encodeValue([]byte(value))[:8])

	store, _ := fakeKeychain(t)
	err = store.save(t.Context(), "X@1#1", []byte(strings.Repeat("QUJD", 1000)))
	require.EqualError(t, err, "the Keychain did not save the value (exit 1)")
}

func TestDeleteRemovesBoth(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.set("GH_TOKEN", "ghp_abcdefgh1234")
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "GH_TOKEN"}, nil))
	assert.Empty(t, e.h.keys())
	assert.Empty(t, values.names())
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

func TestACrashBetweenThePartsLeavesNoItem(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.set("KEY", "the first value")
	kept := values.names()

	var parts []string
	values.onSave = func(name string, _ []byte) error {
		if parts = append(parts, name); len(parts) == 2 {
			panic("crash")
		}
		return nil
	}
	func() {
		defer func() { _ = recover() }()
		_ = e.user("secrets.set", setArgs("KEY", strings.Repeat("a", 5000)), nil)
	}()
	values.onSave = nil
	require.Equal(t, []string{"KEY@2#1", "KEY@2#2"}, parts)

	e.restart()
	testutil.Eventually(t, func() bool {
		keys, err := e.h.StorageList(t.Context(), "pending/")
		return err == nil && len(keys) == 0
	}, 5*time.Second)
	assert.Equal(t, kept, values.names())
	assert.Equal(t, "the first value", e.value("KEY"))
}

func TestEditKeepsTheValueAndReplaceChangesIt(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.set("GH_TOKEN", "ghp_abcdefgh1234")
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "note": "for CI", "scope": []string{testWorkspace}}, nil))
	s, _, err := e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, "for CI", s.Note)
	assert.Equal(t, []string{testWorkspace}, s.Scope)
	assert.Equal(t, "ghp_abcdefgh1234", e.value("GH_TOKEN"))

	require.NoError(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "value": "short"}, nil))
	s, _, err = e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	assert.True(t, s.Short)
	assert.Equal(t, "for CI", s.Note)
	assert.Equal(t, "short", e.value("GH_TOKEN"))
	assert.Len(t, values.names(), 1)

	require.Error(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "kind": "reference"}, nil))
}

func TestReferenceHoldsAMacOSNameAndNoValue(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	args := map[string]any{"name": "RELEASE_CERT", "kind": "reference", "target": "Developer ID Application: Example", "allWorkspaces": true}
	require.NoError(t, e.user("secrets.set", args, nil))
	assert.Empty(t, values.names())
	args["value"] = "x"
	require.Error(t, e.user("secrets.set", args, nil))
}

func TestListHidesOtherWorkspacesFromAnAgent(t *testing.T) {
	e := newEnv(t)
	e.set("HERE", "value-value-1")
	e.set("THERE", "value-value-2", map[string]any{"allWorkspaces": false, "scope": []string{"ws_2"}})
	var list []map[string]any
	require.NoError(t, e.agent("secrets.list", "agt_1", map[string]any{}, &list))
	require.Len(t, list, 1)
	assert.Equal(t, "HERE", list[0]["name"])
	require.NoError(t, e.user("secrets.list", map[string]any{}, &list))
	assert.Len(t, list, 2)
}

func TestChangedSaysHowManyValuesCanBeMasked(t *testing.T) {
	e := newEnv(t)
	e.set("LONG", "value-value-1")
	e.set("SHORT", "abc")
	e.set("OPEN", "http://localhost:3000", map[string]any{"noMask": true})
	all := slices.DeleteFunc(e.h.topics("secrets.changed"), secretsapi.ForHooks)
	require.NotEmpty(t, all)
	assert.JSONEq(t, `{"values":1}`, string(all[len(all)-1]))
}

func TestTheStoreFollowsTheBuild(t *testing.T) {
	tests := []struct {
		name, flavor, test, file string
		want                     valueStore
	}{
		{name: "release", flavor: "release", want: keychainStore{bin: securityBin, service: "Clubmate secrets"}},
		{name: "dev", flavor: "dev", want: keychainStore{bin: securityBin, service: "Clubmate secrets (dev)"}},
		{name: "no flavor", want: noStore{err: errNoStore}},
		{name: "test app", flavor: "dev", test: "1", want: fileStore{dir: "/state/values"}},
		{name: "go test", flavor: "release", file: "1", want: fileStore{dir: "/state/values"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLUBMATE_FLAVOR", tt.flavor)
			t.Setenv("CLUBMATE_TEST_MODE", tt.test)
			t.Setenv("CLUBMATE_TEST_SECRETS_FILE", tt.file)
			t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", "/state")
			assert.Equal(t, tt.want, newValueStore())
		})
	}
}
