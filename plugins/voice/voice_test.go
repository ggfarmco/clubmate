package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/claudecli"
)

const (
	testWorkspace = "ws"
	voiceSession  = "agt_00000000000000f0"
	fakeASREnv    = "VOICE_FAKE_ASR"

	opusPacketBytes = sampleRate / 50 * 2
)

type fakeHost struct {
	mu        sync.Mutex
	storage   map[string]json.RawMessage
	published []changedEvent
	convTold  int
	settings  []settingsResult
	commands  map[string]func(args json.RawMessage) (any, error)
	methods   map[string]func(params any) (any, error)
	runs      []commandCall
	clock     *fakeClock
	renders   []renderCall
}

type renderCall struct {
	workspace string
	slot      string
	node      sdui.Node
}

type commandCall struct {
	ID   string
	Args json.RawMessage
}

type fakeClock struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

type fakeTimer struct {
	clock   *fakeClock
	d       time.Duration
	f       func()
	stopped bool
}

type fakeRecognizer struct {
	mu        sync.Mutex
	sizes     map[string]int
	hints     []string
	final     string
	finals    []string
	partial   string
	fed       int
	cancelled []string
}

func TestMain(m *testing.M) {
	if os.Getenv(fakeASREnv) == "1" {
		fakeASR()
		return
	}
	if os.Getenv(fakeTTSEnv) == "1" {
		fakeTTS()
		return
	}
	if os.Getenv(fakeTurnEnv) == "1" {
		fakeTurnProc()
		return
	}
	if reply, ok := os.LookupEnv(fakeClaudeEnv); ok {
		fakeClaude(reply)
		return
	}
	os.Exit(m.Run())
}

func TestCancelWhileSendingSendsNothing(t *testing.T) {
	v, h, _ := newTestVoice(t)
	uid := start(t, v)
	feed(t, v, uid, minAudioBytes)
	_, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)

	require.NoError(t, v.cancel(testWorkspace, uid))
	h.clock.fire(sendDelay)

	assert.Equal(t, phaseCancelled, phaseOf(t, v, uid))
	assert.Empty(t, h.calls("agents.prompt"))
}

func TestAudioOverLimitWaitsForEnd(t *testing.T) {
	v, _, rec := newTestVoice(t)
	uid := start(t, v)

	for range maxAudioBytes/maxChunkBytes + 2 {
		feed(t, v, uid, maxChunkBytes)
	}

	assert.Equal(t, phaseListening, phaseOf(t, v, uid))
	assert.Equal(t, maxAudioBytes, rec.sizes[uid])
}

func TestSeedDictionaryUntilUserSavesOwn(t *testing.T) {
	v, _, rec := newTestVoice(t)
	rec.final = "смержи ворк три в мсп"
	uid := start(t, v)
	feed(t, v, uid, minAudioBytes)
	res, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)
	assert.Equal(t, "смержи worktree в MCP", res.Heard)

	_, err = v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.dictionary-set", Args: raw(t, map[string]any{"entries": []map[string]string{}})})
	require.NoError(t, err)

	got, err := v.dictionary(t.Context())
	require.NoError(t, err)
	assert.Empty(t, got.Entries)
}

func TestAudioAfterEndFails(t *testing.T) {
	v, _, rec := newTestVoice(t)
	uid := start(t, v)
	_, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)

	_, err = v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, 320)})

	assert.ErrorIs(t, err, errUnknownUtterance)
	assert.Zero(t, rec.fed)
}

func TestCancelStopsUtterance(t *testing.T) {
	v, _, rec := newTestVoice(t)
	uid := start(t, v)

	require.NoError(t, v.cancel(testWorkspace, uid))

	st, err := v.state(testWorkspace, uid)
	require.NoError(t, err)
	assert.Equal(t, phaseCancelled, st.Phase)
	assert.Equal(t, []string{uid}, rec.cancelled)
}

func TestStartCancelsUtteranceLeftListening(t *testing.T) {
	v, _, rec := newTestVoice(t)
	left := start(t, v)

	next := start(t, v)

	st, err := v.state(testWorkspace, left)
	require.NoError(t, err)
	assert.Equal(t, phaseCancelled, st.Phase)
	assert.Equal(t, []string{left}, rec.cancelled)
	st, err = v.state(testWorkspace, next)
	require.NoError(t, err)
	assert.Equal(t, phaseListening, st.Phase)
}

