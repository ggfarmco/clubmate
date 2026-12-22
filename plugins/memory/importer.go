package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
)

const (
	memoryIndex   = "MEMORY.md"
	maxImportFile = 256 << 10
	fileScopeRepo = "repo"
)

var (
	mdLinkRE = regexp.MustCompile(`\]\(([^)\s]+\.md)\)`)
	bulletRE = regexp.MustCompile(`^\s*[-*] `)
	slugRE   = regexp.MustCompile(`[^a-z0-9]+`)
)

type importOut struct {
	Imported int          `json:"imported"`
	Updated  int          `json:"updated"`
	Kept     int          `json:"kept"`
	Skipped  []skippedOut `json:"skipped"`
	Repos    []string     `json:"repos"`
}

type skippedOut struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

type memFile struct {
	Key         string
	Type        string
	Title       string
	Named       string
	Description string
	Body        string
	Glob        string
	User        bool
}

type importArgs struct {
	In string `json:"in"`
}

type importRun struct {
	importOut
	won map[factRef]time.Time
}

func (a *app) importCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnly
	}
	var args importArgs
	if err := decode(cmd.Args, &args); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, switchTimeout)
	defer cancel()
	if err := a.migrateEngine(ctx); err != nil {
		return nil, err
	}
	ws, err := a.resolveWorkspace(ctx, args.In)
	if err != nil {
		return nil, err
	}
	return a.runImport(ctx, ws)
}

func (a *app) runImport(ctx context.Context, workspaces ...pluginsdk.Workspace) (importOut, error) {
	repos, err := a.reposOf(ctx, workspaces...)
	if err != nil {
		return importOut{}, err
	}
	return a.importRepos(ctx, repos)
}

func (a *app) importRepos(ctx context.Context, repos []string) (importOut, error) {
	a.importMu.Lock()
	defer a.importMu.Unlock()
	run := importRun{importOut: importOut{Repos: nonNil(slices.Clone(repos)), Skipped: []skippedOut{}}, won: map[factRef]time.Time{}}
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return run.importOut, err
		}
		if err := a.importRepo(ctx, repo, &run); err != nil {
			return run.importOut, err
		}
	}
	return run.importOut, nil
}

func (a *app) memoryDir(repo string) string {
	return filepath.Join(a.claudeDir, "projects", claudeProjectDir(repo), "memory")
}

func claudeProjectDir(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, path)
}

func (a *app) importRepo(ctx context.Context, repo string, run *importRun) error {
	dir := a.memoryDir(repo)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the memory folder of %s: %w", repo, err)
	}
	pinned := alwaysList(filepath.Join(dir, memoryIndex))
	for _, e := range entries {
		name := e.Name()
		if !isMemFile(e) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := a.importFile(ctx, repo, path, pinned[name], run); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			run.Skipped = append(run.Skipped, skippedOut{File: path, Reason: err.Error()})
		}
	}
	return nil
}

func isMemFile(e os.DirEntry) bool {
	return !e.IsDir() && e.Name() != memoryIndex && strings.HasSuffix(e.Name(), ".md")
}

func readMemFile(path string) (memFile, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return memFile{}, nil, err
	}
	if info.Size() > maxImportFile {
		return memFile{}, nil, fmt.Errorf("larger than %d bytes", maxImportFile)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return memFile{}, nil, err
	}
	if !utf8.Valid(raw) {
		return memFile{}, nil, errors.New("not UTF-8")
	}
	m, err := parseMemFile(strings.TrimSuffix(filepath.Base(path), ".md"), string(raw))
	return m, info, err
}

func (m memFile) scopeIn(repo string) string {
	switch {
	case m.Glob != "":
		return pathPrefix + repo + ":" + m.Glob
	case m.User:
		return scopeUser
	}
	return repoPrefix + repo
}

func (a *app) importFile(ctx context.Context, repo, path string, pinned bool, run *importRun) error {
	m, info, err := readMemFile(path)
	if err != nil {
		return err
	}
	scope := m.scopeIn(repo)
	old, exists, err := a.store.ByKey(ctx, scope, m.Key)
	if err != nil {
		return err
	}
	if exists && old.Deleted {
		run.Kept++
		return nil
	}
	ref := factRef{Scope: scope, Key: m.Key}
	won, again := run.won[ref]
	if exists && !info.ModTime().Truncate(time.Millisecond).After(old.Updated) && !(again && info.ModTime().After(won)) {
		if pinned && !old.Pinned {
			_, _, err := a.store.Upsert(ctx, Fact{Scope: old.Scope, Key: old.Key, Type: old.Type, Title: old.Title, Description: old.Description, Body: old.Body, Author: old.Author, Pinned: true})
			return err
		}
		run.Kept++
		return nil
	}
	_, created, err := a.store.Upsert(ctx, Fact{Scope: scope, Key: m.Key, Type: m.Type, Title: m.Title, Description: m.Description, Body: m.Body, Author: "import", Pinned: pinned})
	if err != nil {
		return err
	}
	run.won[ref] = info.ModTime()
	a.factsChanged(scope)
	switch {
	case created:
		run.Imported++
	case exists:
		run.Updated++
	}
	return nil
}

