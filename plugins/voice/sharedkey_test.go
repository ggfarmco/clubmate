package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/keychain"
	"clubmate/plugins/internal/secretsapi"
)

type fakeSecrets struct {
	h   *fakeHost
	key string
	off bool
}

func newSharedKeyVoice(t *testing.T) (*voice, *fakeSecrets, keychain.Store) {
	t.Helper()
	v, h, _ := newTestVoice(t)
	old := fileKeyStore(filepath.Join(t.TempDir(), keyFileName))
	v.keys = &sharedKeys{h: h, old: old, now: v.now}
	s := &fakeSecrets{h: h}
	on := func(id string, fn func(in secretsapi.VoiceSave) any) {
		h.commands[id] = func(raw json.RawMessage) (any, error) {
			if s.off {
				return nil, errors.New("unknown command")
			}
			var in secretsapi.VoiceSave
			require.NoError(t, json.Unmarshal(raw, &in))
			assert.Equal(t, secretsapi.VoiceKey, in.Name)
			return fn(in), nil
		}
	}
	on("secrets.fetch", func(secretsapi.VoiceSave) any { return secretsapi.Fetched{Value: s.key, Stored: s.key != ""} })
	on("secrets.set", func(in secretsapi.VoiceSave) any { s.key = in.Value; return nil })
	on("secrets.delete", func(secretsapi.VoiceSave) any { s.key = ""; return nil })
	return v, s, old
}

func loadedKey(t *testing.T, v *voice) string {
	t.Helper()
	_, key, err := v.loadSettings(t.Context())
	require.NoError(t, err)
	return key
}

func TestVoiceReadsTheKeyOnceAndCachesIt(t *testing.T) {
	v, s, _ := newSharedKeyVoice(t)
	s.key = testKey

	for range 12 {
		assert.Equal(t, testKey, loadedKey(t, v))
	}
	assert.Len(t, s.h.calls("secrets.fetch"), 1)

	pickScribe(t, v)
	s.key = "sk_test_new_value"
	v.secretsChanged()

	assert.Equal(t, "sk_test_new_value", loadedKey(t, v))
	assert.Equal(t, "sk_test_new_value", v.applied.key)
	assert.Len(t, s.h.calls("secrets.fetch"), 2)
}

func TestSavingInVoiceUpdatesTheStore(t *testing.T) {
	v, s, old := newSharedKeyVoice(t)

	setKey(t, v, testKey)

	assert.Equal(t, testKey, s.key)
	kept, err := old.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, testKey, kept)

	setKey(t, v, "")
	assert.Empty(t, s.key)
	assert.Empty(t, loadedKey(t, v))
}

func TestVoiceFallsBackWhenSecretsIsOff(t *testing.T) {
	v, s, old := newSharedKeyVoice(t)
	s.key, s.off = "sk_test_stale_value", true
	require.NoError(t, old.Save(t.Context(), "sk_test_old_value"))
	assert.Equal(t, "sk_test_old_value", loadedKey(t, v))

	setKey(t, v, testKey)
	assert.Equal(t, testKey, loadedKey(t, v))

	s.off = false
	v.secretsChanged()
	assert.Equal(t, testKey, s.key)
	assert.Equal(t, testKey, loadedKey(t, v))
}
