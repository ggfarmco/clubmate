package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

func (f *fixture) openLine(t *testing.T, id string) *stream {
	t.Helper()
	d, ok := f.srv.devices.byID(id)
	require.True(t, ok)
	st, ok := f.srv.hub.openLine(d, pathTailnet, func() bool { return true })
	require.True(t, ok)
	return st
}

func told(st *stream, front bool) contract.ClientState {
	return contract.ClientState{Device: st.device, Line: st.id, Front: front, Admission: &st.line}
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestAPhoneGetsItsPushUnlessItsLineShowsTheAppInFront(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.srv.lineWait = 20 * time.Millisecond
	f.setPushToken(t, f.pairNamed(t, "phone"), "ab01", "production")
	f.backend.sessions = []byte(`[{"id":"agt_1","needsYou":true}]`)
	hub := f.srv.hub
	done := `{"id":"ntf_1","session":"agt_1","kind":"done","message":"Ready"}`
	pushed := func() bool { return len(relay.requests()) > 0 }

	line := f.openLine(t, "phone")
	hub.tell(told(line, true))
	for range 36 {
		f.clock.add(5 * time.Second)
		hub.heard(line)
	}
	assert.Equal(t, summaryHere, f.pushNotification(t, done).Summary, "three minutes without a touch")
	f.clock.add(5 * time.Second)
	hub.heard(line)
	hub.tell(told(line, false))
	f.srv.escalate(t.Context(), true)
	assert.False(t, pushed(), "the app showed it while it was in front")

	f.pushNotification(t, `{"id":"ntf_2","session":"agt_1","kind":"done","message":"Ready"}`)
	require.Len(t, relay.requests(), 1, "in the back counts at once")
	assert.Equal(t, map[string]any{"workspace": "prj_1", "route": "agents.session", "params": map[string]any{"session": "agt_1"}}, relay.requests()[0].body["payload"].(map[string]any)["place"])

	hub.tell(told(line, true))
	f.pushNotification(t, `{"id":"ntf_3","session":"fc_1","kind":"needs-input","message":"cut","always":true}`)
	testutil.Eventually(t, func() bool { return len(relay.requests()) == 2 }, time.Second)
	f.pushNotification(t, `{"id":"ntf_4","session":"agt_1","kind":"done","message":"cut"}`)
	f.clock.add(lineQuiet + streamGrace - time.Second)
	assert.True(t, f.srv.present(), "60 s run after the line stopped")
	f.clock.add(2 * time.Second)
	assert.False(t, f.srv.present())
	f.srv.escalate(t.Context(), true)
	assert.Len(t, relay.requests(), 3, "what was posted into a cut line comes as a push")
	hub.close(line)
	assert.False(t, f.srv.present())
}

func TestADeviceCommandIsAboutTheDeviceOfItsLine(t *testing.T) {
	f := newFixture(t)
	f.pair(t, "phone")
	a := &app{srv: f.srv}
	run := func(by pluginsdk.Subject, caller string) error {
		_, err := a.command(t.Context(), pluginsdk.CommandRun{ID: devicePushTokenCommand, By: by, Caller: caller, Args: []byte(`{"token":"ab01","environment":"production"}`)})
		return err
	}
	require.ErrorIs(t, run(pluginsdk.Subject{Kind: "app", Local: true, Device: "mac"}, ""), errNotADevice)
	require.ErrorIs(t, run(pluginsdk.Subject{Kind: "app", Device: "phone"}, "agt_1"), errNotADevice)
	require.ErrorIs(t, run(pluginsdk.Subject{Kind: "app", Device: "other"}, ""), errUnknownDevice)
	assert.Empty(t, f.srv.devices.pushTokens())
	require.NoError(t, run(pluginsdk.Subject{Kind: "app", Device: "phone"}, ""))
	assert.Equal(t, []string{"ab01"}, f.srv.devices.pushTokens())
}

func TestFactoryGatePlace(t *testing.T) {
	route, params := openPlace(&contract.NotificationOpen{Section: factorySection, Page: "gate:fr_1?card=fc_1"})
	require.Equal(t, "factory.gate", route)
	require.Equal(t, "fr_1", params["request"])
	require.Equal(t, "fc_1", params["card"])
}
