package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"clubmate/internal/paths"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
)

var (
	ErrNotFound        = errors.New("workspace not found")
	ErrInvalidFolder   = errors.New("folder must be an absolute path to an existing directory")
	ErrDuplicateFolder = errors.New("folder already in workspace")
	ErrEmptyName       = errors.New("workspace name is empty")
	ErrNotFolder       = errors.New("path is not a folder of this workspace")
	ErrLastFolder      = errors.New("a workspace keeps at least one folder")
	ErrNotDirectory    = errors.New("path is not a directory")
)

const (
	homeName      = "Home"
	workspaceCols = "id, name, created_at, home, last_opened_at"
	homeIndex     = `CREATE UNIQUE INDEX IF NOT EXISTS projects_home ON projects(home) WHERE home = 1`

	backfillAddedAt = `UPDATE repos SET added_at = (SELECT created_at FROM projects WHERE projects.id = repos.project_id) WHERE added_at = 0`
)

const schema = `
CREATE TABLE IF NOT EXISTS projects(
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	home INTEGER NOT NULL DEFAULT 0,
	last_opened_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS repos(
	project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
	position INTEGER,
	path TEXT,
	added_by TEXT NOT NULL DEFAULT '',
	added_at INTEGER NOT NULL DEFAULT 0,
	added_afk INTEGER NOT NULL DEFAULT 0,
	seen INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY(project_id, path)
);
CREATE TABLE IF NOT EXISTS worktrees(
	project_id TEXT,
	repo TEXT,
	path TEXT NOT NULL,
	PRIMARY KEY(project_id, repo),
	FOREIGN KEY(project_id, repo) REFERENCES repos(project_id, path) ON DELETE CASCADE
);`

var addedColumns = []struct{ table, name, def string }{
	{table: "projects", name: "home", def: "INTEGER NOT NULL DEFAULT 0"},
	{table: "projects", name: "last_opened_at", def: "INTEGER NOT NULL DEFAULT 0"},
	{table: "repos", name: "added_by", def: "TEXT NOT NULL DEFAULT ''"},
	{table: "repos", name: "added_at", def: "INTEGER NOT NULL DEFAULT 0"},
	{table: "repos", name: "added_afk", def: "INTEGER NOT NULL DEFAULT 0"},
	{table: "repos", name: "seen", def: "INTEGER NOT NULL DEFAULT 1"},
}

type (
	Workspace  = contract.Workspace
	Folder     = contract.Folder
	FolderMeta = contract.FolderMeta
)

type Store struct {
	db *sql.DB

	path  string
	seen  uint64
	mu    sync.Mutex
	cache map[string]Workspace
	gen   map[string]uint64
	loads int
}

type openFile struct {
	open  int
	epoch uint64
}

var openStores = struct {
	mu    sync.Mutex
	files map[string]openFile
}{files: map[string]openFile{}}

func trackOpen(path string, delta int) {
	openStores.mu.Lock()
	defer openStores.mu.Unlock()
	f := openStores.files[path]
	f.open += delta
	if delta > 0 {
		f.epoch++
	}
	openStores.files[path] = f
}

func openState(path string) (bool, uint64) {
	openStores.mu.Lock()
	defer openStores.mu.Unlock()
	f := openStores.files[path]
	return f.open > 1, f.epoch
}

func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace db path: %w", err)
	}
	if err := paths.PrivateDB(abs); err != nil {
		return nil, fmt.Errorf("prepare workspace db: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, fmt.Errorf("open workspace db: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate workspace db: %w", err)
	}
	key := CanonicalPath(abs)
	trackOpen(key, 1)
	_, epoch := openState(key)
	return &Store{db: db, path: key, seen: epoch, cache: map[string]Workspace{}, gen: map[string]uint64{}}, nil
}

func CanonicalPath(path string) string {
	if !filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(resolved)
}

func CanonicalPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		p = CanonicalPath(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Store) Close() error {
	s.mu.Lock()
	path := s.path
	s.path = ""
	s.mu.Unlock()
	if path != "" {
		trackOpen(path, -1)
	}
	return s.db.Close()
}

func (s *Store) Create(ctx context.Context, name string, repos []string) (Workspace, error) {
	return s.create(ctx, name, repos, false)
}

