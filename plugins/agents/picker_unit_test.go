package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestPickerRefusesAGatedRepoPerRowAndDimsAMissingFolder(t *testing.T) {
	d := pickerData{
		places: placesResult{
			Repos: []placeRepo{{Repo: "/shop", Name: "shop", Label: "Worktrees · shop"}, {Repo: "/ledger", Name: "ledger", Label: "Worktrees · ledger · Tool call gates", Reason: "Codex can't run here: ledger has Tool call gates", Use: "claude", UseLabel: "Claude"}},
			Worktrees: []placeWorktree{
				{Path: "/shop", Repo: "/shop", Label: "main", Word: "current", Current: true},
				{Path: "/shop/.worktrees/gone", Repo: "/shop", Label: "gone", Word: "missing", Missing: true, Reason: "The folder .worktrees/gone is gone. Remove it from the title's switcher."},
				{Path: "/ledger", Repo: "/ledger", Label: "main"},
			},
		},
		agents: map[string][]catalogEntry{
			"/shop":   {{Agent: "claude", Label: "Claude", First: true}, {Agent: "codex", Label: "Codex"}},
			"/ledger": {{Agent: "claude", Label: "Claude", First: true}, {Agent: "codex", Label: "Codex", Blocked: "Codex can't run here: this repo has Tool call gates"}},
		},
	}
	form := worktreesView(d, pickerState{open: true, agent: "codex"})

	items := form.Children[0].Props["items"].([]sdui.Item)
	byID := map[string]sdui.Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	assert.False(t, byID["in:/shop"].Disabled)
	assert.True(t, byID["in:/ledger"].Disabled)
	assert.False(t, byID["in:/ledger"].Faint)
	assert.True(t, byID["in:/shop/.worktrees/gone"].Disabled && byID["in:/shop/.worktrees/gone"].Faint)

	footers := map[string]sdui.Node{}
	for _, c := range form.Children[1:] {
		footers[c.Props["footer"].(string)] = c
	}
	ledger := footers["repo:/ledger"]
	require.NotNil(t, findNode(ledger, "newIn/use/claude/repo:/ledger"))
	assert.Equal(t, true, findNode(ledger, "newIn/start/repo:/ledger").Props["disabled"])
	assert.Nil(t, findNode(ledger, "newIn/agent/repo:/ledger").Props["detailTone"])
	assert.Nil(t, findNode(footers["repo:/shop"], "newIn/start/repo:/shop").Props["disabled"])
	assert.Equal(t, true, findNode(footers["missing:/shop/.worktrees/gone"], "newIn/start/missing:/shop/.worktrees/gone").Props["disabled"])
}

func TestPickerOffersTheBranchesPastFiveAsAShowMoreRow(t *testing.T) {
	d := pickerData{places: placesResult{
		Repos:    []placeRepo{{Repo: "/shop", Name: "shop", Label: "Worktrees"}},
		Branches: []placeBranch{{Repo: "/shop", Name: "fx-rates", Word: "+ worktree"}},
		More:     map[string]int{"/shop": 3},
	}}

	items := worktreesView(d, pickerState{open: true}).Children[0].Props["items"].([]sdui.Item)

	last := items[len(items)-1]
	assert.Equal(t, "more:/shop", last.ID)
	assert.Equal(t, "show 3 more", last.Label)
}
