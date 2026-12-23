package bus_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
)

func TestPublishReadAndCursor(t *testing.T) {
	b := openBus(t)
	e1, err := b.Publish(t.Context(), "session.created", "core", json.RawMessage(`{"id":"ses_1"}`))
	require.NoError(t, err)
	e2, err := b.Publish(t.Context(), "workspace.created", "core", nil)
	require.NoError(t, err)
	assert.Equal(t, e2.Seq, b.Head())
	got, err := b.Read(t.Context(), "session.*", 0, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, e1.Seq, got[0].Seq)
	assert.JSONEq(t, `{"id":"ses_1"}`, string(got[0].Payload))
	require.NoError(t, b.SetCursor(t.Context(), "agent-a", e1.Seq))
	cur, err := b.Cursor(t.Context(), "agent-a")
	require.NoError(t, err)
	assert.Equal(t, e1.Seq, cur)
}

func openBus(t *testing.T) *bus.Bus {
	t.Helper()
	b, err := bus.Open(filepath.Join(t.TempDir(), "bus.db"))
	require.NoError(t, err)
	t.Cleanup(func() { b.Close() })
	return b
}