func (s *Store) Home(ctx context.Context, dir string) (Workspace, bool, error) {
	p, err := scanWorkspace(s.db.QueryRowContext(ctx, `SELECT `+workspaceCols+` FROM projects WHERE home = 1 ORDER BY created_at LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		p, err = s.create(ctx, homeName, []string{CanonicalPath(dir)}, true)
		return p, err == nil, err
	}
	if err != nil {
		return Workspace{}, false, fmt.Errorf("get home workspace: %w", err)
	}
	if err := s.loadFolders(ctx, &p); err != nil {
		return Workspace{}, false, err
	}
	return p, false, nil
}

func (s *Store) SetHome(ctx context.Context, id, dir, oldName, newName string) error {
	defer s.drop(id)
	if err := validateRepo(dir); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	var first string
	if err := tx.QueryRowContext(ctx, `SELECT path FROM repos WHERE project_id = ? ORDER BY position LIMIT 1`, id).Scan(&first); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("get home folder: %w", err)
	}
	if first != dir {
		stmts := []struct {
			q    string
			args []any
		}{
			{`DELETE FROM worktrees WHERE project_id = ? AND repo IN (?, ?)`, []any{id, first, dir}},
			{`DELETE FROM repos WHERE project_id = ? AND path IN (?, ?)`, []any{id, first, dir}},
			{`INSERT INTO repos(project_id, position, path, added_at) VALUES(?, (SELECT COALESCE(MIN(position), 1) - 1 FROM repos WHERE project_id = ?), ?, ?)`, []any{id, id, dir, time.Now().UnixNano()}},
		}
		for _, st := range stmts {
			if _, err := tx.ExecContext(ctx, st.q, st.args...); err != nil {
				return fmt.Errorf("set home folder: %w", err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET name = ? WHERE id = ? AND home = 1 AND name = ?`, newName, id, oldName); err != nil {
		return fmt.Errorf("rename home workspace: %w", err)
	}
	return tx.Commit()
}

func (s *Store) FindByRepos(ctx context.Context, repos []string) (Workspace, bool, error) {
	want := pathSet(repos)
	if len(want) == 0 {
		return Workspace{}, false, nil
	}
	return s.findByFolders(ctx, func(folders []string) bool {
		return maps.Equal(pathSet(folders), want)
	})
}

func (s *Store) FindByFirstFolder(ctx context.Context, path string) (Workspace, bool, error) {
	want := CanonicalPath(path)
	return s.findByFolders(ctx, func(folders []string) bool {
		return CanonicalPath(folders[0]) == want
	})
}

func (s *Store) Rename(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrEmptyName
	}
	defer s.drop(id)
	return s.exec(ctx, "rename workspace", `UPDATE projects SET name = ? WHERE id = ?`, name, id)
}

func (s *Store) Touch(ctx context.Context, id string, at time.Time) error {
	defer s.drop(id)
	return s.exec(ctx, "touch workspace", `UPDATE projects SET last_opened_at = ? WHERE id = ?`, at.UnixNano(), id)
}