func parseMemFile(stem, text string) (memFile, error) {
	m := memFile{Type: "project"}
	front, body, hasFront, err := splitFrontmatter(text)
	if err != nil {
		return memFile{}, err
	}
	if hasFront {
		fields := frontFields(front)
		m.Key = fields["name"]
		m.Description = fields["description"]
		m.Type = cmpOr(fields["metadata.type"], fields["type"], "project")
		m.User = fields["metadata.scope"] == scopeUser || m.Type == "user" && fields["metadata.scope"] != fileScopeRepo
		if glob, ok := strings.CutPrefix(fields["metadata.scope"], pathPrefix); ok && validGlob(glob) && keyRE.MatchString(fields["metadata.key"]) {
			m.Key, m.Glob = fields["metadata.key"], glob
			m.Description = strings.TrimPrefix(m.Description, globNote(glob))
		}
	}
	if !slices.Contains(factTypes, m.Type) {
		m.Type = "project"
	}
	m.Body = strings.TrimSpace(body)
	if !keyRE.MatchString(m.Key) {
		m.Key = slugify(cmpOr(m.Key, stem))
	}
	if m.Key == "" {
		return memFile{}, errors.New("no usable name")
	}
	m.Title = firstHeading(m.Body)
	m.Named = oneLine(cmpOr(fields(front, hasFront)["name"], stem), maxTitle)
	if m.Title == "" {
		m.Title = m.Named
	}
	m.Description = strings.Join(strings.Fields(m.Description), " ")
	if m.Description == "" {
		m.Description = oneLine(firstLine(m.Body, m.Title), maxDesc)
	}
	if utf8.RuneCountInString(m.Description) > maxDesc {
		return memFile{}, fmt.Errorf("the description is longer than %d characters", maxDesc)
	}
	m.Title = oneLine(m.Title, maxTitle)
	if len(m.Body) > maxBody {
		return memFile{}, fmt.Errorf("the text is larger than %d bytes", maxBody)
	}
	return m, nil
}

func fields(front string, ok bool) map[string]string {
	if !ok {
		return map[string]string{}
	}
	return frontFields(front)
}

func splitFrontmatter(text string) (front, body string, ok bool, err error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	rest, found := strings.CutPrefix(text, "---\n")
	if !found {
		return "", text, false, nil
	}
	if strings.HasPrefix(rest, "---\n") {
		return "", rest[4:], true, nil
	}
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return rest[:len(rest)-4], "", true, nil
		}
		return "", "", false, errors.New("frontmatter has no closing ---")
	}
	return rest[:end], rest[end+5:], true, nil
}

func frontFields(front string) map[string]string {
	out := map[string]string{}
	parent := ""
	for line := range strings.Lines(front) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), unquote(strings.TrimSpace(v))
		if !indented {
			parent = ""
			if v == "" {
				parent = k
				continue
			}
			out[k] = v
			continue
		}
		if parent != "" {
			out[parent+"."+k] = v
		}
	}
	return out
}

func setField(front, field, value string) string {
	parent, name, nested := strings.Cut(field, ".")
	if !nested {
		parent, name = "", field
	}
	line := name + ": " + value
	if nested {
		line = "  " + line
	}
	lines := strings.Split(front, "\n")
	at, end := "", -1
	for i, l := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		indented := strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")
		if !indented {
			at = k
			if !nested && k == name {
				lines[i] = line
				return strings.Join(lines, "\n")
			}
		}
		if nested && at == parent {
			if indented && k == name {
				lines[i] = l[:len(l)-len(strings.TrimLeft(l, " \t"))] + strings.TrimSpace(line)
				return strings.Join(lines, "\n")
			}
			end = i + 1
		}
	}
	switch {
	case nested && end < 0:
		lines = append(lines, parent+":", line)
	case nested:
		lines = slices.Insert(lines, end, line)
	default:
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func unquote(v string) string {
	if len(v) < 2 || v[0] != v[len(v)-1] {
		return v
	}
	inner := v[1 : len(v)-1]
	switch v[0] {
	case '\'':
		return strings.ReplaceAll(inner, "''", "'")
	case '"':
		if s, err := strconv.Unquote(v); err == nil {
			return s
		}
		return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(inner)
	}
	return v
}

func firstHeading(body string) string {
	for line := range strings.Lines(body) {
		if h, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok {
			return strings.TrimSpace(h)
		}
	}
	return ""
}

func firstLine(body, fallback string) string {
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if line != "" {
			return line
		}
	}
	return fallback
}

func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return string(r[:limit-1]) + "…"
}

func slugify(s string) string {
	s = strings.Trim(slugRE.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 80 {
		s = strings.TrimRight(s[:80], "-")
	}
	return s
}

func cmpOr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func alwaysList(path string) map[string]bool {
	out := map[string]bool{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	in := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		head := strings.ToLower(strings.TrimLeft(line, "# "))
		if strings.HasPrefix(head, "always") && strings.HasSuffix(line, ":") || head == "always" {
			in = true
			continue
		}
		if !in {
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "-") {
			in = false
			continue
		}
		for _, m := range mdLinkRE.FindAllStringSubmatch(line, -1) {
			out[filepath.Base(m[1])] = true
		}
	}
	return out
}
