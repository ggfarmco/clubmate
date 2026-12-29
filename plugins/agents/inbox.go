package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/notify"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
)

const (
	inboxPrefix    = "inbox:"
	inboxNeedsKey  = inboxPrefix + inboxSection
	inboxFoldKey   = inboxPrefix + "needs-you"
	inboxMoreKey   = inboxPrefix + "more:"
	mirrorPrefix   = "mirror:"
	inboxCap       = 4
	inboxMoreWord  = "%d more"
	inboxFoldWord  = "Show 4"
	inboxSection   = "needs"
	inboxStoreKey  = "inbox/"
	inboxNeedsWord = "Needs you"
	inboxNeedsHelp = "Answer them one by one ⌥⌘J"
	inboxNeeds     = "0"
	inboxOpen      = "1"
	belowWords     = "%d below · %s"
	askerWords     = "%s: %s"
)

type inboxEntry struct {
	ID     string
	Run    bool
	Gate   bool
	Card   bool
	Label  string
	Words  string
	Point  string
	Open   bool
	Own    bool
	Target string
	Since  time.Time
	Key    string
	Talk   *agentsapi.NeedTalk
	Asks   []inboxAsk
}

type inboxAsk struct {
	ID    string
	Label string
	Words string
	Since time.Time
}

type inboxMemo struct {
	mu    sync.Mutex
	since map[string]inboxSeen
}

type inboxSeen struct {
	workspace string
	open      bool
	at        time.Time
}

func inboxParent(info sessionInfo) string {
	return cmp.Or(info.NestUnder, info.RowUnder, statusParent(*info.record))
}

func inboxEntries(infos []sessionInfo) []inboxEntry {
	index := make(map[string]int, len(infos))
	for i, info := range infos {
		index[info.ID] = i
	}
	kids := map[string][]int{}
	for i, info := range infos {
		if p := inboxParent(info); p != "" && p != info.ID {
			if _, ok := index[p]; ok {
				kids[p] = append(kids[p], i)
			}
		}
	}
	var earliest func(i int, at func(sessionInfo) time.Time, seen map[int]bool) time.Time
	earliest = func(i int, at func(sessionInfo) time.Time, seen map[int]bool) time.Time {
		seen[i] = true
		best := at(infos[i])
		for _, k := range kids[infos[i].ID] {
			if seen[k] {
				continue
			}
			if t := earliest(k, at, seen); !t.IsZero() && (best.IsZero() || t.Before(best)) {
				best = t
			}
		}
		return best
	}
	var out []inboxEntry
	for i, info := range infos {
		if info.closed() || info.Hidden || info.isAside() {
			continue
		}
		if _, ok := index[inboxParent(info)]; ok {
			continue
		}
		var entry inboxEntry
		switch info.Group {
		case groupNeedsYou:
			entry.Since = earliest(i, needSince, map[int]bool{})
		case groupOpen:
			entry.Open = true
			entry.Since = earliest(i, openSince, map[int]bool{})
		default:
			continue
		}
		entry.ID, entry.Run, entry.Gate, entry.Card = info.ID, info.Kind == kindRun, info.Kind == kindGate, info.Kind == kindCard
		entry.Own = askHeaderWord(*info.record) == askHeaderWhy
		switch {
		case entry.Gate:
			entry.Label, entry.Words, entry.Point = info.Title, needWordsUnder(info, ""), info.gatePoint
		case entry.Card:
			entry.Label, entry.Words, entry.Talk = info.Title, needWordsUnder(info, ""), info.entry.Talk
		case entry.Open:
		case info.browserWaits(), info.PendingSummary != nil:
			entry.Words = needWordsUnder(info, "")
		case entry.Run:
		default:
			entry.Target, entry.Words = waitingBelow(infos, kids, i)
		}
		entry.Since = cmp.Or(entry.Since, info.UpdatedAt)
		if !entry.Open && !entry.Gate && !entry.Card {
			entry.Asks = asksUnder(infos, kids, i, entry.Since)
		}
		out = append(out, entry)
	}
	return out
}

func waitingBelow(infos []sessionInfo, kids map[string][]int, root int) (string, string) {
	var first, count int
	var at time.Time
	seen := map[int]bool{root: true}
	var walk func(i int)
	walk = func(i int) {
		for _, k := range kids[infos[i].ID] {
			if seen[k] {
				continue
			}
			seen[k] = true
			if t := needSince(infos[k]); !t.IsZero() && askerBelow(infos[k]) {
				count++
				if at.IsZero() || t.Before(at) || t.Equal(at) && infos[k].ID < infos[first].ID {
					first, at = k, t
				}
			}
			walk(k)
		}
	}
	walk(root)
	if count == 0 {
		return "", ""
	}
	asker := infos[first]
	words := cmp.Or(asker.Title, "New session")
	if ask := needWordsUnder(asker, ""); ask != "" {
		words = fmt.Sprintf(askerWords, words, ask)
	}
	if count > 1 {
		words = fmt.Sprintf(belowWords, count, words)
	}
	return asker.ID, words
}

