package main

import (
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func (f *convFixture) route(t *testing.T, headphones bool) {
	t.Helper()
	_, err := f.v.setRoute(routeArgs{Headphones: headphones}, false)
	require.NoError(t, err)
}

func (f *convFixture) works(t *testing.T, turn int, text string) {
	t.Helper()
	f.v.onProgress(t.Context(), agentsapi.Progress{Workspace: testWorkspace, Session: turnSessionID, Turn: turn, Text: text, Tool: "read"})
}

func (f *convFixture) finish(t *testing.T, uid string) {
	t.Helper()
	_, err := f.v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)
}

func (f *convFixture) clock(t *testing.T) *atomic.Int64 {
	t.Helper()
	var offset atomic.Int64
	base := time.Now()
	f.v.now = func() time.Time { return base.Add(time.Duration(offset.Load())) }
	return &offset
}

func (f *convFixture) heardPrompt(t *testing.T, want string) {
	t.Helper()
	testutil.Eventually(t, func() bool { return len(f.prompts(t)) == 1 }, 5*time.Second)
	assert.Equal(t, want, f.prompts(t)[0].Text)
}

func TestPhraseWhileTheAgentWorksGoesOutAfterTheUndoWindow(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.works(t, 1, "")
	st := f.v.conversation()
	require.True(t, st.Working)
	assert.True(t, st.Mic)

	uid := f.listen(t)
	assert.Equal(t, convWaiting, f.phase())
	f.rec.partial = "добавь тест"
	f.say(t, uid, time.Second)
	assert.Equal(t, convListening, f.phase())
	f.hush(t, uid, 4)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)
	assert.Empty(t, f.prompts(t))

	f.h.clock.fire(sendAfters[defaultSendAfter])

	f.heardPrompt(t, "ответь да")
	testutil.Eventually(t, func() bool { return f.v.conversation().Sent == 1 }, 5*time.Second)
	assert.True(t, f.v.conversation().Working)
}

func TestStopWordStopsTheSpeechAndSendsNothing(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, true)
	f.rec.partial, f.rec.final = "стоп", "Стоп."
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	uid := f.listen(t)

	f.say(t, uid, turnChunk)

	st := f.v.conversation()
	assert.Equal(t, convListening, st.Phase)
	assert.Nil(t, st.Speech)
	assert.Contains(t, f.sp.cancelled, id)
	f.finish(t, uid)
	testutil.Eventually(t, func() bool { return f.phaseOf(t, uid) == phaseDone }, 5*time.Second)
	assert.Empty(t, f.prompts(t))
	assert.Empty(t, f.h.calls("agents.cancel"))
}

func (f *convFixture) phaseOf(t *testing.T, uid string) string {
	t.Helper()
	return phaseOf(t, f.v, uid)
}

func TestCancelWordAsksAndOnlyASpokenYesStopsTheAgent(t *testing.T) {
	f := newConv(t, nil)
	f.h.commands["agents.cancel"] = func(json.RawMessage) (any, error) { return nil, nil }
	f.rec.final = "Отмена"
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)
	f.finish(t, uid)

	testutil.Eventually(t, func() bool {
		st := f.v.conversation()
		return st.Confirm == confirmCancel && st.Speech != nil
	}, 5*time.Second)
	assert.Equal(t, []string{"Остановить агента?"}, f.sp.spoken())
	assert.Empty(t, f.prompts(t))
	assert.Empty(t, f.h.calls("agents.cancel"))

	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	f.rec.final = "Да"
	uid = f.listen(t)
	f.say(t, uid, time.Second)
	f.finish(t, uid)

	testutil.Eventually(t, func() bool { return len(f.h.calls("agents.cancel")) == 1 }, 5*time.Second)
	assert.Empty(t, f.v.conversation().Confirm)
	assert.Empty(t, f.prompts(t))
}

func TestSilenceAfterTheCancelQuestionDropsTheRequest(t *testing.T) {
	f := newConv(t, nil)
	f.h.commands["agents.cancel"] = func(json.RawMessage) (any, error) { return nil, nil }
	f.rec.final = "Cancel"
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)
	f.finish(t, uid)
	testutil.Eventually(t, func() bool {
		st := f.v.conversation()
		return st.Confirm == confirmCancel && st.Speech != nil
	}, 5*time.Second)
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})

	f.h.clock.fire(cancelAnswerWait)

	assert.Empty(t, f.v.conversation().Confirm)
	f.rec.final = "да"
	uid = f.listen(t)
	f.say(t, uid, time.Second)
	f.finish(t, uid)
	f.heardPrompt(t, "да")
	assert.Empty(t, f.h.calls("agents.cancel"))
}

