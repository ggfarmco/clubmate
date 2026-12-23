package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAHeldNeedComesBackWithNoSecondNotification(t *testing.T) {
	waits, held := []needEntry{{ID: "fc_1"}}, []needEntry{{ID: "fc_1", Held: true}}
	assert.Equal(t, statusWaiting, cardNeedChanges("ws", nil, waits)[0].Status)
	assert.Empty(t, cardNeedChanges("ws", nil, held))
	for _, step := range [][2][]needEntry{{waits, held}, {held, waits}} {
		got := cardNeedChanges("ws", step[0], step[1])
		assert.Len(t, got, 1)
		assert.Empty(t, got[0].Status)
		assert.Empty(t, got[0].RequestKind)
	}
}