func asksUnder(infos []sessionInfo, kids map[string][]int, root int, since time.Time) []inboxAsk {
	var out []inboxAsk
	at := map[int]int{}
	add := func(host, asker int, t time.Time) {
		words := cmp.Or(needWordsUnder(infos[asker], ""), infos[asker].AskDocLine)
		if i, ok := at[host]; ok {
			out[i].Words = cmp.Or(out[i].Words, words)
			return
		}
		at[host] = len(out)
		id := infos[host].ID
		if infos[host].Kind == kindRun {
			id = runPrefix + id
		}
		out = append(out, inboxAsk{ID: id, Label: cmp.Or(infos[host].Title, newSessionText), Words: words, Since: t})
	}
	seen := map[int]bool{}
	var walk func(i, host int)
	walk = func(i, host int) {
		seen[i] = true
		if askerBelow(infos[i]) {
			host = i
		}
		if t := needSince(infos[i]); !t.IsZero() && !infos[i].closed() {
			add(host, i, t)
		}
		for _, k := range kids[infos[i].ID] {
			if !seen[k] {
				walk(k, host)
			}
		}
	}
	walk(root, root)
	if len(out) == 0 {
		add(root, root, since)
	}
	slices.SortStableFunc(out, func(x, y inboxAsk) int { return x.Since.Compare(y.Since) })
	return out
}

func asksOf(entries []inboxEntry) map[string]bool {
	out := map[string]bool{}
	for _, entry := range entries {
		for _, ask := range entry.Asks {
			out[ask.ID] = true
		}
		if entry.Card && entry.Talk != nil && entry.Talk.Session != "" {
			out[entry.Talk.Session] = true
		}
	}
	return out
}

func askerBelow(info sessionInfo) bool {
	return !info.closed() && !info.Hidden && !info.isAside() && info.Night == "" && info.Kind == ""
}

func needSince(info sessionInfo) time.Time {
	if !info.NeedsYou || info.NeedsYouSince == nil {
		return time.Time{}
	}
	return *info.NeedsYouSince
}

func openSince(info sessionInfo) time.Time {
	if info.OpenCount == 0 || info.isAside() {
		return time.Time{}
	}
	return info.OpenSince
}

func inboxKey(entry inboxEntry) string {
	section := inboxNeeds
	if entry.Open {
		section = inboxOpen
	}
	return section + entry.Since.UTC().Format(startLayout) + " " + entry.ID
}

// apply keeps since when each entry waits. A list with rows left out keeps nothing, or the times of those rows would be lost.
func (m *inboxMemo) apply(workspace string, infos []sessionInfo, keep bool) {
	entries := inboxEntries(infos)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.since == nil {
		m.since = map[string]inboxSeen{}
	}
	members := make(map[string]int, len(entries))
	for i, entry := range entries {
		if seen, ok := m.since[entry.ID]; ok && seen.open == entry.Open {
			entry.Since = seen.at
		}
		if keep {
			m.since[entry.ID] = inboxSeen{workspace: workspace, open: entry.Open, at: entry.Since}
		}
		entry.Key = inboxKey(entry)
		entries[i] = entry
		members[entry.ID] = i
	}
	for id, seen := range m.since {
		if _, ok := members[id]; !ok && keep && seen.workspace == workspace {
			delete(m.since, id)
		}
	}
	for i := range infos {
		at, ok := members[infos[i].ID]
		if !ok {
			continue
		}
		infos[i].InboxKey = entries[at].Key
		if entries[at].Target != "" {
			infos[i].InboxTarget, infos[i].InboxWords = entries[at].Target, entries[at].Words
		}
		infos[i].inbox = entries[at]
	}
}

func inboxOf(infos []sessionInfo) []inboxEntry {
	var out []inboxEntry
	for _, info := range infos {
		if info.InboxKey != "" {
			out = append(out, info.inbox)
		}
	}
	slices.SortFunc(out, func(x, y inboxEntry) int { return strings.Compare(x.Key, y.Key) })
	return out
}

func capInbox(items []sdui.TreeItem, more map[string]bool, picked string) []sdui.TreeItem {
	if len(items) <= inboxCap {
		return items
	}
	row := sdui.TreeItem{ID: inboxMoreKey + inboxSection, Action: true, Muted: true, Thin: true}
	if more[inboxSection] {
		row.Label, row.Icon = inboxFoldWord, "chevron.up"
		return append(items, row)
	}
	shown, left := pageOf(items, inboxCap, func(item sdui.TreeItem) bool { return showsRow([]sdui.TreeItem{item}, picked) })
	if left == 0 {
		return shown
	}
	row.Label, row.Icon = fmt.Sprintf(inboxMoreWord, left), "chevron.down"
	return append(shown[:len(shown):len(shown)], row)
}