func TestRecognizerCrashEndsUtterance(t *testing.T) {
	v, _, _ := newTestVoice(t)
	proc := newProcRecognizer(fakeASRCommand, v.lost)
	t.Cleanup(proc.stop)
	v.rec = proc
	uid := start(t, v)

	_, err := v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: []byte("die")})
	require.NoError(t, err)

	testutil.Eventually(t, func() bool {
		st, err := v.state(testWorkspace, uid)
		return err == nil && st.Phase == phaseError && st.Error == msgRecognizerStopped
	}, 5*time.Second)
	next := start(t, v)
	feed(t, v, next, minAudioBytes)
	res, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: next})
	require.NoError(t, err)
	assert.Equal(t, "fake 16000", res.Heard)
}

func TestIdleRecognizerUnloadsAndRespawnsOnNextUtterance(t *testing.T) {
	v, _, _ := newTestVoice(t)
	proc := newProcRecognizer(fakeASRCommand, v.lost)
	proc.idle = 50 * time.Millisecond
	t.Cleanup(proc.stop)
	v.rec = proc
	abandoned := start(t, v)
	feed(t, v, abandoned, 320)
	proc.mu.Lock()
	first := proc.proc
	proc.mu.Unlock()
	require.NotNil(t, first)

	testutil.Eventually(t, func() bool {
		return errors.Is(first.cmd.Process.Signal(syscall.Signal(0)), os.ErrProcessDone)
	}, 5*time.Second)
	assert.False(t, proc.Ready())
	testutil.Eventually(t, func() bool {
		st, err := v.state(testWorkspace, abandoned)
		return err == nil && st.Phase == phaseError
	}, 5*time.Second)

	proc.mu.Lock()
	proc.idle = time.Hour
	proc.mu.Unlock()
	next := start(t, v)
	feed(t, v, next, minAudioBytes)
	res, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: next})
	require.NoError(t, err)
	assert.Equal(t, "fake 16000", res.Heard)
}

func TestAPhraseWithNoWordNamesASilentMicrophone(t *testing.T) {
	const quiet, loud = silentPeak, silentPeak + 1
	cases := []struct {
		name     string
		bytes    int
		peak     int
		open     time.Duration
		gate     bool
		micEnded bool
		want     error
	}{
		{name: "capture ended with no audio", micEnded: true, want: errNoSound},
		{name: "capture ended after a short sound", bytes: minAudioBytes - 2, peak: loud, micEnded: true, want: errNoSound},
		{name: "digital silence", bytes: minAudioBytes, peak: quiet, want: errNoSound},
		{name: "digital silence in the voice mode", bytes: minAudioBytes, peak: quiet, gate: true, want: errNoSound},
		{name: "open a second with no audio", open: noSoundAfter, want: errNoSound},
		{name: "a short press", open: noSoundAfter - time.Millisecond, want: errNothingHeard},
		{name: "a short sound", bytes: minAudioBytes - 2, peak: loud, open: noSoundAfter, want: errNothingHeard},
		{name: "a quiet room", bytes: minAudioBytes, peak: loud, open: time.Minute, want: errNothingHeard},
		{name: "a phone gate that heard no speech", open: 5 * time.Minute, gate: true, want: errNothingHeard},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, _, _ := newTestVoice(t)
			now := time.Now()
			v.now = func() time.Time { return now }
			u := &utterance{audioBytes: tc.bytes, peak: tc.peak, began: now.Add(-tc.open)}
			if tc.gate {
				u.gate = &turnGate{}
			}

			assert.Equal(t, tc.want, v.silenceError(u, tc.micEnded))
		})
	}
}

