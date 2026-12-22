package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMayLandSaysThatTheFilesAreUnread(t *testing.T) {
	t.Parallel()

	call := mayLandCall(t.Context(), "fc_1", landGateArgs{Target: t.TempDir(), Old: "a", Tree: "b"})

	assert.Equal(t, true, call["unread"])
}
