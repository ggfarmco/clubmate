package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestAUnitWithAHiddenRootIsNotShownAsOlder(t *testing.T) {
	t.Parallel()
	now := time.Now()
	old := now.Add(-2 * time.Hour)
	recs := []record{
		{ID: "plain", Status: statusClosed, UpdatedAt: old},
		{ID: "reviewer", Status: statusClosed, UpdatedAt: old, GateFor: &gateFor{Lander: "gone"}},
		{ID: "child", Status: statusClosed, UpdatedAt: old, lineage: lineage{ParentSession: "reviewer"}},
	}
	assert.Equal(t, map[string]string{"plain": "plain"}, shownUnits(recs, now.Add(-time.Hour), nil))
}
