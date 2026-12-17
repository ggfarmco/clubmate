package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func elevenServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("xi-api-key") != "k":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v2/voices":
			_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Anna","category":"premade"},{"voice_id":"v2","name":"Vasko","category":"professional"}]}`))
		case strings.HasPrefix(r.URL.Path, "/v1/text-to-speech/v2/"):
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"detail":{"code":"paid_plan_required","message":"Upgrade"}}`))
		case strings.HasPrefix(r.URL.Path, "/v1/text-to-speech/v1/"):
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write(make([]byte, 100*len(body.Text)))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestElevenVoiceStreamsAndAPaidVoiceSaysSo(t *testing.T) {
	s := newElevenSpeaker(elevenServer(t), "k", "v1", 1)
	assert.Len(t, readAll(t, s.Speak("s1", "abcd")), 400)

	paid := newElevenSpeaker(s.url, "k", "v2", 1).Speak("s2", "abcd")
	readAll(t, paid)
	_, err := paid.result()
	assert.ErrorIs(t, err, errElevenPaid)
}

func TestPickedElevenVoiceSurvivesARestartAndGoesWithTheKey(t *testing.T) {
	v, h, _ := newTestVoice(t)
	v.elevenURL = elevenServer(t)
	v.keys = fileKeyStore{path: filepath.Join(t.TempDir(), keyFileName)}
	voice, key, none := "v2", "k", ""
	_, err := v.setSettings(t.Context(), settingsArgs{Voice: &voice}, false)
	require.ErrorIs(t, err, errVoiceNoKey)

	_, err = v.setSettings(t.Context(), settingsArgs{ScribeKey: &key}, false)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return v.elevenName("v2") == "Vasko" }, 5*time.Second)
	_, err = v.setSettings(t.Context(), settingsArgs{Voice: &voice}, false)
	require.NoError(t, err)

	restarted := newVoice()
	restarted.h, restarted.ctx, restarted.keys, restarted.elevenURL = h, t.Context(), v.keys, v.elevenURL
	assert.NotNil(t, restarted.voiceSpeaker().(*voiceSwitch).current())

	_, err = restarted.setSettings(t.Context(), settingsArgs{ScribeKey: &none}, false)
	require.NoError(t, err)
	assert.Nil(t, restarted.voiceSpeaker().(*voiceSwitch).current())
}

func TestElevenVoiceListIsFetchedAgainAfterAFailedFetch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Anna","category":"premade"}]}`))
	}))
	t.Cleanup(srv.Close)
	v, _, _ := newTestVoice(t)
	v.elevenURL = srv.URL
	key, sounds := "k", true
	_, err := v.setSettings(t.Context(), settingsArgs{ScribeKey: &key}, false)
	require.NoError(t, err)
	testutil.Eventually(t, func() bool { return calls.Load() == 1 }, 5*time.Second)

	testutil.Eventually(t, func() bool {
		_, err := v.setSettings(t.Context(), settingsArgs{Sounds: &sounds}, false)
		return err == nil && v.elevenName("v1") == "Anna"
	}, 5*time.Second)
}
