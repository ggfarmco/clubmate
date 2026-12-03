package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func TestLegacySlotsEqualThePreScreenTrees(t *testing.T) {
	for _, c := range sidebarCases() {
		t.Run(c.name, func(t *testing.T) {
			screen := listScreen(c.jobs, goldenNow)
			row := c.stored
			if row == "" {
				row = screen.Meta.DefaultParam
			}
			assertGolden(t, c.name, downlevel(t, screen, map[string]string{jobRoute: row}))
		})
	}
	for _, c := range mainCases() {
		t.Run(c.name, func(t *testing.T) {
			screen := jobScreen(c.job, c.jobs, c.titles, c.statuses, c.open, c.runs, c.draft, c.cat, goldenNow)
			assertGolden(t, c.name, downlevel(t, screen, nil))
		})
	}
}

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

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", "legacy", name+".json"))
	require.NoError(t, err)
	var w, g any
	require.NoError(t, json.Unmarshal(want, &w))
	require.NoError(t, json.Unmarshal(got, &g))
	assert.Equal(t, w, g)
}
