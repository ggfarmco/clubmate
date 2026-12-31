package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type offerView struct {
	Tool   string `json:"tool"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	State  string `json:"state"`
	Reason string `json:"reason"`
}

type offerEntry struct {
	Kind  string     `json:"kind"`
	Offer *offerView `json:"offer"`
}

type takeOut struct {
	Move *struct {
		Kind    string `json:"kind"`
		Root    string `json:"root"`
		Session string `json:"session"`
	} `json:"move"`
	Note string `json:"note"`
}

const openerManifest = `{"id":"editors","name":"Editors","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"editors.open-worktree","title":"Open worktree","hidden":true}]},"echoResults":{"editors.open-worktree":{}}}`

func (f *fixture) offer(t *testing.T, workspace string, req contract.OfferRequest) string {
	t.Helper()
	var res contract.OfferResult
	require.NoError(t, f.run(t, workspace, contract.CommandAgentsOffer, req, &res))
	require.NotEmpty(t, res.Offer)
	return res.Offer
}

func (f *fixture) offered(t *testing.T, workspace, session string) []offerView {
	t.Helper()
	var out struct {
		Entries []offerEntry `json:"entries"`
	}
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
	var offers []offerView
	for _, e := range out.Entries {
		if e.Kind == "offer" {
			offers = append(offers, *e.Offer)
		}
	}
	return offers
}

func (f *fixture) waitMark(t *testing.T, workspace, session string, marked bool) {
	t.Helper()
	page, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.list", nil)
	require.NoError(t, err)
	page.Wait(t, func(w *testutil.ScreenWindow) bool {
		n, ok := w.Node("sessions")
		if !ok {
			return false
		}
		var items []sdui.TreeItem
		raw, err := json.Marshal(n.Props["items"])
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &items))
		item := rowItem(items, session)
		return item != nil && (item.Offer != "") == marked
	})
}

func rowItem(items []sdui.TreeItem, id string) *sdui.TreeItem {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
		if found := rowItem(items[i].Children, id); found != nil {
			return found
		}
	}
	return nil
}

func TestOfferEntryRecorded(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "after", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "I can show it."}}}}}, testutil.EchoPluginDirAs(t, openerManifest))
	workspace := f.workspace(t, repo)
	session := f.newSession(t, workspace)
	request := contract.OfferRequest{Session: session, Tool: contract.OfferWorktreeSwitch, Label: "Open the scratch screen of main", Detail: "another worktree · starts its nvim", Args: contract.OfferArgs{Root: repo}}

	require.ErrorContains(t, f.runAs(t, workspace, session, contract.CommandAgentsOffer, request, nil), "unknown command")
	id := f.offer(t, workspace, request)
	f.waitMark(t, workspace, session, true)
	f.prompt(t, workspace, session, "after")
	f.waitStatus(t, workspace, session, "done")
	f.waitMark(t, workspace, session, false)

	var transcript json.RawMessage
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &transcript))

	f.restartPlugin(t, workspace)

	want := offerView{Tool: request.Tool, Label: "Worktree · main", Detail: "another worktree", State: "offered"}
	assert.Equal(t, []offerView{want}, f.offered(t, workspace, session))
	require.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.offer-take", "workspaceId": workspace, "caller": session, "args": map[string]any{"session": session, "offer": id}}, nil), "only the user")
	var taken takeOut
	require.NoError(t, f.run(t, workspace, "agents.offer-take", map[string]any{"session": session, "offer": id}, &taken))
	assert.Nil(t, taken.Move)
	testutil.WaitEvents(t, f.h.Bus, "echo.command", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(ev bus.Event) bool {
			return strings.Contains(string(ev.Payload), `"editors.open-worktree"`) && strings.Contains(string(ev.Payload), repo)
		})
	})
	want.State = "used"
	assert.Equal(t, []offerView{want}, f.offered(t, workspace, session))
}
