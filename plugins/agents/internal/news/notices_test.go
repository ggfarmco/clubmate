package news

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"clubmate/pkg/contract"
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

func TestEachPersonReadsTheirOwnNoticesAcrossRestart(t *testing.T) {
	ctx := t.Context()
	kv := noticeKV{}
	now := time.Now()
	load := func() *Store {
		s, err := Load(ctx, kv, func() time.Time { return now })
		require.NoError(t, err)
		return s
	}
	s := load()
	for i := range 2 {
		for _, raw := range []string{`{"id":"ntf_1","workspace":"w","owner":"agt_2","message":"Ready"}`, `{"id":"ntf_2","workspace":"w","to":"a","message":"Answer"}`} {
			changed, err := s.Post(ctx, json.RawMessage(raw), now)
			require.NoError(t, err)
			require.Equal(t, i == 0, changed)
		}
	}
	for i := range noticeLimit {
		_, err := s.Post(ctx, json.RawMessage(fmt.Sprintf(`{"id":"ntf_b%d","workspace":"w","to":"b","message":"Many"}`, i)), now)
		require.NoError(t, err)
	}
	changed, err := s.Opened(ctx, contract.PersonOwner, []string{"ntf_1", "ntf_2", "old"})
	require.NoError(t, err)
	require.True(t, changed)
	s = load()
	require.Len(t, s.Notices(contract.PersonOwner), 1, "the many of another person push nothing out")
	require.True(t, s.Notices(contract.PersonOwner)[0].Read)
	require.Equal(t, "agt_2", s.Notices(contract.PersonOwner)[0].Owner)
	require.Len(t, s.Notices("a"), 1)
	require.Equal(t, "ntf_2", s.Notices("a")[0].ID)
	require.False(t, s.Notices("a")[0].Read, "only the one whom it is for reads it")
	changed, err = s.Opened(ctx, contract.PersonOwner, []string{"ntf_1"})
	require.NoError(t, err)
	require.False(t, changed)
	now = now.Add(Keep)
	require.Empty(t, s.Notices(contract.PersonOwner))
}
