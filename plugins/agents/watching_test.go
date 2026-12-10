package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestShownSlotsWhilePhoneWatches(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), codePanel: true}
	a.present["p"] = true
	a.setSection("p", "processes")
	assert.Equal(t, []string{sidebarSlot, sheetSlot, foldersSlot}, a.shownSlots("p"))

	a.setWatched("p", []string{sectionID, editorSection})
	assert.Equal(t, []string{sidebarSlot, sheetSlot, foldersSlot, mainSlot, asideSlot, codeSlot}, a.shownSlots("p"))
}

func TestShownSlotsFollowWhatIsOnScreen(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), codePanel: true}
	a.present["p"] = true
	a.setScreen(contract.UIScreen{Workspace: "p", Section: "backlog", OnScreen: []string{"page:backlog", "session:agt_1"}})
	assert.Equal(t, []string{sidebarSlot, sheetSlot, foldersSlot, mainSlot, asideSlot}, a.shownSlots("p"))

	a.setScreen(contract.UIScreen{Workspace: "p", Section: "backlog", OnScreen: []string{"nvim:/r", "session:agt_1"}})
	assert.Equal(t, []string{sidebarSlot, sheetSlot, foldersSlot, mainSlot, asideSlot, codeSlot}, a.shownSlots("p"))
}

func TestForgetWorkspaceDropsItsRemindersRunNeedsAndTools(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState()}
	a.reminders.set("p", []reminder{{Session: "agt_1", At: time.Unix(100, 0)}})
	a.runNeeds.set("p", []runNeed{{Run: "run_1"}})
	_, ok := a.tools.apply(nvimInstancesTopic, json.RawMessage(`{"workspace":"p","instances":[{"root":"/r","state":"running"}]}`))
	require.True(t, ok)
	_, ok = a.tools.apply(terminalInstancesTopic, json.RawMessage(`{"workspace":"p","instances":[{"id":"t1","root":"/r"}]}`))
	require.True(t, ok)

	a.forgetWorkspace("p")

	assert.NotContains(t, a.reminders.byWS, "p")
	assert.NotContains(t, a.runNeeds.byWS, "p")
	assert.NotContains(t, a.tools.nvim, "p")
	assert.NotContains(t, a.tools.terminals, "p")
}
