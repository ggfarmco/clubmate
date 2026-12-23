package bus

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"clubmate/pkg/lists"
)

const (
	defaultRetainAge  = 30 * 24 * time.Hour
	defaultRetainRows = 10000
	cursorMaxAge      = 90 * 24 * time.Hour
	pruneEvery        = time.Hour
	pruneBatch        = 5000
	stateAge          = 24 * time.Hour
	stateBatch        = 500
	statePause        = 20 * time.Millisecond
)

type Option func(*Bus)

func WithRetention(age time.Duration, rows int) Option {
	return func(b *Bus) {
		b.retainAge, b.retainRows = age, rows
	}
}

func WithStateTopics(topics ...string) Option {
	return func(b *Bus) {
		b.stateTopics = topics
	}
}

func (b *Bus) Oldest(ctx context.Context) (int64, error) {
	topics, err := json.Marshal(lists.NonNil(b.stateTopics))
	if err != nil {
		return 0, fmt.Errorf("read oldest seq: %w", err)
	}
	var seq int64
	if err := b.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT seq FROM events WHERE +topic NOT IN (SELECT value FROM json_each(?)) ORDER BY seq LIMIT 1), (SELECT MIN(seq) FROM events), 0)`, string(topics)).Scan(&seq); err != nil {
		return 0, fmt.Errorf("read oldest seq: %w", err)
	}
	return seq, nil
}

func (b *Bus) Prune(ctx context.Context, now time.Time) (int64, error) {
	last := b.Head()
	if last == 0 {
		return 0, nil
	}
	replaced, newest, err := b.stateEvents(ctx, now.Add(-stateAge), last)
	if err != nil {
		return 0, err
	}
	deleted, err := b.deleteReplaced(ctx, replaced)
	if err != nil {
		return deleted, err
	}
	kept, err := json.Marshal(lists.NonNil(newest))
	if err != nil {
		return deleted, fmt.Errorf("prune events: %w", err)
	}
	byAge, err := b.firstSince(ctx, now.Add(-b.retainAge), last)
	if err != nil {
		return deleted, err
	}
	cut := min(byAge, last-int64(b.retainRows)+1)
	var lowest sql.NullInt64
	if err := b.db.QueryRowContext(ctx, `SELECT MIN(seq) FROM cursors`).Scan(&lowest); err != nil {
		return deleted, fmt.Errorf("read cursors: %w", err)
	}
	if lowest.Valid {
		ceiling, err := b.firstSince(ctx, now.Add(-cursorMaxAge), last)
		if err != nil {
			return deleted, err
		}
		cut = min(cut, max(lowest.Int64, ceiling))
	}
	cut = min(cut, last)
	for {
		res, err := b.db.ExecContext(ctx, `DELETE FROM events WHERE seq IN (SELECT seq FROM events WHERE seq < ? AND seq NOT IN (SELECT value FROM json_each(?)) ORDER BY seq LIMIT ?)`, cut, string(kept), pruneBatch)
		if err != nil {
			return deleted, fmt.Errorf("prune events: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return deleted, fmt.Errorf("prune events: %w", err)
		}
		deleted += n
		if n < pruneBatch {
			return deleted, nil
		}
	}
}

func (b *Bus) stateEvents(ctx context.Context, before time.Time, last int64) (replaced, newest []int64, err error) {
	for _, topic := range b.stateTopics {
		rows, err := b.db.QueryContext(ctx, `SELECT seq, time, source, CASE WHEN json_valid(payload) THEN CASE WHEN json_type(payload, '$.workspace') = 'text' THEN json_extract(payload, '$.workspace') END END FROM events WHERE topic = ? AND seq <= ? ORDER BY seq DESC`, topic, last)
		if err != nil {
			return nil, nil, fmt.Errorf("read state events: %w", err)
		}
		defer rows.Close()
		seen := map[[2]string]bool{}
		for rows.Next() {
			var seq, nanos int64
			var source string
			var workspace sql.NullString
			if err := rows.Scan(&seq, &nanos, &source, &workspace); err != nil {
				return nil, nil, fmt.Errorf("scan state event: %w", err)
			}
			key := [2]string{source, workspace.String}
			switch {
			case workspace.String == "":
			case !seen[key]:
				seen[key] = true
				newest = append(newest, seq)
			case nanos < before.UnixNano():
				replaced = append(replaced, seq)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, nil, fmt.Errorf("read state events: %w", err)
		}
	}
	return replaced, newest, nil
}

func (b *Bus) deleteReplaced(ctx context.Context, seqs []int64) (int64, error) {
	var deleted int64
	for batch := range slices.Chunk(seqs, stateBatch) {
		list, err := json.Marshal(batch)
		if err != nil {
			return deleted, fmt.Errorf("prune state events: %w", err)
		}
		res, err := b.db.ExecContext(ctx, `DELETE FROM events WHERE seq IN (SELECT value FROM json_each(?))`, string(list))
		if err != nil {
			return deleted, fmt.Errorf("prune state events: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return deleted, fmt.Errorf("prune state events: %w", err)
		}
		deleted += n
		select {
		case <-ctx.Done():
			return deleted, ctx.Err()
		case <-time.After(statePause):
		}
	}
	return deleted, nil
}

func (b *Bus) firstSince(ctx context.Context, t time.Time, last int64) (int64, error) {
	var seq int64
	err := b.db.QueryRowContext(ctx, `SELECT seq FROM events WHERE time >= ? ORDER BY seq LIMIT 1`, t.UnixNano()).Scan(&seq)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return last + 1, nil
	case err != nil:
		return 0, fmt.Errorf("find events since %s: %w", t.Format(time.RFC3339), err)
	}
	return seq, nil
}

func (b *Bus) pruneLoop(ctx context.Context) {
	defer b.wg.Done()
	t := time.NewTicker(pruneEvery)
	defer t.Stop()
	for {
		if n, err := b.Prune(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("prune bus", "err", err)
		} else if n > 0 {
			slog.Info("pruned bus", "events", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
