package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

func TestCardChipDropsTheNumberTheTitleAlreadyHas(t *testing.T) {
	t.Parallel()
	c := &agentsapi.Card{Number: 4, StepTitle: "Analyst"}

	assert.Equal(t, "#4 · Analyst step", cardChip(c, "Analyst"))
	assert.Equal(t, "Analyst step", cardChip(c, "#4 Analyst"))
	assert.Equal(t, "#4 · Analyst step", cardChip(c, "#45 Analyst"))
	assert.Empty(t, cardChip(&agentsapi.Card{Number: 4}, "#4 Analyst"))
}
