package main

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/apns"
	"clubmate/pkg/pluginsdk"
)

const relayToken = "cmr_test"

type fakeRelay struct {
	reply   string
	devices int
	refuse  int
	hang    chan struct{}

	mu         sync.Mutex
	reqs       []relayCall
	registered [][]string
}

type relayCall struct {
	path string
	auth string
	body map[string]any
}

func TestRelayKnowsWhichDevicesThisMacPushesTo(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	a, b := f.pairNamed(t, "phone-a"), f.pairNamed(t, "phone-b")
	f.setPushToken(t, a, "AA01", apns.EnvProduction)
	f.setPushToken(t, b, "bb02", apns.EnvProduction)
	f.setPushToken(t, b, "", "")
	f.setPushToken(t, b, "bb03", apns.EnvProduction)
	require.NoError(t, f.srv.revoke(t.Context(), "phone-a"))

	assert.Equal(t, [][]string{{}, {"aa01"}, {"aa01", "bb02"}, {"aa01"}, {"aa01", "bb03"}, {"bb03"}}, relay.registrations())
	f.pushNotification(t, `{"id":"ntf_1","message":"m","kind":"done"}`)
	assert.Len(t, relay.registrations(), 6)
}

func TestPushRefusedForAnUnregisteredDeviceRegistersAgainAndRetriesOnce(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)
	relay.refuse = 1

	res := f.pushNotification(t, `{"id":"ntf_1","message":"m","kind":"done"}`)

	assert.Equal(t, "phone 200", res.Summary)
	assert.Len(t, relay.requests(), 2)
	assert.Equal(t, []string{"aa01"}, relay.registrations()[len(relay.registrations())-1])
	assert.Len(t, relay.registrations(), 3)
	assert.Empty(t, f.notifyPosts())
}

func TestReplayMarksWhatWasPushedToThatDevice(t *testing.T) {
	f := newFixture(t)
	f.withRelay(t)
	pushed, silent := f.pair(t, "phone-a"), f.pair(t, "phone-b")
	f.setPushToken(t, pushed, "aa01", apns.EnvProduction)
	ev := notifyEvent(`{"id":"ntf_1","message":"m","kind":"done"}`)
	ev.Seq = 1
	f.backend.events = []pluginsdk.Event{ev}
	f.pushNotification(t, string(ev.Payload))

	for token, want := range map[string]string{pushed: `{"id":"ntf_1","message":"m","kind":"done","pushed":true}`, silent: `{"id":"ntf_1","message":"m","kind":"done"}`} {
		_, r := f.openEvents(t, token, "0")
		frame(t, r)
		streamID(t, r)
		var got wireEvent
		require.NoError(t, json.Unmarshal([]byte(strings.SplitN(frame(t, r), "data: ", 2)[1]), &got))
		assert.JSONEq(t, want, string(got.Payload))
	}
}

func TestPushCommandGates(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		relay   bool
		token   bool
		ts      time.Duration
		want    string
	}{
		{"access off", false, true, true, 0, "companion access off"},
		{"no relay", true, false, true, 0, "no relay set"},
		{"stale", true, true, true, 2 * time.Hour, "held: older than 1h"},
		{"no token", true, true, false, 0, "no device with a token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			if tt.relay {
				f.withRelay(t)
			}
			phone := f.pairNamed(t, "phone")
			if tt.token {
				f.setPushToken(t, phone, "aa01", apns.EnvProduction)
			}
			ts := f.clock.Now().Add(-tt.ts).Format(time.RFC3339)

			res, err := f.srv.pushCommand(t.Context(), "prj_1", tt.enabled, pushArgs{Notification: `{"id":"ntf_1","message":"m","kind":"done","ts":"` + ts + `"}`})

			require.NoError(t, err)
			assert.Equal(t, pushResult{Summary: tt.want}, res)
		})
	}
}

