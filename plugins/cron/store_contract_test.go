package main

import (
	"encoding/json"
	"flag"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/pluginsdk"
)

var _ = flag.Bool("update", false, "rewrite the store contract fixtures")

func TestStoreContractSlots(t *testing.T) {
	side := sidebarCases()[0]
	list := listScreen(side.jobs, goldenNow)
	detail := mainCases()[4]
	job := jobScreen(detail.job, detail.jobs, detail.titles, detail.statuses, detail.open, detail.runs, detail.draft, detail.cat, goldenNow)
	const workspace = "prj_00000000000000f1"
	views := []pluginsdk.SlotView{
		{WorkspaceID: workspace, Slot: sidebarSlot, Owner: "cron", Rev: 1, Tree: downlevel(t, list, map[string]string{jobRoute: list.Meta.DefaultParam})},
		{WorkspaceID: workspace, Slot: "cron.main", Owner: "cron", Rev: 1, Tree: downlevel(t, job, nil)},
	}
	raw, err := json.Marshal(views)
	require.NoError(t, err)
	storecontract.CheckSlots(t, "./plugins/cron", "sdui-slots.json", "cron", storecontract.Indent(t, raw))
}
