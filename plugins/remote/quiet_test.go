package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/apns"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func TestQuietDecisionHoldsForLiveAndReplay(t *testing.T) {
	f := newFixture(t)
	f.withRelay(t)
	streaming := f.pair(t, "phone-a")
	f.setPushToken(t, f.pairNamed(t, "phone-b"), "bb02", apns.EnvProduction)
	ev := notifyEvent(`{"id":"ntf_1","message":"m","kind":"done"}`)
	ev.Seq = 1
	f.backend.events = []pluginsdk.Event{ev}
	body, live := f.openEvents(t, streaming, "")
	frame(t, live)
	streamID(t, live)
	f.srv.presence = fixedPresence(true)

	(&app{ctx: t.Context(), srv: f.srv}).busEvent(t.Context(), nil, "", ev)
	want := `{"id":"ntf_1","message":"m","kind":"done","quiet":true}`
	assert.JSONEq(t, want, string(payloadOf(t, frame(t, live))))
	body.Body.Close()
	testutil.Eventually(t, func() bool { return !f.srv.hub.connected("phone-a") }, 10*time.Second)
	f.clock.advance(streamGrace)
	f.srv.presence = fixedPresence(false)
	res := f.pushNotification(t, string(ev.Payload))

	assert.Equal(t, "phone-b 200 quiet, at the Mac", res.Summary)
	_, replay := f.openEvents(t, streaming, "0")
	frame(t, replay)
	streamID(t, replay)
	assert.JSONEq(t, want, string(payloadOf(t, frame(t, replay))))
}

func TestFailedEscalationIsTriedAgain(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	f.backend.sessions = json.RawMessage(`[{"id":"agt_1","needsYou":true}]`)
	f.srv.presence = fixedPresence(true)
	f.pushNotification(t, `{"id":"ntf_1","session":"agt_1","message":"m","kind":"question"}`)
	f.srv.presence = fixedPresence(false)
	relay.reply = `{"status":500,"reason":"InternalServerError"}`

	f.srv.escalate(t.Context(), true)
	relay.reply = `{"status":200,"reason":""}`
	f.srv.escalate(t.Context(), true)
	assert.Len(t, relay.requests(), 1, "waits before it tries again")
	f.clock.advance(20 * time.Second)
	f.srv.escalate(t.Context(), true)

	assert.Len(t, relay.requests(), 2)
	assert.Empty(t, f.srv.quiet.pending(t.Context()))
}

func TestFailedEscalationKeepsADroppedEntryGone(t *testing.T) {
	f := newFixture(t)
	f.srv.quiet.hold(t.Context(), notifyPayload{ID: "ntf_1", Session: "agt_1", Kind: "question"}, true)
	e := f.srv.quiet.pending(t.Context())[0]
	f.srv.quiet.drop(t.Context(), "ntf_1")

	f.srv.quiet.failed(t.Context(), e)

	assert.Empty(t, f.srv.quiet.pending(t.Context()))
}

func TestQuietDecisionSurvivesARestart(t *testing.T) {
	f := newFixture(t)
	f.srv.quiet.decide(t.Context(), "ntf_1", func() bool { return true })
	restarted := newQuietLog(f.kv, f.clock.Now)

	assert.True(t, restarted.quieted(t.Context(), "ntf_1"))
	assert.True(t, restarted.decide(t.Context(), "ntf_1", func() bool { return false }))
	f.clock.advance(pushMaxAge + time.Second)
	assert.False(t, restarted.quieted(t.Context(), "ntf_1"))
	assert.False(t, restarted.decide(t.Context(), "ntf_1", func() bool { return false }))
}

func apsOf(t *testing.T, c relayCall) map[string]any {
	t.Helper()
	payload, ok := c.body["payload"].(map[string]any)
	require.True(t, ok)
	aps, ok := payload["aps"].(map[string]any)
	require.True(t, ok)
	return aps
}

func payloadOf(t *testing.T, fr string) json.RawMessage {
	t.Helper()
	var got wireEvent
	require.NoError(t, json.Unmarshal([]byte(strings.SplitN(fr, "data: ", 2)[1]), &got))
	return got.Payload
}

func TestCompanionOpenCountsAsPresentForAMinuteAfterItCloses(t *testing.T) {
	f := newFixture(t)
	valid := func() bool { return true }
	probe, _ := f.srv.hub.open("ipad", "tailnet", true, valid)
	assert.False(t, f.srv.present(), "a probe stream is no presence")

	open, _ := f.srv.hub.open("ipad", "tailnet", false, valid)
	assert.True(t, f.srv.present())
	f.srv.hub.close(open)
	f.srv.hub.close(probe)
	assert.True(t, f.srv.present())
	assert.False(t, f.srv.presentNow(false), "the grace is only for what is kept")
	f.clock.advance(streamGrace + time.Second)
	assert.False(t, f.srv.present())

	f.srv.startedAt = f.clock.Now()
	assert.True(t, f.srv.present(), "the plugin just started")
}