func TestPushCollapsesOnTheNotificationsGroup(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)

	f.pushNotification(t, `{"id":"ntf_1","session":"agt_1","collapse":"agt_1","message":"Has a question","kind":"question"}`)
	f.pushNotification(t, `{"id":"ntf_2","session":"agt_1","collapse":"agt_1","message":"Finished","kind":"done"}`)

	reqs := relay.requests()
	require.Len(t, reqs, 2)
	assert.Equal(t, "agt_1", reqs[0].body["collapseID"])
	assert.Equal(t, "agt_1", reqs[1].body["collapseID"])
	assert.Equal(t, "cmp|ntf_2", reqs[1].body["payload"].(map[string]any)["id"])
}

func TestPushKeepsTheCommandsWorkspace(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)

	f.pushNotification(t, `{"id":"ntf_1","workspace":"prj_2","message":"m","kind":"done"}`)

	reqs := relay.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, "prj_1", reqs[0].body["payload"].(map[string]any)["workspace"])
}

func TestPushIgnoresACollapseOfAnotherSession(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)

	f.pushNotification(t, `{"id":"ntf_1","session":"agt_2","collapse":"agt_1","message":"m","kind":"done"}`)

	reqs := relay.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, "ntf_1", reqs[0].body["collapseID"])
}

func TestRelayedGoneTokenIsDropped(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	relay.reply = `{"status":410,"reason":"Unregistered"}`
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)

	res := f.pushNotification(t, `{"id":"ntf_1","message":"m","kind":"done"}`)

	assert.Equal(t, "phone 410 Unregistered, token dropped", res.Summary)
	require.Len(t, relay.requests(), 1)
	assert.Empty(t, f.srv.devices.list()[0].PushToken)
	var stored device
	require.NoError(t, json.Unmarshal([]byte(f.kv.get(deviceKey("phone"))), &stored))
	assert.Empty(t, stored.PushToken)
}

func TestRelayErrorKeepsTokensAndGoesOn(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	relay.reply = ""
	f.setPushToken(t, f.pairNamed(t, "phone-a"), "aa01", apns.EnvProduction)
	f.setPushToken(t, f.pairNamed(t, "phone-b"), "bb02", apns.EnvProduction)

	res := f.pushNotification(t, `{"id":"ntf_1","message":"m","kind":"done"}`)

	assert.Equal(t, "phone-a relay unreachable · phone-b relay unreachable", res.Summary)
	assert.Len(t, relay.requests(), 2)
	for _, d := range f.srv.devices.list() {
		assert.NotEmpty(t, d.PushToken)
	}
}

func TestHangingRelayAnswersWithinTheBudgetAsAnOkRun(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	relay.hang = make(chan struct{})
	t.Cleanup(func() { close(relay.hang) })
	f.srv.pushBudget = 50 * time.Millisecond
	f.setPushToken(t, f.pairNamed(t, "phone-a"), "aa01", apns.EnvProduction)
	f.setPushToken(t, f.pairNamed(t, "phone-b"), "bb02", apns.EnvProduction)

	res := f.pushNotification(t, `{"id":"ntf_1","message":"m","kind":"done"}`)

	assert.Equal(t, "phone-a relay unreachable · phone-b relay unreachable", res.Summary)
	require.Len(t, f.notifyPosts(), 1)
	assert.Contains(t, f.notifyPosts()[0].args, relayAlertTitle)
}

func TestSetPushRelay(t *testing.T) {
	f := newFixture(t)
	f.kv.data["apnsKey"] = []byte(`"old"`)

	assert.ErrorIs(t, f.srv.relay.configure(t.Context(), "http://relay.example:8000", relayToken), errRelayNotHTTPS)
	assert.ErrorIs(t, f.srv.relay.configure(t.Context(), "https://relay.example:8000", ""), errNoRelayToken)
	require.NoError(t, f.srv.relay.configure(t.Context(), "https://relay.example:8000/", relayToken))
	reloaded := newRelayClient(f.kv, http.DefaultClient)
	require.NoError(t, reloaded.load(t.Context()))
	assert.True(t, reloaded.configured())
	assert.Equal(t, `"https://relay.example:8000"`, f.kv.get(pushRelayURLKey))
	assert.Empty(t, f.kv.get("apnsKey"))

	require.NoError(t, f.srv.relay.configure(t.Context(), "", relayToken))
	assert.False(t, f.srv.relay.configured())
	assert.Equal(t, `""`, f.kv.get(pushRelayTokenKey))
}

