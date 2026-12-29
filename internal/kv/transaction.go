package kv

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Update acquires SQLite's writer reservation before reading any facts.
// This also serializes independent Store handles on the same database.
func (s *Store) Update(ctx context.Context, apply func(*Tx) error) error {
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE kv SET value=value WHERE 0"); err != nil {
		return err
	}
	if err = apply(&Tx{tx, ctx}); err != nil {
		return err
	}
	return tx.Commit()
}

type Tx struct {
	*sql.Tx
	ctx context.Context
}

func (t *Tx) Read(plugin, key string, dst any) (bool, error) {
	var raw string
	err := t.QueryRowContext(t.ctx, "SELECT value FROM kv WHERE plugin=? AND key=?", plugin, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), dst)
}

func (t *Tx) Put(plugin, key string, value any) error {
	if err := validateKey(key); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(raw) > maxValueBytes {
		return ErrValueTooLarge
	}
	_, err = t.ExecContext(t.ctx, "INSERT INTO kv VALUES (?,?,?) ON CONFLICT(plugin,key) DO UPDATE SET value=excluded.value", plugin, key, string(raw))
	return err
}

func (t *Tx) Each(plugin, pattern string, visit func(string, json.RawMessage) error) error {
	rows, err := t.QueryContext(t.ctx, "SELECT key,value FROM kv WHERE plugin=? AND key GLOB ?", plugin, pattern)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return err
		}
		if err := visit(key, json.RawMessage(raw)); err != nil {
			return err
		}
	}
	return rows.Err()
}
