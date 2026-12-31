package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseLinuxPlatform(t *testing.T) {
	id, err := platformUUID(t.Context())
	if err == nil {
		require.Len(t, id, 32)
	} else {
		require.Empty(t, id)
	}
}
