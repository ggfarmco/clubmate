package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	actionPickRole   = "pickRole"
	actionLessonBack = "bringBack"

	rowLesson   = "lesson/"
	rowMoreOf   = "more/"
	rowFold     = "fold/"
	ownPick     = "agent/"
	firstRows   = 5
	nextRows    = 25
	shortLesson = 60
	lessonBack  = "/back/"
	textNoRows  = "The cleanup changed no lesson of these agents."
	textNoPlan  = "This cleanup changed no lesson."
	tidyKeyHint = "j/k next or previous lesson · ↩ open or fold · B bring the lesson back · Esc back · ⌘N new card or idea"

	dayTidyKeyLine = "j k lesson · ↩ open · B bring back · Esc back"
)

var (
	dayTidyKeys = []string{"j", "k", "down", "up", "return", "b", "esc", "cmd+[", "cmd+n"}

	foldedGroups = []string{dayretro.GroupChanged, dayretro.GroupKept}

	errNoLesson = errors.New("this lesson cannot be brought back")
)

type tidyPick struct {
	id     string
	title  string
	agents []string
}

type tidyScene struct {
	dayScene
	picks []tidyPick
	pick  tidyPick
	names []string
	notes map[string][]Note
	rows  []dayretro.TidyRow
}

func tidyPage(day, role string) string {
	page := kindDayTidy + ":" + day
	if role != "" {
		page += "?" + url.Values{roleParam: {role}}.Encode()
	}
	return page
}

func (s dayScene) tidyPicks(ctx context.Context) []tidyPick {
	if s.day.Tidy == nil {
		return nil
	}
	left := maps.Clone(s.day.Tidy.Sizes)
	team := s.dayTeam(ctx, s.ws)
	var out []tidyPick
	for _, b := range s.store.boards(s.ws) {
		for _, r := range b.Roles {
			agents := slices.DeleteFunc(slices.Clone(team[r.ID]), func(ag string) bool { _, ok := s.day.Tidy.Sizes[ag]; return !ok })
			if len(agents) == 0 || slices.ContainsFunc(out, func(p tidyPick) bool { return p.id == r.ID }) {
				continue
			}
			for _, ag := range agents {
				delete(left, ag)
			}
			out = append(out, tidyPick{id: r.ID, title: r.Title, agents: agents})
		}
	}
	for _, ag := range slices.Sorted(maps.Keys(left)) {
		out = append(out, tidyPick{id: ownPick + ag, title: s.agentName(s.ws, ag), agents: []string{ag}})
	}
	return out
}

func (s dayScene) pickOf(ctx context.Context, agent string) string {
	for _, p := range s.tidyPicks(ctx) {
		if slices.Contains(p.agents, agent) {
			return p.id
		}
	}
	return ""
}

func (a *app) tidyScene(ctx context.Context, ws, id, ref string, mac bool) (tidyScene, bool, error) {
	day, ok := a.dayScene(ws, id, ref, mac)
	s := tidyScene{dayScene: day}
	if !ok {
		return s, false, nil
	}
	s.picks = s.tidyPicks(ctx)
	if len(s.picks) == 0 {
		return s, true, nil
	}
	_, q := pageQuery(ref)
	s.pick = s.picks[max(slices.IndexFunc(s.picks, func(p tidyPick) bool { return p.id == q.Get(roleParam) }), 0)]
	slices.SortFunc(s.pick.agents, func(x, y string) int { return cmp.Compare(a.agentName(ws, x), a.agentName(ws, y)) })
	s.names = a.agentNames(ws, s.pick.agents)
	s.notes = s.tidyNotes()
	var err error
	s.rows, err = s.tidyRows(ctx, s.pick.agents, s.notes)
	return s, true, err
}

func (s dayScene) tidyNotes() map[string][]Note {
	out := map[string][]Note{}
	for agent := range s.day.Tidy.Sizes {
		if ag, ok := s.store.agent(s.ws, agent); ok {
			out[agent], _ = s.profileNotes(ag)
		}
	}
	return out
}

func (s dayScene) tidyRows(ctx context.Context, agents []string, notes map[string][]Note) ([]dayretro.TidyRow, error) {
	plan, err := s.readPlan(ctx, s.ws, s.day)
	if err != nil || s.day.Dropped {
		return nil, err
	}
	return dayretro.TidyRows(agents, *s.day.Tidy, plan.items, plan.images, notes, dayEnd(s.day)), nil
}

