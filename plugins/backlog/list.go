package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

type rowInfo struct {
	owners map[string]owner
	at     places
}

// firstTask stands in place of an empty list. A reader is not asked to add a task.
func firstTask(at places) sdui.Node {
	empty := sdui.EmptyProps{Title: "No Tasks", Icon: "checklist", Center: true}
	if at.reads {
		return sdui.EmptyState("Nobody added a task yet.", empty)
	}
	first := sdui.EmptyState("Add a task here or in Clubmate; agents pick up Todo tasks.", empty)
	first.Children = []sdui.Node{onTap(sdui.WithVariant(sdui.Button("first", "New Task", "plus"), sdui.VariantPrimary), sdui.Push(routeNew, nil, "New Task"))}
	return first
}

func listView(tasks []Task, rows rowInfo, typed string) sdui.Node {
	query := strings.TrimSpace(typed)
	if len(tasks) == 0 {
		return sdui.VStack(whenPointer(sdui.Empty("No tasks yet")), whenTouch(firstTask(rows.at)))
	}
	find := sdui.Action{Do: sdui.DoReplace, Route: routeList, Params: map[string]any{paramSearch: sdui.X("field('" + searchNode + "')"), paramTag: sdui.X(pickedTag)}}
	top := append([]sdui.Node{sdui.WithOn(sdui.WithLive(sdui.TextField(searchNode, typed, "Search, or a #number")), sdui.OnChange, find)}, tagRow(tasks)...)
	number, isNumber := exactID(query)
	pinned := -1
	byStatus, found := map[string][]sdui.TreeItem{}, 0
	for i, t := range tasks {
		switch {
		case isNumber && t.ID == number:
			pinned = i
		case matches(t, query):
			if found++; found <= maxRows {
				byStatus[t.Status] = append(byStatus[t.Status], taskItem(t, rows))
			}
		}
	}
	var groups []sdui.TreeItem
	if pinned >= 0 {
		row := taskItem(tasks[pinned], rows)
		row.Detail += " · " + statusLabels[tasks[pinned].Status]
		row.TouchDetail += " · " + strings.Join(append([]string{statusLabels[tasks[pinned].Status]}, tasks[pinned].Tags...), " · ")
		groups = append(groups, sdui.TreeItem{ID: pinGroup, Label: fmt.Sprintf("Task #%d", number), HasChildren: true, Expanded: true, Fixed: true, Children: []sdui.TreeItem{row}})
	}
	if isNumber && pinned < 0 {
		last := slices.MaxFunc(tasks, func(a, b Task) int { return cmp.Compare(a.ID, b.ID) })
		top = append(top, sdui.MutedText(fmt.Sprintf("No task #%d · last is #%d", number, last.ID)))
	}
	for _, status := range groupOrder {
		if group := byStatus[status]; len(group) > 0 {
			groups = append(groups, sdui.TreeItem{ID: groupPrefix + status, Label: statusLabels[status], Detail: strconv.Itoa(len(group)), HasChildren: true, Expanded: query != "" || !closed(status), Children: group})
		}
	}
	if len(groups) == 0 && !isNumber {
		top = append(top, sdui.Empty("No tasks match"))
	}
	if len(groups) == 0 {
		return sdui.VStack(top...)
	}
	tree := sdui.WithRowMenu(sdui.Tree("tasks", groups, ""), rowEntries(rows.at)...)
	tree.Bind = map[string]sdui.Expr{"tag": pickedTag}
	body := []sdui.Node{sdui.WithOn(tree, sdui.OnSelect, sdui.Push(routeTask, map[string]any{paramID: sdui.X("item.id")}, sdui.X("item.label")))}
	if found > maxRows {
		body = append(body, sdui.MutedText(fmt.Sprintf("%d more tasks. The search finds them.", found-maxRows)))
	}
	return sdui.VStack(append(top, sdui.Scroll(sdui.VStack(body...)))...)
}