func (a *app) inboxMore(ctx context.Context, workspaceID string) (map[string]bool, error) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	loaded, more := p.inboxLoaded, maps.Clone(p.inboxMore)
	a.uiMu.Unlock()
	if loaded {
		return more, nil
	}
	var stored map[string]bool
	if _, err := a.host.StorageGet(ctx, inboxStoreKey+workspaceID, &stored); err != nil {
		return nil, err
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if !p.inboxLoaded {
		p.inboxMore, p.inboxLoaded = stored, true
	}
	return maps.Clone(p.inboxMore), nil
}

func (a *app) toggleInboxMore(ctx context.Context, workspaceID, section string) error {
	more, err := a.inboxMore(ctx, workspaceID)
	if err != nil {
		return err
	}
	if more == nil {
		more = map[string]bool{}
	}
	if more[section] {
		delete(more, section)
	} else {
		more[section] = true
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	p.inboxMore = maps.Clone(more)
	a.uiMu.Unlock()
	return a.host.StorageSet(ctx, inboxStoreKey+workspaceID, more)
}

func gateInboxItem(entry inboxEntry) sdui.TreeItem {
	return sdui.TreeItem{
		ID:       mirrorPrefix + gatePrefix + entry.ID,
		MirrorOf: gatePrefix + entry.ID,
		Label:    dockGateLabel(entry.Label),
		Icon:     pointIcon(entry.Point),
		Tone:     toneWarning,
		Second:   strings.Join(nonEmpty(landWord, entry.Words), " · "),
	}
}

func cardInboxItem(entry inboxEntry, now time.Time) sdui.TreeItem {
	item := sdui.TreeItem{
		ID:       mirrorPrefix + cardItemPrefix + entry.ID,
		MirrorOf: cardItemPrefix + entry.ID,
		Label:    entry.Label,
		Icon:     cardIcon,
		Tone:     toneWarning,
		Action:   true,
		Second:   entry.Words,
	}
	if entry.Talk != nil {
		item.Icon, item.Second = agentsapi.TalkIcon, entry.Talk.Words(entry.Words, now)
		if entry.Talk.Session != "" {
			item.ID, item.MirrorOf, item.Action, item.Open = entry.Talk.Session, "", false, openSessionPage
		}
	}
	return item
}

type inboxRoutes struct {
	app    *app
	store  *news.Store
	host   *pluginsdk.Host
	people *personNeeds
}

func (b inboxRoutes) screen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if r.Person == "" {
		return sdui.Screen{}, errUserAction
	}
	spaces, err := b.host.ListWorkspaces(ctx)
	if err != nil {
		return sdui.Screen{}, err
	}
	owner := notify.For("", r.Person)
	names := map[string]string{}
	for _, w := range spaces {
		if owner || b.people.sees(w.ID, r.Person) {
			names[w.ID] = w.Name
		}
	}
	rows := slices.DeleteFunc(b.store.Notices(r.Person), func(n news.Notice) bool { _, ok := names[n.Workspace]; return !ok })
	items := make([]sdui.Item, 0, len(rows))
	for _, n := range rows {
		item := sdui.Item{ID: n.ID, Label: cmp.Or(n.Title, n.Kind), Detail: n.Message, Caption: names[n.Workspace], Faint: n.Read}
		items = append(items, item)
	}
	list := sdui.List("notices", items, "")
	list.Props["notices"] = rows
	activity := map[string]workspaceActivity{}
	if owner {
		activity = b.app.workspaceActivities(func(rec record) string { return b.app.branchOf(ctx, rec) })
	}
	b.people.addTo(activity, r.Person, maps.Keys(names))
	for id := range activity {
		if _, ok := names[id]; !ok {
			delete(activity, id)
		}
	}
	list.Props["activity"] = activity
	list.On = map[string]sdui.Action{sdui.OnSelect: {Do: sdui.DoEvent, Action: "opened", Offline: sdui.OfflineRead}}
	return sdui.Screen{Tree: list, Meta: sdui.ScreenMeta{Title: "Inbox"}}, nil
}

func (b inboxRoutes) opened(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	if !personDevice(ev.IsPerson(), ev.By.Person, ev.By.Device) {
		return sdui.Result{}, errUserAction
	}
	var value struct {
		ID  string   `json:"id"`
		IDs []string `json:"ids"`
	}
	if len(ev.Value) > 0 {
		if err := decode(ev.Value, &value); err != nil {
			return sdui.Result{}, err
		}
	}
	if id := cmp.Or(value.ID, ev.Item); id != "" {
		value.IDs = append(value.IDs, id)
	}
	changed, err := b.store.Opened(ctx, ev.By.Person, value.IDs)
	if changed {
		err = b.host.Invalidate(ctx, "", routeInbox, nil)
	}
	return sdui.Result{}, err
}
