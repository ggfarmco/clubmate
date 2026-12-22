package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
	"clubmate/plugins/secrets/sign"
)

const (
	dummyPhrase  = "test test test test test test test test test test test junk"
	dummyAddress = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
	dummyKey     = "ac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
)

func (e *testEnv) addKey(name string, more map[string]any) {
	e.t.Helper()
	args := map[string]any{"name": name, "kind": kindSigner, "allWorkspaces": true}
	for k, v := range more {
		args[k] = v
	}
	require.NoError(e.t, e.user("secrets.set", args, nil))
}

func TestSignerIsNeverInEnvFileFetchOrMaskValues(t *testing.T) {
	keys := newMemValues()
	e := &testEnv{t: t, h: newFakeHost(), values: newMemValues(), dir: t.TempDir(), setup: func(p *plugin) { p.keys = keys }}
	e.start()
	e.addKey("HL_BOT", map[string]any{"from": "hex", "value": dummyKey})
	assert.Empty(t, e.values.(*memValues).names())
	assert.Len(t, keys.names(), 1)

	_, err := e.beginIn("/tmp", []string{"HL_BOT"}, "gh")
	assert.ErrorContains(t, err, "it signs with secrets_sign")
	s, _, err := e.p.secret(t.Context(), "HL_BOT")
	require.NoError(t, err)
	_, err = e.p.valueOf(t.Context(), s)
	assert.ErrorIs(t, err, errSignerValue)
	var masks secretsapi.MaskValues
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.mask-values", Via: viaAgents}, nil, &masks))
	assert.Empty(t, masks.Values)
	assert.False(t, masks.Partly)

	var list []map[string]any
	require.NoError(t, e.agent("secrets.list", "agt_1", nil, &list))
	assert.Equal(t, []any{"HL_BOT", "signer", sign.Secp256k1, dummyAddress}, []any{list[0]["name"], list[0]["kind"], list[0]["algorithm"], list[0]["address"]})
	raw, err := json.Marshal(list)
	require.NoError(t, err)
	assert.NotContains(t, string(raw)+e.h.stored(), dummyKey)

	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "HL_BOT"}, nil))
	assert.Empty(t, keys.names())
}

func TestMnemonicIsNotStored(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.addKey("HL_BOT", map[string]any{"from": "phrase", "value": dummyPhrase})
	s, _, err := e.p.secret(t.Context(), "HL_BOT")
	require.NoError(t, err)
	assert.Equal(t, dummyAddress, s.Address)
	raw, err := e.p.readValue(t.Context(), s)
	require.NoError(t, err)
	assert.Equal(t, "secp256k1:"+dummyKey, string(raw))
	assert.NotContains(t, e.h.stored(), "junk")

	err = e.user("secrets.set", map[string]any{"name": "OTHER", "kind": kindSigner, "allWorkspaces": true, "from": "phrase", "value": dummyPhrase + " junk"}, nil)
	assert.EqualError(t, err, "phrase: a recovery phrase has 12, 15, 18, 21 or 24 words")
	assert.Len(t, values.names(), 1)
}

func TestAReplacedKeyIsRefused(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.addKey("HL_BOT", nil)
	s, _, err := e.p.secret(t.Context(), "HL_BOT")
	require.NoError(t, err)
	_, err = e.p.signingKey(t.Context(), s)
	require.NoError(t, err)

	other, err := sign.Generate(sign.Secp256k1)
	require.NoError(t, err)
	require.NoError(t, values.save(t.Context(), values.names()[0], []byte(encodeValue(sign.Marshal(other)))))
	_, err = e.p.signingKey(t.Context(), s)
	assert.ErrorIs(t, err, errOtherKey)

	assert.ErrorIs(t, e.user("secrets.set", map[string]any{"name": "HL_BOT", "from": "hex", "value": dummyKey}, nil), errSignerFixed)
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "HL_BOT", "note": "the bot"}, nil))
}

func TestAnUnsignedBuildTakesNoKey(t *testing.T) {
	e := &testEnv{t: t, h: newFakeHost(), values: newMemValues(), dir: t.TempDir(), setup: func(p *plugin) { p.keys = noStore{err: errUnsigned} }}
	e.start()
	err := e.user("secrets.set", map[string]any{"name": "HL_BOT", "kind": kindSigner, "allWorkspaces": true}, nil)
	assert.ErrorIs(t, err, errUnsigned)
	var list []map[string]any
	require.NoError(t, e.user("secrets.list", nil, &list))
	assert.Empty(t, list)
}

