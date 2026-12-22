package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

const phoneDevice = "dev_phone"

func (f *convFixture) onPhone(t *testing.T) {
	t.Helper()
	_, err := f.v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.conversation-set", Via: pluginsdk.ViaRemote, Args: raw(t, conversationSetArgs{Workspace: testWorkspace, Session: turnSessionID, On: true, Device: phoneDevice})})
	require.NoError(t, err)
}

func (f *convFixture) phoneListen(t *testing.T) string {
	t.Helper()
	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "phone", Section: "agents"}, Mode: modeConversation, Gate: gateClient, phone: true})
	require.NoError(t, err)
	require.NotEmpty(t, res.Utterance)
	return res.Utterance
}

func (f *convFixture) phoneAudio(t *testing.T, uid string, args audioArgs) {
	t.Helper()
	args.Utterance = uid
	_, err := f.v.audio(testWorkspace, args)
	require.NoError(t, err)
}

func TestTheModeMovesBetweenTheMacAndThePhone(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	f.turn(t, 1, statusDone)
	id := f.v.conversation().Speech.ID

	f.onPhone(t)

	st := f.v.conversation()
	assert.Equal(t, ownerPhone, st.Owner)
	assert.Equal(t, phoneDevice, st.OwnerDevice)
	assert.Equal(t, turnSessionID, st.Session)
	assert.True(t, st.Barge)
	assert.Contains(t, f.sp.cancelled, id)
	_, err := f.v.speechAudio(t.Context(), speechArgs{Speech: id})
	assert.ErrorIs(t, err, errConvOwner)
	_, err = f.v.start(t.Context(), testWorkspace, startArgs{Mode: modeConversation})
	assert.ErrorIs(t, err, errConvOwner)

	f.on(t)

	st = f.v.conversation()
	assert.Equal(t, ownerMac, st.Owner)
	assert.Empty(t, st.OwnerDevice)
	_, err = f.v.setRoute(routeArgs{Headphones: true, phone: true}, false)
	assert.ErrorIs(t, err, errConvOwner)
}

func TestThePhoneNeedsADeviceToTakeTheMode(t *testing.T) {
	f := newConv(t, nil)

	_, err := f.v.setConversation(t.Context(), conversationSetArgs{Workspace: testWorkspace, Session: turnSessionID, On: true, phone: true}, false)

	assert.ErrorIs(t, err, errConvNoDevice)
	assert.Equal(t, convOff, f.phase())
}

func TestTheMacFocusDoesNotPauseAPhoneOwnedMode(t *testing.T) {
	f := newConv(t, nil)
	f.onPhone(t)

	_, err := f.v.setActive(activeArgs{Active: false}, false)
	require.NoError(t, err)

	assert.False(t, f.v.conversation().Paused)
	f.on(t)
	assert.True(t, f.v.conversation().Paused)
}

func TestAClientGatedTurnEndsBySilenceMs(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial = "закоммить изменения"
	f.onPhone(t)
	uid := f.phoneListen(t)

	f.phoneAudio(t, uid, audioArgs{PCM: bytes.Repeat([]byte{0x10}, pcmFor(time.Second)), Speech: true, Seq: 1})
	assert.Equal(t, convListening, f.phase())
	f.phoneAudio(t, uid, audioArgs{SilenceMs: 900, Seq: 2})
	assert.False(t, f.ending(uid))
	f.phoneAudio(t, uid, audioArgs{SilenceMs: 100, Seq: 3})

	assert.True(t, f.ending(uid))
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)
}

func TestARepeatedSeqIsFedOnce(t *testing.T) {
	f := newConv(t, nil)
	f.onPhone(t)
	uid := f.phoneListen(t)
	pcm := bytes.Repeat([]byte{0x10}, pcmFor(320*time.Millisecond))

	f.phoneAudio(t, uid, audioArgs{PCM: pcm, Speech: true, Seq: 1})
	f.phoneAudio(t, uid, audioArgs{PCM: pcm, Speech: true, Seq: 1})

	f.v.mu.Lock()
	defer f.v.mu.Unlock()
	assert.Equal(t, len(pcm), f.v.utterances[uid].audioBytes)
}

