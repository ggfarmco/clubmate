package graphs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

type RunSnapshot struct {
	ID        string
	Graph     string
	Title     string
	Number    int
	Dir       string
	Status    string
	Reason    string
	End       string
	Input     string
	Caller    string
	CronJob   string
	StoppedAt time.Time
	Turns     int
	MaxTurns  int
	Nodes     []SnapshotNode
	Need      *agentsapi.RunNeed
}

type SnapshotNode struct {
	ID      string
	Role    string
	Session string
	Step    bool
}

type Definition struct {
	Name       string
	Title      string
	Nodes      int
	Builtin    bool
	Untrusted  bool
	WaitsTrust bool
}

type Page struct {
	Name  string
	Title string
}

type pageList struct {
	stamp string
	pages []Page
}

func (e *Engine) Runs(workspace string) []RunSnapshot {
	runs := e.a.workspaceRuns(workspace, false)
	out := make([]RunSnapshot, 0, len(runs))
	for _, r := range runs {
		if r.Gate {
			continue
		}
		s := RunSnapshot{ID: r.ID, Graph: r.Graph, Title: r.Title, Number: r.Number, Dir: r.Dir, Status: r.Status, Reason: r.Reason, End: r.End, Input: r.Input, Caller: r.Caller, CronJob: r.CronJob, Turns: r.Turns, MaxTurns: r.MaxTurns, Need: r.need()}
		if r.StoppedAt != nil {
			s.StoppedAt = *r.StoppedAt
		}
		for _, n := range r.Nodes {
			s.Nodes = append(s.Nodes, SnapshotNode{ID: n.ID, Role: n.Role, Session: n.Session, Step: n.Step})
		}
		out = append(out, s)
	}
	return out
}

func (e *Engine) Definitions(ctx context.Context, workspace string) []Definition {
	a := e.a
	dirs, err := a.graphDirs(ctx, workspace, false, "")
	logError(err)
	files := plainGraphs(listGraphsCached(dirs, a.home, &a.files))
	untrusted := a.untrustedGraphs(ctx, workspace, dirs, files)
	out := make([]Definition, 0, len(files))
	for _, f := range files {
		if f.Error != "" {
			continue
		}
		d := Definition{Name: f.Name, Title: f.Title, Nodes: f.Nodes, Builtin: f.Builtin, Untrusted: untrusted[f.Name]}
		if d.Untrusted {
			d.WaitsTrust = a.waitsTrust(workspace, f.Name, f.steps)
		}
		out = append(out, d)
	}
	return out
}

func (e *Engine) Pages(ctx context.Context, workspace string) []Page {
	a := e.a
	dirs, err := a.graphDirs(ctx, workspace, false, "")
	logError(err)
	stamp := graphStamp(dirs, a.home)
	a.mu.Lock()
	kept, ok := a.pages[workspace]
	a.mu.Unlock()
	if ok && kept.stamp == stamp {
		return kept.pages
	}
	var pages []Page
	for _, f := range plainGraphs(listGraphs(dirs, a.home)) {
		if f.Error == "" {
			pages = append(pages, Page{Name: f.Name, Title: f.Title})
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.pages[workspace] = pageList{stamp: stamp, pages: pages}
	return pages
}

func graphStamp(dirs []string, home string) string {
	var b strings.Builder
	for _, dir := range append(slices.Clip(dirs), home) {
		if dir == "" {
			continue
		}
		paths, err := filepath.Glob(filepath.Join(dir, graphsDir, "*"+graphExt))
		if err != nil {
			continue
		}
		for _, path := range paths {
			if info, err := os.Stat(path); err == nil {
				fmt.Fprintf(&b, "%s\x00%d\x00%d\n", path, info.Size(), info.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

func trustWaitKey(workspace, graph, hash string) string {
	return workspace + "\n" + graph + "\n" + hash
}

func (a *app) waitsTrust(workspace, graph, hash string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refused[trustWaitKey(workspace, graph, hash)]
}
