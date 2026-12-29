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

func (e *testEnv) press(act pluginsdk.ActionFunc, value any) error {
	e.t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	_, err = act(e.t.Context(), pluginsdk.UIEvent{By: testutil.Owner, Route: routeSettings, Value: raw})
	return err
}

func (e *testEnv) tree() string {
	e.t.Helper()
	s, err := e.p.settingsScreen(e.t.Context(), pluginsdk.ScreenRequest{Route: routeSettings})
	require.NoError(e.t, err)
	raw, err := json.Marshal(s.Tree)
	require.NoError(e.t, err)
	return string(raw)
}

func (e *testEnv) shows(text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return strings.Contains(e.tree(), text) }, 5*time.Second)
}
