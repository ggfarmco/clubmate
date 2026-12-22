package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/files"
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
	switchTimeout = 100 * time.Second
	publishRetry  = 5 * time.Second
)

type engineState struct {
	Engine  string `json:"engine"`
	Since   int64  `json:"since,omitempty"`
	SinceMS int64  `json:"sinceMs,omitempty"`
	Until   int64  `json:"until,omitempty"`
}

type engineRecord struct {
	Workspaces map[string]engineState `json:"workspaces"`
}

type engineArgs struct {
	Engine string `json:"engine"`
	In     string `json:"in"`
}

type engineRow struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Engine string `json:"engine"`
	Since  int64  `json:"since,omitempty"`
	Until  int64  `json:"until,omitempty"`
	Gone   bool   `json:"gone,omitempty"`
}

type factRef struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
}

type engineOut struct {
	Workspaces  []engineRow `json:"workspaces"`
	PathRepos   []string    `json:"pathRepos"`
	Import      *importOut  `json:"import,omitempty"`
	Exported    int         `json:"exported,omitempty"`
	NotExported []factRef   `json:"notExported,omitempty"`
}

type exportFact struct {
	Fact
	Repo string
	Glob string
	Name string
}

func (st engineState) changedFrom() time.Time {
	if st.SinceMS > 0 {
		return time.UnixMilli(st.SinceMS)
	}
	return time.Unix(st.Since, 0)
}

func (st engineState) row(id, name string) engineRow {
	return engineRow{ID: id, Name: name, Engine: cmp.Or(st.Engine, engineFiles), Since: st.Since, Until: st.Until}
}

func globNote(glob string) string {
	return "Files " + glob + ": "
}

func (a *app) loadEngine(ctx context.Context) error {
	var st struct {
		engineRecord
		engineState
	}
	if _, err := a.h.StorageGet(ctx, engineKey, &st); err != nil {
		return fmt.Errorf("read engine: %w", err)
	}
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	a.eng = st.Workspaces
	if st.Workspaces == nil && (st.Engine == enginePlugin || st.Since != 0) {
		a.legacy = &st.engineState
	}
	return nil
}

func (a *app) migrateEngine(ctx context.Context) error {
	if a.oldEngine() == nil {
		return nil
	}
	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	old := a.oldEngine()
	if old == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", errUnconverted, err)
	}
	next := make(map[string]engineState, len(list))
	for _, ws := range list {
		next[ws.ID] = *old
	}
	if err := a.storeEngine(ctx, next); err != nil {
		return fmt.Errorf("%w: %w", errUnconverted, err)
	}
	return nil
}

func (a *app) storeEngine(ctx context.Context, next map[string]engineState) error {
	if err := a.h.StorageSet(ctx, engineKey, engineRecord{Workspaces: next}); err != nil {
		return err
	}
	a.engineMu.Lock()
	a.eng, a.legacy = next, nil
	a.engineMu.Unlock()
	a.wakePublisher()
	return nil
}

func (a *app) oldEngine() *engineState {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	return a.legacy
}

func (a *app) engines() map[string]engineState {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	return maps.Clone(a.eng)
}

func (a *app) on(workspace string) bool {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	if a.legacy != nil {
		return workspace != "" && a.legacy.Engine == enginePlugin
	}
	return a.eng[workspace].Engine == enginePlugin
}

func (a *app) anyOn() bool {
	a.engineMu.Lock()
	defer a.engineMu.Unlock()
	if a.legacy != nil {
		return a.legacy.Engine == enginePlugin
	}
	for _, st := range a.eng {
		if st.Engine == enginePlugin {
			return true
		}
	}
	return false
}

func (a *app) engineCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var args engineArgs
	if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
		return nil, err
	}
	if cmd.Agent || cmd.Caller != "" || args.Engine != "" && !isUser(cmd) {
		return nil, errUserOnly
	}
	if args.Engine != "" && args.Engine != enginePlugin && args.Engine != engineFiles {
		return nil, fmt.Errorf("engine %q: want plugin or files", args.Engine)
	}
	if err := a.migrateEngine(ctx); err != nil {
		return nil, err
	}
	if args.Engine != "" {
		return a.switchEngine(ctx, args)
	}
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	repos, err := a.store.PathRepos(ctx)
	if err != nil {
		return nil, err
	}
	rows := engineRows(list, a.engines())
	if args.In != "" {
		ws, _, err := a.engineTarget(list, args.In)
		if err != nil {
			return nil, err
		}
		rows = slices.DeleteFunc(rows, func(r engineRow) bool { return r.ID != ws.ID })
	}
	return engineOut{Workspaces: rows, PathRepos: repos}, nil
}

