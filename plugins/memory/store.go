package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"clubmate/internal/paths"
)

const (
	dbTimeout          = 2 * time.Second
	maxFTSTerms        = 32
	defaultSearchLimit = 10
	maxSearchLimit     = 50
)

var errNotFound = errors.New("not found")

const schemaSQL = `
CREATE TABLE IF NOT EXISTS facts(
	rowid INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	scope TEXT NOT NULL,
	key TEXT NOT NULL,
	type TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	body TEXT NOT NULL DEFAULT '',
	author TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	read_count INTEGER NOT NULL DEFAULT 0,
	last_read INTEGER NOT NULL DEFAULT 0,
	superseded_by TEXT NOT NULL DEFAULT '',
	deleted INTEGER NOT NULL DEFAULT 0,
	deleted_reason TEXT NOT NULL DEFAULT '',
	pinned INTEGER NOT NULL DEFAULT 0,
	prev TEXT NOT NULL DEFAULT '',
	prev_source TEXT NOT NULL DEFAULT '',
	prev_run TEXT NOT NULL DEFAULT '',
	new INTEGER NOT NULL DEFAULT 0,
	run TEXT NOT NULL DEFAULT '',
	UNIQUE(scope, key)
);
CREATE VIRTUAL TABLE IF NOT EXISTS facts_fts USING fts5(title, description, body, content='facts', content_rowid='rowid', tokenize='porter unicode61');
CREATE TRIGGER IF NOT EXISTS facts_ai AFTER INSERT ON facts BEGIN
	INSERT INTO facts_fts(rowid, title, description, body) VALUES (new.rowid, new.title, new.description, new.body);
END;
CREATE TRIGGER IF NOT EXISTS facts_ad AFTER DELETE ON facts BEGIN
	INSERT INTO facts_fts(facts_fts, rowid, title, description, body) VALUES ('delete', old.rowid, old.title, old.description, old.body);
END;
CREATE TRIGGER IF NOT EXISTS facts_au AFTER UPDATE OF title, description, body ON facts BEGIN
	INSERT INTO facts_fts(facts_fts, rowid, title, description, body) VALUES ('delete', old.rowid, old.title, old.description, old.body);
	INSERT INTO facts_fts(rowid, title, description, body) VALUES (new.rowid, new.title, new.description, new.body);
END;
CREATE TABLE IF NOT EXISTS journal(
	at INTEGER NOT NULL,
	session TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	channel TEXT NOT NULL DEFAULT '',
	query TEXT NOT NULL DEFAULT '',
	ids TEXT NOT NULL DEFAULT '[]',
	tokens INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	workspace TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS journal_at ON journal(at);
CREATE TABLE IF NOT EXISTS told(
	session TEXT NOT NULL,
	fact TEXT NOT NULL,
	at INTEGER NOT NULL,
	PRIMARY KEY(session, fact)
);
CREATE TABLE IF NOT EXISTS applied_ops(
	op TEXT PRIMARY KEY,
	result TEXT NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tidy_reviewed(
	item TEXT PRIMARY KEY,
	at INTEGER NOT NULL,
	stamp TEXT NOT NULL
);`

const factColumns = `id, scope, key, type, title, description, body, author, created, updated, read_count, last_read, superseded_by, deleted, pinned, prev, prev_source, prev_run, new, run`