func newTestVoice(t *testing.T) (*voice, *fakeHost, *fakeRecognizer) {
	h := &fakeHost{
		storage:  map[string]json.RawMessage{},
		commands: map[string]func(json.RawMessage) (any, error){},
		methods:  map[string]func(any) (any, error){},
	}
	var sessions []map[string]any
	stubAgents(h, nil, nil)
	h.commands["agents.sessions"] = func(json.RawMessage) (any, error) { return sessions, nil }
	h.commands["agents.new"] = func(json.RawMessage) (any, error) {
		sessions = append(sessions, map[string]any{"id": voiceSession, "title": "Voice", "status": "idle", "startModel": voiceModel})
		return map[string]string{"session": voiceSession}, nil
	}
	h.commands["agents.prompt"] = func(json.RawMessage) (any, error) { return nil, nil }
	h.methods["command.list"] = func(any) (any, error) { return testCommands, nil }
	rec := &fakeRecognizer{sizes: map[string]int{}, final: "ответь да"}
	h.clock = &fakeClock{}
	v := newVoice()
	v.h, v.rec, v.ctx, v.after = h, rec, t.Context(), h.clock.after
	v.keys = fileKeyStore{path: filepath.Join(t.TempDir(), keyFileName)}
	v.cleaner = func(dictionary) cleaner { return &fakeCleaner{err: claudecli.ErrMissing} }
	v.elevenURL = "http://127.0.0.1:1"
	return v, h, rec
}

func start(t *testing.T, v *voice) string {
	t.Helper()
	res, err := v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac", Section: "agents"}})
	require.NoError(t, err)
	return res.Utterance
}

func feed(t *testing.T, v *voice, uid string, n int) string {
	t.Helper()
	res, err := v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, n)})
	require.NoError(t, err)
	return res.Partial
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func fakeASRCommand() (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), fakeASREnv+"=1")
	return cmd, nil
}

