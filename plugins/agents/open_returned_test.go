package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
)

func TestPrefillSurvivesRecordRoundTripUntilTaken(t *testing.T) {
	s := &session{loaded: true}
	s.rec.ID = "s"
	s.opens = []*entry{{Items: []openItem{{ID: "oi-1", State: itemOpen, Kind: itemDecision, Options: []openOption{{Label: "Build"}}}}}}
	require.NoError(t, s.prefillOpen("oi-1", "Build", "Check logs", "phone"))
	s.entries = []*entry{{Elicitation: &elicitation{Fields: []elicitField{
		{Key: "db", Type: fieldChoice, Options: []elicitOption{{Label: "Redis", Value: "redis"}}},
		{Key: "db" + customSuffix, Type: fieldText},
		{Key: "cache", Type: fieldChoice, Options: []elicitOption{{Label: "No", Value: "no"}}},
	}}}}
	s.index = map[string]int{key(entryElicitation, "e"): 0}
	s.perms = map[string]*pendingPermission{"e": {elicit: make(chan acp.ElicitationResponse, 1)}}
	require.NoError(t, s.prefillElicitation("e", 0, "Redis", "Local only", "phone"))
	raw, err := json.Marshal(s.rec)
	require.NoError(t, err)
	var rec record
	require.NoError(t, json.Unmarshal(raw, &rec))
	require.Empty(t, returnedFields(rec, ""))
	open := returnedFields(rec, openFormNode("s"))
	require.Len(t, open, 2)
	require.Equal(t, "Build", open[0].Value)
	require.Equal(t, "s/open/oi-1/other", open[1].Field)
	ask := returnedFields(rec, elicitationNode("s", "e"))
	require.Len(t, ask, 2)
	require.Equal(t, "redis", ask[0].Value)
	require.Equal(t, "Local only", ask[1].Text)
	require.False(t, rec.took(ask[0].ID, "mac", ask[0].At))
	require.True(t, rec.took(ask[0].ID, "phone", ask[0].At))
	require.True(t, rec.took(ask[0].ID, "phone", ask[0].At))
	require.True(t, rec.took(ask[1].ID, "mac", ask[1].At.Add(time.Minute)))
	require.Equal(t, open, rec.Returned)
}

func TestPageReturnsToItsOwnFields(t *testing.T) {
	fields := []sdui.Returned{{Field: "s/open/oi-1/other", Text: "after lunch"}, {Field: "s/open/next", Value: []string{"oi-2"}}}
	form := sdui.GiveBack(sdui.Form("s/open"), fields)
	page := pageNode(form)
	require.Equal(t, "page:s/open", page.ID)
	got := page.Props["returned"].([]sdui.Returned)
	require.Equal(t, "page:s/open/oi-1/other", got[0].Field)
	require.Equal(t, "page:s/open/next", got[1].Field)
	require.Equal(t, "s/open/oi-1/other", fields[0].Field)
	require.Equal(t, "s/open/next", fields[1].Field)
}

func TestChatDecisionsRequireASignedInPerson(t *testing.T) {
	for _, action := range []string{actPermission, actElicitation, actElicitPick, actElicitDecline, actConnectAnswer, actLandAnswer, actOpenSend} {
		ev := pluginsdk.UIEvent{Action: action}
		require.True(t, refusedPress(ev, false), action)
		ev.By = contract.Subject{Kind: contract.KindApp, Person: contract.PersonOwner, Device: "mac", Local: true}
		require.False(t, refusedPress(ev, false), action)
		ev.By.Local = false
		ev.By.Device = "phone"
		ev.Through = pluginsdk.ViaRemote
		require.False(t, refusedPress(ev, false), action)
		ev.By.Person = "visitor"
		require.False(t, refusedPress(ev, false), "the core checks the right of a visitor: "+action)
		ev.By.Person = ""
		require.True(t, refusedPress(ev, false), action)
		ev.By.Person = contract.PersonOwner
		ev.Through = "voice"
		require.True(t, refusedPress(ev, false), action)
	}
}
