package r5

import (
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func helper(start time.Time) {
	require.Less(nil, time.Since(start), time.Second) // want "unscaled time bound"
	require.Less(nil, time.Since(start), testutil.Timeout(time.Second))
}
