package main

import (
	"encoding/json"
	"net/url"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const testKey = "sk_test_secret_value"

func setKey(t *testing.T, v *voice, key string) settingsResult {
	t.Helper()
	res, err := v.setSettings(t.Context(), settingsArgs{ScribeKey: &key}, false)
	require.NoError(t, err)
	return res
}

func pickScribe(t *testing.T, v *voice) {
	t.Helper()
	on, id := true, scribeModelID
	_, err := v.setSettings(t.Context(), settingsArgs{Enabled: &on, Model: &id}, false)
	require.NoError(t, err)
}

func TestScribeNeedsAKey(t *testing.T) {
	v, _, _ := newTestVoice(t)
	id := scribeModelID

	_, err := v.setSettings(t.Context(), settingsArgs{Model: &id}, false)

	require.ErrorIs(t, err, errScribeNoKey)
}

func TestScribeKeyIsNeverReturnedOrRendered(t *testing.T) {
	v, h, _ := newTestVoice(t)

	res := setKey(t, v, " "+testKey+" ")

	assert.Equal(t, keySet, res.ScribeKey)
	stored, err := v.keys.load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, testKey, stored)
	seen, err := json.Marshal([]any{res, h.settings, h.renders, h.storage})
	require.NoError(t, err)
	assert.NotContains(t, string(seen), testKey)
}

func TestRefusedSettingsLeaveTheKeyAlone(t *testing.T) {
	v, _, _ := newTestVoice(t)
	setKey(t, v, testKey)
	empty, bogus := "", "bogus"

	_, err := v.setSettings(t.Context(), settingsArgs{ScribeKey: &empty, Model: &bogus}, false)

	require.Error(t, err)
	stored, err := v.keys.load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, testKey, stored)
}

func TestScribeURLOverrideWorksOnlyInTestMode(t *testing.T) {
	t.Setenv(scribeURLEnv, "ws://127.0.0.1:1/x")
	t.Setenv(testModeEnv, "")
	assert.Equal(t, scribeURL, scribeEndpoint())

	t.Setenv(testModeEnv, "1")
	assert.Equal(t, "ws://127.0.0.1:1/x", scribeEndpoint())
}

func TestAgentCannotSetTheScribeKey(t *testing.T) {
	v, _, _ := newTestVoice(t)
	key := testKey
	raw, _ := json.Marshal(key)

	_, cmdErr := v.setSettings(t.Context(), settingsArgs{ScribeKey: &key}, true)
	_, uiErr := v.uiEvent(t.Context(), nil, pluginsdk.UIEvent{Slot: settingsSlot, Action: "scribeKey", Value: raw, Agent: true})

	require.ErrorIs(t, cmdErr, errKeyUserOnly)
	require.ErrorIs(t, uiErr, errKeyUserOnly)
	_, err := v.keys.load(t.Context())
	require.ErrorIs(t, err, errNoKey)
}

func TestRemovingTheKeyFallsBackToNemotron(t *testing.T) {
	v, _, _ := newTestVoice(t)
	setKey(t, v, testKey)
	pickScribe(t, v)

	res := setKey(t, v, "")

	assert.Equal(t, defaultModel, res.Model)
	assert.Equal(t, keyNone, res.ScribeKey)
	assert.IsType(t, &procRecognizer{}, v.recognizer())
}

func TestScribeUtteranceEndToEndAndANewKeyRestartsIt(t *testing.T) {
	keys := make(chan string, 2)
	v, _, _ := newTestVoice(t)
	v.asr = func(model) func() (*exec.Cmd, error) { return fakeASRCommand }
	v.scribeURL = scribeServer(t, func(_ url.Values, key string, c scribeConn) {
		keys <- key
		for !c.read().Commit {
		}
		c.send("committed_transcript", "открой worktree")
	})
	setKey(t, v, testKey)
	pickScribe(t, v)

	uid := start(t, v)
	feed(t, v, uid, 6400*4)
	res, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})

	require.NoError(t, err)
	assert.Equal(t, "открой worktree", res.Heard)
	assert.Equal(t, testKey, <-keys)

	setKey(t, v, "sk_other")
	start(t, v)

	assert.Equal(t, "sk_other", <-keys)
}

