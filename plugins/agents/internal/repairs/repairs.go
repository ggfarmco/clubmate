package repairs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	Window   = 72 * time.Hour
	fileName = "repairs.json"
	rest     = 30 * time.Second
	timeout  = 30 * time.Minute
)

var (
	fixSubject = regexp.MustCompile(`^(?:(?:fix|revert)(?:\([^)]*\))?!?:|Revert ")`)
	hunk       = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? `)
	blameLine  = regexp.MustCompile(`^([0-9a-f]{40}) \d+ \d+`)
	skipped    = []string{":(exclude)*.md", ":(exclude)*.json", ":(exclude)*_test.go", ":(exclude)*Tests.swift"}
)

type entry struct {
	At     time.Time `json:"at"`
	Blamed []string  `json:"blamed"`
}

type Hit struct {
	Fixes  []string
	Weight float64
}

type Store struct {
	mu      sync.Mutex
	path    string
	report  func(what string, err error)
	blamed  map[string]entry
	loaded  bool
	running bool
	ended   time.Time
}

type Scope struct {
	Repo  string
	Into  string
	Since time.Time
}

func New(dir string, report func(what string, err error)) *Store {
	return &Store{path: filepath.Join(dir, fileName), report: report}
}

func (r *Store) loadLocked() {
	if r.loaded {
		return
	}
	r.loaded, r.blamed = true, map[string]entry{}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return
	}
	var blamed map[string]entry
	if json.Unmarshal(data, &blamed) == nil && blamed != nil {
		r.blamed = blamed
	}
}

func (r *Store) Of(landed map[string]time.Time) map[string]Hit {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	out := map[string]Hit{}
	for _, fix := range slices.Sorted(maps.Keys(r.blamed)) {
		entry := r.blamed[fix]
		k := 0
		for _, c := range entry.Blamed {
			if _, ok := landed[c]; ok {
				k++
			}
		}
		for _, c := range entry.Blamed {
			at, ok := landed[c]
			if !ok || entry.At.After(at.Add(Window)) {
				continue
			}
			hit := out[c]
			hit.Fixes = append(hit.Fixes, fix)
			hit.Weight += 1 / float64(k)
			out[c] = hit
		}
	}
	return out
}

func (r *Store) known(commit string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	_, ok := r.blamed[commit]
	return ok
}

func (r *Store) put(commit string, at time.Time, blamed []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	r.blamed[commit] = entry{At: at, Blamed: blamed}
	return r.saveLocked()
}

func (r *Store) saveLocked() error {
	data, err := json.Marshal(r.blamed)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	return files.Save(r.path, data)
}

func (r *Store) Start(now time.Time) (bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return false, true
	}
	if now.Sub(r.ended) < rest {
		return false, false
	}
	r.running = true
	return true, true
}

func (r *Store) done() {
	r.mu.Lock()
	r.running, r.ended = false, time.Now()
	r.mu.Unlock()
}

func (r *Store) prune(cutoff time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	before := len(r.blamed)
	maps.DeleteFunc(r.blamed, func(_ string, e entry) bool { return e.At.Before(cutoff) })
	if len(r.blamed) == before {
		return
	}
	r.report("prune repairs", r.saveLocked())
}

func (r *Store) Scan(scopes []Scope) {
	defer r.done()
	if len(scopes) > 0 {
		r.prune(slices.MinFunc(scopes, func(x, y Scope) int { return x.Since.Compare(y.Since) }).Since)
	}
	ctx, cancel := context.WithTimeout(pluginsdk.Own("look for repairs"), timeout)
	defer cancel()
	for _, sc := range scopes {
		r.report("scan repairs", r.scanScope(ctx, sc))
	}
}

func (r *Store) scanScope(ctx context.Context, sc Scope) error {
	if _, err := gitrepo.Run(ctx, sc.Repo, "rev-parse", "--verify", "-q", "refs/heads/"+sc.Into); err != nil {
		return nil
	}
	out, err := gitrepo.Run(ctx, sc.Repo, "log", "--no-merges", "--format=%H%x09%P%x09%ct%x09%s", "--since="+sc.Since.Format(time.RFC3339), sc.Into, "--")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(out)) {
		commit, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		parent, rest, _ := strings.Cut(rest, "\t")
		stamp, subject, _ := strings.Cut(rest, "\t")
		if parent == "" || !fixSubject.MatchString(subject) || r.known(commit) {
			continue
		}
		blamed, err := blameChanged(ctx, sc.Repo, parent, commit)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.report("blame "+commit, err)
		secs, _ := strconv.ParseInt(stamp, 10, 64)
		if err := r.put(commit, time.Unix(secs, 0).UTC(), blamed); err != nil {
			return err
		}
	}
	return nil
}

func blameChanged(ctx context.Context, repo, parent, commit string) ([]string, error) {
	diff, err := gitrepo.Run(ctx, repo, slices.Concat([]string{"-c", "core.quotePath=false", "diff", "-U0", "--no-renames", "--no-ext-diff", "--no-color", parent, commit, "--", "."}, skipped)...)
	if err != nil {
		return nil, err
	}
	var files []string
	ranges := map[string][]string{}
	var file string
	var errs []error
	header := false
	sc := bufio.NewScanner(bytes.NewReader(diff))
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "diff --git "):
			header, file = true, ""
			continue
		case header && strings.HasPrefix(line, "--- "):
			file = diffPath(strings.TrimPrefix(line, "--- "))
			continue
		case header && strings.HasPrefix(line, "@@ "):
			header = false
		case header:
			continue
		}
		if file == "" {
			continue
		}
		m := hunk.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start, _ := strconv.Atoi(m[1])
		n := 1
		if m[2] != "" {
			n, _ = strconv.Atoi(m[2])
		}
		if n == 0 {
			continue
		}
		if _, ok := ranges[file]; !ok {
			files = append(files, file)
		}
		ranges[file] = append(ranges[file], fmt.Sprintf("%d,%d", start, start+n-1))
	}
	seen := map[string]bool{}
	for _, file := range files {
		args := []string{"blame", "--porcelain"}
		for _, r := range ranges[file] {
			args = append(args, "-L", r)
		}
		blame, err := gitrepo.Run(ctx, repo, append(args, parent, "--", file)...)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", file, err))
			continue
		}
		for bl := range strings.Lines(string(blame)) {
			if m := blameLine.FindStringSubmatch(bl); m != nil && m[1] != commit {
				seen[m[1]] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen)), errors.Join(append(errs, sc.Err())...)
}

func diffPath(field string) string {
	field = strings.TrimSuffix(field, "\t")
	if strings.HasPrefix(field, `"`) {
		if unquoted, err := strconv.Unquote(field); err == nil {
			field = unquoted
		}
	}
	path, ok := strings.CutPrefix(field, "a/")
	if !ok {
		return ""
	}
	return path
}
