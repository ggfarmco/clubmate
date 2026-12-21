package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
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
	v.keys = fileKeyStore{path: filepath.Join(t.TempDir(), keyFileName)}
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

func (f *convFixture) prompts(t *testing.T) []promptArgs {
	t.Helper()
	var out []promptArgs
	for _, raw := range f.h.calls("agents.prompt") {
		var p promptArgs
		require.NoError(t, json.Unmarshal(raw, &p))
		out = append(out, p)
	}
	return out
}

func (f *convFixture) playAll(t *testing.T) string {
	t.Helper()
	st := f.v.conversation()
	require.NotNil(t, st.Speech)
	offset := 0
	for range 10 {
		res, err := f.v.speechAudio(t.Context(), speechArgs{Speech: st.Speech.ID, Offset: offset})
		require.NoError(t, err)
		offset = res.Next
		if res.Done {
			return st.Speech.ID
		}
	}
	t.Fatal("speech did not end")
	return ""
}

func TestTurnEndSpeaksThenListensThenPrompts(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	assert.Equal(t, convWaiting, f.phase())
	assert.Equal(t, "Fix tests", f.v.conversation().Title)

	f.turn(t, 1, statusDone)
	assert.Equal(t, convSpeaking, f.phase())
	assert.Equal(t, "Готово.", f.v.conversation().Speech.Text)
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	assert.Equal(t, convListening, f.phase())

	uid := f.listen(t)
	f.say(t, uid, time.Second)
	_, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return f.phase() == convWaiting }, 5*time.Second)
	assert.Equal(t, []promptArgs{{Session: turnSessionID, Text: "ответь да"}}, f.prompts(t))
	assert.Equal(t, "ответь да", f.v.conversation().Said)
}

func TestReplyToASpokenPhraseIsSpokenInTheAgentsOwnWords(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	ask := func(n int, reply string) {
		sent := len(f.prompts(t))
		uid := f.listen(t)
		f.say(t, uid, time.Second)
		_, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
		require.NoError(t, err)
		testutil.Eventually(t, func() bool { return len(f.prompts(t)) == sent+1 && f.v.conversation().Working }, 5*time.Second)
		f.v.onTurn(t.Context(), agentsapi.Turn{Workspace: testWorkspace, Session: turnSessionID, Turn: n, Status: statusDone, Finished: true, Reply: reply})
		f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	}

	ask(1, "Нашёл, дело в **таймере**. Чинить?\n\nФайл `timer.go`.")
	ask(2, "Правка в `timer.go`.")
	f.turn(t, 3, statusDone)

	assert.Equal(t, []string{"Нашёл, дело в таймере. Чинить?", "Готово.", "Готово."}, f.sp.spoken())
}

func TestReturnToTheAppKeepsTheWorkingPhase(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.v.convUpdate(func(st *ConversationState) bool { st.Working = true; return true })

	_, err := f.v.setActive(activeArgs{Active: false}, false)
	require.NoError(t, err)
	_, err = f.v.setActive(activeArgs{Active: true}, false)
	require.NoError(t, err)

	assert.Equal(t, convWaiting, f.phase())
}

func TestMicrophoneOpensAgainAfterAReturnToTheApp(t *testing.T) {
	for name, leave := range map[string]func(f *convFixture){
		"agent works":  func(f *convFixture) { f.works(t, 1, "") },
		"agent speaks": func(f *convFixture) { f.turn(t, 1, statusDone) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newConv(t, nil)
			f.route(t, true)
			f.on(t)
			leave(f)
			f.listen(t)

			_, err := f.v.setActive(activeArgs{Active: false}, false)
			require.NoError(t, err)
			_, err = f.v.setActive(activeArgs{Active: true}, false)
			require.NoError(t, err)

			res, err := f.v.start(t.Context(), testWorkspace, startArgs{Mode: modeConversation})
			require.NoError(t, err)
			assert.False(t, res.Busy)
		})
	}
}

func TestModelDownloadShowsItsProgressUntilReady(t *testing.T) {
	f := newConv(t, nil)
	f.sp.loading = &loadProgress{Got: 1, Total: 4, Left: 30}
	f.on(t)
	f.v.enginesChanged()
	assert.Equal(t, convLoading, f.phase())
	assert.Equal(t, &loadProgress{Got: 1, Total: 4, Left: 30}, f.v.conversation().Loading)

	f.sp.mu.Lock()
	f.sp.loading = nil
	f.sp.mu.Unlock()
	f.v.enginesChanged()

	assert.Equal(t, convWaiting, f.phase())
	assert.Nil(t, f.v.conversation().Loading)
}

func TestRepeatedTurnIsSpokenOnce(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)

	f.turn(t, 1, statusDone)
	f.turn(t, 1, statusDone)
	f.turn(t, 1, statusWaiting)

	assert.Equal(t, []string{"Готово."}, f.sp.spoken())
}

