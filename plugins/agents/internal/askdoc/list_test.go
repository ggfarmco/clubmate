package askdoc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReplayAfterUndo(t *testing.T) {
	var docs List
	at := time.Now()
	require.True(t, docs.Add(Payload{Request: "doc"}, at, 1))
	first := Closed{Request: "doc", State: Held, ID: "first"}
	undo := Closed{Request: "doc", State: Waiting, ID: "undo"}
	require.NotEmpty(t, docs.Close(first, at, 1))
	require.NotEmpty(t, docs.Close(undo, at, 1))
	require.Empty(t, docs.Close(first, at, 1))
	require.True(t, docs[0].Waits())
	require.NotEmpty(t, docs.Close(Closed{Request: "doc", State: Held, ID: "second"}, at, 1))
	require.Empty(t, docs.Close(undo, at, 1))
	require.Equal(t, "second", docs[0].AnswerID)
}
