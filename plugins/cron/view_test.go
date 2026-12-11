package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/shortcuttest"
)

func TestEditArgsKeepTheAgentArgsAndSendOnlyChanges(t *testing.T) {
	j := &Job{ID: "cj_a", Name: "Nightly", Command: agentNewCommand, Missed: missedOnce,
		Args:     json.RawMessage(`{"agent":"claude","prompt":"Audit","branch":"audit"}`),
		Schedule: Schedule{Cron: "0 3 * * *", Timezone: "UTC"}}
	require.NoError(t, isdui.Validate(editView(j, draft{}, agentpick.Catalog{})))
	values := editValues(j)
	values[fieldPrompt] = "Audit again"
	values[fieldBranch] = ""

	args, err := editArgs(j, values)
	require.NoError(t, err)
	assert.Equal(t, jobArgs{ID: "cj_a", Name: "Nightly", Missed: missedOnce, Args: `{"agent":"claude","prompt":"Audit again"}`}, args)
}

func TestViewShortcutsDeclared(t *testing.T) {
	j := &Job{ID: "cj_a", Name: "a", Enabled: true, Command: agentNewCommand, Schedule: Schedule{Every: "1m"}}
	shortcuttest.RequireDeclared(t, mainView(j, nil, nil, nil, automation.Open{}, automation.RunsView{}, draft{}, agentpick.Catalog{}, time.Now()), mainView(nil, nil, nil, nil, automation.Open{}, automation.RunsView{}, draft{}, agentpick.Catalog{}, time.Now()), editView(j, draft{}, agentpick.Catalog{}))
}
