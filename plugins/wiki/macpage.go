package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/wikiapi"
)

const (
	pageColumn   = 680
	rowLines     = 2
	toolTimeout  = 5 * time.Second
	toolWait     = time.Second
	keptTaskSets = 64
)

type linkedTask struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Note        string `json:"note"`
}

type taskKey struct {
	workspace string
	page      wikiapi.Name
}

func nameOf(listed []projectView, id string) wikiapi.Name {
	var ids []string
	for _, p := range listed {
		for _, pg := range p.Pages {
			ids = append(ids, pageID(p.Name, pg.Path))
		}
	}
	names := wikiapi.Names(ids)
	if i := slices.Index(ids, id); i >= 0 {
		return names[i]
	}
	return wikiapi.Name{ID: id}
}

func (w *wiki) tasksOn(ctx context.Context, key taskKey) []linkedTask {
	return w.tasks.Get(ctx, key, func(ctx context.Context) ([]linkedTask, error) {
		return w.readTasks(ctx, key)
	}, func(ctx context.Context) {
		if w.painter.Present(key.workspace) {
			logError("render "+key.workspace, w.renderNow(ctx, key.workspace))
		}
	})
}

func (w *wiki) readTasks(ctx context.Context, key taskKey) ([]linkedTask, error) {
	var out struct {
		Tasks []linkedTask `json:"tasks"`
	}
	_, path, _ := splitID(key.page.ID)
	if err := w.h.RunCommand(ctx, cmdid.BacklogList, key.workspace, map[string]string{"query": path}, &out); err != nil {
		return nil, err
	}
	var tasks []linkedTask
	for _, t := range out.Tasks {
		if key.page.In(t.Title, t.Description, t.Note) {
			tasks = append(tasks, linkedTask{ID: t.ID, Title: t.Title})
		}
	}
	return tasks, nil
}

func (w *wiki) tasksEvent(ctx context.Context, ev pluginsdk.Event) bool {
	if ev.Topic != backlogapi.TopicChanged && ev.Topic != backlogapi.TopicReady {
		return false
	}
	var p struct {
		Workspace string `json:"workspace"`
	}
	_ = json.Unmarshal(ev.Payload, &p)
	for _, key := range w.tasks.Stale(func(key taskKey) bool { return p.Workspace == "" || p.Workspace == key.workspace }) {
		if slices.Contains(w.painter.Views(key.workspace).Front, key.page.ID) {
			w.tasksOn(ctx, key)
		}
	}
	return true
}

func deleteAsk(path string) string {
	return "Delete " + path + "? It stays in the wiki's git history."
}

func pageMenu() []sdui.MenuEntry {
	return []sdui.MenuEntry{
		{Action: copyNode, Label: "Copy path"},
		{Action: revealNode, Label: "Reveal in Finder"},
		{Action: deleteNode, Label: "Delete", Confirm: deleteAsk("this page")},
	}
}

func menuFor(p Page) []sdui.MenuEntry {
	menu := pageMenu()
	if p.Report {
		return menu[:len(menu)-1]
	}
	menu[len(menu)-1].Confirm = deleteAsk(p.Path)
	return menu
}

func isPageAct(action string) bool {
	return action == copyNode || action == revealNode || action == deleteNode
}

func (w *wiki) pageAct(ctx context.Context, workspaceID, id, action string) error {
	s, page, err := w.pageStore(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	path := filepath.Join(s.p.Dir, filepath.FromSlash(page))
	switch action {
	case copyNode:
		return runTool(ctx, path, "/usr/bin/pbcopy")
	case revealNode:
		return runTool(ctx, "", "/usr/bin/open", "-R", path)
	case deleteNode:
		return w.deletePage(ctx, workspaceID, s, page, id)
	}
	return fmt.Errorf("%w: %q", errUnknownAction, action)
}

func runTool(ctx context.Context, input, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = toolWait
	cmd.Env = append(cmd.Environ(), "LC_ALL=en_US.UTF-8")
	cmd.Stdin = strings.NewReader(input)
	return cmd.Run()
}

func (w *wiki) openTask(ctx context.Context, ev pluginsdk.UIEvent, id int) error {
	if !ev.ByUser() {
		return errors.New("only the user opens a task in Clubmate: read it with backlog_get")
	}
	return w.h.RunCommand(ctx, cmdid.BacklogReveal, ev.WorkspaceID, map[string]int{"id": id}, nil)
}

func updatedLine(p Page, now time.Time) string {
	if p.Report {
		return "Updated daily by " + appName + " · " + stamp(p.Updated, now)
	}
	return meta(p.Updated, p.By, now)
}

func pageHead(p Page, now time.Time) string {
	line := updatedLine(p, now)
	return `<h1 class="wiki-title">` + html.EscapeString(p.Title) + `</h1><p class="wiki-by">` + html.EscapeString(strings.ToUpper(line[:1])+line[1:]) + `</p>`
}

func linkedRows(pages []linkedPage, tasks []linkedTask) string {
	if len(pages)+len(tasks) == 0 {
		return ""
	}
	var b strings.Builder
	row := func(href, title, detail string) {
		b.WriteString(`<a class="wl-row" href="` + html.EscapeString(href) + `"><span>` + html.EscapeString(title) + `</span><span class="wl-detail">` + html.EscapeString(detail) + `</span></a>`)
	}
	b.WriteString(`<section class="wiki-linked"><div class="wl-cap">Linked from</div>`)
	for _, t := range tasks {
		row(docrender.TaskHref(t.ID), t.Title, fmt.Sprintf("Backlog · #%d", t.ID))
	}
	for _, p := range pages {
		detail := "Wiki"
		if p.Shadow {
			detail = notesLabel
		}
		row(docHref(p.Path, ""), p.Title, detail)
	}
	b.WriteString(`</section>`)
	return b.String()
}
