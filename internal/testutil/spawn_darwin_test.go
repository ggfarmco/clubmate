package testutil

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpawnReturnsBothStreamsAndTheExitStatus(t *testing.T) {
	t.Setenv("SPAWN_PROBE", "env")

	out, err := Spawn("sh", "-c", `echo "out $SPAWN_PROBE"; echo err >&2; read line; echo "in $line"; exit 3`)

	var spawnErr *SpawnError
	require.True(t, errors.As(err, &spawnErr), "%v", err)
	assert.Equal(t, 3, spawnErr.Status.ExitStatus())
	assert.Equal(t, "out env\nerr\nin \n", string(out))
}
