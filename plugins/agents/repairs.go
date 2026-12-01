package main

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

	"clubmate/plugins/internal/gitrepo"
)

const (
	repairWindow    = 72 * time.Hour
	repairsFileName = "repairs.json"
	repairsRest     = 30 * time.Second
	repairsTimeout  = 30 * time.Minute
)

var (
	repairSubject = regexp.MustCompile(`^(?:(?:fix|revert)(?:\([^)]*\))?!?:|Revert ")`)
	repairHunk    = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? `)
	blameLine     = regexp.MustCompile(`^([0-9a-f]{40}) \d+ \d+`)
	repairSkipped = []string{":(exclude)*.md", ":(exclude)*.json", ":(exclude)*_test.go", ":(exclude)*Tests.swift"}
)

type repairEntry struct {
	At     time.Time `json:"at"`
	Blamed []string  `json:"blamed"`
}

type repairHit struct {
	Fixes  []string
	Weight float64
}

type repairStore struct {
	mu      sync.Mutex
	path    string
	blamed  map[string]repairEntry
	loaded  bool
	running bool
	ended   time.Time
}

type repairScope struct {
	repo  string
	into  string
	since time.Time
}

func newRepairStore(stateDir string) *repairStore {
	return &repairStore{path: filepath.Join(stateDir, outcomesDirName, repairsFileName)}
}

func (r *repairStore) loadLocked() {
	if r.loaded {
		return
	}
	r.loaded, r.blamed = true, map[string]repairEntry{}
	data, err := os.ReadFile(r.path)
	if err != nil {
		return
	}
	var blamed map[string]repairEntry
	if json.Unmarshal(data, &blamed) == nil && blamed != nil {
		r.blamed = blamed
	}
}

func (r *repairStore) repairsOf(landed map[string]time.Time) map[string]repairHit {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	out := map[string]repairHit{}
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
			if !ok || entry.At.After(at.Add(repairWindow)) {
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

func (r *repairStore) known(commit string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	_, ok := r.blamed[commit]
	return ok
}

func (r *repairStore) put(commit string, at time.Time, blamed []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	r.blamed[commit] = repairEntry{At: at, Blamed: blamed}
	return r.saveLocked()
}

func (r *repairStore) saveLocked() error {
	data, err := json.Marshal(r.blamed)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	return writeAtomic(r.path, data)
}

func (r *repairStore) start(now time.Time) (bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return false, true
	}
	if now.Sub(r.ended) < repairsRest {
		return false, false
	}
	r.running = true
	return true, true
}

func (r *repairStore) done() {
	r.mu.Lock()
	r.running, r.ended = false, time.Now()
	r.mu.Unlock()
}

func (r *repairStore) prune(cutoff time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loadLocked()
	before := len(r.blamed)
	maps.DeleteFunc(r.blamed, func(_ string, e repairEntry) bool { return e.At.Before(cutoff) })
	if len(r.blamed) == before {
		return
	}
	logError("prune repairs", r.saveLocked())
}

func (r *repairStore) scan(scopes []repairScope) {
	defer r.done()
	if len(scopes) > 0 {
		r.prune(slices.MinFunc(scopes, func(x, y repairScope) int { return x.since.Compare(y.since) }).since)
	}
	ctx, cancel := context.WithTimeout(context.Background(), repairsTimeout)
	defer cancel()
	for _, sc := range scopes {
		logError("scan repairs", r.scanScope(ctx, sc))
	}
}

func (r *repairStore) scanScope(ctx context.Context, sc repairScope) error {
	if _, err := gitrepo.Run(ctx, sc.repo, "rev-parse", "--verify", "-q", "refs/heads/"+sc.into); err != nil {
		return nil
	}
	out, err := gitrepo.Run(ctx, sc.repo, "log", "--no-merges", "--format=%H%x09%P%x09%ct%x09%s", "--since="+sc.since.Format(time.RFC3339), sc.into, "--")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(out)) {
		commit, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		parent, rest, _ := strings.Cut(rest, "\t")
		stamp, subject, _ := strings.Cut(rest, "\t")
		if parent == "" || !repairSubject.MatchString(subject) || r.known(commit) {
			continue
		}
		blamed, err := blameChanged(ctx, sc.repo, parent, commit)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logError("blame "+commit, err)
		secs, _ := strconv.ParseInt(stamp, 10, 64)
		if err := r.put(commit, time.Unix(secs, 0).UTC(), blamed); err != nil {
			return err
		}
	}
	return nil
}

func blameChanged(ctx context.Context, repo, parent, commit string) ([]string, error) {
	diff, err := gitrepo.Run(ctx, repo, slices.Concat([]string{"-c", "core.quotePath=false", "diff", "-U0", "--no-renames", "--no-ext-diff", "--no-color", parent, commit, "--", "."}, repairSkipped)...)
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
		m := repairHunk.FindStringSubmatch(line)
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

func landingRepo(l landingOutcome) string {
	if l.Repo != "" {
		return l.Repo
	}
	sep := string(filepath.Separator)
	if i := strings.Index(l.Worktree, sep+worktreesDir+sep); i >= 0 {
		return l.Worktree[:i]
	}
	return l.Worktree
}

func repairScopes(landings []outcomeEntry) []repairScope {
	first := map[[2]string]time.Time{}
	for _, e := range landings {
		repo := landingRepo(*e.Landing)
		if repo == "" || e.Landing.Into == "" {
			continue
		}
		key := [2]string{repo, e.Landing.Into}
		if at, ok := first[key]; !ok || e.At.Before(at) {
			first[key] = e.At
		}
	}
	var out []repairScope
	for key, at := range first {
		if _, err := os.Stat(key[0]); errors.Is(err, os.ErrNotExist) {
			continue
		}
		out = append(out, repairScope{repo: key[0], into: key[1], since: at.Add(-time.Hour)})
	}
	slices.SortFunc(out, func(x, y repairScope) int { return strings.Compare(x.repo+x.into, y.repo+y.into) })
	return out
}

func (a *app) refreshRepairs(landings []outcomeEntry) bool {
	if a.repairs == nil {
		return false
	}
	scopes := repairScopes(landings)
	if len(scopes) == 0 {
		return false
	}
	started, running := a.repairs.start(time.Now())
	if started {
		go a.repairs.scan(scopes)
	}
	return running
}
