package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

const (
	turnChunk         = 320 * time.Millisecond
	fakeTurnEnv       = "VOICE_FAKE_TURN"
	fakeTurnSilentEnv = "VOICE_FAKE_TURN_SILENT"
)

type fakeTurn struct {
	mu      sync.Mutex
	prob    float64
	closed  []string
	loading atomic.Bool
}

func (f *fakeTurn) warm() error   { return nil }
func (f *fakeTurn) release()      {}
func (f *fakeTurn) Ready() bool   { return !f.loading.Load() }
func (f *fakeTurn) Failed() error { return nil }
func (f *fakeTurn) stop()         {}

func (f *fakeTurn) Voice(_ string, pcm []byte) (string, error) {
	var b strings.Builder
	for i := 0; i < len(pcm); i += turnFrameBytes {
		if bytes.ContainsFunc(pcm[i:min(len(pcm), i+turnFrameBytes)], func(r rune) bool { return r != 0 }) {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	return b.String(), nil
}

func (f *fakeTurn) Turn(string) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prob, nil
}

func (f *fakeTurn) Close(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
}

func pcmFor(d time.Duration) int {
	return int(d * bytesPerSecond / time.Second)
}

func (f *convFixture) hush(t *testing.T, uid string, chunks int) {
	t.Helper()
	for range chunks {
		_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, pcmFor(turnChunk))})
		require.NoError(t, err)
	}
}

func TestMicrophoneSleepsAfterSilenceAndWakesOnStart(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	uid := f.listen(t)
	f.hush(t, uid, 3)

	f.h.clock.fire(turnSleepAfter)

	assert.Equal(t, convAsleep, f.phase())
	assert.Equal(t, phaseCancelled, phaseOf(t, f.v, uid))
	f.listen(t)
	assert.Equal(t, convListening, f.phase())
}

func TestSummarizerIsReplacedAfterATurnWithNoSpeakableText(t *testing.T) {
	f := newConv(t, nil)
	calls := 0
	f.v.summarizer = func() cleaner {
		calls++
		if calls == 1 {
			return &fakeCleaner{err: errors.New("closed pipe")}
		}
		return &fakeCleaner{text: "Готово."}
	}
	f.on(t)

	f.v.onTurn(t.Context(), agentsapi.Turn{Workspace: testWorkspace, Session: turnSessionID, Turn: 1, Status: statusDone, Finished: true})
	f.turn(t, 2, statusDone)

	assert.Equal(t, []string{"Готово."}, f.sp.spoken())
}

func fakeTurnProc() {
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"ev": "ready", "engine": "fake"})
	f := &fakeTurn{prob: 0.75}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var req turnRequest
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		switch req.Op {
		case "audio":
			flags, _ := f.Voice(req.ID, req.PCM)
			_ = out.Encode(turnReply{Ev: "vad", ID: req.ID, Seq: req.Seq, Speech: flags})
		case "turn":
			if os.Getenv(fakeTurnSilentEnv) == "1" {
				continue
			}
			_ = out.Encode(turnReply{Ev: "turn", ID: req.ID, Seq: req.Seq, Prob: f.prob})
		}
	}
}