func fakeASR() {
	out := json.NewEncoder(os.Stdout)
	_ = out.Encode(map[string]any{"ev": "ready", "engine": "fake", "streaming": true})
	sizes := map[string]int{}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var msg struct {
			Op  string `json:"op"`
			ID  string `json:"id"`
			PCM []byte `json:"pcm"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		switch msg.Op {
		case "start":
			sizes[msg.ID] = 0
		case "audio":
			if string(msg.PCM) == "die" {
				os.Exit(3)
			}
			sizes[msg.ID] += len(msg.PCM)
			_ = out.Encode(map[string]any{"ev": "partial", "id": msg.ID, "text": strconv.Itoa(sizes[msg.ID])})
		case "end":
			_ = out.Encode(map[string]any{"ev": "final", "id": msg.ID, "text": fmt.Sprintf("fake %d", sizes[msg.ID]), "ms": 1})
			delete(sizes, msg.ID)
		case "cancel":
			delete(sizes, msg.ID)
		}
	}
}

func (h *fakeHost) Call(_ context.Context, method string, params, result any) error {
	h.mu.Lock()
	fn := h.methods[method]
	h.mu.Unlock()
	if fn == nil {
		return fmt.Errorf("unexpected call %s", method)
	}
	out, err := fn(params)
	if err != nil {
		return err
	}
	return roundTrip(out, result)
}

func (h *fakeHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.runs = append(h.runs, commandCall{ID: id, Args: b})
	fn := h.commands[id]
	h.mu.Unlock()
	if fn == nil {
		return fmt.Errorf("unexpected command %s", id)
	}
	res, err := fn(b)
	if err != nil {
		return err
	}
	return roundTrip(res, out)
}

func (h *fakeHost) Publish(_ context.Context, topic string, payload any) (pluginsdk.Event, error) {
	if ev, ok := payload.(changedEvent); ok && topic == changedTopic {
		h.mu.Lock()
		h.published = append(h.published, ev)
		h.mu.Unlock()
	}
	if topic == conversationTopic {
		h.mu.Lock()
		h.convTold++
		h.mu.Unlock()
	}
	if res, ok := payload.(settingsResult); ok && topic == settingsTopic {
		h.mu.Lock()
		h.settings = append(h.settings, res)
		h.mu.Unlock()
	}
	return pluginsdk.Event{Topic: topic}, nil
}

func (h *fakeHost) Render(_ context.Context, workspaceID, slot string, n sdui.Node) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.renders = append(h.renders, renderCall{workspace: workspaceID, slot: slot, node: n})
	return int64(len(h.renders)), nil
}

func (h *fakeHost) StorageGet(_ context.Context, key string, out any) (bool, error) {
	h.mu.Lock()
	b, ok := h.storage[key]
	h.mu.Unlock()
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, out)
}

func (h *fakeHost) StorageSet(_ context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.storage[key] = b
	h.mu.Unlock()
	return nil
}

func (h *fakeHost) calls(id string) []json.RawMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []json.RawMessage
	for _, c := range h.runs {
		if c.ID == id {
			out = append(out, c.Args)
		}
	}
	return out
}

func (c *fakeClock) after(d time.Duration, f func()) stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{clock: c, d: d, f: f}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

func (r *fakeRecognizer) Start(id, _, hint string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sizes[id] = 0
	r.hints = append(r.hints, hint)
	return nil
}

func (r *fakeRecognizer) Feed(id string, pcm []byte) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fed++
	r.sizes[id] += len(pcm)
	if r.partial != "" {
		return r.partial, nil
	}
	return strconv.Itoa(r.sizes[id]), nil
}

func (r *fakeRecognizer) Finish(context.Context, string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.finals) > 0 {
		text := r.finals[0]
		r.finals = r.finals[1:]
		return text, nil
	}
	return r.final, nil
}

func (r *fakeRecognizer) Cancel(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelled = append(r.cancelled, id)
}

func (r *fakeRecognizer) Ready() bool {
	return true
}

func roundTrip(in, out any) error {
	if out == nil {
		return nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func TestStartRepliesWithFormatItDecodes(t *testing.T) {
	tests := []struct {
		name string
		ask  string
		want string
	}{
		{"opus", formatOpus, formatOpus},
		{"unknown", "flac", formatPCM},
		{"none", "", formatPCM},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, _, _ := newTestVoice(t)
			res, err := v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.start", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"format": tt.ask})})
			require.NoError(t, err)
			assert.Equal(t, tt.want, res.(startResult).Format)
		})
	}
}

func TestOpusPhraseReachesRecognizerAsPCM(t *testing.T) {
	v, _, rec := newTestVoice(t)
	packets := phrasePackets(t)
	uid := startOpus(t, v)

	for batch := range slices.Chunk(packets, 16) {
		_, err := v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.audio", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"utterance": uid, "opus": batch})})
		require.NoError(t, err)
	}

	assert.Equal(t, len(packets)*opusPacketBytes, rec.sizes[uid])
	assert.Greater(t, v.utterances[uid].peak, 1000)
	assert.Equal(t, phaseListening, phaseOf(t, v, uid))
}

func TestOpusOverLimitWaitsForEnd(t *testing.T) {
	v, _, rec := newTestVoice(t)
	packets := phrasePackets(t)
	uid := startOpus(t, v)

	for range maxAudioBytes/(len(packets)*opusPacketBytes) + 2 {
		_, err := v.audio(testWorkspace, audioArgs{Utterance: uid, Opus: packets})
		require.NoError(t, err)
	}

	assert.Equal(t, maxAudioBytes, rec.sizes[uid])
	assert.Equal(t, phaseListening, phaseOf(t, v, uid))
}

func TestOpusAudioRejected(t *testing.T) {
	tests := []struct {
		name  string
		args  audioArgs
		err   error
		phase string
	}{
		{"bad packet", audioArgs{Opus: [][]byte{{0xff}}}, nil, phaseError},
		{"pcm field", audioArgs{PCM: make([]byte, 640)}, errWrongFormat, phaseListening},
		{"empty packet", audioArgs{Opus: [][]byte{{}}}, errEmptyPacket, phaseListening},
		{"packet too large", audioArgs{Opus: [][]byte{make([]byte, maxOpusPacket+1)}}, errPacketTooLarge, phaseListening},
		{"too many packets", audioArgs{Opus: slices.Repeat([][]byte{{0x48}}, maxCallPackets+1)}, errTooManyPackets, phaseListening},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, _, rec := newTestVoice(t)
			uid := startOpus(t, v)
			tt.args.Utterance = uid

			_, err := v.audio(testWorkspace, tt.args)

			require.Error(t, err)
			if tt.err != nil {
				assert.ErrorIs(t, err, tt.err)
			}
			assert.Equal(t, tt.phase, phaseOf(t, v, uid))
			assert.Zero(t, rec.fed)
		})
	}
}

func startOpus(t *testing.T, v *voice) string {
	t.Helper()
	res, err := v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "phone", Section: "agents"}, Format: formatOpus})
	require.NoError(t, err)
	return res.Utterance
}

func phrasePackets(t *testing.T) [][]byte {
	t.Helper()
	b, err := os.ReadFile("testdata/phrase.opus.json")
	require.NoError(t, err)
	var packets [][]byte
	require.NoError(t, json.Unmarshal(b, &packets))
	require.NotEmpty(t, packets)
	return packets
}
