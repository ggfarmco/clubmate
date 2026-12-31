package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"

	"github.com/stretchr/testify/require"
)

func TestCommandRefusalReasons(t *testing.T) {
	for _, e := range []error{errTurnChanged, errConnectSeen, errArchiveSeen, errArchiveHeld, errNoTask, errNoSession} {
		wrapped := fmt.Errorf("submit: %w", e)
		got := withReason(wrapped)
		require.Equal(t, contract.ReasonStale, pluginsdk.ReasonOf(got))
		require.EqualError(t, got, wrapped.Error())
	}
	require.EqualError(t, errTurnChanged, "the session's turn changed since you saw it")
	for _, e := range []error{errConnectStale, errLandStale} {
		require.Equal(t, contract.ReasonAnswered, pluginsdk.ReasonOf(withReason(e)))
	}
}

func TestImportUnreadReportsWithoutTheOldScreen(t *testing.T) {
	var saved savedRecord
	require.NoError(t, json.Unmarshal([]byte(`{"id":"agt_123","resultFold":{"opened":2},"openOnSelect":[{"for":"a","path":"one"}],"docsLater":{"lead":"two","docs":[{"for":"a","path":"one"},{"for":"b","path":"two"}]}}`), &saved))
	rec := saved.current()
	require.Equal(t, "agt_123", rec.ID)
	require.Len(t, rec.UnreadDocs, 2)
	require.Equal(t, "two", rec.UnreadDocs[1].Path)
	raw, err := json.Marshal(rec)
	require.NoError(t, err)
	for _, key := range []string{"resultFold", "openOnSelect", "docsLater"} {
		require.NotContains(t, string(raw), key)
	}
	var next savedRecord
	require.NoError(t, json.Unmarshal(raw, &next))
	require.Equal(t, rec.UnreadDocs, next.current().UnreadDocs)
}