func TestDoneWhileTheCompanionIsOpenOnTheIPadIsNotPushedToThePhone(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	ipad, _ := f.srv.hub.open("ipad", "tailnet", false, func() bool { return true })
	t.Cleanup(func() { f.srv.hub.close(ipad) })

	res := f.pushNotification(t, `{"id":"ntf_1","session":"agt_1","message":"m","kind":"done","quiet":true}`)

	assert.Equal(t, summaryHere, res.Summary)
	assert.Empty(t, relay.requests())
	assert.Empty(t, f.srv.quiet.pending(t.Context()))
}

func TestDoneRightAfterTheCompanionClosedIsStillPushed(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	refresh, _ := f.srv.hub.open("phone", "tailnet", false, func() bool { return true })
	f.srv.hub.close(refresh)

	res := f.pushNotification(t, `{"id":"ntf_1","session":"agt_1","message":"m","kind":"done"}`)

	assert.Equal(t, "phone 200", res.Summary)
	require.Len(t, relay.requests(), 1)
	assert.Equal(t, alertSound, apsOf(t, relay.requests()[0])["sound"])
}

func TestTerminalQuestionWhilePresentGoesQuietSinceNothingCanEscalateIt(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	f.srv.presence = fixedPresence(true)

	res := f.pushNotification(t, `{"id":"ntf_1","session":"ses_term","message":"m","kind":"question"}`)

	assert.Equal(t, "phone 200 quiet, at the Mac", res.Summary)
	require.Len(t, relay.requests(), 1)
	assert.NotContains(t, apsOf(t, relay.requests()[0]), "sound")
}

func TestHeldQuestionNudgesQuietAtTenMinutesAndRingsOnceAway(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	f.backend.sessions = json.RawMessage(`[{"id":"agt_1","needsYou":true}]`)
	f.srv.presence = fixedPresence(true)
	ts := f.clock.Now().Format(time.RFC3339)
	f.pushNotification(t, `{"id":"ntf_1","session":"agt_1","message":"m","kind":"question","ts":"`+ts+`"}`)
	f.srv.escalate(t.Context(), true)
	assert.Empty(t, relay.requests())

	f.clock.advance(nudgeAfter)
	f.srv.escalate(t.Context(), true)
	f.srv.escalate(t.Context(), true)
	require.Len(t, relay.requests(), 1)
	assert.NotContains(t, apsOf(t, relay.requests()[0]), "sound")

	f.clock.advance(2 * time.Hour)
	f.srv.quiet = newQuietLog(f.kv, f.clock.Now)
	f.srv.escalate(t.Context(), true)
	require.Len(t, relay.requests(), 1, "the nudge survives a restart")
	f.srv.presence = fixedPresence(false)
	f.srv.escalate(t.Context(), true)

	require.Len(t, relay.requests(), 2)
	assert.Equal(t, alertSound, apsOf(t, relay.requests()[1])["sound"])
	assert.Empty(t, f.srv.quiet.pending(t.Context()))
}

type testPresence struct {
	here  bool
	input time.Time
}

func (p *testPresence) atMac() bool {
	return p.here
}

func (p *testPresence) inputSince(t time.Time) bool {
	return p.input.After(t)
}

func TestUnseenDoneGoesWithSoundOnceAwayAndSeenOnesAreDropped(t *testing.T) {
	wentOn := func(f *fixture, _ *testPresence) {
		f.srv.quiet.resolved(context.Background(), agentsapi.Changed{Session: "agt_1", Kind: changeResolved, RequestKind: requestEnd})
	}
	for _, tc := range []struct {
		name   string
		agent  bool
		seen   func(f *fixture, p *testPresence)
		pushes int
	}{
		{"unseen", false, func(*fixture, *testPresence) {}, 1},
		{"touched the Mac after it", false, func(f *fixture, p *testPresence) { p.input = f.clock.Now() }, 0},
		{"opened the Companion after it", false, func(f *fixture, _ *testPresence) {
			st, _ := f.srv.hub.open("ipad", "tailnet", false, func() bool { return true })
			f.srv.hub.close(st)
		}, 0},
		{"the session went on", false, wentOn, 0},
		{"an agent's own post after the session went on", true, wentOn, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			relay := f.withRelay(t)
			f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
			p := &testPresence{here: true, input: f.clock.Now()}
			f.srv.presence = p
			f.clock.advance(time.Second)
			res := f.pushNotification(t, fmt.Sprintf(`{"id":"ntf_1","session":"agt_1","message":"m","kind":"done","agent":%t}`, tc.agent))
			assert.Equal(t, summaryHere, res.Summary)

			f.clock.advance(time.Minute)
			tc.seen(f, p)
			f.srv.escalate(t.Context(), true)
			assert.Empty(t, relay.requests(), "nothing while you are here")
			p.here = false
			f.clock.advance(streamGrace)
			f.srv.escalate(t.Context(), true)

			require.Len(t, relay.requests(), tc.pushes)
			if tc.pushes > 0 {
				assert.Equal(t, alertSound, apsOf(t, relay.requests()[0])["sound"])
			}
			assert.Empty(t, f.srv.quiet.pending(t.Context()))
		})
	}
}
