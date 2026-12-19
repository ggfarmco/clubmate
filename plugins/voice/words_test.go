package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

type heldCleaner struct {
	fakeCleaner
	release chan struct{}
}

func (c *heldCleaner) Clean(ctx context.Context, text string) (string, error) {
	<-c.release
	return c.fakeCleaner.Clean(ctx, text)
}

func (f *convFixture) autoEnd(t *testing.T, uid string) {
	t.Helper()
	f.say(t, uid, time.Second)
	f.hush(t, uid, 4)
}

func (f *convFixture) sendPhrase(t *testing.T, final string) {
	t.Helper()
	f.rec.final = final
	uid := f.listen(t)
	f.say(t, uid, time.Second)
	f.finish(t, uid)
	testutil.Eventually(t, func() bool { return f.phaseOf(t, uid) == phaseDone }, 5*time.Second)
}

func TestMuteWordMutesAtTheEndOfThePhraseAndSendsNothing(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial, f.rec.final = "мьют", "Мьют."
	f.on(t)
	uid := f.listen(t)

	f.autoEnd(t, uid)

	testutil.Eventually(t, func() bool { return f.v.conversation().Muted }, 5*time.Second)
	st := f.v.conversation()
	assert.False(t, st.Mic)
	assert.Empty(t, st.SendAt)
	assert.Equal(t, phaseCancelled, f.phaseOf(t, uid))
	f.h.clock.fire(sendAfters[defaultSendAfter])
	assert.Empty(t, f.prompts(t))
	assert.Empty(t, f.sp.spoken())
}

func TestMuteWordInTheUndoWindowDropsThePendingPhrase(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial, f.rec.finals = "посмотри логи", []string{"Посмотри логи", "Выключи микрофон"}
	f.on(t)
	uid := f.listen(t)
	f.autoEnd(t, uid)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)

	f.autoEnd(t, uid)

	testutil.Eventually(t, func() bool { return f.v.conversation().Muted }, 5*time.Second)
	f.h.clock.fire(sendAfters[defaultSendAfter])
	assert.Equal(t, phaseCancelled, f.phaseOf(t, uid))
	assert.Empty(t, f.prompts(t))
}

func TestQuietWordInTheUndoWindowSendsThePhraseAndMakesTheModeTextOnly(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial, f.rec.finals = "посмотри логи", []string{"Посмотри логи", "Только текстом"}
	f.on(t)
	uid := f.listen(t)
	f.autoEnd(t, uid)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)

	f.autoEnd(t, uid)
	testutil.Eventually(t, func() bool { return f.v.conversation().Quiet }, 5*time.Second)
	f.h.clock.fire(sendAfters[defaultSendAfter])

	f.heardPrompt(t, "Посмотри логи")
}

func TestQuietModeStopsTheSpeechSpeaksNoAnswerRingsTheChimeAndSurvivesARestart(t *testing.T) {
	f := newConv(t, nil)
	f.route(t, true)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID

	st, err := f.v.setQuietArgs(quietArgs{Quiet: true}, false)

	require.NoError(t, err)
	assert.True(t, st.Quiet)
	assert.Nil(t, st.Speech)
	assert.Contains(t, f.sp.cancelled, id)
	f.v = f.attach(t, newVoice())
	require.True(t, f.v.conversation().Quiet)
	chime := f.v.conversation().Chime
	f.turn(t, 2, statusDone)
	assert.Len(t, f.sp.spoken(), 1)
	assert.Equal(t, chime+1, f.v.conversation().Chime)
	assert.Equal(t, convListening, f.phase())
}

func TestSpeakWordEndsTheTextOnlyMode(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.v.setQuiet(true)

	f.sendPhrase(t, "Говори.")

	testutil.Eventually(t, func() bool { return !f.v.conversation().Quiet }, 5*time.Second)
	assert.Equal(t, []string{"Хорошо."}, f.sp.spoken())
	assert.Empty(t, f.prompts(t))
}

func TestSendAfterSettingSetsTheUndoWindowAndSurvivesARestart(t *testing.T) {
	f := newConv(t, nil)
	half := "0.5"
	_, err := f.v.setSettings(t.Context(), settingsArgs{SendAfter: &half}, false)
	require.NoError(t, err)
	f.v = f.attach(t, newVoice())
	f.rec.partial, f.rec.final = "посмотри логи", "Посмотри логи"
	f.on(t)
	uid := f.listen(t)
	f.autoEnd(t, uid)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)

	assert.Equal(t, 500, f.v.conversation().UndoMs)
	f.h.clock.fire(500 * time.Millisecond)

	f.heardPrompt(t, "Посмотри логи")
}