func TestFirstInterimMessageIsSpokenOnceAndLaterOnesAreThrottled(t *testing.T) {
	f := newConv(t, nil)
	offset := f.clock(t)
	f.on(t)

	f.works(t, 1, "Сейчас посмотрю, где это вызывается")
	assert.Equal(t, []string{"Понял, сейчас посмотрю."}, f.sp.spoken())
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	assert.Equal(t, convWaiting, f.phase())

	f.works(t, 1, "Теперь поправлю тест")
	assert.Len(t, f.sp.spoken(), 1)

	offset.Store(int64(progressEvery + time.Second))
	f.works(t, 1, "Теперь поправлю тест")
	assert.Len(t, f.sp.spoken(), 2)
}

func TestSoundsOnlySpeaksNoProgress(t *testing.T) {
	f := newConv(t, nil)
	sounds := workSpeechSounds
	_, err := f.v.setSettings(t.Context(), settingsArgs{WorkSpeech: &sounds}, false)
	require.NoError(t, err)
	f.on(t)

	f.works(t, 1, "Сейчас посмотрю")
	f.h.clock.fire(progressQuiet)

	assert.Empty(t, f.sp.spoken())
	assert.True(t, f.v.conversation().Working)
}

func TestQuietTurnGetsOneNeutralPhraseFromTheToolKind(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.works(t, 1, "")

	f.h.clock.fire(progressQuiet)

	assert.Equal(t, []string{"Reading the code."}, f.sp.spoken())
}

func TestPermissionInterruptsProgressSpeech(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.works(t, 1, "Сейчас посмотрю")
	progress := f.v.conversation().Speech.ID

	f.turn(t, 1, statusWaiting)

	st := f.v.conversation()
	assert.Equal(t, convSpeaking, st.Phase)
	assert.Equal(t, "Сделал.", st.Speech.Text)
	assert.Contains(t, f.sp.cancelled, progress)
	assert.False(t, st.Working)
}

func TestBargeInConfirmsAfterHalfASecondOfSpeech(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, true)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	uid := f.listen(t)
	assert.True(t, f.v.conversation().Mic)

	f.say(t, uid, turnChunk)
	st := f.v.conversation()
	assert.True(t, st.Hold)
	assert.Equal(t, convSpeaking, st.Phase)

	f.say(t, uid, turnChunk)
	st = f.v.conversation()
	assert.False(t, st.Hold)
	assert.Equal(t, convListening, st.Phase)
	assert.Nil(t, st.Speech)
	assert.Contains(t, f.sp.cancelled, id)
}

func TestShortNoiseResumesTheSpeechAndSendsNothing(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, true)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	uid := f.listen(t)
	f.say(t, uid, turnChunk)
	require.True(t, f.v.conversation().Hold)

	f.h.clock.fire(bargeResumeAfter)

	st := f.v.conversation()
	assert.False(t, st.Hold)
	assert.Equal(t, convSpeaking, st.Phase)
	assert.Equal(t, id, st.Speech.ID)
	f.hush(t, uid, 4)
	testutil.Never(t, func() bool { return f.v.conversation().SendAt != "" || len(f.prompts(t)) > 0 }, 300*time.Millisecond)
}

func TestSpeakersGetNoVoiceBargeIn(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, false)
	f.on(t)
	uid := f.listen(t)
	f.turn(t, 1, statusDone)

	st := f.v.conversation()
	assert.Equal(t, convSpeaking, st.Phase)
	assert.False(t, st.Barge)
	assert.False(t, st.Mic)
	assert.Empty(t, st.Utterance)
	_, err := f.v.audio(testWorkspace, audioArgs{Utterance: uid, PCM: make([]byte, pcmFor(turnChunk))})
	assert.Error(t, err)
	assert.False(t, f.v.conversation().Hold)
}

