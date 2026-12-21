package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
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

type strictScribe struct {
	url     string
	commits atomic.Int32
	refused atomic.Int32
	closed  chan struct{}
}

func newStrictScribe(t *testing.T) *strictScribe {
	const serverMinimum = bytesPerSecond * 3 / 10
	s := &strictScribe{closed: make(chan struct{}, 8)}
	s.url = scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
		defer func() { s.closed <- struct{}{} }()
		uncommitted, part := 0, 0
		for {
			m := c.read()
			if m.Type == "closed" {
				return
			}
			audio, _ := base64.StdEncoding.DecodeString(m.Audio)
			uncommitted += len(audio)
			if !m.Commit {
				continue
			}
			s.commits.Add(1)
			if uncommitted < serverMinimum {
				s.refused.Add(1)
				c.send("commit_throttled", "")
				return
			}
			uncommitted = 0
			part++
			c.send("committed_transcript", "часть "+strconv.Itoa(part))
		}
	})
	return s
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
			for !c.read().Commit {
			}
			raw, _ := json.Marshal(map[string]string{"message_type": kind, "error": "bad audio"})
			_ = c.conn.Write(context.Background(), websocket.MessageText, raw)
			_, _, _ = c.conn.Read(context.Background())
		})
		r := newScribeRecognizer(u, "scribe_v2_realtime", "k", nil)
		require.NoError(t, r.Start("u1", "ru", ""))
		_, err := r.Feed("u1", []byte{1, 2})
		require.NoError(t, err)

		_, err = r.Finish(t.Context(), "u1")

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

func TestScribeDictationKeepsStreamingPastOneMinute(t *testing.T) {
	received := make(chan int, 1)
	u := scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
		total, part := 0, 0
		for {
			m := c.read()
			if m.Type == "closed" {
				received <- total
				return
			}
			audio, _ := base64.StdEncoding.DecodeString(m.Audio)
			total += len(audio)
			if m.Commit {
				part++
				c.send("committed_transcript", "часть "+string(rune('0'+part)))
			}
		}
	})
	v, _, _ := newTestVoice(t)
	v.rec = newScribeRecognizer(u, "scribe_v3_live", "k", nil)
	uid := start(t, v)

	for range (maxAudioBytes + 10*bytesPerSecond) / maxChunkBytes {
		feed(t, v, uid, maxChunkBytes)
	}
	res, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})

	require.NoError(t, err)
	assert.Equal(t, "часть 1 часть 2 часть 3", res.Heard)
	assert.Greater(t, <-received, maxAudioBytes)
}

func TestScribeDropKeepsTheTextOnlyForDictation(t *testing.T) {
	for _, mode := range []string{modeDictation, modeAssistant} {
		u := scribeServer(t, func(_ url.Values, _ string, c scribeConn) {
			c.read()
			c.send("committed_transcript", "разреши")
			c.send("partial_transcript", "нет")
			_ = c.conn.Close(websocket.StatusNormalClosure, "")
		})
		v, _, _ := newTestVoice(t)
		rec := newScribeRecognizer(u, "scribe_v3_live", "k", nil)
		v.rec = rec
		res, err := v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "phone", Section: "agents"}, Mode: mode})
		require.NoError(t, err)
		feed(t, v, res.Utterance, minAudioBytes)
		testutil.Eventually(t, func() bool {
			_, _, err := rec.lookup(res.Utterance).state()
			return err != nil
		}, 5*time.Second)

		_, err = v.audio(testWorkspace, audioArgs{Utterance: res.Utterance, PCM: make([]byte, 320)})

		if mode == modeAssistant {
			require.ErrorIs(t, err, errTextKept)
			assert.Equal(t, phaseError, phaseOf(t, v, res.Utterance))
			continue
		}
		require.NoError(t, err)
		end, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: res.Utterance})
		require.NoError(t, err)
		assert.Equal(t, "разреши нет", end.Heard)
	}
}

func TestScribeKeepsAShortRestAfterACommit(t *testing.T) {
	const first, rest = scribeCommitBytes, bytesPerSecond / 5
	for _, mode := range []string{modeDictation, modeAssistant} {
		srv := newStrictScribe(t)
		v, _, _ := newTestVoice(t)
		v.rec = newScribeRecognizer(srv.url, "scribe_v3_live", "k", nil)
		res, err := v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac"}, Mode: mode})
		require.NoError(t, err)
		for range first / scribeChunkBytes {
			feed(t, v, res.Utterance, scribeChunkBytes)
		}
		feed(t, v, res.Utterance, rest)

		end, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: res.Utterance})

		require.NoError(t, err, mode)
		assert.Equal(t, "часть 1 часть 2", end.Heard, mode)
		assert.Zero(t, srv.refused.Load(), mode)
	}
}

func TestScribeKeepsAShortSegmentOfAVoiceModeTurn(t *testing.T) {
	srv := newStrictScribe(t)
	f := newConv(t, nil)
	f.v.rec = newScribeRecognizer(srv.url, "scribe_v3_live", "k", nil)
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, turnCommitEvery+turnChunk)
	f.hush(t, uid, 1)
	_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: bytes.Repeat([]byte{0x10}, 6*turnFrameBytes)})
	require.NoError(t, err)

	res, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})

	require.NoError(t, err)
	assert.Equal(t, "часть 1 часть 2 часть 1", res.Heard)
	assert.Zero(t, srv.refused.Load())
}

func TestScribeGetsNoCommitForTooLittleAudio(t *testing.T) {
	for _, n := range []int{0, bytesPerSecond * 26 / 100} {
		srv := newStrictScribe(t)
		v, _, _ := newTestVoice(t)
		v.rec = newScribeRecognizer(srv.url, "scribe_v3_live", "k", nil)
		uid := start(t, v)
		feed(t, v, uid, n)

		_, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})

		require.NoError(t, err)
		st, err := v.state(testWorkspace, uid)
		require.NoError(t, err)
		assert.Equal(t, phaseError, st.Phase)
		assert.Equal(t, msgNothingHeard, st.Error)
		testutil.Eventually(t, func() bool { return len(srv.closed) == 1 }, 5*time.Second)
		assert.Zero(t, srv.commits.Load())
	}
}