func TestSpokenPromptGetsAnAcknowledgementAndTheFirstInterimTextRightAfterIsNotSpoken(t *testing.T) {
	f := newConv(t, nil)
	offset := f.clock(t)
	f.v.acker = func() cleaner { return &fakeCleaner{text: "Сейчас посмотрю логи."} }
	f.on(t)

	f.sendPhrase(t, "Посмотри логи")

	testutil.Eventually(t, func() bool { return len(f.sp.spoken()) == 1 }, 5*time.Second)
	assert.Equal(t, []string{"Сейчас посмотрю логи."}, f.sp.spoken())
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	f.works(t, 1, "Посмотрю логи сервера")
	assert.Len(t, f.sp.spoken(), 1)
	offset.Store(int64(ackGap + time.Second))
	f.works(t, 1, "Теперь поправлю тест")
	assert.Len(t, f.sp.spoken(), 2)
}

func TestAcknowledgementFallsBackToAFixedPhrase(t *testing.T) {
	f := newConv(t, nil)
	f.v.acker = func() cleaner { return &fakeCleaner{err: context.DeadlineExceeded} }
	f.on(t)

	f.sendPhrase(t, "Посмотри логи")

	testutil.Eventually(t, func() bool { return len(f.sp.spoken()) == 1 }, 5*time.Second)
	assert.Equal(t, []string{ackFixed[true]}, f.sp.spoken())
}

func TestAcknowledgementIsDroppedWhenTheAnswerCameFirst(t *testing.T) {
	f := newConv(t, nil)
	held := &heldCleaner{fakeCleaner: fakeCleaner{text: "Сейчас посмотрю логи."}, release: make(chan struct{})}
	f.v.acker = func() cleaner { return held }
	f.on(t)
	f.sendPhrase(t, "Посмотри логи")

	f.turn(t, 1, statusDone)
	close(held.release)

	testutil.Never(t, func() bool { return len(f.sp.spoken()) > 1 }, 200*time.Millisecond)
	assert.Equal(t, []string{"Сделал."}, f.sp.spoken())
}

func TestUnfinishedTurnAfterASpokenPromptIsSpoken(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.sendPhrase(t, "Запусти двух помощников")

	f.v.onTurn(t.Context(), agentsapi.Turn{Workspace: testWorkspace, Session: turnSessionID, Turn: 1, Status: statusDone, Reply: "Запустил двух помощников, жду их."})

	assert.Equal(t, []string{"Запустил двух помощников, жду их."}, f.sp.spoken())
	assert.True(t, f.v.conversation().Working)
}

func TestCallMakesTheModeTextOnlyUntilItEndsAndLeavesTheUsersTextOnly(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	_, err := f.v.setActive(activeArgs{Active: false}, false)
	require.NoError(t, err)
	_, err = f.v.setMicBusy(micArgs{Busy: true}, false)
	require.NoError(t, err)
	require.True(t, f.v.conversation().CallQuiet)
	f.turn(t, 1, statusDone)

	_, err = f.v.setActive(activeArgs{Active: true}, false)

	require.NoError(t, err)
	assert.Empty(t, f.sp.spoken())
	_, err = f.v.setMicBusy(micArgs{Busy: false}, false)
	require.NoError(t, err)
	assert.False(t, f.v.conversation().CallQuiet)
	f.turn(t, 2, statusDone)
	assert.Len(t, f.sp.spoken(), 1)
	f.v.setQuiet(true)
	_, err = f.v.setMicBusy(micArgs{Busy: true}, false)
	require.NoError(t, err)
	_, err = f.v.setMicBusy(micArgs{Busy: false}, false)
	require.NoError(t, err)
	assert.True(t, f.v.conversation().Quiet)
}

func TestCleanersAreStartedOutsideTheConversationLock(t *testing.T) {
	f := newConv(t, nil)
	var made, locked atomic.Int32
	probe := func() cleaner {
		made.Add(1)
		if f.v.conv.mu.TryLock() {
			f.v.conv.mu.Unlock()
		} else {
			locked.Add(1)
		}
		return &fakeCleaner{text: "."}
	}
	f.v.summarizer, f.v.progressor, f.v.acker = probe, probe, probe
	f.on(t)
	require.EqualValues(t, 3, made.Load())

	f.sendPhrase(t, "Посмотри логи")
	require.NotNil(t, f.v.takeProgressor())
	f.turn(t, 1, statusDone)

	testutil.Eventually(t, func() bool { return made.Load() == 6 }, 5*time.Second)
	assert.Zero(t, locked.Load())
}
