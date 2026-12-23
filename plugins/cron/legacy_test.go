package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func downlevel(t *testing.T, screen sdui.Screen, selected map[string]string) []byte {
	t.Helper()
	raw, err := json.Marshal(screen)
	require.NoError(t, err)
	var decoded sdui.Screen
	require.NoError(t, json.Unmarshal(raw, &decoded))
	compiled, err := isdui.CompileScreen(decoded, func(route string) bool { return route == jobRoute || route == listRoute }, nil)
	require.NoError(t, err)
	var parts struct {
		Tree  json.RawMessage `json:"tree"`
		State json.RawMessage `json:"state"`
	}
	require.NoError(t, json.Unmarshal(compiled, &parts))
	tree, err := sdui.IndexKeyed(parts.Tree)
	require.NoError(t, err)
	out, err := isdui.Downlevel(tree, parts.State, time.Now(), selected)
	require.NoError(t, err)
	return out
}
