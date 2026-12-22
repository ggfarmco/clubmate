package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscussionReadsAreReadOnly(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../*/plugin.json")
	require.NoError(t, err)
	var reads []string
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var manifest struct {
			Contributes struct {
				Commands []struct {
					ID       string `json:"id"`
					Agent    bool   `json:"agent"`
					ReadOnly bool   `json:"readOnly"`
				} `json:"commands"`
			} `json:"contributes"`
		}
		require.NoError(t, json.Unmarshal(raw, &manifest))
		for _, c := range manifest.Contributes.Commands {
			if c.Agent && c.ReadOnly {
				reads = append(reads, strings.NewReplacer(".", "_", "-", "_").Replace(c.ID))
			}
		}
	}
	assert.Subset(t, reads, discussReads)
}
