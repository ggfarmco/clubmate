package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type scribeChunk struct {
	Type   string `json:"message_type"`
	Audio  string `json:"audio_base_64"`
	Commit bool   `json:"commit"`
	Rate   int    `json:"sample_rate"`
}

type scribeConn struct {
	conn *websocket.Conn
}

func (c scribeConn) read() scribeChunk {
	_, raw, err := c.conn.Read(context.Background())
	if err != nil {
		return scribeChunk{Type: "closed", Commit: true}
	}
	var m scribeChunk
	_ = json.Unmarshal(raw, &m)
	return m
}

func (c scribeConn) send(kind, text string) {
	raw, _ := json.Marshal(map[string]string{"message_type": kind, "text": text})
	_ = c.conn.Write(context.Background(), websocket.MessageText, raw)
}

func scribeServer(t *testing.T, serve func(q url.Values, key string, c scribeConn)) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		serve(r.URL.Query(), r.Header.Get("xi-api-key"), scribeConn{conn: conn})
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func TestScribeStreamsPartialsAndFinal(t *testing.T) {
	var query url.Values
	var key string
	var audio []byte
	u := scribeServer(t, func(q url.Values, k string, c scribeConn) {
		query, key = q, k
		c.send("session_started", "")
		m := c.read()
		audio, _ = base64.StdEncoding.DecodeString(m.Audio)
		assert.Equal(t, "input_audio_chunk", m.Type)
		assert.Equal(t, 16000, m.Rate)
		c.send("partial_transcript", "открой")
		m = c.read()
		assert.False(t, m.Commit)
		c.send("partial_transcript", "открой pull")
		for !c.read().Commit {
		}
		c.send("committed_transcript", "Открой pull request.")
	})
	r := newScribeRecognizer(u, "scribe_v2_realtime", "k1", func() []string { return []string{"worktree", "PR"} })

	require.NoError(t, r.Start("u1", "ru", "hint from context"))
	_, err := r.Feed("u1", []byte{1, 2, 3, 4})
	require.NoError(t, err)
	var partial string
	testutil.Eventually(t, func() bool {
		partial, err = r.Feed("u1", []byte{5, 6})
		return err != nil || partial == "открой pull"
	}, 5*time.Second)
	require.NoError(t, err)
	heard, err := r.Finish(t.Context(), "u1")

	require.NoError(t, err)
	assert.Equal(t, "Открой pull request.", heard)
	assert.Equal(t, []byte{1, 2, 3, 4}, audio)
	assert.Equal(t, "k1", key)
	assert.Equal(t, "scribe_v2_realtime", query.Get("model_id"))
	assert.Equal(t, "ru", query.Get("language_code"))
	assert.Equal(t, "pcm_16000", query.Get("audio_format"))
	assert.Equal(t, "manual", query.Get("commit_strategy"))
	assert.Equal(t, []string{"worktree", "PR"}, query["keyterms"])
	assert.NotContains(t, query.Encode(), "hint")
}

func TestScribeJoinsAutoCommits(t *testing.T) {
	u := scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
		c.read()
		c.send("committed_transcript", "первая часть")
		c.send("partial_transcript", "вторая")
		for !c.read().Commit {
		}
		c.send("committed_transcript", "вторая часть")
	})
	r := newScribeRecognizer(u, "scribe_v2_realtime", "k", nil)
	require.NoError(t, r.Start("u1", "auto", ""))
	var partial string
	var err error
	testutil.Eventually(t, func() bool {
		partial, err = r.Feed("u1", []byte{1, 2})
		return err != nil || partial == "первая часть вторая"
	}, 5*time.Second)
	require.NoError(t, err)

	heard, err := r.Finish(t.Context(), "u1")

	require.NoError(t, err)
	assert.Equal(t, "первая часть вторая часть", heard)
}

func TestScribeAutoLangSendsNoLanguage(t *testing.T) {
	seen := make(chan url.Values, 1)
	u := scribeServer(t, func(q url.Values, _ string, c scribeConn) {
		seen <- q
		c.read()
	})
	r := newScribeRecognizer(u, "scribe_v2_realtime", "k", nil)
	require.NoError(t, r.Start("u1", "auto", ""))
	q := <-seen
	r.Cancel("u1")

	assert.False(t, q.Has("language_code"))
}

func TestScribeMapsAuthAndQuotaErrors(t *testing.T) {
	for kind, want := range map[string]string{
		"auth_error":       "ElevenLabs refused the key",
		"quota_exceeded":   "the ElevenLabs quota is used up",
		"input_error":      "ElevenLabs: bad audio",
		"commit_throttled": "ElevenLabs throttled the commit (too many commits in a short time): bad audio",
	} {
		u := scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
			raw, _ := json.Marshal(map[string]string{"message_type": kind, "error": "bad audio"})
			_ = c.conn.Write(context.Background(), websocket.MessageText, raw)
			_, _, _ = c.conn.Read(context.Background())
		})
		r := newScribeRecognizer(u, "scribe_v2_realtime", "k", nil)
		require.NoError(t, r.Start("u1", "ru", ""))

		_, err := r.Finish(t.Context(), "u1")

		require.EqualError(t, err, want, kind)
	}
}

func TestScribeFinishFailsWhenTheServerGoesAway(t *testing.T) {
	u := scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
		c.read()
		_ = c.conn.CloseNow()
	})
	r := newScribeRecognizer(u, "scribe_v2_realtime", "k", nil)
	require.NoError(t, r.Start("u1", "ru", ""))
	_, err := r.Feed("u1", []byte{1, 2})
	require.NoError(t, err)

	_, err = r.Finish(t.Context(), "u1")

	require.ErrorContains(t, err, "ElevenLabs is unreachable")
}

func TestScribeStartFailsWhenNothingListens(t *testing.T) {
	r := newScribeRecognizer("ws://127.0.0.1:1", "scribe_v2_realtime", "k", nil)

	err := r.Start("u1", "ru", "")

	require.ErrorContains(t, err, "ElevenLabs is unreachable")
}
