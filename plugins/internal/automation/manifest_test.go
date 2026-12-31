package automation_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandsOnOneObjectRequireItsID(t *testing.T) {
	for section, commands := range map[string][]string{
		"cron":     {"show", "update", "pause", "resume", "run", "delete"},
		"triggers": {"show", "update", "pause", "resume", "delete"},
	} {
		raw, err := os.ReadFile(filepath.Join("..", "..", section, "plugin.json"))
		require.NoError(t, err)
		var m struct {
			Contributes struct {
				Commands []struct {
					ID   string `json:"id"`
					Args struct {
						Required []string `json:"required"`
					} `json:"args"`
				} `json:"commands"`
			} `json:"contributes"`
		}
		require.NoError(t, json.Unmarshal(raw, &m))
		var named []string
		for _, c := range m.Contributes.Commands {
			if slices.Contains(c.Args.Required, "id") {
				named = append(named, c.ID)
			}
		}
		for _, name := range commands {
			assert.Contains(t, named, section+"."+name)
		}
	}
}
