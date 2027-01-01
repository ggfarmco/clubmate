package graphs

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStepPlaceIsRelativeOnlyInsideTheRunFolder(t *testing.T) {
	t.Parallel()
	for dir, want := range map[string]string{
		"/repo":            "",
		"/repo/.wt/side":   ".wt/side",
		"/repository":      "whole",
		"/":                "whole",
		"/other/repo/.wt/": "whole",
	} {
		assert.Equal(t, want, stepPlace("/repo", dir, "whole"), dir)
	}
	assert.Equal(t, "whole", stepPlace("", "/repo", "whole"), "a run with no folder")
}
