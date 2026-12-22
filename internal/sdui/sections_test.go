package sdui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil/storecontract"
)

func TestPhoneTrueIsKeptForASectionOutsideTheRail(t *testing.T) {
	yes, no := true, false
	list := internalsdui.NewSections([]internalsdui.Section{
		{SectionDef: internalsdui.SectionDef{ID: "a", Phone: &yes}, Plugin: "p"},
		{SectionDef: internalsdui.SectionDef{ID: "b", Phone: &yes, Rail: &yes}, Plugin: "p"},
		{SectionDef: internalsdui.SectionDef{ID: "c", Phone: &yes, Rail: &no}, Plugin: "p"},
		{SectionDef: internalsdui.SectionDef{ID: "d", Phone: &no}, Plugin: "p"},
	}).List()
	assert.Nil(t, list[0].Phone)
	assert.Nil(t, list[1].Phone)
	assert.Equal(t, &yes, list[2].Phone)
	assert.Equal(t, &no, list[3].Phone)
}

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
