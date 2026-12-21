package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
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

func (f *convFixture) say(t *testing.T, uid string, d time.Duration) {
	t.Helper()
	for range int(d / turnChunk) {
		_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: bytes.Repeat([]byte{0x10}, pcmFor(turnChunk))})
		require.NoError(t, err)
	}
}

func (f *convFixture) hush(t *testing.T, uid string, chunks int) {
	t.Helper()
	for range chunks {
		_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, pcmFor(turnChunk))})
		require.NoError(t, err)
	}
}

func (f *convFixture) ending(uid string) bool {
	f.v.mu.Lock()
	defer f.v.mu.Unlock()
	return f.v.utterances[uid].gate.ending
}

func (f *convFixture) turnLog(t *testing.T) []turnLogLine {
	t.Helper()
	file, err := os.Open(filepath.Join(f.logDir, turnLogFile))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	defer file.Close()
	var out []turnLogLine
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var l turnLogLine
		require.NoError(t, json.Unmarshal(sc.Bytes(), &l))
		out = append(out, l)
	}
	return out
}

func TestEndOfTurnWaitsByTheTable(t *testing.T) {
	cases := []struct {
		name    string
		prob    float64
		partial string
		card    bool
		key     bool
		wait    time.Duration
	}{
		{name: "complete", prob: 0.9, partial: "закоммить изменения", wait: turnWaitComplete},
		{name: "complete on a card", prob: 0.9, partial: "первый вариант", card: true, wait: turnWaitCard},
		{name: "intonation open", prob: 0.2, partial: "закоммить изменения", wait: turnWaitOpen},
		{name: "connective at the end", prob: 0.9, partial: "закоммить и", wait: turnWaitOpen},
		{name: "one word", prob: 0.9, partial: "закоммить", wait: turnWaitOpen},
		{name: "short answer", prob: 0.9, partial: "да", wait: turnWaitComplete},
		{name: "both open", prob: 0.1, partial: "сделай так чтобы", wait: turnWaitThink},
		{name: "key only", prob: 0.9, partial: "закоммить изменения", key: true, wait: 4 * turnWaitMax},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newConv(t, nil)
			f.trn.prob, f.rec.partial = tc.prob, tc.partial
			if tc.key {
				require.NoError(t, f.h.StorageSet(t.Context(), settingsKey, settings{Enabled: true, Model: defaultModel, EndOfPhrase: endOfPhraseKey}))
			}
			f.on(t)
			if tc.card {
				f.v.conv.mu.Lock()
				f.v.conv.rec.LastStatus = statusWaiting
				f.v.conv.mu.Unlock()
			}
			uid := f.listen(t)
			f.say(t, uid, time.Second)
			chunks := int((tc.wait + turnChunk - 1) / turnChunk)

			f.hush(t, uid, chunks-1)
			assert.False(t, f.ending(uid))
			if tc.key {
				return
			}
			f.hush(t, uid, 1)
			assert.True(t, f.ending(uid))

			testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)
			st := f.v.conversation()
			assert.Equal(t, convSending, st.Phase)
			assert.Equal(t, endAuto, st.End)
		})
	}
}

func TestUndoWindowSendsAtSendAtAndSpeechInItJoinsTheTurn(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial, f.rec.finals = "закоммить изменения", []string{"Закоммить изменения", "и запушь"}
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)
	f.hush(t, uid, 4)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)

	f.say(t, uid, time.Second)
	assert.Equal(t, convListening, f.phase())
	assert.Empty(t, f.v.conversation().SendAt)
	f.hush(t, uid, 4)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)
	assert.Empty(t, f.prompts(t))

	f.h.clock.fire(sendAfters[defaultSendAfter])

	testutil.Eventually(t, func() bool { return len(f.prompts(t)) == 1 }, 5*time.Second)
	assert.Equal(t, "Закоммить изменения и запушь", f.prompts(t)[0].Text)
	log := f.turnLog(t)
	require.Len(t, log, 2)
	assert.True(t, log[0].Undone)
	assert.Equal(t, "Закоммить изменения", log[0].Text)
	assert.False(t, log[1].Undone)
	assert.Equal(t, endAuto, log[1].End)
	assert.Empty(t, log[1].Audio)
	wavs, err := filepath.Glob(filepath.Join(f.logDir, "*.wav"))
	require.NoError(t, err)
	assert.Empty(t, wavs)
}

