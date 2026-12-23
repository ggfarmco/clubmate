package sdui_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func keyed(t testing.TB, tree string) *sdui.Keyed {
	t.Helper()
	k, err := sdui.IndexKeyed([]byte(tree))
	require.NoError(t, err)
	return k
}
