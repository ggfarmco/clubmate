package news

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type noticeKV map[string]json.RawMessage

func (m noticeKV) StorageSet(_ context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	m[key] = raw
	return err
}
func (m noticeKV) StorageGet(_ context.Context, key string, out any) (bool, error) {
	raw, ok := m[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}
func (m noticeKV) StorageList(context.Context, string) ([]string, error) { return nil, nil }
func (m noticeKV) StorageDelete(_ context.Context, key string) error     { delete(m, key); return nil }

func TestReadMarksFollowAPersonAcrossRestart(t *testing.T) {
	ctx := t.Context()
	kv := noticeKV{}
	now := time.Now()
	load := func() *Store {
		s, err := Load(ctx, kv, func() time.Time { return now })
		require.NoError(t, err)
		return s
	}
	s := load()
	raw := json.RawMessage(`{"id":"ntf_1","workspace":"w","owner":"agt_2","message":"Ready"}`)
	for i := range 2 {
		changed, err := s.Post(ctx, raw, now)
		require.NoError(t, err)
		require.Equal(t, i == 0, changed)
	}
	changed, err := s.Opened(ctx, "a", []string{"ntf_1", "old"})
	require.NoError(t, err)
	require.True(t, changed)
	s = load()
	require.Len(t, s.Notices("a"), 1)
	require.True(t, s.Notices("a")[0].Read)
	require.False(t, s.Notices("b")[0].Read)
	require.Equal(t, "agt_2", s.Notices("b")[0].Owner)
	changed, err = s.Opened(ctx, "a", []string{"ntf_1"})
	require.NoError(t, err)
	require.False(t, changed)
	now = now.Add(Keep)
	require.Empty(t, s.Notices("a"))
}