func (s *Store) findByFolders(ctx context.Context, match func(folders []string) bool) (Workspace, bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.project_id, r.path FROM repos r JOIN projects p ON p.id = r.project_id
		 ORDER BY p.last_opened_at DESC, p.created_at DESC, p.rowid DESC, r.position`)
	if err != nil {
		return Workspace{}, false, fmt.Errorf("find workspace by repos: %w", err)
	}
	defer rows.Close()
	var order []string
	byWorkspace := map[string][]string{}
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return Workspace{}, false, fmt.Errorf("scan repo: %w", err)
		}
		if _, ok := byWorkspace[id]; !ok {
			order = append(order, id)
		}
		byWorkspace[id] = append(byWorkspace[id], path)
	}
	if err := rows.Err(); err != nil {
		return Workspace{}, false, fmt.Errorf("find workspace by repos: %w", err)
	}
	for _, id := range order {
		if !match(byWorkspace[id]) {
			continue
		}
		p, err := s.Get(ctx, id)
		if err != nil {
			return Workspace{}, false, err
		}
		return p, true, nil
	}
	return Workspace{}, false, nil
}

func (s *Store) create(ctx context.Context, name string, repos []string, home bool) (Workspace, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Workspace{}, ErrEmptyName
	}
	seen := map[string]bool{}
	for _, repo := range repos {
		if err := validateRepo(repo); err != nil {
			return Workspace{}, err
		}
		if seen[repo] {
			return Workspace{}, fmt.Errorf("%w: %s", ErrDuplicateFolder, repo)
		}
		seen[repo] = true
	}
	p := Workspace{ID: id.New("prj"), Name: name, CreatedAt: time.Now(), Home: home}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Workspace{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO projects(id, name, created_at, home) VALUES(?, ?, ?, ?)`, p.ID, p.Name, p.CreatedAt.UnixNano(), p.Home); err != nil {
		return Workspace{}, fmt.Errorf("insert workspace: %w", err)
	}
	for i, repo := range repos {
		if _, err := tx.ExecContext(ctx, `INSERT INTO repos(project_id, position, path, added_at) VALUES(?, ?, ?, ?)`, p.ID, i, repo, p.CreatedAt.UnixNano()); err != nil {
			return Workspace{}, fmt.Errorf("insert repo: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Workspace{}, fmt.Errorf("commit: %w", err)
	}
	p.Folders = make([]Folder, 0, len(repos))
	for _, repo := range repos {
		p.Folders = append(p.Folders, Folder{Path: repo, AddedAt: p.CreatedAt, Seen: true})
	}
	return p, nil
}

func (s *Store) List(ctx context.Context) ([]Workspace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+workspaceCols+` FROM projects ORDER BY last_opened_at DESC, created_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		p, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	for i := range out {
		if err := s.loadFolders(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, id string) (Workspace, error) {
	s.mu.Lock()
	cached := s.path != ""
	var epoch uint64
	if cached {
		var shared bool
		shared, epoch = openState(s.path)
		if shared || epoch != s.seen {
			clear(s.cache)
			s.seen = epoch
		}
		cached = !shared
	}
	p, ok := s.cache[id]
	gen := s.gen[id]
	s.mu.Unlock()
	if ok && cached {
		return withMissing(p), nil
	}
	p, err := s.load(ctx, id)
	if err != nil {
		return Workspace{}, err
	}
	s.mu.Lock()
	if cached && s.gen[id] == gen && s.unchanged(epoch) {
		s.cache[id] = p
	} else {
		delete(s.cache, id)
	}
	s.mu.Unlock()
	return withMissing(p), nil
}

func (s *Store) unchanged(epoch uint64) bool {
	shared, now := openState(s.path)
	return !shared && now == epoch && s.seen == epoch
}

func (s *Store) drop(id string) {
	s.mu.Lock()
	s.gen[id]++
	delete(s.cache, id)
	s.mu.Unlock()
}

func withMissing(p Workspace) Workspace {
	folders := make([]Folder, len(p.Folders))
	for i, f := range p.Folders {
		f.Missing = f.Worktree != "" && !isDir(f.Worktree)
		folders[i] = f
	}
	p.Folders = folders
	if p.LastOpenedAt != nil {
		p.LastOpenedAt = new(*p.LastOpenedAt)
	}
	return p
}

func (s *Store) load(ctx context.Context, id string) (Workspace, error) {
	s.mu.Lock()
	s.loads++
	s.mu.Unlock()
	p, err := scanWorkspace(s.db.QueryRowContext(ctx, `SELECT `+workspaceCols+` FROM projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	if err != nil {
		return Workspace{}, err
	}
	if err := s.loadFolders(ctx, &p); err != nil {
		return Workspace{}, err
	}
	return p, nil
}

func (s *Store) AddRepo(ctx context.Context, id, path string, meta FolderMeta) (Workspace, error) {
	if err := validateRepo(path); err != nil {
		return Workspace{}, err
	}
	if _, err := s.Get(ctx, id); err != nil {
		return Workspace{}, err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO repos(project_id, position, path, added_by, added_at, added_afk, seen)
		 VALUES(?, (SELECT COALESCE(MAX(position), -1) + 1 FROM repos WHERE project_id = ?), ?, ?, ?, ?, ?)`,
		id, id, path, meta.AddedBy, time.Now().UnixNano(), meta.AddedAfk, !meta.AddedAfk && meta.AddedBy == "")
	s.drop(id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Workspace{}, fmt.Errorf("%w: %s", ErrDuplicateFolder, path)
		}
		return Workspace{}, fmt.Errorf("insert repo: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *Store) RemoveFolder(ctx context.Context, id, path string) (Workspace, error) {
	if err := s.requireFolder(ctx, id, path); err != nil {
		return Workspace{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM repos WHERE project_id = ? AND path = ?
		 AND (SELECT COUNT(*) FROM repos WHERE project_id = ?) > 1`,
		id, path, id)
	s.drop(id)
	if err != nil {
		return Workspace{}, fmt.Errorf("remove folder: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Workspace{}, fmt.Errorf("remove folder: %w", err)
	}
	if n == 0 {
		return Workspace{}, ErrLastFolder
	}
	return s.Get(ctx, id)
}

func (s *Store) MarkFolderSeen(ctx context.Context, id, path string) (Workspace, error) {
	if err := s.requireFolder(ctx, id, path); err != nil {
		return Workspace{}, err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE repos SET seen = 1 WHERE project_id = ? AND path = ?`, id, path)
	s.drop(id)
	if err != nil {
		return Workspace{}, fmt.Errorf("mark folder seen: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *Store) SetWorktree(ctx context.Context, id, repo, path string) (Workspace, error) {
	if err := s.requireFolder(ctx, id, repo); err != nil {
		return Workspace{}, err
	}
	var err error
	if path == "" || filepath.Clean(path) == repo {
		_, err = s.db.ExecContext(ctx, `DELETE FROM worktrees WHERE project_id = ? AND repo = ?`, id, repo)
	} else {
		if !isDir(path) {
			return Workspace{}, ErrNotDirectory
		}
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO worktrees(project_id, repo, path) VALUES(?, ?, ?)
			 ON CONFLICT(project_id, repo) DO UPDATE SET path = excluded.path`,
			id, repo, filepath.Clean(path))
	}
	s.drop(id)
	if err != nil {
		return Workspace{}, fmt.Errorf("set worktree: %w", err)
	}
	return s.Get(ctx, id)
}

func (s *Store) Delete(ctx context.Context, id string) error {
	defer s.drop(id)
	return s.exec(ctx, "delete workspace", `DELETE FROM projects WHERE id = ?`, id)
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	for _, col := range addedColumns {
		existing, err := hasColumn(db, col.table, col.name)
		if err != nil {
			return err
		}
		if existing {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE ` + col.table + ` ADD COLUMN ` + col.name + ` ` + col.def); err != nil {
			return fmt.Errorf("add column %s: %w", col.name, err)
		}
	}
	if _, err := db.Exec(backfillAddedAt); err != nil {
		return fmt.Errorf("backfill added_at: %w", err)
	}
	if _, err := db.Exec(homeIndex); err != nil {
		return fmt.Errorf("create home index: %w", err)
	}
	if _, err := db.Exec(uiStateSchema); err != nil {
		return fmt.Errorf("create ui state table: %w", err)
	}
	return nil
}

func hasColumn(db *sql.DB, table, name string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, name).Scan(&n)
	return n > 0, err
}

func (s *Store) exec(ctx context.Context, op, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) requireFolder(ctx context.Context, id, path string) error {
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(p.Folders, func(f Folder) bool { return f.Path == path }) {
		return ErrNotFolder
	}
	return nil
}

func (s *Store) folders(ctx context.Context, id string) ([]Folder, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, added_by, added_at, added_afk, seen FROM repos WHERE project_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, fmt.Errorf("list repos: %w", err)
	}
	defer rows.Close()
	var out []Folder
	for rows.Next() {
		var f Folder
		var added int64
		if err := rows.Scan(&f.Path, &f.AddedBy, &added, &f.AddedAfk, &f.Seen); err != nil {
			return nil, fmt.Errorf("scan repo: %w", err)
		}
		f.AddedAt = time.Unix(0, added)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) loadFolders(ctx context.Context, p *Workspace) error {
	folders, err := s.folders(ctx, p.ID)
	if err != nil {
		return err
	}
	selected, err := s.worktrees(ctx, p.ID)
	if err != nil {
		return err
	}
	p.Folders = make([]Folder, 0, len(folders))
	for _, f := range folders {
		f.Worktree = selected[f.Path]
		f.Missing = f.Worktree != "" && !isDir(f.Worktree)
		p.Folders = append(p.Folders, f)
	}
	return nil
}

func (s *Store) worktrees(ctx context.Context, id string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo, path FROM worktrees WHERE project_id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("list worktrees: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var repo, path string
		if err := rows.Scan(&repo, &path); err != nil {
			return nil, fmt.Errorf("scan worktree: %w", err)
		}
		out[repo] = path
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanWorkspace(r scanner) (Workspace, error) {
	var p Workspace
	var created, opened int64
	if err := r.Scan(&p.ID, &p.Name, &created, &p.Home, &opened); err != nil {
		return Workspace{}, err
	}
	p.CreatedAt = time.Unix(0, created)
	if opened != 0 {
		p.LastOpenedAt = new(time.Unix(0, opened))
	}
	return p, nil
}

func pathSet(paths []string) map[string]bool {
	out := make(map[string]bool, len(paths))
	for _, p := range CanonicalPaths(paths) {
		out[p] = true
	}
	return out
}

func validateRepo(path string) error {
	if !isDir(path) {
		return fmt.Errorf("%w: %s", ErrInvalidFolder, path)
	}
	return nil
}

func isDir(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