func TestMuteClosesTheMicrophoneAndUnmuteWakesAnAsleepMode(t *testing.T) {
	f := newConv(t, nil)
	f.onPhone(t)
	f.phoneListen(t)
	muted, open := true, false

	_, err := f.v.setMicBusy(micArgs{Muted: &muted, phone: true}, false)
	require.NoError(t, err)

	st := f.v.conversation()
	assert.True(t, st.Muted)
	assert.False(t, st.Mic)
	assert.Empty(t, st.Utterance)
	_, err = f.v.start(t.Context(), testWorkspace, startArgs{Mode: modeConversation, Gate: gateClient, phone: true})
	assert.ErrorIs(t, err, errConvMuted)

	_, err = f.v.setMicBusy(micArgs{Muted: &open, phone: true}, false)
	require.NoError(t, err)
	_, err = f.v.setMicBusy(micArgs{Busy: true, phone: true}, false)
	require.NoError(t, err)
	assert.Equal(t, convAsleep, f.phase())
	assert.Equal(t, asleepCall, f.v.conversation().AsleepWhy)

	_, err = f.v.setMicBusy(micArgs{Muted: &open, phone: true}, false)
	require.NoError(t, err)

	st = f.v.conversation()
	assert.NotEqual(t, convAsleep, st.Phase)
	assert.True(t, st.Mic)
}

func TestMuteInTheUndoWindowStillSendsThePhrase(t *testing.T) {
	f := newConv(t, nil)
	f.rec.partial, f.rec.finals = "закоммить изменения", []string{"Закоммить изменения", "и запушь"}
	f.on(t)
	uid := f.listen(t)
	f.say(t, uid, time.Second)
	f.hush(t, uid, 4)
	testutil.Eventually(t, func() bool { return f.v.conversation().SendAt != "" }, 5*time.Second)
	muted := true

	_, err := f.v.setMicBusy(micArgs{Muted: &muted}, false)
	require.NoError(t, err)
	f.say(t, uid, time.Second)
	f.h.clock.fire(sendAfters[defaultSendAfter])

	testutil.Eventually(t, func() bool { return len(f.prompts(t)) == 1 }, 5*time.Second)
	assert.Equal(t, "Закоммить изменения", f.prompts(t)[0].Text)
	assert.False(t, f.v.conversation().Mic)
}

func TestAMutedModeStillSpeaksTheAnswer(t *testing.T) {
	f := newConv(t, nil)
	f.on(t)
	muted := true
	_, err := f.v.setMicBusy(micArgs{Muted: &muted}, false)
	require.NoError(t, err)

	f.turn(t, 2, "done")

	testutil.Eventually(t, func() bool { return f.phase() == convSpeaking }, 5*time.Second)
	assert.False(t, f.v.conversation().Mic)
	f.v.spoken(spokenArgs{Speech: f.playAll(t)})
	st := f.v.conversation()
	assert.Equal(t, convListening, st.Phase)
	assert.True(t, st.Muted)
	assert.False(t, st.Mic)
}

func TestOwnerAndMutedSurviveARestart(t *testing.T) {
	f := newConv(t, nil)
	f.onPhone(t)
	muted := true
	_, err := f.v.setMicBusy(micArgs{Muted: &muted, phone: true}, false)
	require.NoError(t, err)

	f.v = f.attach(t, newVoice())

	st := f.v.conversation()
	assert.Equal(t, ownerPhone, st.Owner)
	assert.Equal(t, phoneDevice, st.OwnerDevice)
	assert.True(t, st.Muted)
	assert.False(t, st.Mic)
}

func TestDictationWorksWhileAPhoneOwnsTheMode(t *testing.T) {
	f := newConv(t, nil)
	f.onPhone(t)

	res, err := f.v.start(t.Context(), testWorkspace, startArgs{Pointer: Pointer{Device: "phone", Section: "agents"}, Mode: modeDictation})

	require.NoError(t, err)
	assert.NotEmpty(t, res.Utterance)
}
