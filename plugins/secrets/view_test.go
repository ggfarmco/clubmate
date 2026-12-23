package main

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

const pastedValue = "ghp_dummyvalue1234567890"

func (e *testEnv) ui(action, node string, value any) error {
	e.t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	_, err = e.p.uiEvent(e.t.Context(), pluginsdk.UIEvent{Slot: settingsSlot, NodeID: node, Action: action, Value: raw})
	return err
}

func (e *testEnv) tree() string {
	e.h.mu.Lock()
	defer e.h.mu.Unlock()
	return string(e.h.trees["/"+settingsSlot])
}

func (e *testEnv) shows(text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return strings.Contains(e.tree(), text) }, 5*time.Second)
}
