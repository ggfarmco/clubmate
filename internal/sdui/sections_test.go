package sdui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil/storecontract"
)

func TestStoreContractSections(t *testing.T) {
	var all []internalsdui.Section
	for _, id := range []string{"cron", "docs", "hooks", "secrets"} {
		raw, err := os.ReadFile(filepath.Join("../../plugins", id, "plugin.json"))
		require.NoError(t, err)
		var manifest struct {
			Contributes struct {
				Sections []internalsdui.SectionDef `json:"sections"`
			} `json:"contributes"`
		}
		require.NoError(t, json.Unmarshal(raw, &manifest))
		for _, def := range manifest.Contributes.Sections {
			all = append(all, internalsdui.Section{SectionDef: def, Plugin: id})
		}
	}
	storecontract.Check(t, "./internal/sdui -run StoreContract", "ui-sections.json", storecontract.Marshal(t, internalsdui.NewSections(all).List()))
}