func engineRows(list []pluginsdk.Workspace, states map[string]engineState) []engineRow {
	rows := make([]engineRow, 0, len(list))
	for _, ws := range list {
		rows = append(rows, states[ws.ID].row(ws.ID, ws.Name))
		delete(states, ws.ID)
	}
	for _, id := range slices.Sorted(maps.Keys(states)) {
		row := states[id].row(id, "")
		row.Gone = true
		rows = append(rows, row)
	}
	return rows
}

func (a *app) engineTarget(list []pluginsdk.Workspace, in string) (ws pluginsdk.Workspace, gone bool, err error) {
	ws, err = pickWorkspace(list, in)
	if err == nil {
		return ws, false, nil
	}
	id := strings.TrimSpace(in)
	if _, ok := a.engines()[id]; ok {
		return pluginsdk.Workspace{ID: id}, true, nil
	}
	return pluginsdk.Workspace{}, false, err
}

func (a *app) switchEngine(ctx context.Context, args engineArgs) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, switchTimeout)
	defer cancel()
	a.switchMu.Lock()
	defer a.switchMu.Unlock()
	list, err := a.h.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	ws, gone, err := a.engineTarget(list, args.In)
	if err != nil {
		return nil, err
	}
	if gone && args.Engine == enginePlugin {
		return nil, fmt.Errorf("workspace %s is deleted: it can only go to files", ws.ID)
	}
	repos, err := a.store.PathRepos(ctx)
	if err != nil {
		return nil, err
	}
	states := a.engines()
	cur, out := states[ws.ID], engineOut{PathRepos: repos}
	next := cur
	switch {
	case cur.Engine == args.Engine || cur.Engine == "" && args.Engine == engineFiles:
		if !gone {
			out.Workspaces = []engineRow{cur.row(ws.ID, ws.Name)}
			return out, nil
		}
	case args.Engine == enginePlugin:
		imported, err := a.runImport(ctx, ws)
		if err != nil {
			return nil, fmt.Errorf("nothing is switched, the import of the memory files failed: %w", err)
		}
		now := a.now()
		out.Import, next = &imported, engineState{Engine: enginePlugin, Since: now.Unix(), SinceMS: now.UnixMilli()}
	default:
		if err := a.backToFiles(ctx, ws, list, cur, &out); err != nil {
			return nil, fmt.Errorf("nothing is switched: %w", err)
		}
		next.Engine, next.Until = engineFiles, a.now().Unix()
	}
	if states == nil {
		states = map[string]engineState{}
	}
	states[ws.ID] = next
	if gone {
		delete(states, ws.ID)
	}
	if err := a.storeEngine(ctx, states); err != nil {
		return nil, err
	}
	if next.Engine == enginePlugin {
		a.startBaseline()
	}
	row := next.row(ws.ID, ws.Name)
	row.Gone = gone
	out.Workspaces = []engineRow{row}
	return out, nil
}

func (a *app) wakePublisher() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

func (a *app) publishLoop(ctx context.Context) {
	var last []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.wake:
		}
		for {
			sent, err := a.publishChanged(ctx, last)
			if err == nil {
				last = sent
				break
			}
			if ctx.Err() != nil {
				return
			}
			logError("publish "+changedTopic, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(publishRetry):
			}
		}
	}
}