func (a *app) dayTidyView(ctx context.Context, ws, id, ref string, mac bool) sdui.Node {
	s, ok, err := a.tidyScene(ctx, ws, id, ref, mac)
	if !ok {
		return sdui.Empty(textGone)
	}
	logUI("read the cleanup of "+s.day.ID, err)
	page := func(body ...sdui.Node) sdui.Node {
		return pageKeys(id, dayTidyKeys, tidyKeyHint, sdui.VStack(dayHeader(nameDayTidy, "", joinRow(strings.Join(s.names, ", "), dayName(s.day))), s.reading(sectionGap, body)))
	}
	if len(s.picks) == 0 {
		return page(sdui.MutedText(textNoPlan))
	}
	sizes := make([]dayretro.Size, 0, len(s.pick.agents))
	for _, ag := range s.pick.agents {
		sizes = append(sizes, s.day.Tidy.Sizes[ag])
	}
	var top []sdui.Node
	if len(s.picks) > 1 {
		options := make([]sdui.Option, 0, len(s.picks))
		for _, p := range s.picks {
			options = append(options, sdui.Option{Value: p.id, Label: p.title})
		}
		top = append(top, sdui.HStack(sdui.WithAction(sdui.Select(id+"/role", options, s.pick.id), actionPickRole)))
	}
	top = append(top, sdui.Text(hadLine(s.names, sizes, dayretro.SameLessons(s.pick.agents, s.notes, dayEnd(s.day)))))
	if at := s.day.Tidy.Undone; at != nil {
		top = append(top, sdui.MutedText("You undid this cleanup "+dayTime(*at, s.now)+"."))
	}
	switch {
	case err != nil:
		top = append(top, sdui.MutedText(textDayLost))
	case s.day.Dropped:
		top = append(top, sdui.MutedText(textTidyGone))
	case len(s.rows) == 0:
		top = append(top, sdui.MutedText(textNoRows))
	}
	body := []sdui.Node{section(top...)}
	for _, group := range dayretro.TidyGroups {
		if rows := s.group(group); len(rows) > 0 {
			body = append(body, s.groupNode(group, rows))
		}
	}
	return page(body...)
}

func (s tidyScene) group(group string) []dayretro.TidyRow {
	return slices.DeleteFunc(slices.Clone(s.rows), func(r dayretro.TidyRow) bool { return r.Group != group })
}

func (s tidyScene) shown(group string, rows []dayretro.TidyRow) []dayretro.TidyRow {
	if slices.Contains(foldedGroups, group) && !s.draft.Folds[group] {
		return nil
	}
	return rows[:min(firstRows+s.draft.More[group], len(rows))]
}

func (s tidyScene) groupNode(group string, rows []dayretro.TidyRow) sdui.Node {
	shown := s.shown(group, rows)
	var list []foldRow
	var nodes []sdui.Node
	if slices.Contains(foldedGroups, group) {
		icon := iconFold
		if s.draft.Folds[group] {
			icon = iconUnfold
		}
		nodes = append(nodes, s.dayScene.rows(s.id+"/"+group, []sdui.Item{{ID: rowFold + group, Label: tidyTitles[group], Detail: strconv.Itoa(len(rows)), Icon: icon}}))
		if len(shown) == 0 {
			return nodes[0]
		}
	} else {
		nodes = append(nodes, headingNote(tidyTitles[group], strconv.Itoa(len(rows))))
	}
	for _, r := range shown {
		list = append(list, s.lessonRow(r))
	}
	if left := len(rows) - len(shown); left > 0 {
		label := "Show " + strconv.Itoa(left) + " more"
		if left > nextRows {
			label = fmt.Sprintf("Show %d more · %d left", nextRows, left)
		}
		list = append(list, foldRow{item: sdui.Item{ID: rowMoreOf + group, Label: label, Icon: iconFold}})
	}
	return section(append(nodes, s.foldRows(s.id+"/rows/"+group, list)...)...)
}

func (s tidyScene) holders(r dayretro.TidyRow) []string {
	return slices.Sorted(maps.Keys(r.Notes))
}

func (s tidyScene) canBring(r dayretro.TidyRow) bool {
	return s.day.Tidy.Stands() && !s.day.Dropped && r.Group != dayretro.GroupKept && !r.Added && r.Back.IsZero()
}

func (s tidyScene) lessonRow(r dayretro.TidyRow) foldRow {
	names := s.agentNames(s.ws, s.holders(r))
	caption := []string{strings.Join(names, ", "), givenWords(s.agentNames(s.ws, r.Given), r.Added)}
	switch {
	case !r.Back.IsZero():
		caption = append(caption, "Brought back "+dayTime(r.Back, s.now), "later cleanups leave it alone")
	default:
		if r.Group == dayretro.GroupMoved && r.To != "" {
			caption = append(caption, "To "+s.roleName(s.ws, r.To))
		}
		caption = append(caption, plainWords(r.Why), plainWords(r.Proof))
	}
	row := foldRow{item: sdui.Item{ID: rowLesson + r.Key, Label: texts.OneLine(r.Text, dayRowChars), Icon: tidyIcons[r.Group], Caption: joinRow(caption...)}}
	if s.draft.Open != r.Key {
		return row
	}
	if utf8.RuneCountInString(r.Text) > shortLesson {
		row.detail = []sdui.Node{sdui.Markdown(prose(r.Text))}
	}
	if r.Now != "" {
		row.detail = append(row.detail, titled("Now in this lesson", sdui.Markdown(prose(r.Now))))
	}
	if s.canBring(r) {
		button := sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+lessonBack+r.Key, forAll("Bring back", " to "+names[0], len(names)), ""), actionLessonBack), sdui.VariantGhost)
		if s.mac {
			button = sdui.WithHint(button, "b")
		}
		nodes := []sdui.Node{sdui.HStack(button)}
		if line := noRoomLine(s.agentNames(s.ws, s.full(r))); line != "" {
			nodes = append(nodes, sdui.MutedText(line))
		}
		row.detail = append(row.detail, sdui.WithGap(sdui.VStack(nodes...), 2))
	}
	return row
}