type Fact struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Scope        string    `json:"scope"`
	Type         string    `json:"type"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Body         string    `json:"body"`
	Author       string    `json:"author,omitempty"`
	Created      time.Time `json:"created"`
	Updated      time.Time `json:"updated"`
	ReadCount    int       `json:"readCount"`
	LastRead     time.Time `json:"lastRead,omitzero"`
	SupersededBy string    `json:"supersededBy,omitempty"`
	Deleted      bool      `json:"deleted,omitempty"`
	Pinned       bool      `json:"pinned,omitempty"`
	Prev         string    `json:"prev,omitempty"`
	PrevSource   string    `json:"prevSource,omitempty"`
	PrevRun      string    `json:"prevRun,omitempty"`
	New          bool      `json:"new,omitempty"`
	Run          string    `json:"run,omitempty"`
}

type Query struct {
	Text   string
	Scopes []string
	Type   string
	Limit  int
}

type Hit struct {
	Fact
	Snippet string
	Rank    float64
}

type Entry struct {
	At        time.Time
	Workspace string
	Session   string
	Kind      string
	Channel   string
	Query     string
	IDs       []string
	Tokens    int
	Note      string
}

type Store struct {
	db  *sql.DB
	now func() time.Time
}

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func OpenStore(ctx context.Context, path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve memory db path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return nil, fmt.Errorf("create memory db dir: %w", err)
	}
	if err := paths.PrivateDB(abs); err != nil {
		return nil, fmt.Errorf("prepare memory db: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, fmt.Errorf("open memory db: %w", err)
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate memory db: %w", err)
	}
	if err := addJournalWorkspace(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate memory db: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

func addJournalWorkspace(ctx context.Context, db *sql.DB) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('journal') WHERE name = 'workspace'`).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := db.ExecContext(ctx, `ALTER TABLE journal ADD COLUMN workspace TEXT NOT NULL DEFAULT ''`)
	return err
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) Upsert(ctx context.Context, f Fact) (Fact, bool, error) {
	var out Fact
	var created bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var err error
		out, created, err = s.upsertTx(ctx, tx, f)
		return err
	})
	return out, created, err
}