func taskItem(t Task, rows rowInfo) sdui.TreeItem {
	item := sdui.TreeItem{ID: strconv.Itoa(t.ID), Label: t.Title, Icon: statusIcons[t.Status], Lines: rowLines, MenuOff: menuOff(&t, rows.owners[t.ClaimedBy], rows.at), Activity: taskActivityID(t.ID), Tags: t.Tags, Seen: seenOf(&t, rowFields...)}
	if t.Status == statusInProgress {
		item.Tone, item.PhoneTone = "accent", true
	}
	number := fmt.Sprintf("#%d", t.ID)
	words, touch := []string{number}, []string{number}
	if word, mark := priorityWords(t.Priority); word != "" {
		words, touch = append(words, word), append([]string{mark}, touch...)
	}
	switch place := t.place(); {
	case place == nil && len(t.Tags) > 0:
		words = append(words, t.Tags[0])
	case place == nil:
	case place.NeedsYou:
		item.Badges = []sdui.HeaderBadge{{Text: place.Word, Tone: toneWarning, Help: placeHelp[place.Word] + ", and it asks you"}}
	default:
		words, touch = append(words, place.Word), append([]string{place.Word}, touch...)
		item.Help = t.Title + " · " + placeHelp[place.Word]
	}
	if line := rowLine(t, rows.owners); line != "" {
		touch = append(touch, line)
	}
	item.Detail, item.TouchDetail = strings.Join(words, " · "), strings.Join(touch, " · ")
	return item
}

func rowLine(t Task, owners map[string]owner) string {
	if t.Status != statusInProgress {
		line, _, _ := strings.Cut(strings.TrimSpace(t.Note), "\n")
		return line
	}
	if o := owners[t.ClaimedBy]; o.session {
		return o.agentLabel() + " · " + o.label
	}
	return labelOf(owners, t.ClaimedBy)
}

func tagRow(tasks []Task) []sdui.Node {
	counts := tagCounts(tasks)
	if len(counts) == 0 {
		return nil
	}
	open := 0
	for _, t := range tasks {
		if !closed(t.Status) {
			open++
		}
	}
	tags := slices.SortedFunc(maps.Keys(counts), func(a, b string) int { return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b)) })
	chip := func(tag string) sdui.Item {
		return sdui.Item{ID: tagPrefix + tag, Label: tag, Badge: strconv.Itoa(counts[tag])}
	}
	pick := func(value string) sdui.Action {
		return sdui.Action{Do: sdui.DoSet, State: stateTag, Value: sdui.X(value)}
	}
	first := sdui.Tabs(tagsNode, []sdui.Item{{ID: tagAll, Label: "All", Badge: strconv.Itoa(open)}, chip(tags[0])}, tagAll)
	first.Bind = map[string]sdui.Expr{"selected": sdui.Expr(fmt.Sprintf("contains(%s, %s) ? '%s' + %s : '%s'", stateTags, stateTag, tagPrefix, stateTag, tagAll))}
	row := []sdui.Node{sdui.WithOn(first, sdui.OnSelect, pick(fmt.Sprintf("item.id == '%s' ? '' : item.label", tagAll)))}
	rest := tags[1:]
	if len(rest) == 0 {
		return row
	}
	opts := []sdui.Option{{Value: "", Label: fmt.Sprintf("+%d", len(rest))}}
	for i, tag := range rest {
		opts = append(opts, sdui.Option{Value: tag, Label: fmt.Sprintf("%s %d", tag, counts[tag])})
		if i < maxTagChips {
			picked := sdui.Tabs(tagPrefix+tag, []sdui.Item{chip(tag)}, tagPrefix+tag)
			row = append(row, showIf(picked, fmt.Sprintf("%s == '%s'", stateTag, tag)))
		}
	}
	return []sdui.Node{sdui.HStack(append(row, sdui.WithOn(sdui.Select(tagMenu, opts, ""), sdui.OnChange, pick("field('"+tagMenu+"')")))...)}
}