func TestAnUnsignedBuildLeavesTheDeletedKeyForASignedOne(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	e.addKey("HL_BOT", nil)
	e.setup = func(p *plugin) { p.keys = noStore{err: errUnsigned} }
	e.restart()
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "HL_BOT"}, nil))
	assert.Len(t, values.names(), 1)
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "HL_BOT", "kind": kindEnv, "value": "dummy-value-1", "allWorkspaces": true}, nil))
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "HL_BOT"}, nil))
	assert.Len(t, values.names(), 1, "only the signing key waits")

	e.setup = nil
	e.restart()
	testutil.Eventually(t, func() bool { return len(values.names()) == 0 }, 5*time.Second)
}

func TestExportIsRefusedForAgentsAndThePhone(t *testing.T) {
	e := newEnv(t)
	e.addKey("HL_BOT", map[string]any{"from": "hex", "value": dummyKey})
	path := filepath.Join(t.TempDir(), "bot.key")
	args := map[string]any{"name": "HL_BOT", "path": path}
	for _, cmd := range []pluginsdk.CommandRun{{Agent: true, Caller: "agt_1"}, {Caller: "agt_1"}, {Via: "remote"}, {Via: "voice"}} {
		cmd.ID = "secrets.export-key"
		assert.ErrorIs(t, e.run(cmd, args, nil), errUserOnly)
	}

	var asked []map[string]any
	answer := errors.New("denied by user")
	e.h.approve = func(params map[string]any) error {
		asked = append(asked, params)
		return answer
	}
	assert.ErrorContains(t, e.user("secrets.export-key", args, nil), "denied by user")
	assert.NoFileExists(t, path)
	require.Len(t, asked, 1)
	assert.Equal(t, "Write the private key of HL_BOT to a file", asked[0]["title"])

	answer = nil
	var reply map[string]any
	require.NoError(t, e.user("secrets.export-key", args, &reply))
	assert.Equal(t, map[string]any{"path": path}, reply)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "0x"+dummyKey+"\n", string(raw))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode())
	assert.ErrorIs(t, e.user("secrets.export-key", args, nil), errFileExists)
	assert.Equal(t, decisionExported, e.records(nil)[0].Decision)
}

func TestSheetMakesAndImportsAKey(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.ui(actAdd, "add", nil))
	require.NoError(t, e.ui(actKind, "kind", kindSigner))
	require.NoError(t, e.ui(actKeyMode, e.sheet()+"/key", keyImport))
	assert.NotContains(t, e.tree(), "RSA")
	require.NoError(t, e.ui(actKeyFrom, "from", fromPEM))
	require.NoError(t, e.ui(actKeyAlg, "algorithm", sign.RSA))
	require.NoError(t, e.ui(actKeyFrom, "from", fromPhrase))
	assert.Contains(t, e.tree(), "m/44'/60'/0'/0/0")
	assert.NotContains(t, e.tree(), "P-256")
	form := map[string]any{"name": "sol-bot", "works": "all", "phrase": "test junk", "keyPath": "m/44'/60'/0'/0/0"}
	require.NoError(t, e.ui(actKeyAlg, "algorithm", sign.Ed25519))
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	assert.Contains(t, e.tree(), "A recovery phrase has 12, 15, 18, 21 or 24 words.")
	form["phrase"] = dummyPhrase
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	assert.Contains(t, e.tree(), "Ed25519 needs ' after each number")

	form["keyPath"] = "m/44'/501'/0'/0'"
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	testutil.Eventually(t, func() bool { return strings.HasPrefix(e.sheet(), "secret/edit/") }, 5*time.Second)
	e.node()
	s, _, err := e.p.secret(t.Context(), "SOL_BOT")
	require.NoError(t, err)
	e.shows(s.Address)
	assert.NotContains(t, e.tree(), "junk")

	path := filepath.Join(t.TempDir(), "sol.key")
	require.NoError(t, e.ui(actKeyOpen, e.sheet()+"/export", nil))
	require.NoError(t, e.ui(actKeyWrite, e.sheet()+"/export/form", map[string]any{"keyPath": path}))
	e.shows("The key of SOL_BOT is in sol.key.")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	back, err := sign.ImportPEM(sign.Ed25519, string(raw))
	require.NoError(t, err)
	address, err := back.Address(sign.AddressSolana)
	require.NoError(t, err)
	assert.Equal(t, s.Address, address)
}
