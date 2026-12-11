package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduleTimesHaveNoMonotonicReading(t *testing.T) {
	now := time.Now()
	every, err := parseSchedule("", "", "15m", "", "", now)
	require.NoError(t, err)
	next, ok := every.Next(now)
	require.True(t, ok)
	in, err := parseSchedule("", "", "", "", "30m", now)
	require.NoError(t, err)
	assert.NotContains(t, next.String(), "m=")
	assert.NotContains(t, in.At.String(), "m=")
}
