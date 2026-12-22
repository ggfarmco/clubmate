package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/shortcuttest"
)

func TestEditArgsKeepTheAgentArgsAndSendOnlyChanges(t *testing.T) {
	j := &Job{
		Item: automation.Item{
			ID:      "cj_a",
			Name:    "Nightly",
			Command: agentNewCommand,
			Args:    json.RawMessage(`{"agent":"claude","prompt":"Audit","branch":"audit"}`),
		},
		Missed:   missedOnce,
		Schedule: Schedule{Cron: "0 3 * * *", Timezone: "UTC"},
	}
	require.NoError(t, isdui.Validate(editView(j, draft{}, agentpick.Catalog{})))
	values := editValues(j)
	values[fieldPrompt] = "Audit again"
	values[fieldBranch] = ""

	args, err := editArgs(j, values)
	require.NoError(t, err)
	assert.Equal(t, jobArgs{ID: "cj_a", Name: "Nightly", Missed: missedOnce, Args: `{"agent":"claude","prompt":"Audit again"}`}, args)
}

func TestEditFormFieldsAreCollectedByTheOuterForm(t *testing.T) {
	j := &Job{
		Item: automation.Item{
			ID:      "cj_a",
			Name:    "Nightly",
			Command: agentNewCommand,
			Args:    json.RawMessage(`{"agent":"claude","prompt":"Audit"}`),
		},
		Missed:   missedOnce,
		Schedule: Schedule{Cron: "0 3 * * *", Timezone: "UTC"},
	}
	form := editView(j, draft{}, agentpick.Catalog{}).Children[0]
	require.Equal(t, "form", form.Type)

	var ids []string
	var visit func(children []sdui.Node)
	visit = func(children []sdui.Node) {
		for _, c := range children {
			if c.Type == "form" {
				continue
			}
			if c.Type == "textField" || c.Type == "select" {
				ids = append(ids, c.ID)
			}
			visit(c.Children)
		}
	}
	visit(form.Children)
	assert.ElementsMatch(t, []string{fieldName, fieldWhen, fieldZone, fieldPrompt, fieldBranch, fieldMissed}, ids)
}

func TestViewShortcutsDeclared(t *testing.T) {
	j := &Job{Item: automation.Item{ID: "cj_a", Name: "a", Enabled: true, Command: agentNewCommand}, Schedule: Schedule{Every: "1m"}}
	shortcuttest.RequireDeclared(t, mainView(j, nil, nil, nil, automation.Open{}, automation.RunsView{}, draft{}, agentpick.Catalog{}, time.Now()), mainView(nil, nil, nil, nil, automation.Open{}, automation.RunsView{}, draft{}, agentpick.Catalog{}, time.Now()), editView(j, draft{}, agentpick.Catalog{}))
}
