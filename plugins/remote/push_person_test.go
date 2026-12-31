package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func TestAPushGoesToTheDevicesOfItsPerson(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	tokens := map[string]string{"owner-phone": "aa01", "a-phone": "aa02", "b-phone": "aa03"}
	people := map[string]string{"a-phone": "prs_a", "b-phone": "prs_b"}
	for name, token := range tokens {
		f.setPushToken(t, f.pairNamed(t, name), token, "production")
	}
	var bindings []contract.DeviceBinding
	for _, d := range f.srv.devices.list() {
		bindings = append(bindings, contract.DeviceBinding{Device: d.ID, Generation: d.Generation, Person: people[d.ID], TokenHash: d.TokenHash, TicketHash: d.TicketHash})
	}
	f.srv.devices.index("m", bindings)
	f.backend.sessions = []byte(`[{"id":"agt_1","needsYou":true,"notifyEffective":"muted"}]`)
	sentTo := func(res pushResult) []string {
		var out []string
		for _, d := range res.Devices {
			out = append(out, d.Device)
		}
		return out
	}

	f.srv.presence = fixedPresence(true)
	res := f.pushNotification(t, `{"id":"ntf_1","to":"prs_a","question":"q1","session":"agt_1","kind":"question","message":"Ship?"}`)
	require.Equal(t, []string{"a-phone"}, sentTo(res), "the owner at the Mac and the policy of the owner hold nothing: %s", res.Summary)
	var body alertBody
	raw, err := json.Marshal(relay.requests()[0].body["payload"])
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &body))
	require.Equal(t, "agents.question", body.Place.Route)
	require.Equal(t, alertSound, body.APS.Sound)
	require.Equal(t, summaryMuted, f.pushNotification(t, `{"id":"ntf_2","session":"agt_1","kind":"question","message":"Ship?"}`).Summary)

	f.srv.presence = fixedPresence(false)
	guest := f.openLine(t, "b-phone")
	f.srv.hub.tell(told(guest, true))
	require.False(t, f.srv.present(), "an app that another person holds is not the owner at the Mac")
	res = f.pushNotification(t, `{"id":"ntf_3","kind":"question","message":"For the owner"}`)
	require.Equal(t, []string{"owner-phone"}, sentTo(res))

	before := len(relay.requests())
	raw, err = json.Marshal(agentsapi.Changed{Workspace: "prj_1", Session: "fc_1", Kind: agentsapi.ChangeResolved, To: "prs_a"})
	require.NoError(t, err)
	ev := pluginsdk.Event{Topic: agentsChangedTopic, Payload: raw}
	f.srv.push(t.Context(), ev)
	require.Len(t, relay.requests(), before+1)
	_, ok := resolvedChange(ev)
	require.False(t, ok, "it ends nothing that is held for the owner")

	_, err = f.srv.pushCommand(t.Context(), "prj_1", true, pushArgs{Notification: `{"id":"ntf_4","to":"prs_a","message":"x"}`, agent: true})
	require.ErrorIs(t, err, errAgentNames)
	f.backend.events = append(f.backend.events,
		pluginsdk.Event{Seq: 1, Topic: notifyTopic, Source: "cli", Payload: []byte(`{"id":"ntf_5","workspace":"prj_1","to":"prs_a","message":"forged"}`)},
		pluginsdk.Event{Seq: 2, Topic: notifyTopic, Source: "plugin:agents", Payload: []byte(`{"id":"ntf_4","workspace":"prj_1","to":"prs_a","question":"q2","message":"Stored"}`)})
	trigger := func(notification string) (pushResult, error) {
		return f.srv.pushCommand(t.Context(), "prj_1", true, pushArgs{Notification: notification, agent: true})
	}
	res, err = trigger(`{"id":"ntf_4","workspace":"prj_1","to":"prs_a","message":"changed"}`)
	require.NoError(t, err)
	require.Equal(t, []string{"a-phone"}, sentTo(res))
	last := relay.requests()[len(relay.requests())-1]
	raw, err = json.Marshal(last.body["payload"])
	require.NoError(t, err)
	require.Contains(t, string(raw), "Stored")
	_, err = trigger(`{"id":"ntf_4","workspace":"prj_1","to":"prs_b","message":"x"}`)
	require.ErrorIs(t, err, errAgentNames)
	_, err = trigger(`{"id":"ntf_5","workspace":"prj_1","to":"prs_a","message":"x"}`)
	require.ErrorIs(t, err, errAgentNames, "a line of the command line is no plugin")
}
