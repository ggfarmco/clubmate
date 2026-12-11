package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/apns"
	"clubmate/pkg/pluginsdk"
)

func TestQuietDecisionHoldsForLiveAndReplay(t *testing.T) {
	f := newFixture(t)
	f.withRelay(t)
	streaming := f.pair(t, "phone-a")
	f.setPushToken(t, f.pairNamed(t, "phone-b"), "bb02", apns.EnvProduction)
	ev := notifyEvent(`{"id":"ntf_1","message":"m","kind":"done"}`)
	ev.Seq = 1
	f.backend.events = []pluginsdk.Event{ev}
	_, live := f.openEvents(t, streaming, "")
	frame(t, live)
	streamID(t, live)
	f.srv.presence = fixedPresence(true)

	(&app{ctx: t.Context(), srv: f.srv}).busEvent(t.Context(), nil, "", ev)
	f.srv.presence = fixedPresence(false)
	res := f.pushNotification(t, string(ev.Payload))

	want := `{"id":"ntf_1","message":"m","kind":"done","quiet":true}`
	assert.JSONEq(t, want, string(payloadOf(t, frame(t, live))))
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
	assert.Len(t, relay.requests(), 2, "waits before it tries again")
	f.clock.advance(20 * time.Second)
	f.srv.escalate(t.Context(), true)

	assert.Len(t, relay.requests(), 3)
	assert.Empty(t, f.srv.quiet.pending(t.Context()))
}

func TestFailedEscalationKeepsADroppedEntryGone(t *testing.T) {
	f := newFixture(t)
	f.srv.quiet.hold(t.Context(), notifyPayload{ID: "ntf_1", Session: "agt_1", Kind: "question"})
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

func payloadOf(t *testing.T, fr string) json.RawMessage {
	t.Helper()
	var got wireEvent
	require.NoError(t, json.Unmarshal([]byte(strings.SplitN(fr, "data: ", 2)[1]), &got))
	return got.Payload
}
