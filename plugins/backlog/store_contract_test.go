package main_test

import (
	"encoding/json"
	"flag"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

var (
	cursorRe    = regexp.MustCompile(`"cursor":\s*"[^"]*"`)
	workspaceRe = regexp.MustCompile(`prj_[0-9a-f]{16}`)
)

func TestStoreContractFixtures(t *testing.T) {
	agents := strings.Replace(agentsManifest, `{"id":"agt_dead","status":"closed"}`, `{"id":"agt_new","agent":"claude","status":"idle","needsYou":true},{"id":"agt_00000000000000a1","agent":"claude","status":"running"}`, 1)
	factory := strings.NewReplacer(`"commands":[`, `"commands":[{"id":"factory.refs","title":"Cards","hidden":true},`, `"echoResults":{`, `"echoResults":{"factory.refs":{"cards":[],"tasks":{"8":[{"id":"fc_1","number":3,"title":"On a board","state":"In progress","icon":"play.circle","opens":true,"own":true},{"id":"fc_2","number":4,"title":"Attached","state":"Done · Dec 22","icon":"checkmark","opens":true}]}},`).Replace(boardFactoryManifest)
	e := newFactoryEnv(t, testutil.EchoPluginDirAs(t, agents), testutil.EchoPluginDirAs(t, factory))
	first := e.add("Plan the release", map[string]any{"description": "Steps:\n- build\n- ship", "priority": "high", "tags": []string{"release"}})
	second := e.add("Write the docs", map[string]any{"status": "idea", "priority": "low"})
	third := e.add("Fix the crash", map[string]any{"status": "todo"})
	e.must(e.agent("agt_00000000000000a1", "backlog.claim", map[string]any{"id": third.ID}))
	e.must(e.user("backlog.update", map[string]any{"id": first.ID, "note": "waits for QA", "links": []map[string]any{{"kind": "blocks", "task": second.ID}}}))
	for _, status := range []string{"done", "not_now"} {
		e.must(e.user("backlog.update", map[string]any{"id": e.add("Closed as "+status, nil).ID, "status": status}))
	}
	e.must(e.user("backlog.close", map[string]any{"id": e.add("Closed as wont_do", nil).ID, "reason": "superseded"}))
	talked := e.add("Discussed", nil)
	key := fmt.Sprintf("task/%s/%d", e.p, talked.ID)
	raw, _, err := e.h.KV.Get(t.Context(), "backlog", key)
	require.NoError(t, err)
	raw = fmt.Appendf(raw[:len(raw)-1], `,"discussion":{"session":"agt_new","agent":"Claude","at":%q}}`, time.Now().Format(time.RFC3339Nano))
	require.NoError(t, e.h.KV.Set(t.Context(), "backlog", key, raw))
	require.NoError(t, e.h.Sup.Restart("backlog"))
	testutil.WaitEvents(t, e.h.Bus, "backlog.ready", func(events []bus.Event) bool { return len(events) > 1 })
	placed := e.add("On a board", nil)
	e.sync(1, time.Now(), boardCard(placed.ID))
	details := make([]json.RawMessage, 2)
	for i, id := range []int{talked.ID, placed.ID} {
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.get", "workspaceId": e.p, "args": map[string]any{"id": id}}, &details[i]))
	}

	var list json.RawMessage
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"since": ""}}, &list))
	patterns := map[*regexp.Regexp]string{cursorRe: `"cursor": "cursor"`, workspaceRe: "prj_00000000000000f1"}
	storecontract.Check(t, "./plugins/backlog", "backlog-list.json", storecontract.Scrub(t, list, patterns))
	storecontract.Check(t, "./plugins/backlog", "backlog-details.json", storecontract.Scrub(t, mustMarshal(t, details), patterns))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
