package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/news"
	"clubmate/plugins/internal/agentsapi"
)

type awayMove struct {
	pick  string
	fold  string
	open  bool
	reply any
	act   *agentsapi.AwayAct
	stuck string
	other string
	row   *news.Item
}

func waitingEntries(infos []sessionInfo) []inboxEntry {
	var out []inboxEntry
	for _, info := range infos {
		if info.InboxKey == "" || info.inbox.Open {
			continue
		}
		entry := info.inbox
		entry.Label = cmp.Or(entry.Label, texts.FirstLine(info.Title), newSessionLabel)
		out = append(out, entry)
	}
	slices.SortFunc(out, func(x, y inboxEntry) int { return strings.Compare(x.Key, y.Key) })
	return out
}

func awayOthers(store *newsWire, names map[string]string, workspace string) []awayOther {
	var out []awayOther
	for id, name := range names {
		if id == workspace {
			continue
		}
		if words := store.View(id).Own.Words(); words != "" {
			out = append(out, awayOther{Workspace: id, Name: name, Words: words})
		}
	}
	slices.SortFunc(out, func(x, y awayOther) int {
		return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(x.Workspace, y.Workspace))
	})
	return out
}

func awayEntryOf(view *news.View) *awayEntry {
	if view.Away.Empty() {
		return nil
	}
	return &awayEntry{Words: view.Away.Words(), Broken: len(view.Away.Broken) > 0}
}

func phoneAwayEntries(store *newsWire, names map[string]string, home string) map[string]*awayEntry {
	out := map[string]*awayEntry{}
	own := false
	for id := range names {
		view := store.View(id)
		if view.Own.Empty() {
			continue
		}
		own = true
		out[id] = awayEntryOf(view)
	}
	if own || home == "" {
		return out
	}
	if entry := awayEntryOf(store.View(home)); entry != nil {
		out[home] = entry
	}
	return out
}

func (p awayPage) foldKey(id string) string {
	if _, ok := p.item(id); ok {
		return foldRow + id
	}
	return id
}

func (p awayPage) selects(items []sdui.TreeItem, id string) (awayMove, error) {
	if id == awayQuietID {
		return awayMove{}, nil
	}
	if strings.HasPrefix(id, awayActID) {
		return p.acts(id)
	}
	if row, ok := strings.CutPrefix(id, awayOpenID); ok {
		return p.opensRow(row)
	}
	item, ok := treeItem(items, id)
	if !ok {
		return awayMove{}, errAwayGone
	}
	if !p.hasBar() || item.HasChildren || p.picked(items) == id {
		return p.goes(items, id)
	}
	return awayMove{pick: id}, nil
}

func (p awayPage) goes(items []sdui.TreeItem, id string) (awayMove, error) {
	item, ok := treeItem(items, id)
	if !ok {
		return awayMove{}, errAwayGone
	}
	if item.HasChildren {
		return awayMove{pick: id, fold: p.foldKey(id), open: !item.Expanded}, nil
	}
	if other, ok := strings.CutPrefix(id, awayOtherID); ok {
		if p.Phone {
			return awayMove{pick: id, reply: phoneOpens(phoneTarget{Section: awaySection, Workspace: other})}, nil
		}
		return awayMove{pick: id, other: other}, nil
	}
	if id == awayStuckID {
		to := cmp.Or(p.View.StuckPage, stuckPage)
		if p.Phone {
			return awayMove{pick: id, reply: phoneOpens(phoneTarget{Section: factorySection, Page: to})}, nil
		}
		return awayMove{pick: id, stuck: to}, nil
	}
	m, err := p.opensRow(id)
	m.pick = id
	return m, err
}

func (p awayPage) presses(items []sdui.TreeItem, combo string) (awayMove, error) {
	stops := awayStops(items)
	if len(stops) == 0 {
		return awayMove{}, nil
	}
	pick := p.picked(items)
	at := slices.Index(stops, pick)
	switch combo {
	case "up", "k":
		return awayMove{pick: stops[max(at-1, 0)]}, nil
	case "down", "j":
		return awayMove{pick: stops[min(at+1, len(stops)-1)]}, nil
	case "return":
		if at >= 0 {
			return p.goes(items, pick)
		}
	case "right", "left":
		item, ok := treeItem(items, pick)
		if !ok {
			break
		}
		if open := combo == "right"; item.HasChildren && item.Expanded != open {
			return awayMove{fold: p.foldKey(pick), open: open}, nil
		}
		if up := awayParent(items, pick); combo == "left" && slices.Contains(stops, up) {
			return awayMove{pick: up}, nil
		}
	}
	return awayMove{}, nil
}

func (p awayPage) acts(node string) (awayMove, error) {
	act, rev, row, ok := parseAwayAct(node)
	if !ok {
		return awayMove{}, fmt.Errorf("%w: %s", errUnknownAction, node)
	}
	it, ok := p.item(row)
	if !ok || it.Rev != rev || !slices.ContainsFunc(it.Acts, func(a agentsapi.NewsAct) bool { return a.ID == act }) {
		return awayMove{}, errAwayGone
	}
	return awayMove{act: &agentsapi.AwayAct{Card: it.Open.Ref, Act: act, Rev: rev}}, nil
}

func (p awayPage) opensRow(id string) (awayMove, error) {
	it, ok := p.item(id)
	if !ok {
		return awayMove{}, errAwayGone
	}
	if p.Phone {
		return awayMove{reply: phoneRow(it)}, nil
	}
	return awayMove{row: &it}, nil
}

func (p awayPage) item(id string) (news.Item, bool) {
	all := p.View.Items()
	i := slices.IndexFunc(all, func(it news.Item) bool { return it.ID == id })
	if i < 0 {
		return news.Item{}, false
	}
	return all[i], true
}

func phoneRow(it news.Item) any {
	switch it.Open.Kind {
	case news.OpenCard:
		return phoneOpens(phoneTarget{Section: factorySection, Page: "card:" + it.Open.Ref})
	case news.OpenRun:
		return phoneOpens(phoneTarget{Run: it.Open.Ref})
	case news.OpenCron:
		return phoneOpens(phoneTarget{Section: cronSection, Page: it.Open.Ref})
	}
	if it.Open.Ref == "" {
		return nil
	}
	return phoneOpens(phoneTarget{Session: it.Open.Ref, Workspace: it.Open.Workspace})
}