func (a *app) publishChanged(ctx context.Context, last []byte) ([]byte, error) {
	if a.oldEngine() != nil {
		return last, nil
	}
	repos, err := a.store.PathRepos(ctx)
	if err != nil {
		return nil, err
	}
	states := a.engines()
	rows := make([]engineRow, 0, len(states))
	for _, id := range slices.Sorted(maps.Keys(states)) {
		rows = append(rows, states[id].row(id, ""))
	}
	payload, err := json.Marshal(engineOut{Workspaces: rows, PathRepos: repos})
	if err != nil || bytes.Equal(payload, last) {
		return last, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	if _, err := a.h.Publish(ctx, changedTopic, json.RawMessage(payload)); err != nil {
		return nil, err
	}
	return payload, nil
}

func (a *app) factsChanged(scope string) {
	if strings.HasPrefix(scope, pathPrefix) {
		a.wakePublisher()
	}
}

func (a *app) backToFiles(ctx context.Context, ws pluginsdk.Workspace, list []pluginsdk.Workspace, st engineState, out *engineOut) error {
	repos, err := a.reposOf(ctx, ws)
	if err != nil {
		return err
	}
	mine, err := a.claimedRepos(ctx, ws)
	if err != nil {
		return err
	}
	others, err := a.claimedRepos(ctx, slices.DeleteFunc(slices.Clone(list), func(o pluginsdk.Workspace) bool { return o.ID == ws.ID })...)
	if err != nil {
		return err
	}
	changed, err := a.changedFacts(ctx, st.changedFrom())
	if err != nil {
		return err
	}
	for _, f := range changed {
		if f.Repo != "" && !slices.Contains(repos, f.Repo) && (mine[f.Repo] || !others[f.Repo]) {
			repos = append(repos, f.Repo)
		}
	}
	imported, err := a.importRepos(ctx, repos)
	if err != nil {
		return fmt.Errorf("the import of the memory files failed: %w", err)
	}
	out.Import = &imported
	if changed, err = a.changedFacts(ctx, st.changedFrom()); err != nil {
		return err
	}
	if out.Exported, out.NotExported, err = a.exportToFiles(ctx, changed, repos); err != nil {
		return fmt.Errorf("the export of the facts to memory files failed: %w", err)
	}
	return nil
}

func (a *app) changedFacts(ctx context.Context, since time.Time) ([]exportFact, error) {
	facts, err := a.store.List(ctx, nil)
	if err != nil {
		return nil, err
	}
	var changed []exportFact
	for _, f := range facts {
		if f.Updated.Before(since) || f.Type == "note" {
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
		changed = append(changed, e)
	}
	return changed, nil
}

func (a *app) exportToFiles(ctx context.Context, changed []exportFact, repos []string) (int, []factRef, error) {
	withMemory := slices.DeleteFunc(slices.Clone(repos), func(repo string) bool {
		_, err := os.Stat(a.memoryDir(repo))
		return err != nil && !slices.ContainsFunc(changed, func(f exportFact) bool { return f.Repo == repo })
	})
	if len(withMemory) == 0 {
		withMemory = repos
	}
	var left []factRef
	for _, f := range changed {
		if f.Repo != "" && !slices.Contains(repos, f.Repo) || len(repos) == 0 {
			left = append(left, factRef{Scope: f.Scope, Key: f.Key})
		}
	}
	n := 0
	for _, repo := range withMemory {
		if err := ctx.Err(); err != nil {
			return n, nil, err
		}
		dir, err := openMemDir(a.memoryDir(repo), repo)
		if err != nil {
			return n, nil, err
		}
		for _, f := range changed {
			if f.Repo != "" && f.Repo != repo {
				continue
			}
			wrote, err := dir.write(f)
			if err != nil {
				return n, nil, err
			}
			if wrote {
				n++
			}
		}
	}
	return n, left, nil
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
	if err := files.Replace(path, []byte("---\n"+frontFor(front, f)+"\n---\n\n"+body+"\n"), 0o600); err != nil {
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
		return files.Replace(path, []byte(next), 0o600)
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return files.Replace(path, []byte(text+"- "+entry+"\n"), 0o600)
}

func (a *app) dailyLoop(ctx context.Context) {
	t := time.NewTicker(dailyCheck)
	defer t.Stop()
	for {
		logError("convert the memory engine", a.migrateEngine(ctx))
		a.startBaseline()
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
	if !a.anyOn() {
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
	list, err := a.onWorkspaces(ctx)
	if err != nil {
		logError("daily import", err)
		return
	}
	if _, err := a.runImport(ctx, list...); err != nil {
		logError("daily import", err)
		return
	}
	logError("store last import", a.h.StorageSet(ctx, lastImportKey, today))
}
