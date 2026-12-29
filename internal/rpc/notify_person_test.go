package rpc_test

import (
	"encoding/json"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

// The owner on this Mac and on a phone, and two people, each on a device of their own.
func TestEachNotificationReachesOnePerson(t *testing.T) {
	h := testutil.NewHarness(t)
	var child atomic.Bool
	h.Child = func(int) bool { return child.Load() }
	startBoard(t, h)
	mine := h.CreateWorkspace(t, "mine")
	other := h.CreateWorkspace(t, "other")
	h.Srv.SetGrants(func(person string) []contract.Grant {
		return []contract.Grant{{Person: person, Workspace: mine.ID}}
	})
	mac := h.Client(t)
	child.Store(true)
	host := testutil.AdmitHost(t, h)
	lines := map[string]*rpc.Client{"mac": mac}
	for device, person := range map[string]string{"phone": contract.PersonOwner, "a": "prs_a", "b": "prs_b"} {
		binding := host.Bind(t, device, nil)
		conn, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })
		require.NoError(t, conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: host.Ticket(t, device, binding)}, nil))
		h.Srv.Pretend(device, person)
		lines[device] = conn
	}
	topics := []string{"notify.posted", contract.TopicUINeeds}
	for _, c := range lines {
		for _, topic := range topics {
			require.NoError(t, c.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: topic}, nil))
		}
	}
	post := func(plugin string, n contract.Notification) (string, error) {
		var out struct{ ID string }
		err := h.PluginCallResult(t, plugin, "notify.post", n, &out)
		return out.ID, err
	}
	factory := connectAs(t, h.Srv, rpc.Caller{PluginID: "factory", PID: 1})
	needs := func(person string, count int) {
		require.NoError(t, factory.Call(t.Context(), "ui.needs.set", map[string]any{"workspaceId": mine.ID, "section": "factory", "to": person, "count": count}, nil))
	}
	question := contract.Notification{WorkspaceID: mine.ID, To: "prs_a", Question: "q1", Message: "for a"}
	first, err := post("agents", question)
	require.NoError(t, err)
	again, err := post("agents", question)
	require.NoError(t, err)
	assert.Equal(t, first, again, "the same question is the same notification")
	for person, text := range map[string]string{"prs_b": "for b", "": "for the owner"} {
		_, err := post("agents", contract.Notification{WorkspaceID: mine.ID, To: person, Message: text})
		require.NoError(t, err)
	}
	_, err = post("agents", contract.Notification{WorkspaceID: other.ID, To: "prs_a", Message: "no access"})
	require.Error(t, err)
	require.Error(t, mac.Call(t.Context(), "notify.post", contract.Notification{WorkspaceID: mine.ID, To: "prs_a", Message: "from a command line"}, nil))

	want := map[string]string{"mac": "for the owner", "phone": "for the owner", "a": "for a", "b": "for b"}
	counts := map[string]int{"mac": 1, "phone": 1, "a": 2, "b": 3}
	needs("", 1)
	needs("prs_a", 2)
	needs("prs_b", 3)
	for name, c := range lines {
		var texts []string
		count := 0
		for count == 0 || len(texts) == 0 {
			var got struct {
				Event struct {
					Topic   string
					Payload struct {
						Message string
						Count   int
					}
				}
			}
			require.NoError(t, json.Unmarshal((<-c.Notifications()).Params, &got))
			if got.Event.Topic == contract.TopicUINeeds {
				count = got.Event.Payload.Count
				continue
			}
			texts = append(texts, got.Event.Payload.Message)
		}
		assert.Equal(t, []string{want[name]}, slices.Compact(texts), name)
		assert.Equal(t, counts[name], count, name)
		var kept map[string]int
		require.NoError(t, c.Call(t.Context(), "ui.needs.get", map[string]string{"workspaceId": mine.ID}, &kept))
		assert.Equal(t, map[string]int{"factory": counts[name]}, kept, name)
	}
	var read []contract.Event
	require.NoError(t, mac.Call(t.Context(), "bus.read", contract.ReadBusParams{Pattern: "notify.posted", Limit: 10}, &read))
	assert.Len(t, read, 1)
}