func TestPickedHeadsetMicrophoneTurnsBargeInOnForSpeakersAndSurvivesUnplugging(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, false)
	f.on(t)
	mac := microphone{ID: "mac", Name: "MacBook Pro Microphone", Default: true}
	pods := microphone{ID: "pods", Name: "AirPods", Headset: true}
	require.NoError(t, f.v.setMicrophones(t.Context(), microphonesArgs{Devices: []microphone{mac, pods}}, false))
	assert.False(t, f.v.conversation().Barge)

	_, err := f.v.setSettings(t.Context(), settingsArgs{Microphone: &pods.ID}, false)
	require.NoError(t, err)
	st := f.v.conversation()
	assert.True(t, st.Barge)
	assert.Equal(t, "pods", st.Microphone)

	require.NoError(t, f.v.setMicrophones(t.Context(), microphonesArgs{Devices: []microphone{mac}}, false))
	f.v = f.attach(t, newVoice())
	st = f.v.conversation()
	assert.False(t, st.Barge)
	assert.Equal(t, "pods", st.Microphone)
	s, err := f.v.settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "AirPods · not connected, system default is used", microphoneOptions([]microphone{mac}, s.settings)[2].Label)
}

func TestPromptAfterAnInterruptionNamesWhatTheUserHeard(t *testing.T) {
	f := newConv(t, nil)
	f.sp.size = 48000
	f.v.summarizer = func() cleaner { return &fakeCleaner{text: "Первое. Второе. Третье."} }
	f.route(t, true)
	f.rec.final = "Давай дальше"
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	f.v.spoken(spokenArgs{Speech: id, Held: true, PositionMs: 400})
	uid := f.listen(t)
	f.say(t, uid, 2*turnChunk)
	require.Nil(t, f.v.conversation().Speech)

	f.finish(t, uid)

	f.heardPrompt(t, `[Clubmate voice] You were speaking to the user and they interrupted you. They heard: "Первое.". They did not hear: "Второе. Третье.".`+"\n\nДавай дальше")
}

func TestModeSleepsOnlyWhenTheAgentWaitsForTheUser(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, true)
	f.on(t)
	f.works(t, 1, "")
	uid := f.listen(t)

	f.h.clock.fire(turnSleepAfter)
	assert.NotEqual(t, convAsleep, f.phase())
	assert.Equal(t, uid, f.v.conversation().Utterance)

	f.turn(t, 1, statusWaiting)
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	f.h.clock.fire(turnSleepAfter)

	st := f.v.conversation()
	assert.Equal(t, convAsleep, st.Phase)
	assert.Equal(t, asleepSilence, st.AsleepWhy)
	assert.False(t, st.Mic)
}

func TestAnotherAppRecordingPutsTheModeAsleep(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	uid := f.listen(t)

	_, err := f.v.setMicBusy(micArgs{Busy: true}, false)

	require.NoError(t, err)
	st := f.v.conversation()
	assert.Equal(t, convAsleep, st.Phase)
	assert.Equal(t, asleepCall, st.AsleepWhy)
	assert.Empty(t, st.Utterance)
	assert.Equal(t, phaseCancelled, f.phaseOf(t, uid))
}

func TestRouteAndMicrophoneReportsAreUserOnly(t *testing.T) {
	f := newConv(t, nil)
	for _, id := range []string{"voice.conversation-route", "voice.conversation-mic"} {
		_, err := f.v.command(t.Context(), nil, pluginsdk.CommandRun{ID: id, Agent: true, Args: raw(t, map[string]bool{"headphones": true, "busy": true})})
		assert.ErrorIs(t, err, errConvUserOnly, id)
	}
}

func TestRestartKeepsTheLiveSettingsAndTheMode(t *testing.T) {
	f := newConv(t, nil)
	sounds := workSpeechSounds
	_, err := f.v.setSettings(t.Context(), settingsArgs{WorkSpeech: &sounds}, false)
	require.NoError(t, err)
	f.on(t)

	f.v = f.attach(t, newVoice())

	s, _, err := f.v.loadSettings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, workSpeechSounds, s.WorkSpeech)
	st := f.v.conversation()
	assert.Equal(t, convWaiting, st.Phase)
}

func TestEscapeDropsThePhraseAndTheMicrophoneStaysOpen(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)

	require.NoError(t, f.v.cancel(testWorkspace, uid))

	st := f.v.conversation()
	assert.Empty(t, f.prompts(t))
	assert.Empty(t, st.Utterance)
	assert.Equal(t, convListening, st.Phase)
	assert.True(t, st.Mic)
	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "mac", Section: "agents"}, Mode: modeConversation})
	require.NoError(t, err)
	assert.NotEmpty(t, res.Utterance)
}

func TestMicrophoneNoteShowsOnlyAtTheFirstTurnOn(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	assert.True(t, f.v.conversation().FirstRun)

	f.v.conversationOff()
	f.on(t)

	assert.False(t, f.v.conversation().FirstRun)
}

