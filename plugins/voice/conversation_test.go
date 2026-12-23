package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/claudecli"
)

type fakeSpeaker struct {
	mu        sync.Mutex
	failed    error
	texts     []string
	cancelled []string
	size      int
	loading   *loadProgress
}

func (s *fakeSpeaker) Loading() *loadProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loading
}

func (s *fakeSpeaker) warm() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed
}

func (s *fakeSpeaker) release() {}

func (s *fakeSpeaker) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed == nil && s.loading == nil
}

func (s *fakeSpeaker) Failed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failed
}

func (s *fakeSpeaker) Speak(_, text string) *speechBuf {
	s.mu.Lock()
	s.texts = append(s.texts, text)
	s.mu.Unlock()
	b := newSpeechBuf(1)
	b.add(make([]byte, max(s.size, 480)))
	b.finish(nil)
	return b
}

func (s *fakeSpeaker) Cancel(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelled = append(s.cancelled, id)
}

func (s *fakeSpeaker) stop() {}

func (s *fakeSpeaker) spoken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.texts)
}

type convFixture struct {
	v      *voice
	h      *fakeHost
	rec    *fakeRecognizer
	sp     *fakeSpeaker
	trn    *fakeTurn
	logDir string
}

func newConv(t *testing.T, entries []map[string]any) *convFixture {
	t.Helper()
	v, h, rec := newTestVoice(t)
	stubTurnSession(h, "claude", entries)
	h.commands["agents.new"] = func(json.RawMessage) (any, error) { return map[string]string{"session": voiceSession}, nil }
	require.NoError(t, h.StorageSet(t.Context(), settingsKey, settings{Enabled: true, Model: defaultModel}))
	f := &convFixture{h: h, rec: rec, sp: &fakeSpeaker{}, trn: &fakeTurn{prob: 0.9}, logDir: t.TempDir()}
	f.v = f.attach(t, v)
	return f
}

func (f *convFixture) attach(t *testing.T, v *voice) *voice {
	t.Helper()
	v.h, v.rec, v.ctx, v.after = f.h, f.rec, t.Context(), f.h.clock.after
	v.keys = fileKeyStore(filepath.Join(t.TempDir(), keyFileName))
	v.cleaner = func(dictionary) cleaner { return &fakeCleaner{err: claudecli.ErrMissing} }
	v.spk = f.sp
	v.trn = f.trn
	v.turnLogDir = f.logDir
	v.summarizer = func() cleaner { return &fakeCleaner{text: "Готово."} }
	v.progressor = func() cleaner { return &fakeCleaner{text: "Понял, сейчас посмотрю."} }
	v.acker = func() cleaner { return &fakeCleaner{text: "."} }
	v.conversationInit(t.Context())
	testutil.Eventually(t, func() bool { return v.conversation().Phase != convLoading }, 5*time.Second)
	return v
}

func (f *convFixture) on(t *testing.T) {
	t.Helper()
	_, err := f.v.setConversation(t.Context(), conversationSetArgs{Workspace: testWorkspace, Session: turnSessionID, On: true}, false)
	require.NoError(t, err)
}

func (f *convFixture) turn(t *testing.T, n int, status string) {
	t.Helper()
	f.v.onTurn(t.Context(), agentsapi.Turn{Workspace: testWorkspace, Session: turnSessionID, Turn: n, Status: status, Finished: status == statusDone, Reply: "Сделал."})
}

func (f *convFixture) listen(t *testing.T) string {
	t.Helper()
	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac", Section: "agents"}, Mode: modeConversation})
	require.NoError(t, err)
	require.NotEmpty(t, res.Utterance)
	return res.Utterance
}

func (f *convFixture) phase() string {
	return f.v.conversation().Phase
}
