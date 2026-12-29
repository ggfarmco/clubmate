package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// "What is written here" gets the words that the speaker sees: no closed form, no hidden part, no page source.
func TestPageTextHasOnlyWhatIsOnThePage(t *testing.T) {
	page := `{"meta": {"title": "The lamp"}, "tree": {"type": "column", "props": {}, "children": [
		{"type": "document", "props": {"html": "<style>p{}</style><p>It hangs in\n the hall.</p><ul><li>red</li> <li>blue</li></ul>"}},
		{"type": "button", "props": {"label": "Delete"}, "children": [{"type": "text", "props": {"text": "in the closed form"}}]},
		{"type": "text", "props": {"text": "hidden"}, "showIf": ["lit", false]}]}}`
	got, err := pageText(json.RawMessage(page), time.Now())
	require.NoError(t, err)
	require.Equal(t, "The lamp\nIt hangs in the hall.\nred\nblue\nDelete", got)

	long := cutText(strings.Repeat("я", maxViewBytes))
	require.LessOrEqual(t, len(long), maxViewBytes)
	require.True(t, strings.HasSuffix(long, cutNote))
}
