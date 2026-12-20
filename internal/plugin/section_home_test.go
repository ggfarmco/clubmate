package plugin_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
)

func TestSectionHomeReachesUISections(t *testing.T) {
	h := testutil.NewHarness(t)
	manifest := `{"id":"alpha","name":"Alpha","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"alpha","title":"Alpha","views":true,"home":"page/needs"}]}}`
	h.Start(t, testutil.EchoPluginDirAs(t, manifest))

	var list []internalsdui.Section
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.sections", struct{}{}, &list))

	require.Len(t, list, 1)
	assert.Equal(t, "page/needs", list[0].Home)
}
