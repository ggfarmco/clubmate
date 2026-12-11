package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCleanupPreTicksOnlyWhatCostsNothing(t *testing.T) {
	t.Parallel()
	free := folderWorktree{Read: true, Landed: true}
	tests := []struct {
		name string
		row  cleanupRow
		want bool
	}{
		{"merged and free", cleanupRow{Group: cleanupMerged, State: free}, true},
		{"proved PR", cleanupRow{Group: cleanupPRMerged, State: free}, true},
		{"not read yet", cleanupRow{Group: cleanupMerged}, false},
		{"ignored files", cleanupRow{Group: cleanupMerged, State: folderWorktree{Read: true, Landed: true, Ignored: 1}}, true},
		{"a secret file", cleanupRow{Group: cleanupMerged, State: folderWorktree{Read: true, Landed: true, Ignored: 1, Secrets: []string{".env.local"}}}, false},
		{"an open session", cleanupRow{Group: cleanupMerged, Closes: []string{"agt_1"}, State: free}, false},
		{"no proof", cleanupRow{Group: cleanupGone, State: free}, false},
		{"idle", cleanupRow{Group: cleanupIdle, State: free}, false},
		{"by hand", cleanupRow{Group: cleanupHand, State: free}, false},
		{"risky", cleanupRow{Group: cleanupRisky, State: free}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.row.preTick())
		})
	}
}

func TestArchiveRemovesIgnoredFilesButKeepsSecrets(t *testing.T) {
	t.Parallel()
	built, _ := treeStep(folderWorktree{Read: true, Remote: true, Ignored: 40}, false, false, nil)
	kept, anyway := treeStep(folderWorktree{Read: true, Remote: true, Ignored: 40, Secrets: []string{"api/.env.local"}}, false, false, nil)

	assert.Equal(t, stepRemove, built.Action)
	assert.Equal(t, stepKeep, kept.Action)
	assert.Equal(t, ".env.local would be lost", kept.Why)
	assert.True(t, anyway)
}
