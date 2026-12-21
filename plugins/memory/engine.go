package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	enginePlugin  = "plugin"
	engineFiles   = "files"
	engineKey     = "engine"
	lastImportKey = "last-import"
	changedTopic  = "memory.changed"
	dailyCheck    = 30 * time.Minute
	dailyTimeout  = 2 * time.Minute
)

type engineState struct {
	Engine string `json:"engine"`
	Since  int64  `json:"since,omitempty"`
	Until  int64  `json:"until,omitempty"`
}

type engineArgs struct {
	Engine string `json:"engine"`
}

type engineOut struct {
	Engine    string   `json:"engine"`
	Since     int64    `json:"since,omitempty"`
	Until     int64    `json:"until,omitempty"`
	PathRepos []string `json:"pathRepos"`
	Exported  int      `json:"exported,omitempty"`
}

type exportFact struct {
	Fact
	Repo string
	Glob string
	Name string
}

func globNote(glob string) string {
	return "Files " + glob + ": "
}

func (a *app) loadEngine(ctx context.Context) error {
	var st engineState
	ok, err := a.h.StorageGet(ctx, engineKey, &st)
	if err != nil {
		return fmt.Errorf("read engine: %w", err)
	}
	if !ok || st.Engine == "" {
		st = engineState{Engine: engineFiles}
	}
	a.engineMu.Lock()
	a.eng = st
	a.engineMu.Unlock()
	return nil
}

func (a *app) engine() engineState {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	return a.eng
}

func (a *app) pluginOn() bool {
	return a.engine().Engine == enginePlugin
}

func (a *app) engineCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args engineArgs
	if err := decode(cmd.Args, &args); err != nil {
		return nil, err
	}
	if cmd.Agent || cmd.Caller != "" {
		return nil, errUserOnly
	}
	if args.Engine == "" {
		return a.engineState(ctx)
	}
	if !isUser(cmd) {
		return nil, errUserOnly
	}
	if args.Engine != enginePlugin && args.Engine != engineFiles {
		return nil, fmt.Errorf("engine %q: want plugin or files", args.Engine)
	}
	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	cur := a.engine()
	if cur.Engine == args.Engine {
		return a.engineState(ctx)
	}
	next := engineState{Engine: args.Engine, Since: cur.Since, Until: a.now().Unix()}
	exported := 0
	if args.Engine == enginePlugin {
		next = engineState{Engine: enginePlugin, Since: a.now().Unix()}
	} else {
		n, err := a.exportToFiles(ctx, time.Unix(cur.Since, 0))
		if err != nil {
			return nil, fmt.Errorf("export facts to memory files: %w", err)
		}
		exported = n
	}
	if err := a.h.StorageSet(ctx, engineKey, next); err != nil {
		return nil, err
	}
	a.engineMu.Lock()
	a.eng = next
	a.engineMu.Unlock()
	out, err := a.engineState(ctx)
	if err != nil {
		return nil, err
	}
	out.Exported = exported
	a.publishChanged(ctx, out)
	return out, nil
}

func (a *app) engineState(ctx context.Context) (engineOut, error) {
	st := a.engine()
	repos, err := a.store.PathRepos(ctx)
	if err != nil {
		return engineOut{}, err
	}
	return engineOut{Engine: st.Engine, Since: st.Since, Until: st.Until, PathRepos: repos}, nil
}

func (a *app) publishChanged(ctx context.Context, out engineOut) {
	out.Exported = 0
	a.engineMu.Lock()
	a.lastPathRepos = out.PathRepos
	a.engineMu.Unlock()
	_, err := a.h.Publish(ctx, changedTopic, out)
	logError("publish "+changedTopic, err)
}

func (a *app) factsChanged(ctx context.Context, scope string) {
	if !strings.HasPrefix(scope, pathPrefix) {
		return
	}
	out, err := a.engineState(ctx)
	if err != nil {
		logError("path repos", err)
		return
	}
	a.engineMu.Lock()
	same := slices.Equal(a.lastPathRepos, out.PathRepos)
	a.engineMu.Unlock()
	if !same {
		a.publishChanged(ctx, out)
	}
}

func (a *app) exportToFiles(ctx context.Context, since time.Time) (int, error) {
	facts, err := a.store.List(ctx, nil)
	if err != nil {
		return 0, err
	}
	repos, err := a.repos(ctx)
	if err != nil {
		return 0, err
	}
	var changed []exportFact
	for _, f := range facts {
		if !f.Updated.After(since) || f.Type == "note" {
			continue
		}
		e := exportFact{Fact: f, Name: f.Key}
		if repo, glob, ok := pathScopeParts(f.Scope); ok {
			sum := sha256.Sum256([]byte(glob))
			e.Repo, e.Glob, e.Name = repo, glob, fmt.Sprintf("path-%s-%x", f.Key, sum[:3])
		} else if repo, ok := strings.CutPrefix(f.Scope, repoPrefix); ok {
			e.Repo = repo
		} else if f.Scope != scopeUser {
			continue
		}
		if e.Repo != "" && !slices.Contains(repos, e.Repo) {
			repos = append(repos, e.Repo)
		}
		changed = append(changed, e)
	}
	withMemory := slices.DeleteFunc(slices.Clone(repos), func(repo string) bool {
		_, err := os.Stat(a.memoryDir(repo))
		return err != nil && !slices.ContainsFunc(changed, func(f exportFact) bool { return f.Repo == repo })
	})
	if len(withMemory) == 0 {
		withMemory = repos
	}
	n := 0
	for _, repo := range withMemory {
		dir, err := openMemDir(a.memoryDir(repo), repo)
		if err != nil {
			return n, err
		}
		for _, f := range changed {
			if f.Repo != "" && f.Repo != repo {
				continue
			}
			wrote, err := dir.write(f)
			if err != nil {
				return n, err
			}
			if wrote {
				n++
			}
		}
	}
	return n, nil
}