func TestSetPushRelayTakesLoopbackHTTPInTestModeOnly(t *testing.T) {
	f := newFixture(t)

	assert.ErrorIs(t, f.srv.relay.configure(t.Context(), "http://127.0.0.1:8000", relayToken), errRelayNotHTTPS)
	t.Setenv(testModeEnv, "1")
	assert.ErrorIs(t, f.srv.relay.configure(t.Context(), "http://relay.example:8000", relayToken), errRelayNotHTTPS)
	require.NoError(t, f.srv.relay.configure(t.Context(), "http://127.0.0.1:8000", relayToken))
	assert.Equal(t, `"http://127.0.0.1:8000"`, f.kv.get(pushRelayURLKey))
}

func (f *fixture) withRelay(t *testing.T) *fakeRelay {
	t.Helper()
	relay := &fakeRelay{reply: `{"status":200,"reason":""}`}
	ts := httptest.NewTLSServer(relay)
	t.Cleanup(ts.Close)
	f.relayServer = ts
	f.srv.relay.client = ts.Client()
	require.NoError(t, f.srv.relay.configure(t.Context(), ts.URL, relayToken))
	return relay
}

func (f *fixture) pairNamed(t *testing.T, name string) string {
	t.Helper()
	return f.pairDevice(t, deviceInfo{ID: name, Name: name, Model: "iPhone"}).Token
}

func (f *fixture) pushNotification(t *testing.T, payload string) pushResult {
	t.Helper()
	res, err := f.srv.pushCommand(t.Context(), "prj_1", true, pushArgs{Notification: payload})
	require.NoError(t, err)
	return res
}

func (f *fixture) notifyPosts() []runCall {
	return slices.DeleteFunc(f.backend.calls(), func(c runCall) bool { return c.id != notifyPostCommand })
}

func (f *fixture) setPushToken(t *testing.T, token, push, env string) {
	t.Helper()
	_, reply := f.call(t, token, "pushToken", pushTokenRequest{Token: push, Environment: env})
	require.Nil(t, reply.Error)
}

func (r *fakeRelay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	if req.URL.Path == relayDevicesPath {
		var d relayDevices
		_ = json.Unmarshal(raw, &d)
		r.mu.Lock()
		r.registered = append(r.registered, d.Tokens)
		status := cmp.Or(r.devices, http.StatusNoContent)
		r.mu.Unlock()
		w.WriteHeader(status)
		return
	}
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	r.mu.Lock()
	r.reqs = append(r.reqs, relayCall{path: req.URL.Path, auth: req.Header.Get("Authorization"), body: body})
	reply := r.reply
	refuse := r.refuse > 0
	r.refuse = max(0, r.refuse-1)
	r.mu.Unlock()
	if r.hang != nil {
		select {
		case <-r.hang:
		case <-req.Context().Done():
		}
		return
	}
	if refuse {
		http.Error(w, "device token not registered for this Mac", http.StatusForbidden)
		return
	}
	if reply == "" {
		http.Error(w, "too many pushes", http.StatusTooManyRequests)
		return
	}
	_, _ = io.WriteString(w, reply)
}

func (r *fakeRelay) registrations() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registered
}

func (r *fakeRelay) requests() []relayCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reqs
}

func notifyEvent(payload string) pluginsdk.Event {
	return pluginsdk.Event{Topic: notifyTopic, Workspace: "prj_1", Payload: json.RawMessage(payload)}
}
