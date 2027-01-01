package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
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

func (w *wiki) tasksOn(key taskKey) []linkedTask {
	return w.tasks.Get(w.h.Own("read the tasks that name a page"), key, func(ctx context.Context) ([]linkedTask, error) {
		return w.readTasks(ctx, key)
	}, func(ctx context.Context) { w.redraw(ctx, key.workspace, routePage) })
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
	redrawn := map[string]bool{}
	for _, key := range w.tasks.Stale(func(key taskKey) bool { return p.Workspace == "" || p.Workspace == key.workspace }) {
		if !redrawn[key.workspace] {
			redrawn[key.workspace] = true
			w.redraw(ctx, key.workspace, routePage)
		}
	}
	return true
}

func deleteAsk(path string) string {
	return "Delete " + path + "? It stays in the wiki's git history."
}

// reader is what the screens need to know of the person who looks: a reader gets no control that changes a page, and a guest no
// path of the owner's computer.
type reader struct {
	reads bool
	guest bool
}

func readerOf(ctx context.Context) reader {
	return reader{reads: !pluginsdk.May(ctx, contract.RightAgentPrompt), guest: pluginsdk.AskedBy(ctx) != ""}
}

func pageMenu(r reader) []sdui.MenuEntry {
	var menu []sdui.MenuEntry
	if !r.guest {
		menu = append(menu, sdui.MenuEntry{Action: actionCopy, Label: "Copy path"})
	}
	menu = append(menu, sdui.MenuEntry{Action: actionReveal, Label: "Reveal in Finder"})
	if !r.reads {
		menu = append(menu, sdui.MenuEntry{Action: actionDelete, Label: "Delete", Confirm: deleteAsk("this page")})
	}
	return menu
}

func menuFor(p Page, r reader) []sdui.MenuEntry {
	r.reads = r.reads || p.Report
	menu := pageMenu(r)
	if !r.reads {
		menu[len(menu)-1].Confirm = deleteAsk(p.Path)
	}
	return menu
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