type factRef struct {
	Scope string
	Key   string
}

type heldFile struct {
	Name string
	memFile
}

type memDir struct {
	path  string
	held  map[factRef][]heldFile
	taken map[string]bool
}

func openMemDir(path, repo string) (*memDir, error) {
	d := &memDir{path: path, held: map[factRef][]heldFile{}, taken: map[string]bool{strings.ToLower(memoryIndex): true}}
	entries, err := os.ReadDir(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		d.taken[strings.ToLower(e.Name())] = true
		if !isMemFile(e) {
			continue
		}
		m, _, err := readMemFile(filepath.Join(path, e.Name()))
		if err != nil {
			continue
		}
		ref := factRef{Scope: m.scopeIn(repo), Key: m.Key}
		d.held[ref] = append(d.held[ref], heldFile{Name: e.Name(), memFile: m})
	}
	return d, nil
}

func (d *memDir) write(f exportFact) (bool, error) {
	held := d.held[factRef{Scope: f.Scope, Key: f.Key}]
	if len(held) == 0 {
		return true, writeMemFile(d.path, d.freeName(f.Name), bodyFor(f, f.Name), f)
	}
	wrote := false
	for _, h := range held {
		body := bodyFor(f, h.Named)
		if h.Type == f.Type && h.Description == f.Description && h.Body == body {
			continue
		}
		if err := writeMemFile(d.path, h.Name, body, f); err != nil {
			return wrote, err
		}
		wrote = true
	}
	return wrote, nil
}

func bodyFor(f exportFact, named string) string {
	body := strings.TrimSpace(f.Body)
	if firstHeading(body) == "" && f.Title != named {
		return strings.TrimSpace("# " + f.Title + "\n\n" + body)
	}
	return body
}

func (d *memDir) freeName(stem string) string {
	name := stem + ".md"
	for i := 2; d.taken[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s-%d.md", stem, i)
	}
	d.taken[strings.ToLower(name)] = true
	return name
}

func writeMemFile(dir, name, body string, f exportFact) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	front, _, ok, err := splitFrontmatter(string(raw))
	if err != nil {
		return err
	}
	if !ok || front == "" {
		front = "name: " + f.Name
	}
	if f.Glob != "" {
		f.Description = globNote(f.Glob) + f.Description
	}
	if err := writeAtomic(path, []byte("---\n"+frontFor(front, f)+"\n---\n\n"+body+"\n")); err != nil {
		return err
	}
	return setIndexLine(filepath.Join(dir, memoryIndex), name, f.Fact)
}

func frontFor(front string, f exportFact) string {
	old := frontFields(front)
	front = setField(front, "description", yamlValue(f.Description))
	typeField := "metadata.type"
	if old["metadata.type"] == "" && old["type"] != "" {
		typeField = "type"
	}
	front = setField(front, typeField, f.Type)
	switch {
	case f.Glob != "":
		front = setField(front, "metadata.scope", yamlValue(pathPrefix+f.Glob))
		front = setField(front, "metadata.key", f.Key)
	case f.Scope == scopeUser:
		front = setField(front, "metadata.scope", scopeUser)
	case f.Type == "user":
		front = setField(front, "metadata.scope", fileScopeRepo)
	}
	if old["metadata.modified"] != "" {
		front = setField(front, "metadata.modified", f.Updated.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	return front
}

func linkText(s string) string {
	return strings.NewReplacer("[", "(", "]", ")").Replace(s)
}

func yamlValue(s string) string {
	if !strings.ContainsAny(s, ":#\"'") && !strings.ContainsAny(s[:min(1, len(s))], "-?[]{},*&!|>%@`") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func setIndexLine(path, name string, f Fact) error {
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text, link := string(raw), "]("+name+")"
	entry := fmt.Sprintf("[%s](%s) — %s", linkText(f.Title), name, f.Description)
	if strings.Contains(text, link) {
		if f.Type != "feedback" && f.Type != "user" && !f.Pinned {
			return nil
		}
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			bullet := bulletRE.FindString(line)
			if bullet != "" && strings.Contains(line, link) && len(mdLinkRE.FindAllString(line, -1)) == 1 {
				lines[i] = bullet + entry
			}
		}
		next := strings.Join(lines, "\n")
		if next == text {
			return nil
		}
		return writeAtomic(path, []byte(next))
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return writeAtomic(path, []byte(text+"- "+entry+"\n"))
}

func (a *app) dailyLoop(ctx context.Context) {
	t := time.NewTicker(dailyCheck)
	defer t.Stop()
	for {
		a.dailyImport(ctx)
		a.dailyTidy(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *app) dailyImport(ctx context.Context) {
	if !a.pluginOn() {
		return
	}
	today := a.now().Format(time.DateOnly)
	var last string
	if _, err := a.h.StorageGet(ctx, lastImportKey, &last); err != nil || last == today {
		logError("read last import", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, dailyTimeout)
	defer cancel()
	if _, err := a.runImport(ctx); err != nil {
		logError("daily import", err)
		return
	}
	logError("store last import", a.h.StorageSet(ctx, lastImportKey, today))
}
