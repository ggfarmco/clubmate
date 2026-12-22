package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func TestASettingsEntryIsNotAFactoryCard(t *testing.T) {
	t.Parallel()
	const first, second = "sec_0000000000000001", "fc_0000000000000002"
	a := &app{registry: newRegistry(), ui: map[string]*workspaceUI{}}
	since := time.Now()
	set := func(entries ...needEntry) error {
		_, err := a.needsSetCommand(t.Context(), pluginsdk.CommandRun{Via: "secrets", WorkspaceID: "ws"}, agentsapi.NeedsSet{Home: "secrets", Entries: entries})
		return err
	}
	entry := needEntry{ID: first, Title: "Nightly could not use GH_TOKEN", Text: storeLead + "it needs a grant", Since: since, Settings: "secrets"}
	require.NoError(t, set(entry, needEntry{ID: second, Title: "Other", Since: since.Add(time.Second)}))

	row := a.cardRows("ws")[0]
	assert.Nil(t, row.Card)
	assert.Equal(t, "secrets", row.Settings)
	assert.Equal(t, kindCard, row.Kind)

	for _, id := range []string{mirrorPrefix + cardItemPrefix + first, first} {
		value, err := json.Marshal(id)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"open": map[string]string{"settings": "secrets"}}, a.openSettings(pluginsdk.UIEvent{WorkspaceID: "ws", Value: value}))
	}

	target, err := a.nextNeeds("ws", 1)
	require.NoError(t, err)
	assert.Equal(t, navTarget{Settings: "secrets"}, target)
	target, err = a.nextNeeds("ws", 1)
	require.NoError(t, err)
	assert.Equal(t, second, target.Card)

	other := entry
	other.Settings = "git"
	assert.ErrorIs(t, set(other), errNeedsPage)
}