func TestScribeIsV3LiveAndScribeV2IsV2Realtime(t *testing.T) {
	models := make(chan string, 2)
	v, _, _ := newTestVoice(t)
	v.scribeURL = scribeServer(t, func(q url.Values, _ string, _ scribeConn) {
		models <- q.Get("model_id")
	})
	setKey(t, v, testKey)
	pickScribe(t, v)
	start(t, v)
	assert.Equal(t, "scribe_v3_live", <-models)

	id := scribeV2ModelID
	_, err := v.setSettings(t.Context(), settingsArgs{Model: &id}, false)
	require.NoError(t, err)
	start(t, v)

	assert.Equal(t, "scribe_v2_realtime", <-models)
}

func TestEndOfPhraseChangeKeepsTheRecognizer(t *testing.T) {
	v, _, _ := newTestVoice(t)
	setKey(t, v, testKey)
	pickScribe(t, v)
	before := v.rec

	_, err := v.setSettings(t.Context(), settingsArgs{EndOfPhrase: new(endOfPhraseKey), KeepTurnAudio: new(true)}, false)

	require.NoError(t, err)
	assert.Same(t, before, v.rec)
}

func TestVoiceSettingsSurviveAPluginRestart(t *testing.T) {
	v, h, _ := newTestVoice(t)
	setKey(t, v, testKey)
	pickScribe(t, v)
	_, err := v.setSettings(t.Context(), settingsArgs{EndOfPhrase: new(endOfPhraseKey), KeepTurnAudio: new(true)}, false)
	require.NoError(t, err)

	again, _, _ := newTestVoice(t)
	again.h, again.keys = h, v.keys
	res, err := again.settings(t.Context())

	require.NoError(t, err)
	assert.Equal(t, scribeModelID, res.Model)
	assert.Equal(t, keySet, res.ScribeKey)
	assert.Equal(t, endOfPhraseKey, res.EndOfPhrase)
	assert.True(t, res.KeepTurnAudio)
}

func TestKeytermsHoldDictionaryTargetsAndFixedHintsOnly(t *testing.T) {
	v, _, _ := newTestVoice(t)

	terms := v.keyterms()

	assert.Contains(t, terms, "worktree")
	assert.Contains(t, terms, "Clubmate")
	assert.NotContains(t, terms, "")
}

func TestSettingsThatDoNotDecodeRenderTheDefaults(t *testing.T) {
	v, h, _ := newTestVoice(t)
	h.storage[settingsKey] = json.RawMessage(`"broken"`)

	s, key, err := v.loadSettings(t.Context())

	require.Error(t, err)
	assert.Equal(t, settings{}.withDefaults(), s)
	assert.NotPanics(t, func() { _ = v.renderSettings(t.Context(), s, key) })
}

func settingsTree(t *testing.T, v *voice, h *fakeHost) sdui.Node {
	t.Helper()
	s, key, err := v.loadSettings(t.Context())
	require.NoError(t, err)
	require.NoError(t, v.renderSettings(t.Context(), s, key))
	return h.renders[len(h.renders)-1].node
}

func TestPrivacyFollowsTheModel(t *testing.T) {
	v, h, _ := newTestVoice(t)
	local, err := v.settings(t.Context())
	require.NoError(t, err)
	assert.Contains(t, local.Privacy, "audio stays on this Mac")

	cloud, err := v.setSettings(t.Context(), settingsArgs{ScribeKey: new(testKey), Model: new(scribeModelID)}, false)
	require.NoError(t, err)
	assert.Contains(t, cloud.Privacy, "your speech goes to ElevenLabs")
	assert.Contains(t, testutil.Texts(settingsTree(t, v, h)), cloud.Privacy)
}

func TestSettingsKeepEveryControl(t *testing.T) {
	v, h, _ := newTestVoice(t)

	assert.Equal(t, []string{
		"select endOfPhrase endOfPhrase",
		"select microphone microphone",
		"select model model",
		"select sendAfter sendAfter",
		"select speechSpeed speechSpeed",
		"select voice voice",
		"select workSpeech workSpeech",
		"textField scribeKey scribeKey",
		"toggle dictationSend dictationSend",
		"toggle enabled enabled",
		"toggle keepTurnAudio keepTurnAudio",
		"toggle sounds sounds",
		"toggle speakerBarge speakerBarge",
	}, testutil.ControlActions(settingsTree(t, v, h)))
}
