package main

import (
	"context"
	"strconv"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	trailAll     = "all"
	trailAllowed = decisionAllowed
	trailDenied  = decisionDenied
	trailLeaks   = "leaks"
)

var (
	trailTabs  = []sdui.Item{{ID: trailAll, Label: "All"}, {ID: trailAllowed, Label: "Allowed"}, {ID: trailDenied, Label: "Denied"}, {ID: trailLeaks, Label: "Leaks"}}
	trailWords = map[string]string{trailAllowed: decisionAllowed, trailDenied: decisionDenied + "," + decisionRefused, trailLeaks: wordLeak}
)

// trailScreen is the audit on another device: it only reads, and what is picked is in its address.
func (p *plugin) trailScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	tab := r.Params[paramTab]
	if trailWords[tab] == "" {
		tab = trailAll
	}
	set, err := p.settings(ctx)
	if err != nil {
		return sdui.Screen{}, err
	}
	limit := auditLimit(r.Params)
	log, read, err := p.audits(auditView{words: trailWords[tab], limit: limit})
	if err != nil {
		return sdui.Screen{}, err
	}
	place := func(params map[string]any) sdui.Action {
		return sdui.Action{Do: sdui.DoReplace, Route: routeTrail, Params: params}
	}
	tabs := append([]sdui.Item(nil), trailTabs...)
	if log.leaks > 0 {
		tabs[len(tabs)-1].Badge = strconv.Itoa(log.leaks)
	}
	rows := []sdui.Node{sdui.WithOn(sdui.Tabs("decisions", tabs, tab), sdui.OnSelect, place(map[string]any{paramTab: sdui.X("item.id")}))}
	left := log.total - len(log.records)
	switch {
	case !read:
		rows = append(rows, sdui.MutedText("Reading…"))
	case len(log.records) > 0:
		rows = append(rows, sdui.WithOn(sdui.List("records", auditItems(log.records, p.now()), ""), sdui.OnSelect, sdui.Push(routeTrailRecord, map[string]any{paramRecord: sdui.X("item.id")}, nil)))
	case tab == trailAll:
		rows = append(rows, noRecords(set.AuditDays))
	default:
		rows = append(rows, sdui.EmptyState("No records match this filter.", sdui.EmptyProps{Icon: "line.3.horizontal.decrease"}))
	}
	switch {
	case left == 0:
	case limit >= auditMost:
		rows = append(rows, sdui.MutedText(strconv.Itoa(left)+" older: see Settings › Secrets on the Mac."))
	default:
		rows = append(rows, moreButton(left, place(map[string]any{paramTab: tab, paramLimit: strconv.Itoa(log.more(limit))})))
	}
	return sdui.Screen{Tree: sdui.VStack(rows...), Meta: sdui.ScreenMeta{Title: "Secrets audit"}}, nil
}

func (p *plugin) recordScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	id := r.Params[paramRecord]
	rec, read, err := p.view.records.get(p, id, func(context.Context) (*Record, error) { return p.auditRecord(id) })
	switch {
	case err != nil:
		return sdui.Screen{}, err
	case !read:
		return sdui.Screen{Tree: sdui.MutedText("Reading…")}, nil
	case rec == nil:
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	node := recordView(*rec, p.facts(ctx).workspaceName(rec.Workspace), p.now(), r.Route == routeRecord)
	return sdui.Screen{Tree: sdui.Scroll(node), Meta: sdui.ScreenMeta{Title: rec.Secret}}, nil
}