func (s tidyScene) full(r dayretro.TidyRow) []string {
	return slices.DeleteFunc(s.holders(r), func(agent string) bool {
		rest := slices.DeleteFunc(slices.Clone(s.notes[agent]), func(n Note) bool { return n.ID == r.Notes[agent] })
		return !dayretro.HasNoRoom(rest, r.Text, s.now)
	})
}

func (s tidyScene) stops() []string {
	var out []string
	for _, group := range dayretro.TidyGroups {
		rows := s.group(group)
		if len(rows) == 0 {
			continue
		}
		folds := slices.Contains(foldedGroups, group)
		if folds {
			out = append(out, rowFold+group)
		}
		shown := s.shown(group, rows)
		for _, r := range shown {
			out = append(out, rowLesson+r.Key)
		}
		if len(shown) < len(rows) && (!folds || s.draft.Folds[group]) {
			out = append(out, rowMoreOf+group)
		}
	}
	return out
}

func (a *app) dayTidyAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	s, ok, err := a.tidyScene(ctx, ws, id, ref, mac)
	if !ok {
		return nil, dayretro.ErrNoDay
	}
	if err != nil {
		logUI("read the cleanup of "+s.day.ID, err)
	}
	switch ev.Action {
	case actionPickRole:
		role, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.turnTo(ctx, ws, tidyPage(s.day.ID, role), mac)
	case actionDayRow:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(s.stops(), row) {
			return nil, fmt.Errorf("invalid_params: the page has no row %q", texts.OneLine(row, dayRowChars))
		}
		if mac {
			a.moveCursor(ws, id, func(string) string { return row })
		}
		s.open(row)
		a.keepKeys(ctx, ws, id, mac)
		return nil, nil
	case actionLessonBack:
		_, key, _ := strings.Cut(ev.NodeID, lessonBack)
		return a.bringBack(ctx, ev, s, key)
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.dayTidyKey(ctx, ev, s, combo)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (s tidyScene) open(row string) {
	kind, ref, _ := strings.Cut(row, "/")
	s.edit(func(d *dayDraft) {
		switch kind + "/" {
		case rowFold:
			d.toggle(ref)
		case rowMoreOf:
			more := maps.Clone(d.More)
			if more == nil {
				more = map[string]int{}
			}
			more[ref] += nextRows
			d.More = more
		case rowLesson:
			if d.Open == ref {
				ref = ""
			}
			d.Open = ref
		}
	})
}

func (a *app) bringBack(ctx context.Context, ev pluginsdk.UIEvent, s tidyScene, key string) (any, error) {
	i := slices.IndexFunc(s.rows, func(r dayretro.TidyRow) bool { return r.Key == key })
	if i < 0 || !s.canBring(s.rows[i]) {
		return nil, errNoLesson
	}
	out, err := a.run(ctx, ev, cmdid.FactoryTidyUndo, tidyUndoArgs{Day: s.day.ID, Notes: slices.Sorted(maps.Values(s.rows[i].Notes))})
	if reply, ok := out.(tidyUndoReply); err == nil && ok {
		err = stillGone(reply.Kept)
	}
	return out, err
}

func (a *app) dayTidyKey(ctx context.Context, ev pluginsdk.UIEvent, s tidyScene, combo string) (any, error) {
	if down, ok := stepsDown(combo); ok {
		a.moveCursor(s.ws, s.id, func(at string) string { return nextStop(s.stops(), at, down) })
		return nil, nil
	}
	switch combo {
	case "return":
		if slices.Contains(s.stops(), s.at) {
			s.open(s.at)
		}
	case "b":
		key, ok := strings.CutPrefix(s.at, rowLesson)
		if ok && slices.ContainsFunc(s.rows, func(r dayretro.TidyRow) bool { return r.Key == key && s.canBring(r) }) {
			return a.bringBack(ctx, ev, s, key)
		}
	case "esc", "cmd+[":
		if s.mac {
			return a.goBack(ctx, s.ws, s.id)
		}
	case "cmd+n":
		return a.show(ctx, s.ws, pageIdea, s.mac)
	}
	return nil, nil
}