func (s *Store) upsertTx(ctx context.Context, q querier, f Fact) (Fact, bool, error) {
	now := fromMS(ms(s.now()))
	old, ok, err := byKey(ctx, q, f.Scope, f.Key)
	if err != nil {
		return Fact{}, false, err
	}
	if !ok {
		f.ID = newFactID(now)
		f.Created, f.Updated = now, now
		_, err := q.ExecContext(ctx, `INSERT INTO facts(id, scope, key, type, title, description, body, author, created, updated, pinned, prev, prev_source, prev_run, new, run) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.ID, f.Scope, f.Key, f.Type, f.Title, f.Description, f.Body, f.Author, ms(now), ms(now), f.Pinned, f.Prev, f.PrevSource, f.PrevRun, f.New, f.Run)
		if err != nil {
			return Fact{}, false, err
		}
		return f, true, nil
	}
	if same(old, f) {
		return old, false, nil
	}
	prev, prevSource, prevRun := old.Prev, old.PrevSource, old.PrevRun
	if old.Body != f.Body {
		prev, prevSource, prevRun = old.Body, old.Author, old.Run
	}
	_, err = q.ExecContext(ctx, `UPDATE facts SET type=?, title=?, description=?, body=?, author=?, updated=?, deleted=0, deleted_reason='', pinned=?, prev=?, prev_source=?, prev_run=?, new=?, run=? WHERE id=?`,
		f.Type, f.Title, f.Description, f.Body, f.Author, ms(now), old.Pinned || f.Pinned, prev, prevSource, prevRun, f.New, f.Run, old.ID)
	if err != nil {
		return Fact{}, false, err
	}
	out, _, err := get(ctx, q, old.ID)
	return out, false, err
}

func same(old, f Fact) bool {
	return !old.Deleted && old.Type == f.Type && old.Title == f.Title && old.Description == f.Description && old.Body == f.Body && old.New == f.New && old.Run == f.Run && (old.Pinned || !f.Pinned)
}

func (s *Store) Get(ctx context.Context, id string) (Fact, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	return get(ctx, s.db, id)
}

func (s *Store) ByKey(ctx context.Context, scope, key string) (Fact, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	return byKey(ctx, s.db, scope, key)
}

func get(ctx context.Context, q querier, id string) (Fact, bool, error) {
	return one(q.QueryRowContext(ctx, `SELECT `+factColumns+` FROM facts WHERE id=?`, id))
}

func byKey(ctx context.Context, q querier, scope, key string) (Fact, bool, error) {
	return one(q.QueryRowContext(ctx, `SELECT `+factColumns+` FROM facts WHERE scope=? AND key=?`, scope, key))
}

func one(row *sql.Row) (Fact, bool, error) {
	f, err := scanFact(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Fact{}, false, nil
	}
	if err != nil {
		return Fact{}, false, err
	}
	return f, true, nil
}

func scanFact(scan func(dest ...any) error, extra ...any) (Fact, error) {
	var f Fact
	var created, updated, lastRead int64
	dest := []any{&f.ID, &f.Scope, &f.Key, &f.Type, &f.Title, &f.Description, &f.Body, &f.Author, &created, &updated, &f.ReadCount, &lastRead, &f.SupersededBy, &f.Deleted, &f.Pinned, &f.Prev, &f.PrevSource, &f.PrevRun, &f.New, &f.Run}
	if err := scan(append(dest, extra...)...); err != nil {
		return Fact{}, err
	}
	f.Created, f.Updated, f.LastRead = fromMS(created), fromMS(updated), fromMS(lastRead)
	return f, nil
}

func (s *Store) List(ctx context.Context, scopes []string) ([]Fact, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	return list(ctx, s.db, scopes)
}

func list(ctx context.Context, q querier, scopes []string) ([]Fact, error) {
	where, args := scopeFilter("scope", scopes)
	rows, err := q.QueryContext(ctx, `SELECT `+factColumns+` FROM facts WHERE deleted=0`+where+` ORDER BY updated DESC, rowid DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Fact
	for rows.Next() {
		f, err := scanFact(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func scopeFilter(column string, scopes []string) (string, []any) {
	if scopes == nil {
		return "", nil
	}
	if len(scopes) == 0 {
		return " AND 0", nil
	}
	var parts []string
	var args []any
	for _, sc := range scopes {
		if prefix, ok := strings.CutSuffix(sc, "*"); ok {
			parts = append(parts, "substr("+column+", 1, length(?)) = ?")
			args = append(args, prefix, prefix)
			continue
		}
		parts = append(parts, column+" = ?")
		args = append(args, sc)
	}
	return " AND (" + strings.Join(parts, " OR ") + ")", args
}

var wordRE = regexp.MustCompile(`[\p{L}\p{N}_]{3,}`)

func ftsQuery(text string) string {
	seen := map[string]bool{}
	var terms []string
	for _, w := range wordRE.FindAllString(strings.ToLower(text), -1) {
		if seen[w] || len(terms) == maxFTSTerms {
			continue
		}
		seen[w] = true
		terms = append(terms, `"`+w+`"`)
	}
	return strings.Join(terms, " OR ")
}

func (s *Store) Search(ctx context.Context, q Query) ([]Hit, error) {
	match := ftsQuery(q.Text)
	if match == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	cols := "f." + strings.ReplaceAll(factColumns, ", ", ", f.")
	where, args := scopeFilter("f.scope", q.Scopes)
	if q.Type != "" {
		where += " AND f.type = ?"
		args = append(args, q.Type)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+`, snippet(facts_fts, -1, '', '', '…', 16), bm25(facts_fts, 5, 3, 1) AS rank
		FROM facts_fts JOIN facts f ON f.rowid = facts_fts.rowid
		WHERE facts_fts MATCH ? AND f.deleted = 0`+where+` ORDER BY rank LIMIT ?`, append(append([]any{match}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		var rank float64
		f, err := scanFact(rows.Scan, &h.Snippet, &rank)
		if err != nil {
			return nil, err
		}
		h.Fact, h.Rank = f, -rank
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) PathRepos(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT scope FROM facts WHERE deleted = 0 AND substr(scope, 1, 5) = 'path:'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			return nil, err
		}
		if repo, glob, ok := pathScopeParts(scope); ok && validGlob(glob) && !slices.Contains(out, repo) {
			out = append(out, repo)
		}
	}
	slices.Sort(out)
	return out, rows.Err()
}

func (s *Store) Tombstone(ctx context.Context, id, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	return tombstone(ctx, s.db, id, reason, s.now())
}

func tombstone(ctx context.Context, q querier, id, reason string, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE facts SET deleted=1, deleted_reason=?, updated=? WHERE id=?`, reason, ms(now), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *Store) MarkRead(ctx context.Context, ids []string) error {
	now := s.now()
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE facts SET read_count = read_count + 1, last_read = ? WHERE id = ?`, ms(now), id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Reviewed(ctx context.Context) (map[string]review, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT item, at, stamp FROM tidy_reviewed`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]review{}
	for rows.Next() {
		var r review
		var at int64
		if err := rows.Scan(&r.Item, &at, &r.Stamp); err != nil {
			return nil, err
		}
		r.At = fromMS(at)
		out[r.Item] = r
	}
	return out, rows.Err()
}

func (s *Store) MarkReviewed(ctx context.Context, items []review) error {
	if len(items) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, r := range items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO tidy_reviewed(item, at, stamp) VALUES(?, ?, ?) ON CONFLICT(item) DO UPDATE SET at = excluded.at, stamp = excluded.stamp`, r.Item, ms(r.At), r.Stamp); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Journal(ctx context.Context, e Entry) error {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	return journal(ctx, s.db, e, s.now())
}

func journal(ctx context.Context, q querier, e Entry, now time.Time) error {
	if e.At.IsZero() {
		e.At = now
	}
	ids, err := json.Marshal(nonNil(e.IDs))
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO journal(at, workspace, session, kind, channel, query, ids, tokens, note) VALUES (?,?,?,?,?,?,?,?,?)`,
		ms(e.At), e.Workspace, e.Session, e.Kind, e.Channel, e.Query, string(ids), e.Tokens, e.Note)
	return err
}

func (s *Store) Entries(ctx context.Context, workspace string, from, to time.Time) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT at, workspace, session, kind, channel, query, ids, tokens, note FROM journal WHERE workspace = ? AND at >= ? AND at < ? ORDER BY at, rowid`, workspace, ms(from), ms(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var at int64
		var ids string
		if err := rows.Scan(&at, &e.Workspace, &e.Session, &e.Kind, &e.Channel, &e.Query, &ids, &e.Tokens, &e.Note); err != nil {
			return nil, err
		}
		e.At = fromMS(at)
		if err := json.Unmarshal([]byte(ids), &e.IDs); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) Told(ctx context.Context, session string, ids []string) ([]string, error) {
	now := s.now()
	var fresh []string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		fresh = nil
		for _, id := range ids {
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO told(session, fact, at) VALUES (?,?,?)`, session, id, ms(now))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 1 {
				fresh = append(fresh, id)
			}
		}
		return nil
	})
	return fresh, err
}

func (s *Store) NotTold(ctx context.Context, session string, ids []string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	var out []string
	for _, id := range ids {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM told WHERE session = ? AND fact = ?`, session, id).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			out = append(out, id)
		}
	}
	return out, nil
}

func nonNil(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func newFactID(now time.Time) string {
	var b [16]byte
	t := uint64(now.UnixMilli())
	for i := range 6 {
		b[i] = byte(t >> (40 - 8*i))
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err)
	}
	var out [26]byte
	for i := range out {
		var v byte
		for j := range 5 {
			bit := i*5 + j - 2
			v <<= 1
			if bit >= 0 && b[bit/8]>>(7-bit%8)&1 == 1 {
				v |= 1
			}
		}
		out[i] = crockford[v]
	}
	return "mf_" + string(out[:])
}
