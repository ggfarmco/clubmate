package main

import (
	"encoding/json"
	"testing"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAHeldNeedComesBackWithNoSecondNotification(t *testing.T) {
	waits, held := []needEntry{{ID: "fc_1"}}, []needEntry{{ID: "fc_1", Held: true}}
	assert.Equal(t, statusWaiting, cardNeedChanges("ws", nil, waits)[0].Status)
	assert.Empty(t, cardNeedChanges("ws", nil, held))
	for _, step := range [][2][]needEntry{{waits, held}, {held, waits}} {
		got := cardNeedChanges("ws", step[0], step[1])
		assert.Len(t, got, 1)
		assert.Empty(t, got[0].Status)
		assert.Empty(t, got[0].RequestKind)
	}
}

func TestGateTargetAndDiscussion(t *testing.T) {
	e := needEntry{ID: "fc_1", Page: "gate:fb_1:dev?card=fc_1", Kind: agentsapi.DecideGate, FactoryRequest: "fr_1"}
	row := waitingRowOf(cardInfo("ws", homeNeed{Home: factoryPlugin, Entry: e}))
	require.Equal(t, "gate:fr_1?card=fc_1", row.Target.Page)
	require.Equal(t, needTarget(factoryPlugin, e), row.Target)
	e.Talk = &agentsapi.NeedTalk{Session: "agt_chat"}
	require.Equal(t, "agt_chat", waitingRowOf(cardInfo("ws", homeNeed{Home: factoryPlugin, Entry: e})).Talk.Session)
}

func TestLocalSendBack(t *testing.T) {
	e := needEntry{ID: "fc_1", FactoryRequest: "fr_1"}
	ev := flowEvent{step: flowStep{Key: "gate", Entry: &e, Request: e.FactoryRequest}, part: "/send/back"}
	ev.Action = actFlowAnswer
	d := agentsapi.Decision{BackSteps: []agentsapi.DecisionStep{{ID: "arch", Title: "Architect"}}, Earlier: []agentsapi.DecisionStep{{ID: "design", Title: "Design"}}}
	v := flowView{lead: ev.lead()}
	v.id.Client = flowPhone
	v.head = sdui.DecisionProps{Key: "gate", Title: flowTitle}
	v.sendBack(d)
	raw, err := sdui.CompileScreen(sdui.Screen{Tree: v.node()}, sdui.AnyRoute, nil)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "flowBack")
	require.Contains(t, string(raw), "Design")
	_, err = sdui.ReadLive(raw)
	require.NoError(t, err)
	for _, step := range []string{"design", "gone"} {
		ev.Value, err = json.Marshal(map[string]string{ev.lead() + flowStepsNode + "/0": step, ev.lead() + flowTextNode: "Please fix caching"})
		require.NoError(t, err)
		plan, err := planGate(ev, flowAsked{Decision: d})
		if step == "gone" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, step, plan.Factory.Args["step"])
		require.Equal(t, "Please fix caching", plan.Factory.Args["notes"])
	}
}
