package dayretro

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/memoryapi"
)

const testWS = "ws"

type memStorage map[string][]byte

func (s memStorage) StorageGet(_ context.Context, key string, out any) (bool, error) {
	raw, ok := s[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (s memStorage) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	s[key] = raw
	return err
}

func (s memStorage) StorageDeletePrefix(_ context.Context, prefix string) error {
	maps.DeleteFunc(s, func(key string, _ []byte) bool { return strings.HasPrefix(key, prefix) })
	return nil
}

func (s memStorage) StorageList(_ context.Context, prefix string) ([]string, error) {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(s)), func(key string) bool { return !strings.HasPrefix(key, prefix) }), nil
}

type memNotes map[string][]memoryapi.Note

func (n memNotes) Read(_ context.Context, _ string, agents []string) (map[string][]memoryapi.Note, error) {
	out := map[string][]memoryapi.Note{}
	for _, agent := range agents {
		out[agent] = slices.Clone(n[agent])
	}
	return out, nil
}

func (n memNotes) Change(ctx context.Context, ws string, agents []string, _ string, _ time.Duration, fn func(map[string][]memoryapi.Note) (string, error)) (string, error) {
	cur, _ := n.Read(ctx, ws, agents)
	meta, err := fn(cur)
	if err == nil {
		maps.Copy(n, cur)
	}
	return meta, err
}

type tidySession struct {
	m     *Module
	crew  Crew
	notes memNotes
}

func (s tidySession) Start(ctx context.Context, ws string, d Day, _ string, _ council.Seat) error {
	_, err := s.m.ReadTidy(ctx, ws, d.ID, s.crew, s.notes)
	return err
}

func (tidySession) Remind(context.Context, string, Day, string, council.Seat, string) error {
	return nil
}

func TestUndoOfACleanupBringsBackEachNoteThatNobodyChanged(t *testing.T) {
	ctx, storage := t.Context(), memStorage{}
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	boot := func() *Module {
		m := New(storage, func() time.Time { return now }, func(string, Day) {})
		require.NoError(t, m.Load(ctx, testWS))
		return m
	}
	old := now.Add(-72 * time.Hour)
	note := func(id, source string, size, hours int) memoryapi.Note {
		return memoryapi.Note{ID: id, Text: id + strings.Repeat(".", size), Source: source, Run: "run", At: old.Add(time.Duration(hours) * time.Hour)}
	}
	notes := memNotes{
		"dev1": {note("fn_user", SourceUser, 900, 0), note("fn_own", SourceSelf, 900, 9)},
		"dev2": {note("fn_twin", "retro #2", 900, 5), note("fn_kept", "retro #3", 200, 6)},
		"qa1":  {note("fn_moved", "retro #4", 300, 7)},
	}
	for i := range 14 {
		notes["dev1"] = append(notes["dev1"], note("fn_long"+string(rune('a'+i)), "retro #1", 990, i+1))
	}
	before, _ := notes.Read(ctx, testWS, []string{"dev1", "dev2", "qa1"})
	crew := Crew{Team: Team{"dev": {"dev1", "dev2"}, "qa": {"qa1"}}, Agents: []string{"dev1", "dev2", "qa1"}}

	m := boot()
	d, _, err := m.Open(ctx, testWS, nil, true)
	require.NoError(t, err)
	_, err = m.BeginTidy(ctx, testWS, d.ID, crew, notes)
	require.NoError(t, err)
	require.NoError(t, m.StartJob(ctx, testWS, d.ID, JobTidy, council.Work{}, tidySession{m, crew, notes}))
	d, _ = m.Day(testWS, d.ID)
	call := TidyCall{Finish: true, Exists: func(string) bool { return true }, Items: []TidyItem{
		{Note: "fn_longa", Do: DoChange, Text: "Short.", Why: "shorter"},
		{Note: "fn_twin", Do: DoMerge, Into: "fn_longa", Why: "the same"},
		{Note: "fn_kept", Do: DoMerge, Into: "fn_own", Why: "the same"},
		{Note: "fn_moved", Do: DoMove, To: "dev", Why: "a developer does it"},
		{Note: "fn_longb", Do: DoRemove, Proof: "docs/a.md", Why: "a document says it"},
	}}
	_, err = m.PlanTidy(ctx, testWS, d.Runs[JobTidy].Run, crew, call, notes)
	require.ErrorContains(t, err, "12000")
	require.ErrorContains(t, err, "into names the own note fn_own")
	assert.Equal(t, before["dev1"], notes["dev1"])
	call.Items = []TidyItem{{Note: "fn_kept", Do: DoChange, Text: "Kept.", Why: "shorter"}}
	for _, id := range []string{"c", "d", "e", "f"} {
		call.Items = append(call.Items, TidyItem{Note: "fn_long" + id, Do: DoRemove, Why: NotNeeded + " one card"})
	}
	_, err = m.PlanTidy(ctx, testWS, d.Runs[JobTidy].Run, crew, call, notes)
	require.NoError(t, err)
	d, err = m.ApplyTidy(ctx, testWS, d.ID, crew, notes, nil)
	require.NoError(t, err)
	require.Equal(t, TidyApplied, d.Tidy.State)
	for agent, list := range notes {
		assert.True(t, SeesAll(list), agent)
	}
	assert.Empty(t, notes["qa1"])

	now = now.Add(8 * time.Hour)
	edited := slices.IndexFunc(notes["dev1"], func(n memoryapi.Note) bool { return n.ID == "fn_longa" })
	notes["dev1"][edited] = memoryapi.Note{ID: "fn_longa", Text: "Mine.", Source: SourceUser, At: now}
	added := memoryapi.Note{ID: "fn_added", Text: "New.", Source: SourceUser, At: now}
	notes["dev2"] = append(notes["dev2"], added)

	out, err := boot().UndoTidy(ctx, testWS, d.ID, crew, notes)
	require.NoError(t, err)
	assert.Equal(t, []KeptNote{{Note: "fn_longa", Agent: "dev1"}}, out.Kept)
	i := slices.IndexFunc(before["dev1"], func(n memoryapi.Note) bool { return n.ID == "fn_longa" })
	before["dev1"][i] = memoryapi.Note{ID: "fn_longa", Text: "Mine.", Source: SourceUser, At: now}
	before["dev2"] = append(before["dev2"], added)
	for agent, list := range before {
		assert.ElementsMatch(t, list, notes[agent], agent)
		assert.Equal(t, ShownNotes(list), ShownNotes(notes[agent]), agent)
	}
	_, off := TidyOff(boot().Days(testWS))
	assert.True(t, off)
}
