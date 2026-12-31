package turntimes

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStopSurvivesRestart(t *testing.T) {
	t.Parallel()
	dir, start := t.TempDir(), time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	line := func(turn, seq int, after time.Duration, kind, payload string) string {
		return fmt.Sprintf(`{"workspace":"w","session":"agt_1","turn":%d,"seq":%d,"ts":%q,"kind":%q,"payload":%s}`+"\n", turn, seq, start.Add(after).Format(time.RFC3339Nano), kind, payload)
	}
	log := []string{
		line(1, 1, 0, "session/prompt", `{"prompt":[]}`),
		line(1, 2, time.Minute, "turn_end", `{"error":"You've hit your weekly limit"}`),
		line(1, 3, time.Minute, KindLimitStop, `{"turn":1,"at":"2026-11-30T02:01:00Z","name":"weekly","reset":"2026-11-30T10:00:00Z","next":"2026-11-30T10:01:30Z"}`),
		line(2, 4, 8*time.Hour+90*time.Second, "session/prompt", `{"prompt":[]}`),
		line(2, 5, 9*time.Hour, "turn_end", `{"stopReason":"end_turn"}`),
	}
	read := func(lines []string, off int64, last *Row) *Store {
		store, err := OpenStore(dir, start.Add(12*time.Hour))
		require.NoError(t, err)
		m, book := NewMeter("claude", Traits{ClaudeSession: true, LosesCalls: true}, last), NewStopBook(store.OpenStop("agt_1"))
		var rows []Row
		for _, l := range lines {
			off += int64(len(l))
			got, events := m.Take([]byte(l), off)
			rows = append(rows, got...)
			book.Take(events...)
		}
		_, seq := m.End()
		require.NoError(t, store.Append(rows, book.Changed(), &Mark{Session: "agt_1", Off: off, Last: seq}))
		return store
	}

	store := read(log[:3], 0, nil)
	open, ok := store.OpenStop("agt_1")
	require.True(t, ok)
	assert.Equal(t, "agt_1@1", open.ID)

	last, err := store.LastRow("agt_1")
	require.NoError(t, err)
	want := open
	want.End = start.Add(8*time.Hour + 90*time.Second)
	assert.Equal(t, []Stop{want}, read(log[3:], store.Cursor("agt_1").Off, last).Stops("w", ""))
	assert.Equal(t, []Stop{want}, read(log, 0, nil).Stops("w", ""))
}

func TestStopsCountOnce(t *testing.T) {
	t.Parallel()
	at := func(hour float64) time.Time {
		return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(hour * float64(time.Hour)))
	}
	hours := func(n float64) int64 { return ms(int64(n * float64(time.Hour.Milliseconds()))).Milliseconds() }
	stop := func(id, session, card string, turn int, from, reset, end float64) Stop {
		return Stop{ID: id, Workspace: "w", Session: session, Card: card, Turn: turn, Agent: "claude", Name: "weekly", From: at(from), Reset: at(reset), Next: at(reset), End: at(end)}
	}
	stops := []Stop{
		stop("a@1", "a", "card", 1, 2, 5, 5),
		stop("a@2", "a", "card", 2, 5, 8, 9),
		stop("card@1", "", "card", 0, 2, 5, 5),
		stop("b@7", "b", "", 7, 3, 5, 5),
		stop("moved@1", "", "moved", 0, 4, 5, 4.01),
	}
	row := func(session string, turn int, from, to, limit float64) Row {
		return Row{ID: fmt.Sprint(session, from), Workspace: "w", Session: session, Turn: turn, Agent: "claude", From: at(from), To: at(to), Limit: hours(limit)}
	}
	rows := []Row{
		row("b", 6, 1, 2, 2),
		row("b", 7, 5.25, 5.5, 1),
		row("c", 1, 6, 7, 0),
	}
	stops[3].Why, rows[1].Own = WhyCancelled, true

	all := WithLimitRows(stops, rows)
	r := StopsOf(ResolveStops(all, all, nil, at(12), func(Stop) bool { return false }), rows, Filter{Days: 7}, Clock{Now: at(12), Zone: time.UTC})

	require.Len(t, r.List, 1)
	item := r.List[0]
	assert.Equal(t, hours(7), item.Clock)
	assert.Equal(t, hours(9), item.Sum)
	assert.Equal(t, hours(6), *item.Before)
	assert.Equal(t, hours(1), *item.After)
	assert.Equal(t, hours(1.25), *item.Others)
	assert.Len(t, item.Members, 3)
}
