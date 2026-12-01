package rpc_test

import (
	"encoding/json"
	"flag"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/notify"
	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

var (
	notifyIDRe  = regexp.MustCompile(`ntf_[0-9a-z]+`)
	workspaceRe = regexp.MustCompile(`prj_[0-9a-f]{16}`)
	seqRe       = regexp.MustCompile(`"seq":\s*\d+`)
	eventTimeRe = regexp.MustCompile(`"time":\s*"[^"]+"`)
)

func TestStoreContractNotifyPosted(t *testing.T) {
	c, b := startServerWithBus(t)
	for _, kind := range notify.Kinds {
		p := createWorkspace(t, c)
		require.NoError(t, c.Call(t.Context(), "notify.post", map[string]any{"workspaceId": p.ID, "message": "Run the tests?", "kind": kind, "title": "Claude", "quiet": kind == "done", "request": "lg_1"}, nil))
	}
	events := testutil.WaitEvents(t, b, "notify.posted", func(e []bus.Event) bool { return len(e) == len(notify.Kinds) })
	patterns := map[*regexp.Regexp]string{notifyIDRe: "ntf_1", workspaceRe: "prj_00000000000000f1", seqRe: `"seq": 1`, eventTimeRe: `"time": "2026-10-30T09:41:00Z"`}
	storecontract.Check(t, "./internal/rpc -run StoreContract", "notify-posted.json", storecontract.Scrub(t, mustMarshal(t, events), patterns))
	storecontract.Check(t, "./internal/rpc -run StoreContract", "enums-notification-kind.json", storecontract.Marshal(t, notify.Kinds))
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
