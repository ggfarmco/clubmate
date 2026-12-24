package asking_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/asking"
)

type noStore struct{}

func (noStore) Get(context.Context, string, any) (bool, error) { return false, nil }
func (noStore) Set(string, any) error                          { return nil }
func (noStore) Delete(string)                                  {}

func TestOnlyANewerAnswerBringsAPutOffCardBack(t *testing.T) {
	t.Parallel()
	var f asking.Flows
	id := asking.FlowID{Workspace: "ws", Client: "mac"}
	require.NoError(t, f.Load(t.Context(), noStore{}, id))
	settle := func(marks asking.Marks) string {
		turn, _ := f.Turn(id)
		p, _ := f.Settle(id, turn, []string{"card", "other"}, nil, marks)
		return p.Current
	}
	f.Start(id, "")
	require.Equal(t, "card", settle(nil))
	failed := time.Date(2026, 12, 23, 14, 42, 0, 0, time.UTC)
	f.PutOff(id, "card", failed)
	require.Equal(t, "other", settle(asking.Marks{"card": failed}))
	f.PutOff(id, "other", time.Time{})
	assert.Empty(t, settle(nil))
	assert.Empty(t, settle(asking.Marks{"card": failed.Add(-time.Minute)}))
	assert.Equal(t, "card", settle(asking.Marks{"card": failed.Add(time.Minute)}))
}
