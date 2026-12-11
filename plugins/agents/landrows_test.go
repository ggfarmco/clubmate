package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBackFromAReviewerGoesWhereItWasOpened(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_r", GateFor: &gateFor{Lander: "agt_l"}}
	assert.Equal(t, "gate:gt_1", reviewBack(rec, reviewTrail{Reviewer: "agt_r", From: "gate:gt_1"}))
	assert.Equal(t, "agt_l", reviewBack(rec, reviewTrail{Reviewer: "agt_other", From: "gate:gt_1"}))
}
