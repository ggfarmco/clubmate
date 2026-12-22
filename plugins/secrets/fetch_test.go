package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const oldVoiceKey = "sk_dummy_voice_key"

func newReleaseEnv(t *testing.T, values *memValues) (*testEnv, *memValues) {
	t.Helper()
	old := newMemValues()
	old.items[voiceOldItem] = []byte(oldVoiceKey)
	e := &testEnv{t: t, h: newFakeHost(), values: values, dir: t.TempDir(), setup: func(p *plugin) { p.voice.release, p.voice.old = true, old }}
	e.start()
	return e, old
}

func (e *testEnv) voice(id string, args, out any) error {
	e.t.Helper()
	return e.run(pluginsdk.CommandRun{ID: id, Via: viaVoice}, args, out)
}

func (e *testEnv) fetch() (secretsapi.Fetched, error) {
	e.t.Helper()
	var out secretsapi.Fetched
	err := e.voice("secrets.fetch", secretsapi.FetchArgs{Name: secretsapi.VoiceKey}, &out)
	return out, err
}

func TestMigrationCopiesAndKeepsTheOldItem(t *testing.T) {
	e, old := newReleaseEnv(t, newMemValues())

	got, err := e.fetch()

	require.NoError(t, err)
	assert.Equal(t, secretsapi.Fetched{Value: oldVoiceKey, Stored: true}, got)
	assert.Equal(t, []string{voiceOldItem}, old.names())

	require.NoError(t, e.user("secrets.delete", nameArgs{Name: secretsapi.VoiceKey}, nil))
	e.restart()
	got, err = e.fetch()
	require.NoError(t, err)
	assert.False(t, got.Stored)
}

func TestMigrationIsNotMarkedDoneWhenTheCopyFails(t *testing.T) {
	values := newMemValues()
	values.onSave = func(string, []byte) error { return errors.New("locked") }
	e, _ := newReleaseEnv(t, values)

	_, err := e.fetch()
	require.Error(t, err)
	assert.NotContains(t, e.h.keys(), voiceDone)

	values.mu.Lock()
	values.onSave = nil
	values.mu.Unlock()
	got, err := e.fetch()
	require.NoError(t, err)
	assert.Equal(t, oldVoiceKey, got.Value)
}

func TestMigrationRunsOnlyInRelease(t *testing.T) {
	e := newEnv(t)
	e.p.voice.old = &memValues{items: map[string][]byte{voiceOldItem: []byte(oldVoiceKey)}}

	got, err := e.fetch()

	require.NoError(t, err)
	assert.False(t, got.Stored)
	require.ErrorIs(t, e.voice("secrets.set", setInput{Name: secretsapi.VoiceKey, Value: new("sk_dummy_other")}, nil), errUserOnly)
}

func TestFetchOnlyFromVoice(t *testing.T) {
	e := newEnv(t)
	e.set(secretsapi.VoiceKey, "sk_dummy_1")
	e.set("GH_TOKEN", "ghp_dummy_1")
	args := secretsapi.FetchArgs{Name: secretsapi.VoiceKey}

	require.ErrorIs(t, e.user("secrets.fetch", args, nil), errPluginOnly)
	require.ErrorIs(t, e.agent("secrets.fetch", "agt_1", args, nil), errPluginOnly)
	require.ErrorIs(t, e.run(pluginsdk.CommandRun{ID: "secrets.fetch", Via: viaAgents}, args, nil), errPluginOnly)
	require.ErrorIs(t, e.voice("secrets.fetch", secretsapi.FetchArgs{Name: "GH_TOKEN"}, nil), errVoiceName)

	got, err := e.fetch()
	require.NoError(t, err)
	assert.Equal(t, "sk_dummy_1", got.Value)
	last := e.records(nil)[0]
	assert.Equal(t, Record{Caller: callerVoice, Secret: secretsapi.VoiceKey, Mode: modeFetch, Decision: decisionAllowed}, withoutID(last))
}

func TestSavingInVoiceUpdatesTheStore(t *testing.T) {
	e, _ := newReleaseEnv(t, newMemValues())
	require.NoError(t, e.user("secrets.set", map[string]any{"name": secretsapi.VoiceKey, "kind": "env", "value": "sk_dummy_1", "scope": []string{testWorkspace}}, nil))

	require.NoError(t, e.voice("secrets.set", secretsapi.VoiceSave{Name: secretsapi.VoiceKey, Value: "sk_dummy_2"}, nil))

	assert.Equal(t, "sk_dummy_2", e.value(secretsapi.VoiceKey))
	s, _, _ := e.p.secret(t.Context(), secretsapi.VoiceKey)
	assert.Equal(t, []string{testWorkspace}, s.Scope)
	require.ErrorIs(t, e.voice("secrets.set", secretsapi.VoiceSave{Name: "GH_TOKEN", Value: "sk_dummy_2"}, nil), errUserOnly)

	remove := secretsapi.FetchArgs{Name: secretsapi.VoiceKey}
	require.NoError(t, e.voice("secrets.delete", remove, nil))
	require.NoError(t, e.voice("secrets.delete", remove, nil))
	got, err := e.fetch()
	require.NoError(t, err)
	assert.False(t, got.Stored)
}

func TestRequestOffersTheAddSheet(t *testing.T) {
	e := newEnv(t)
	e.set("OLD_TOKEN", "ghp_dummy_1")
	e.agents(agt1)
	var offers []contract.OfferRequest
	e.h.on(contract.CommandAgentsOffer, func(_ string, raw json.RawMessage) (any, error) {
		var req contract.OfferRequest
		require.NoError(t, json.Unmarshal(raw, &req))
		offers = append(offers, req)
		return contract.OfferResult{Offer: "of-1"}, nil
	})
	ask := func(name string) (out requestReply) {
		require.NoError(t, e.agent("secrets.request", agt1, requestArgs{Name: name, Kind: kindEnv, Why: "gh with ghp_dummy_1"}, &out))
		return out
	}

	assert.Equal(t, requestReply{Exists: true}, ask("OLD_TOKEN"))
	assert.Equal(t, requestReply{Offered: true}, ask("GH_TOKEN"))
	assert.Equal(t, requestReply{Offered: true}, ask("GH_TOKEN"))
	require.Len(t, offers, 1)
	assert.Equal(t, "Add GH_TOKEN to Secrets", offers[0].Label)
	assert.Equal(t, "gh with ‹OLD_TOKEN›", offers[0].Detail)
	require.ErrorIs(t, e.user("secrets.request", requestArgs{Name: "GH_TOKEN", Kind: kindEnv, Why: "x"}, nil), errAgentOnly)

	e.restart()
	open := secretsapi.RequestOpen{Request: offers[0].Args.Request}
	require.ErrorIs(t, e.agent("secrets.request-open", "agt_1", open, nil), errPluginOnly)
	var opened secretsapi.RequestOpened
	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.request-open", Via: viaAgents}, open, &opened))
	assert.Empty(t, opened.Gone)
	e.shows("“Session 1” asks for it: “gh with ‹OLD_TOKEN›”")
	require.NoError(t, e.ui(actSave, e.sheet(), map[string]any{fieldName: "GH_TOKEN", fieldValue: "ghp_dummy_2", fieldWorks: worksAll}))
	testutil.Eventually(t, func() bool { _, ok, _ := e.p.secret(t.Context(), "GH_TOKEN"); return ok }, 5*time.Second)

	require.NoError(t, e.run(pluginsdk.CommandRun{ID: "secrets.request-open", Via: viaAgents}, open, &opened))
	assert.NotEmpty(t, opened.Gone)
}