func TestSoundsAreOnUntilTheUserTurnsThemOff(t *testing.T) {
	f := newConv(t, nil)
	s, _, err := f.v.loadSettings(t.Context())
	require.NoError(t, err)
	assert.True(t, *s.Sounds)
	off := false

	res, err := f.v.setSettings(t.Context(), settingsArgs{Sounds: &off}, false)

	require.NoError(t, err)
	assert.False(t, *res.Sounds)
}

func TestSpeakerBargeNeedsReportedEchoCancellationAndTheSetting(t *testing.T) {
	f := newConv(t, nil)
	_, err := f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	f.on(t)
	f.turn(t, 1, statusDone)

	st := f.v.conversation()
	assert.True(t, st.CancelEcho)
	assert.True(t, st.Barge)
	assert.True(t, st.Mic)

	_, err = f.v.setRoute(routeArgs{}, false)
	require.NoError(t, err)
	assert.False(t, f.v.conversation().Barge)

	_, err = f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	off := false
	_, err = f.v.setSettings(t.Context(), settingsArgs{SpeakerBarge: &off}, false)
	require.NoError(t, err)
	st = f.v.conversation()
	assert.False(t, st.CancelEcho)
	assert.False(t, st.Barge)

	_, err = f.v.setRoute(routeArgs{Headphones: true, Echo: true}, false)
	require.NoError(t, err)
	st = f.v.conversation()
	assert.False(t, st.Echo)
	assert.True(t, st.Barge)
}

func TestSpeakerVoiceOnsetIsIgnoredWhileTheCancellerWarmsUp(t *testing.T) {
	f := newConv(t, nil)
	offset := f.clock(t)
	_, err := f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	_, err = f.v.speechAudio(t.Context(), speechArgs{Speech: id})
	require.NoError(t, err)
	uid := f.listen(t)

	f.say(t, uid, 2*turnChunk)
	assert.Equal(t, convSpeaking, f.phase())
	assert.False(t, f.v.conversation().Hold)
	assert.NotContains(t, f.sp.cancelled, id)

	offset.Store(int64(bargeWarmUp))
	f.say(t, uid, 2*turnChunk)
	assert.Equal(t, convListening, f.phase())
	assert.Contains(t, f.sp.cancelled, id)
}

func TestEchoHeardOnlyWhileTheCancellerWarmsUpIsNeverSent(t *testing.T) {
	f := newConv(t, nil)
	f.clock(t)
	_, err := f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	_, err = f.v.speechAudio(t.Context(), speechArgs{Speech: id})
	require.NoError(t, err)
	uid := f.listen(t)
	f.rec.final = "delete the branch"

	f.say(t, uid, 2*turnChunk)
	f.rec.mu.Lock()
	streams := len(f.rec.sizes)
	f.rec.mu.Unlock()
	assert.Equal(t, 1, streams)
	f.v.spoken(spokenArgs{Speech: id})
	f.hush(t, uid, 30)

	testutil.Never(t, func() bool { return f.v.conversation().SendAt != "" || len(f.prompts(t)) > 0 }, 300*time.Millisecond)
}

func TestATurnEndedWhileTheCancellerWarmsUpSendsNothing(t *testing.T) {
	f := newConv(t, nil)
	f.clock(t)
	_, err := f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	f.on(t)
	f.turn(t, 1, statusDone)
	_, err = f.v.speechAudio(t.Context(), speechArgs{Speech: f.v.conversation().Speech.ID})
	require.NoError(t, err)
	uid := f.listen(t)
	f.rec.final = "delete the branch"

	f.say(t, uid, 2*turnChunk)
	f.finish(t, uid)

	testutil.Never(t, func() bool { return len(f.prompts(t)) > 0 }, 300*time.Millisecond)
}

func TestSpeakerStopWordInterruptsDuringWarmUp(t *testing.T) {
	f := newConv(t, nil)
	f.clock(t)
	_, err := f.v.setRoute(routeArgs{Echo: true}, false)
	require.NoError(t, err)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID
	_, err = f.v.speechAudio(t.Context(), speechArgs{Speech: id})
	require.NoError(t, err)
	uid := f.listen(t)

	f.say(t, uid, turnChunk)
	f.rec.partial = "стоп"
	f.say(t, uid, turnChunk)

	assert.Equal(t, convListening, f.phase())
	assert.Contains(t, f.sp.cancelled, id)
}
