package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/notify"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/apns"
	"clubmate/pkg/pluginsdk"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

const contractPackage = "./plugins/remote -run StoreContract"

func TestStoreContractHello(t *testing.T) {
	f := newFixture(t)
	f.srv.identity.comp = computer{ID: "cmp_00000000000000a1", Name: "Studio", Colour: "blue", Model: modelLaptop}
	f.backend.commands = []commandInfo{
		{ID: "agents.sessions", Remote: true, Running: true},
		{ID: "agents.graph-show", Remote: true, Running: true},
		{ID: "backlog.list", Remote: true, Running: true},
	}
	token := f.pair(t, "phone")
	_, plain := f.call(t, token, "hello", nil)
	var hello helloResult
	require.NoError(t, json.Unmarshal(plain.Result, &hello))
	hello.Tunnel = &tunnelInfo{URL: "https://relay.example.com", Key: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8", KID: "k1a2b3c4d5e6f708"}

	storecontract.Check(t, contractPackage, "hello.json", storecontract.Marshal(t, []helloResult{hello}))
}

func TestStoreContractPushPayloads(t *testing.T) {
	f := newFixture(t)
	relay := f.withRelay(t)
	f.setPushToken(t, f.pairNamed(t, "phone"), "aa01", apns.EnvProduction)

	for _, kind := range notify.Kinds {
		payload, err := json.Marshal(map[string]any{"id": "ntf_" + kind, "workspace": "prj_1", "session": "agt_0123456789abcdef", "message": "Run the tests?", "kind": kind, "request": "lg_1"})
		require.NoError(t, err)
		f.pushNotification(t, string(payload))
	}
	f.pushNotification(t, `{"id":"ntf_card","workspace":"prj_1","session":"fc_00000000000000c1","collapse":"fc_00000000000000c1","message":"Answer on the Mac · Waits for your approval","macMessage":"Waits for your approval","kind":"needs-input","request":"card:fc_00000000000000c1","open":{"section":"factory","page":"gate:fb_00000000000000c4:merge?card=fc_00000000000000c1"}}`)
	resolved, err := json.Marshal(map[string]any{"session": "agt_0123456789abcdef", "kind": changeResolved, "request": "lg_1", "requestKind": "gate"})
	require.NoError(t, err)
	f.srv.pushResolved(t.Context(), pluginsdk.Event{Payload: resolved})

	var payloads []json.RawMessage
	for _, req := range relay.requests() {
		raw, err := json.Marshal(req.body["payload"])
		require.NoError(t, err)
		payloads = append(payloads, raw)
	}
	require.Len(t, payloads, len(notify.Kinds)+2)
	storecontract.Check(t, contractPackage, "push-payloads.json", storecontract.Marshal(t, payloads))
}

func TestStoreContractWorkspaces(t *testing.T) {
	f := newFixture(t)
	activity, err := os.ReadFile(filepath.Join(storecontract.Dir, "agents-activity.json"))
	require.NoError(t, err)
	f.backend.activity = activity
	f.backend.workspaces = []pluginsdk.Workspace{{ID: "prj_00000000000000f1", Name: "Shop", Home: true, Folders: []pluginsdk.Folder{{Path: "/Users/me/src/shop"}}}, {ID: "prj_00000000000000f2", Name: "Empty"}}
	f.backend.boards = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"prj_00000000000000f1":{"boards":2}}`), nil
	}
	token := f.pair(t, "phone")
	_, got := f.call(t, token, "workspaces", nil)

	storecontract.Check(t, contractPackage, "workspaces.json", storecontract.Indent(t, got.Result))
}