func TestModeReadDuringPluginStartIsOffAndClientsReadAgain(t *testing.T) {
	f := newConv(t, nil)
	v := newVoice()
	assert.Equal(t, convOff, v.conversation().Phase)

	f.h.mu.Lock()
	before := f.h.convTold
	f.h.mu.Unlock()
	f.attach(t, v)
	f.h.mu.Lock()
	defer f.h.mu.Unlock()
	assert.Greater(t, f.h.convTold, before)
}

func TestModeSurvivesARestartWithNoOpenMicrophone(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.turn(t, 1, statusDone)

	restarted := f.attach(t, newVoice())
	f.v = restarted

	st := restarted.conversation()
	assert.Equal(t, convWaiting, st.Phase)
	assert.Equal(t, turnSessionID, st.Session)
	assert.Empty(t, st.Utterance)
	f.turn(t, 1, statusDone)
	assert.Len(t, f.sp.spoken(), 1)
	f.turn(t, 2, statusDone)
	assert.Len(t, f.sp.spoken(), 2)
}

func TestOffWhileSpeakingStopsAndIgnoresLateSpoken(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID

	_, err := f.v.setConversation(t.Context(), conversationSetArgs{On: false}, false)
	require.NoError(t, err)
	f.v.spoken(spokenArgs{Speech: id})

	assert.Equal(t, convOff, f.phase())
	assert.Contains(t, f.sp.cancelled, id)
	_, err = f.v.start(t.Context(), testWorkspace, startArgs{Mode: modeConversation})
	assert.ErrorIs(t, err, errConvNotHere)
}

func TestPausedModeSpeaksAndListensOnlyAfterResume(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.turn(t, 1, statusDone)
	first := f.v.conversation().Speech.ID

	_, err := f.v.setActive(activeArgs{Active: false}, false)
	require.NoError(t, err)
	f.turn(t, 2, statusWaiting)

	st := f.v.conversation()
	assert.True(t, st.Paused)
	assert.Equal(t, convWaiting, st.Phase)
	assert.Contains(t, f.sp.cancelled, first)
	assert.Len(t, f.sp.spoken(), 1)
	_, err = f.v.start(t.Context(), testWorkspace, startArgs{Mode: modeConversation})
	assert.ErrorIs(t, err, errConvPaused)

	_, err = f.v.setActive(activeArgs{Active: true}, false)
	require.NoError(t, err)

	assert.Equal(t, convSpeaking, f.phase())
	assert.Len(t, f.sp.spoken(), 2)
}

func TestSpeakerFailureStillOpensTheMicrophone(t *testing.T) {
	f := newConv(t, nil)
	f.sp.failed = errUVMissing
	f.on(t)
	assert.Equal(t, convWaiting, f.phase())
	assert.Equal(t, errUVMissing.Error(), f.v.conversation().Error)

	f.turn(t, 1, statusDone)
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})

	assert.Equal(t, convListening, f.phase())
	assert.Empty(t, f.sp.spoken())
}

func TestConversationDoesNotCancelAPhoneUtterance(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	phone := start(t, f.v)

	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac"}, Mode: modeConversation})

	require.NoError(t, err)
	assert.True(t, res.Busy)
	assert.Equal(t, phaseListening, phaseOf(t, f.v, phone))
}

func TestAgentCannotTurnTheModeOn(t *testing.T) {
	f := newConv(t, nil)

	_, err := f.v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.conversation-set", Agent: true, Args: raw(t, conversationSetArgs{Workspace: testWorkspace, Session: turnSessionID, On: true})})

	assert.ErrorIs(t, err, errConvUserOnly)
	assert.Equal(t, convOff, f.phase())
}

func TestPendingPermissionGoesThroughTheAssistant(t *testing.T) {
	f := newConv(t, []map[string]any{{
		"kind": "permission", "id": "p1", "toolCall": map[string]any{"title": "Run make test"},
		"options": []map[string]any{{"optionId": "a", "name": "Allow", "kind": "allow_once"}},
	}})
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)

	_, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)

	testutil.Eventually(t, func() bool { return len(f.prompts(t)) == 1 }, 5*time.Second)
	assert.Equal(t, voiceSession, f.prompts(t)[0].Session)
	assert.Equal(t, convListening, f.phase())
}

func TestADeadMicrophoneShowsInTheVoiceModeUntilTheNextStart(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	uid := f.listen(t)

	_, err := f.v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.end", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"utterance": uid, "micEnded": true})})

	require.NoError(t, err)
	assert.Equal(t, msgNoSound, f.v.conversation().Error)
	uid = f.listen(t)
	assert.Empty(t, f.v.conversation().Error)

	require.NoError(t, f.v.cancel(testWorkspace, uid))
	f.v.convError(uid, errScribeQuota)
	f.listen(t)
	assert.Equal(t, errScribeQuota.Error(), f.v.conversation().Error)
}