func TestKeySendsAtOnce(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial = "закоммить и"
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)

	res, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})

	require.NoError(t, err)
	assert.Equal(t, "ответь да", res.Heard)
	testutil.Eventually(t, func() bool { return len(f.prompts(t)) == 1 }, 5*time.Second)
	assert.Equal(t, endKey, f.v.conversation().End)
}

func TestSilenceNeverReachesTheRecognizerButThePreRollDoes(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	uid := f.listen(t)

	f.hush(t, uid, 6)
	f.rec.mu.Lock()
	assert.Zero(t, f.rec.fed)
	assert.Empty(t, f.rec.sizes)
	f.rec.mu.Unlock()

	f.say(t, uid, turnChunk)

	f.rec.mu.Lock()
	defer f.rec.mu.Unlock()
	assert.Equal(t, map[string]int{uid + segmentSep + "1": pcmFor(turnPreRoll) + pcmFor(turnChunk)}, f.rec.sizes)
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

func TestTurnEngineAnswersEachChunk(t *testing.T) {
	e := newProcTurn(func() (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), fakeTurnEnv+"=1")
		return cmd, nil
	}, func() {})
	t.Cleanup(e.stop)
	_, err := e.Voice("vu_1", make([]byte, turnFrameBytes))
	assert.ErrorIs(t, err, errTurnNotReady)

	require.NoError(t, e.warm())
	testutil.Eventually(t, e.Ready, 10*time.Second)
	flags, err := e.Voice("vu_1", append(make([]byte, turnFrameBytes), bytes.Repeat([]byte{1}, turnFrameBytes)...))
	require.NoError(t, err)
	prob, err := e.Turn("vu_1")
	require.NoError(t, err)

	assert.Equal(t, "01", flags)
	assert.InDelta(t, 0.75, prob, 1e-9)
}

func TestReleaseAnswersACallInFlight(t *testing.T) {
	e := newProcTurn(func() (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), fakeTurnEnv+"=1", fakeTurnSilentEnv+"=1")
		return cmd, nil
	}, func() {})
	t.Cleanup(e.stop)
	require.NoError(t, e.warm())
	testutil.Eventually(t, e.Ready, 10*time.Second)
	errs := make(chan error, 1)
	go func() {
		_, err := e.Turn("vu_1")
		errs <- err
	}()
	testutil.Eventually(t, func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.pending) == 1
	}, 5*time.Second)

	e.release()

	assert.ErrorIs(t, <-errs, errTurnStopped)
}

func TestModeStartsAgainATurnDetectorThatALateOffKilled(t *testing.T) {
	f := newConv(t, nil)
	e := newProcTurn(func() (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), fakeTurnEnv+"=1")
		return cmd, nil
	}, f.v.enginesChanged)
	t.Cleanup(e.stop)
	f.v.trn = e
	f.on(t)
	testutil.Eventually(t, e.Ready, 10*time.Second)

	e.release()
	uid := f.listen(t)
	testutil.Repeat(t, func() { f.say(t, uid, turnChunk) }, func() bool {
		f.rec.mu.Lock()
		defer f.rec.mu.Unlock()
		return len(f.rec.sizes) > 0
	}, 10*time.Second)
}

func TestModeIsLoadingUntilTheTurnDetectorIsReady(t *testing.T) {
	f := newConv(t, nil)
	f.trn.loading.Store(true)
	f.on(t)
	f.listen(t)
	assert.Equal(t, convLoading, f.phase())

	f.trn.loading.Store(false)
	f.v.enginesChanged()

	assert.Equal(t, convWaiting, f.phase())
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
