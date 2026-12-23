package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTheCoreWaitsLongerThanAWriteTakes(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	require.NoError(t, err)
	var manifest struct {
		Contributes struct {
			Commands []struct {
				ID      string
				Timeout int
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	for _, c := range manifest.Contributes.Commands {
		if !slices.Contains(readOnly, c.ID) {
			assert.Greater(t, time.Duration(c.Timeout)*time.Second, writeTimeout, c.ID)
		}
	}
}
