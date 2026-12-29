package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseLinuxPlatform(t *testing.T) {
	require.NoError(t, new(awake).init(t.Context(), nil))
	_, err := assertIOKit(nil)
	require.ErrorIs(t, err, errPower)
	require.ErrorIs(t, setClamshellIOKit(true), errPower)
}
