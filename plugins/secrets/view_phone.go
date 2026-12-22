package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	auditSection = "secrets.audit"
	auditSidebar = auditSection + ".sidebar"
	auditMain    = auditSection + ".main"

	actTrailTab  = "decision"
	actTrailMore = "more"
	actTrailOpen = "record"

	trailAll     = "all"
	trailAllowed = decisionAllowed
	trailDenied  = decisionDenied
	trailLeaks   = "leaks"

	trailPause = 5 * time.Second
	viaRemote  = "remote"
)

var (
	errAuditLog = errors.New("the audit log was not read, try again")

	trailTabs  = []sdui.Item{{ID: trailAll, Label: "All"}, {ID: trailAllowed, Label: "Allowed"}, {ID: trailDenied, Label: "Denied"}, {ID: trailLeaks, Label: "Leaks"}}
	trailWords = map[string][]string{trailAllowed: {decisionAllowed}, trailDenied: {decisionDenied, decisionRefused}, trailLeaks: {wordLeak}}
)

type trailView struct {
	tab    string
	limit  int
	record string
}

type trailPage struct {
	view    trailView
	records []Record
	left    int
	leaks   int
	days    int
	record  *Record
	spaces  []pluginsdk.Workspace
	now     time.Time
}

type trailState struct {
	mu    sync.Mutex
	views map[string]trailView
	drawn map[string][]byte
	dirty chan struct{}
	pause time.Duration

	renderMu sync.Mutex
}

func newTrailState() trailState {
	return trailState{views: map[string]trailView{}, drawn: map[string][]byte{}, dirty: make(chan struct{}, 1), pause: trailPause}
}

func (t *trailState) view(workspace string) trailView {
	t.mu.Lock()
	defer t.mu.Unlock()
	if v, ok := t.views[workspace]; ok {
		return v
	}
	return trailView{tab: trailAll, limit: auditStep}
}

func (t *trailState) set(workspace string, v trailView) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.views[workspace] = v
}

func (p *plugin) trailActions() map[string]func(v *trailView, value string) {
	return map[string]func(v *trailView, value string){
		actTrailTab: func(v *trailView, tab string) {
			if tab == trailAll || trailWords[tab] != nil {
				*v = trailView{tab: tab, limit: auditStep, record: v.record}
			}
		},
		actTrailMore: func(v *trailView, _ string) { v.limit = min(v.limit+auditStep, auditMost) },
		actTrailOpen: func(v *trailView, id string) { v.record = clipLine(id, maxNameShown) },
	}
}

func (p *plugin) trailEvent(ctx context.Context, ev pluginsdk.UIEvent) error {
	if ev.Agent || ev.Caller != "" || ev.Via != "" && ev.Via != viaCore && ev.Via != viaRemote {
		return errUserOnly
	}
	act, ok := p.trailActions()[ev.Action]
	if !ok {
		return fmt.Errorf("unknown action %q", ev.Action)
	}
	v := p.trail.view(ev.WorkspaceID)
	act(&v, textOf(ev.Value))
	p.trail.set(ev.WorkspaceID, v)
	return p.drawTrails(ctx, []string{ev.WorkspaceID})
}

func (p *plugin) trailLoop(ctx context.Context) {
	for {
		p.renderTrails(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(p.trail.pause):
		}
		midnight := time.NewTimer(untilTomorrow(p.now()))
		select {
		case <-ctx.Done():
		case <-midnight.C:
		case <-p.trail.dirty:
		}
		midnight.Stop()
	}
}

func untilTomorrow(now time.Time) time.Duration {
	y, m, d := now.Local().Date()
	return time.Date(y, m, d+1, 0, 0, 1, 0, time.Local).Sub(now)
}

func (p *plugin) redrawTrails() {
	select {
	case p.trail.dirty <- struct{}{}:
	default:
	}
}

func (p *plugin) renderTrails(ctx context.Context) {
	list, err := p.h.ListWorkspaces(ctx)
	if err != nil {
		logError("read the workspaces", err)
		return
	}
	ids := make([]string, 0, len(list))
	for _, w := range list {
		ids = append(ids, w.ID)
	}
	logError("draw the phone's audit", p.drawTrails(ctx, ids))
}

