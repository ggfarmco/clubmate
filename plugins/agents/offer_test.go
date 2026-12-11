package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil/storecontract"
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
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool {
		var items []sdui.TreeItem
		raw, err := json.Marshal(cardsOf(n, "tree")[0].Props["items"])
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
	f := start(t, map[string]any{"prompt": []map[string]any{{"match": "after", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "I can show it."}}}}})
	workspace := f.workspace(t, repo)
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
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
	storecontract.Check(t, "./plugins/agents -run OfferEntryRecorded", "agents-transcript-offer.json", normalize(t, strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace), transcript))

	f.restartPlugin(t, workspace)

	want := offerView{Tool: request.Tool, Label: request.Label, Detail: request.Detail, State: "offered"}
	assert.Equal(t, []offerView{want}, f.offered(t, workspace, session))
	require.ErrorContains(t, f.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.offer-take", "workspaceId": workspace, "caller": session, "args": map[string]any{"session": session, "offer": id}}, nil), "only the user")
	var taken takeOut
	require.NoError(t, f.run(t, workspace, "agents.offer-take", map[string]any{"session": session, "offer": id}, &taken))
	require.NotNil(t, taken.Move)
	assert.Equal(t, [3]string{"scratch", repo, session}, [3]string{taken.Move.Kind, taken.Move.Root, taken.Move.Session})
	want.State = "used"
	assert.Equal(t, []offerView{want}, f.offered(t, workspace, session))
}

func TestOfferInAnotherWorkspaceIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{})
	home := f.workspace(t, newRepo(t))
	other := f.workspace(t, newRepo(t))
	session := f.newSession(t, home)

	err := f.run(t, other, contract.CommandAgentsOffer, contract.OfferRequest{Session: session, Tool: contract.OfferOpen, Label: "Open a.go"}, nil)

	require.ErrorContains(t, err, "an agent never moves the Mac")
}