func (p *plugin) drawTrails(ctx context.Context, workspaces []string) error {
	ctx, cancel := context.WithTimeout(ctx, renderWait)
	defer cancel()
	p.trail.renderMu.Lock()
	defer p.trail.renderMu.Unlock()
	pages := map[trailView]trailPage{}
	var errs []error
	for _, id := range workspaces {
		v := p.trail.view(id)
		pg, ok := pages[v]
		if !ok {
			var err error
			if pg, err = p.trailPage(ctx, v); err != nil {
				logError("read the audit for the phone", err)
				return errAuditLog
			}
			pages[v] = pg
		}
		errs = append(errs, p.drawTrail(ctx, id, auditSidebar, pg.node()), p.drawTrail(ctx, id, auditMain, pg.main()))
	}
	return errors.Join(errs...)
}

func (p *plugin) drawTrail(ctx context.Context, workspace, slot string, node sdui.Node) error {
	raw, err := json.Marshal(node)
	if err != nil {
		return err
	}
	key := workspace + "/" + slot
	if bytes.Equal(raw, p.trail.drawn[key]) {
		return nil
	}
	if _, err := p.h.Render(ctx, workspace, slot, node); err != nil {
		return fmt.Errorf("draw %s: %w", slot, err)
	}
	p.trail.drawn[key] = raw
	return nil
}

func (p *plugin) trailPage(ctx context.Context, v trailView) (trailPage, error) {
	set, err := p.settings(ctx)
	if err != nil {
		return trailPage{}, err
	}
	pg := trailPage{view: v, days: set.AuditDays, now: p.now()}
	if v.record != "" {
		pg.spaces, err = p.h.ListWorkspaces(ctx)
		logError("read the workspaces", err)
		if pg.record, err = p.auditRecord(v.record); err != nil {
			return trailPage{}, err
		}
	}
	leaks := auditFilter{words: trailWords[trailLeaks]}
	total := 0
	pg.records, total, err = p.auditPart(auditFilter{words: trailWords[v.tab]}, v.limit, func(d dayDigest) { pg.leaks += d.count(leaks) })
	pg.left = total - len(pg.records)
	return pg, err
}

func (pg trailPage) main() sdui.Node {
	if pg.record == nil {
		return sdui.EmptyState("Pick a record.", sdui.EmptyProps{Icon: "list.bullet"})
	}
	return recordView(*pg.record, page{workspaces: pg.spaces}.workspaceName(pg.record.Workspace), pg.now, false)
}

func (pg trailPage) node() sdui.Node {
	tabs := append([]sdui.Item(nil), trailTabs...)
	if pg.leaks > 0 {
		tabs[len(tabs)-1].Badge = strconv.Itoa(pg.leaks)
	}
	rows := []sdui.Node{sdui.WithAction(sdui.Tabs("decisions", tabs, pg.view.tab), actTrailTab)}
	switch {
	case len(pg.records) > 0:
		selected := ""
		if pg.record != nil {
			selected = pg.record.ID
		}
		rows = append(rows, sdui.WithAction(sdui.List("records", auditItems(pg.records, pg.now), selected), actTrailOpen))
	case pg.view.tab == trailAll:
		rows = append(rows, noRecords(pg.days))
	default:
		rows = append(rows, sdui.EmptyState("No records match this filter.", sdui.EmptyProps{Icon: "line.3.horizontal.decrease"}))
	}
	switch {
	case pg.left == 0:
	case pg.view.limit >= auditMost:
		rows = append(rows, sdui.MutedText(strconv.Itoa(pg.left)+" older: see Settings › Secrets on the Mac."))
	default:
		more := sdui.WithVariant(sdui.WithAction(sdui.Button("more", moreText(pg.left), ""), actTrailMore), sdui.VariantGhost)
		rows = append(rows, sdui.HStack(more, sdui.Spacer()))
	}
	return sdui.VStack(rows...)
}
