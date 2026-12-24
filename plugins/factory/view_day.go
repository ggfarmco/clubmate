package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	nameDay     = "Daily retro"
	nameDayTalk = "Discussion"
	nameDayTidy = "Memory cleanup"
	iconDay     = "arrow.triangle.2.circlepath"
	iconFold    = "chevron.right"
	iconUnfold  = "chevron.down"

	textDayLost = "A part of this day could not be read. Open the page again."
	textNoDay   = "No daily retro yet"

	actionDayPick = "dayPick"
	actionDayRow  = "dayRow"
	actionDayTalk = "dayTalk"
	actionDayTidy = "dayTidy"
	actionDayUndo = "dayUndo"
	actionDayRun  = "dayRun"
	actionSort    = "sort"
	actionSelect  = "select"

	rowTopic  = "topic/"
	rowCard   = "card/"
	rowAgent  = "agent/"
	rowSeat   = "seat/"
	rowMore   = "more"
	rowStages = "stages"
	rowSeats  = "seats"

	columnAgent  = "agent"
	columnBefore = "before"
	columnNow    = "now"

	problemParam = "problem"
	agentParam   = "agent"
	roleParam    = "role"

	phoneForm    = "phone/"
	shownAgents  = 5
	dayRowChars  = 160
	mostDays     = 60
	keptDays     = 4
	dayDetailGap = 10

	dayKeyHints = "j/k row · ↩ open or fold · T discussion · [ older day · ] newer day · U undo the cleanup · R run the cleanup · ⌘N new card or idea"
)

var dayKeys = []string{"j", "k", "down", "up", "return", "t", "r", "[", "]", "cmd+n"}

type dayDraft struct {
	Open   string
	More   map[string]int
	Folds  map[string]bool
	Column string
	Desc   bool
}

type dayTalk struct {
	alone   map[string]councils.Answer
	rounds  [][]councils.Say
	signals map[string]dayretro.Signal
}

type dayPlan struct {
	items  []dayretro.TidyItem
	images map[string][]dayretro.Image
}

type foldRow struct {
	item   sdui.Item
	detail []sdui.Node
}

type dayScene struct {
	*app
	ws    string
	id    string
	form  string
	mac   bool
	now   time.Time
	all   []dayretro.Day
	day   dayretro.Day
	talk  dayTalk
	draft dayDraft
	at    string
}

func (a *app) dayChanged(ws string, _ dayretro.Day) {
	a.touch(ws, "", "")
}

func (a *app) dayOf(ws, day string) (dayretro.Day, bool) {
	if day != "" {
		return a.days.Day(ws, day)
	}
	all := a.days.Days(ws)
	if len(all) == 0 {
		return dayretro.Day{}, false
	}
	return all[0], true
}

func (a *app) dayRow(ws string) (sdui.Item, bool) {
	news := dayNews(a.days.Days(ws))
	return sdui.Item{ID: kindDay, Label: nameDay, Detail: news, Icon: iconDay, Activity: pageActivity(kindDay)}, news != ""
}

func (a *app) dayScene(ws, id, ref string, mac bool) (dayScene, bool) {
	base, _ := pageQuery(ref)
	d, ok := a.dayOf(ws, base)
	s := dayScene{app: a, ws: ws, id: id, form: id, mac: mac, now: a.now(), day: d}
	if mac {
		s.at = a.cursor(ws, id)
	} else {
		s.form = phoneForm + id
	}
	s.draft = a.form(ws, s.form).Day
	if ok {
		s.all = a.days.Days(ws)
	}
	return s, ok
}

func (s dayScene) edit(edit func(*dayDraft)) {
	s.editForm(s.ws, s.form, func(f *pageForm) {
		f.Kind = kindDay
		edit(&f.Day)
	})
}

func readDay[T any](a *app, ws, day string, still bool, in func(*pagesUI) map[string]T, read func() (T, error)) (T, error) {
	a.ui.mu.Lock()
	kept, ok := in(a.ui.pages(ws))[day]
	a.ui.mu.Unlock()
	if ok {
		return kept, nil
	}
	out, err := read()
	if err != nil || !still {
		return out, err
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	known := in(a.ui.pages(ws))
	if len(known) >= keptDays {
		clear(known)
	}
	known[day] = out
	return out, nil
}

func (a *app) readTalk(ctx context.Context, ws string, d dayretro.Day) (dayTalk, error) {
	if d.Council == nil || d.Dropped {
		return dayTalk{}, nil
	}
	return readDay(a, ws, d.ID, talkOver(d), func(p *pagesUI) map[string]dayTalk { return p.talks }, func() (dayTalk, error) {
		out := dayTalk{signals: map[string]dayretro.Signal{}}
		for round := range d.Round() + 1 {
			said, err := councils.NewTexts(a.store.h).Round(ctx, ws, *d.Council, round)
			if err != nil {
				return dayTalk{}, err
			}
			if round == 0 {
				out.alone = said
				continue
			}
			out.rounds = append(out.rounds, d.Council.SaysOf(said, round))
		}
		if !talkOver(d) {
			return out, nil
		}
		cards, err := a.cardDays(ctx, ws, d.Cards)
		for _, c := range cards {
			for _, s := range dayretro.Signals(c) {
				out.signals[s.ID] = s
			}
		}
		return out, err
	})
}

func (a *app) readPlan(ctx context.Context, ws string, d dayretro.Day) (dayPlan, error) {
	if d.Tidy == nil || d.Tidy.State != dayretro.TidyApplied || d.Dropped {
		return dayPlan{}, nil
	}
	return readDay(a, ws, d.ID, !d.Open(), func(p *pagesUI) map[string]dayPlan { return p.plans }, func() (dayPlan, error) {
		items, err := a.days.Plan(ctx, ws, d.ID, d.Tidy.Parts)
		out := dayPlan{items: items, images: map[string][]dayretro.Image{}}
		for agent := range d.Tidy.Sizes {
			if err == nil {
				out.images[agent], err = a.days.Images(ctx, ws, d.ID, agent)
			}
		}
		return out, err
	})
}

func (t dayTalk) says(topic string) []councils.Say {
	var out []councils.Say
	for _, says := range t.rounds {
		round := slices.DeleteFunc(slices.Clone(says), func(say councils.Say) bool { return say.Topic != topic })
		slices.SortStableFunc(round, func(x, y councils.Say) int { return cmp.Or(x.At.Compare(y.At), cmp.Compare(x.Seat, y.Seat)) })
		out = append(out, round...)
	}
	return out
}

func (t dayTalk) named() int {
	n := 0
	for _, answer := range t.alone {
		n += len(answer.Points)
	}
	return n
}

func (a *app) agentName(ws, agent string) string {
	return a.whoName(ws, agentAddress(agent))
}

func (a *app) agentNames(ws string, agents []string) []string {
	out := make([]string, 0, len(agents))
	for _, agent := range agents {
		out = append(out, a.agentName(ws, agent))
	}
	slices.Sort(out)
	return out
}

func (a *app) roleName(ws, role string) string {
	for _, b := range a.store.boards(ws) {
		if r, ok := roleOf(b, role); ok {
			return cmp.Or(r.Title, role)
		}
	}
	return role
}

func dayHeader(title, icon, meta string) sdui.Node {
	return sdui.WithInline(sdui.Header(title, sdui.HeaderProps{Icon: icon, Meta: meta, Large: true}))
}

func dayBody(nodes ...sdui.Node) sdui.Node {
	return sdui.WithInset(sdui.WithGap(sdui.VStack(nodes...), sectionGap), sdui.InsetPage)
}

func (s dayScene) reading(gap int, body []sdui.Node) sdui.Node {
	main := sdui.WithGap(sdui.VStack(body...), gap)
	if s.mac {
		main = sdui.VStack(sdui.WithInset(main, sdui.InsetReading))
	}
	return sdui.Scroll(sdui.WithInset(main, sdui.InsetPage))
}

func (a *app) dayView(ctx context.Context, ws, id, ref string, mac bool) sdui.Node {
	s, ok := a.dayScene(ws, id, ref, mac)
	if !ok {
		return pageKeys(id, dayKeys, dayKeyHints, sdui.VStack(dayHeader(nameDay, iconDay, ""), sdui.Empty(textNoDay)))
	}
	var err error
	if s.talk, err = a.readTalk(ctx, ws, s.day); err != nil {
		logUI("read the discussion of "+s.day.ID, err)
	}
	lost := err != nil
	header := dayHeader(nameDay, iconDay, "")
	if mac {
		header = dayHeader(nameDay, iconDay, joinRow(s.cardsWord(), s.seatsWord(), dayClock(s.day)))
	}
	body := []sdui.Node{s.top()}
	if lost {
		body = append(body, sdui.MutedText(textDayLost))
	}
	if talkOver(s.day) {
		body = append(body, s.topics()...)
	}
	if n, ok := s.tidy(ctx); ok {
		body = append(body, n)
	}
	side := []sdui.Node{s.stages()}
	if n, ok := s.seats(); ok {
		side = append(side, n)
	}
	if !mac {
		body = append(body, s.folds(side)...)
		return pageKeys(id, dayKeys, dayKeyHints, sdui.VStack(header, s.reading(sectionGap, body)))
	}
	body = append(body, sdui.AsideFold(id+"/side", s.foldTitle(), s.totalTime(), s.cost()))
	return pageKeys(id, dayKeys, dayKeyHints, sdui.VStack(header, sdui.WithAsideColumn(sdui.Split("horizontal", s.reading(sectionGap, body), sdui.Scroll(dayBody(side...))))))
}

func (s dayScene) cardsWord() string {
	if len(s.day.Cards) == 0 {
		return "only the cleanup"
	}
	return countNoun(len(s.day.Cards), "card")
}

func (s dayScene) seatsWord() string {
	if n := len(daySeats(s.day)); n > 0 {
		return countNoun(n, "agent")
	}
	return ""
}

func (s dayScene) top() sdui.Node {
	first := s.all[len(s.all)-1].ID == s.day.ID
	var lines []sdui.Node
	if s.day.Open() {
		now := stageNow(s.day, s.talk.named(), s.now)
		icon := sdui.WithTone(sdui.Icon("play.circle"), sdui.ToneAccent)
		if now.Wait {
			icon = sdui.Icon("clock")
		}
		row := []sdui.Node{icon, sdui.StrongText(now.Name)}
		if now.Tail != "" {
			row = append(row, sdui.MutedText(now.Tail))
		}
		lines = append(lines, sdui.WithWrap(spaced(row...)))
	}
	if !s.day.Open() || talkOver(s.day) && len(s.day.Cards) > 0 {
		lines = append(lines, sdui.Text(resultLine(s.day, first)))
	}
	if line := seenLine(s.day.Tidy); line != "" {
		lines = append(lines, sdui.Text(line))
	}
	facts := missingLines(s.day, s.now)
	if !s.mac {
		facts = append([]string{joinRow(s.cardsWord(), dayClock(s.day)) + "."}, facts...)
	}
	if s.day.Unmerged() {
		facts = append(facts, "The problems were not joined into one list, so each stands as its agent wrote it.")
	}
	for _, line := range facts {
		lines = append(lines, sdui.MutedText(line))
	}
	if s.day.Open() && !talkOver(s.day) {
		lines = append(lines, sdui.MutedText(textTalkLater))
	}
	said := sdui.WithGap(sdui.VStack(lines...), headingGap)
	if !s.mac {
		return sdui.WithGap(sdui.VStack(sdui.HStack(s.pickDay()), said), dayDetailGap)
	}
	return sdui.WithAlign(spaced(said, sdui.Spacer(), s.pickDay()), "top")
}

func (s dayScene) pickDay() sdui.Node {
	options := make([]sdui.Option, 0, min(len(s.all), mostDays))
	labels := map[string]int{}
	for _, d := range s.all {
		labels[dayLabel(d.At, s.now)]++
	}
	for i, d := range s.all {
		if i >= mostDays && d.ID != s.day.ID {
			continue
		}
		label := dayLabel(d.At, s.now)
		if labels[label] > 1 {
			label += keySeparator + d.At.In(time.Local).Format(clockLayout)
		}
		options = append(options, sdui.Option{Value: d.ID, Label: label})
	}
	return sdui.WithAction(sdui.Select(s.id+"/day", options, s.day.ID), actionDayPick)
}

func (s dayScene) rows(id string, items []sdui.Item) sdui.Node {
	list := sdui.WithAction(sdui.List(id, items, ""), actionDayRow)
	if !s.mac {
		return list
	}
	if slices.ContainsFunc(items, func(it sdui.Item) bool { return it.ID == s.at }) {
		list = list.WithFocus(s.at)
	}
	return list.WithKeyCursor()
}

func (s dayScene) topics() []sdui.Node {
	agreed, split, listed := topicGroups(s.day)
	var out []sdui.Node
	if len(agreed) > 0 {
		out = append(out, section(append([]sdui.Node{headingNote("Agreed", strconv.Itoa(len(agreed)))}, s.topicRows("agreed", agreed)...)...))
	}
	if len(split) > 0 {
		out = append(out, section(append([]sdui.Node{headingNote("Not agreed", strconv.Itoa(len(split))+" · nobody got a lesson")}, s.topicRows("split", split)...)...))
	}
	if len(listed) > 0 {
		items := make([]sdui.Item, 0, len(listed))
		for _, t := range listed {
			items = append(items, sdui.Item{ID: rowTopic + t.ID, Label: t.Title, Detail: s.cardTags(t.Cards)})
		}
		note := fmt.Sprintf("%d · the limit is %d a night, most cards first", len(listed), dayretro.MostDiscussed)
		out = append(out, section(headingNote("Not discussed", note), s.rows(s.id+"/listed", items)))
	}
	return out
}

func (s dayScene) topicRows(name string, topics []dayretro.Topic) []sdui.Node {
	rows := make([]foldRow, 0, len(topics))
	for _, t := range topics {
		talk := talkTopic(s.day, t.ID)
		row := foldRow{item: sdui.Item{ID: rowTopic + t.ID, Label: t.Title, Icon: "arrow.triangle.branch", Strong: true}}
		if talk.State != councils.TopicAgreed {
			row.detail = s.splitDetail(t, talk)
			rows = append(rows, row)
			continue
		}
		chosen, _ := proposalOf(talk, talk.Chosen)
		row.item.Icon, row.item.Detail = "checkmark", s.lessonWords(chosen.Acts)
		if s.mac && row.item.Detail != "" {
			row.item.Detail = "· " + row.item.Detail
		}
		row.item.Excerpt = texts.OneLine(chosen.Text, dayRowChars)
		if s.draft.Open == t.ID {
			row.item.Excerpt, row.detail = "", s.agreedDetail(t, talk)
		}
		rows = append(rows, row)
	}
	return s.foldRows(s.id+"/"+name, rows)
}

func (s dayScene) foldRows(id string, rows []foldRow) []sdui.Node {
	var out []sdui.Node
	var items []sdui.Item
	flush := func() {
		if len(items) > 0 {
			out = append(out, s.rows(id+"/"+strconv.Itoa(len(out)), items))
			items = nil
		}
	}
	for _, r := range rows {
		items = append(items, r.item)
		if len(r.detail) > 0 {
			flush()
			out = append(out, sdui.WithInset(sdui.WithGap(sdui.VStack(r.detail...), dayDetailGap), sdui.InsetIcon))
		}
	}
	flush()
	return out
}

func (s dayScene) lessonWords(acts []councils.Act) string {
	var titles []string
	idea := false
	for _, act := range acts {
		if act.Role == dayretro.RoleBacklog {
			idea = true
			continue
		}
		if title := s.roleName(s.ws, act.Role); !slices.Contains(titles, title) {
			titles = append(titles, title)
		}
	}
	return lessonFor(titles, idea)
}

func (s dayScene) factWords(fact string) string {
	if fact == "" {
		return ""
	}
	if signal, ok := s.talk.signals[fact]; ok {
		return joinWith(", ", s.cardTags([]string{signal.Card}), signalWords[signal.Kind], signal.At.In(time.Local).Format(clockLayout))
	}
	for seat, answer := range s.talk.alone {
		if slices.ContainsFunc(answer.Points, func(p councils.Point) bool { return p.ID == fact }) {
			return "named by " + seatName(s.day, seat)
		}
	}
	return "#" + fact
}

func (s dayScene) cardTags(cards []string) string {
	var out []string
	for _, id := range cards {
		if c, ok := s.store.card(s.ws, id); ok {
			out = append(out, "#"+cardNo(c))
		}
	}
	return strings.Join(out, " ")
}

func titled(title string, nodes ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.VStack(append([]sdui.Node{sdui.StrongText(title)}, nodes...)...), 2)
}

func (s dayScene) agreedDetail(t dayretro.Topic, talk councils.Topic) []sdui.Node {
	chosen, _ := proposalOf(talk, talk.Chosen)
	var parts []sdui.Node
	if t.Cause != "" {
		parts = append(parts, titled("Why", sdui.Markdown(prose(t.Cause))))
	}
	parts = append(parts, titled("Decision", sdui.Markdown(prose(chosen.Text))), titled("Agreed", s.agreedRows(t, talk, chosen)...))
	for _, l := range s.day.Lessons {
		if l.Topic != t.ID {
			continue
		}
		agents := s.haveNow(l)
		title := "Lesson for " + joinRow(s.roleName(s.ws, l.Role), strings.Join(s.agentNames(s.ws, agents), ", "))
		nodes := []sdui.Node{sdui.Markdown(prose(l.Text))}
		if len(l.Notes) > 0 && len(agents) == 0 {
			nodes = append(nodes, sdui.MutedText(textLessonGone))
		}
		if len(l.Left) > 0 {
			nodes = append(nodes, sdui.MutedText("Not given to "+texts.And(s.agentNames(s.ws, l.Left))+": the memory is full."))
		}
		parts = append(parts, titled(title, nodes...))
	}
	for _, idea := range s.day.Ideas {
		if idea.Topic != t.ID {
			continue
		}
		title := "Backlog idea"
		if idea.Task > 0 {
			title += " #" + strconv.Itoa(idea.Task)
		}
		nodes := []sdui.Node{sdui.Markdown(prose(idea.Text))}
		if idea.Why != "" {
			nodes = append(nodes, sdui.MutedText("Not added: "+idea.Why))
		}
		parts = append(parts, titled(title, nodes...))
	}
	return s.detail(t, parts)
}

func (s dayScene) haveNow(l dayretro.Lesson) []string {
	var out []string
	notes := map[string][]Note{}
	for agent := range l.Notes {
		ag, here := s.store.agent(s.ws, agent)
		if !here {
			continue
		}
		var loaded bool
		if notes[agent], loaded = s.profileNotes(ag); !loaded {
			out = append(out, agent)
		}
	}
	return slices.AppendSeq(out, maps.Keys(l.Copies(notes)))
}

func (s dayScene) agreedRows(t dayretro.Topic, talk councils.Topic, chosen councils.Proposal) []sdui.Node {
	says := s.talk.says(t.ID)
	var rows []sdui.Node
	for _, seat := range talk.Agreed {
		fact := ""
		if seat == chosen.Seat {
			fact = "proposed it"
		} else {
			for _, say := range slices.Backward(says) {
				if say.Seat == seat && say.Stand == councils.StandAgree && say.Proposal == chosen.N {
					fact = cmp.Or(say.Text, s.factWords(say.Fact))
					break
				}
			}
		}
		name := sdui.Text(seatName(s.day, seat))
		if fact == "" {
			rows = append(rows, name)
			continue
		}
		rows = append(rows, sdui.WithLabelled(spaced(name, sdui.MutedText(plainWords(fact)))))
	}
	if len(talk.Agreed) == 1 {
		rows = append(rows, sdui.MutedText("Nobody else took part in the discussion."))
	}
	if without := decidedWithout(s.day, chosen.Acts); len(without) > 0 {
		names := make([]string, 0, len(without))
		for _, role := range without {
			names = append(names, s.roleName(s.ws, role))
		}
		rows = append(rows, sdui.MutedText("Decided without "+texts.And(names)+"."))
	}
	return rows
}

func (s dayScene) splitDetail(t dayretro.Topic, talk councils.Topic) []sdui.Node {
	var parts []sdui.Node
	for _, side := range splitSides(talk, s.talk.says(t.ID)) {
		parts = append(parts, titled(strings.Join(seatNames(s.day, side.Who), ", "), sdui.Markdown(prose(side.Text))))
	}
	if len(parts) == 0 {
		parts = append(parts, sdui.MutedText(textNoProposal))
	}
	return s.detail(t, parts)
}

func (s dayScene) detail(t dayretro.Topic, parts []sdui.Node) []sdui.Node {
	agreed := talkTopic(s.day, t.ID).State == councils.TopicAgreed
	if cards := s.cardRows(t.Cards); agreed && len(cards) > 0 {
		parts = append(parts, titled("Cards", s.rows(s.id+"/cards/"+t.ID, cards)))
	}
	if !s.day.Dropped {
		show := sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/talk/"+t.ID, "Show discussion", ""), actionDayTalk), sdui.VariantGhost)
		if s.mac && s.talkTarget() == t.ID {
			show = sdui.WithHint(show, "t")
		}
		parts = append(parts, sdui.HStack(show))
	}
	return parts
}

func (s dayScene) cardRows(cards []string) []sdui.Item {
	var out []sdui.Item
	for _, id := range cards {
		if c, ok := s.store.card(s.ws, id); ok {
			out = append(out, sdui.Item{ID: rowCard + c.ID, Label: "#" + cardNo(c) + " " + c.Title, Icon: "rectangle.portrait"})
		}
	}
	return out
}

func (s dayScene) talkTarget() string {
	if topic, ok := strings.CutPrefix(s.at, rowTopic); ok {
		return topic
	}
	return s.draft.Open
}

func (s dayScene) tidyFacts(ctx context.Context) tidyFacts {
	f := tidyFacts{Days: s.all, Now: s.now, Agent: func(id string) string { return s.agentName(s.ws, id) }}
	owner := map[string]string{}
	for _, ag := range s.store.agents(s.ws) {
		notes, ok := s.profileNotes(ag)
		if !ok {
			continue
		}
		f.All++
		if size := dayretro.SizeOf(notes, notes); size.Saw < size.Had {
			f.Part++
		}
		for _, n := range notes {
			owner[n.ID] = ag.Name
		}
	}
	f.Owner = func(note string) string { return cmp.Or(owner[note], "a deleted agent") }
	if t := s.day.Tidy; t.Stands() && seenLine(t) == "" && !s.day.Dropped {
		rows, err := s.tidyRows(ctx, slices.Sorted(maps.Keys(t.Sizes)), s.tidyNotes())
		logUI("read the cleanup of "+s.day.ID, err)
		f.Rows = rows
	}
	return f
}

func (s dayScene) tidy(ctx context.Context) (sdui.Node, bool) {
	w, ok := tidyLines(s.day, s.tidyFacts(ctx))
	if !ok {
		return sdui.Node{}, false
	}
	var button *sdui.Node
	switch {
	case w.Undo:
		title, message := undoQuestion(s.day)
		n := sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/undo", "Undo the cleanup", ""), actionDayUndo), sdui.VariantSecondary)
		n = sdui.WithShortcut(sdui.WithConfirmMessage(n, title, message), "u")
		button = &n
	case w.Run:
		n := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/run", "Run the cleanup", ""), actionDayRun), sdui.VariantSecondary), "r")
		button = &n
	}
	heading := headingNote(nameDayTidy, w.Note)
	if button != nil && s.mac {
		heading = spaced(sdui.StrongText(nameDayTidy), sdui.MutedText(w.Note), sdui.Spacer(), *button)
	}
	nodes := []sdui.Node{heading}
	for _, line := range w.Lines {
		nodes = append(nodes, sdui.MutedText(line))
	}
	if button != nil && !s.mac {
		nodes = append(nodes, sdui.HStack(*button))
	}
	if w.Table {
		nodes = append(nodes, s.seenTable()...)
	}
	return section(nodes...), true
}

type seenRow struct {
	agent string
	name  string
	size  dayretro.Size
}

func (s dayScene) seenRows() (changed, same []seenRow) {
	for agent, size := range s.day.Tidy.Sizes {
		row := seenRow{agent: agent, name: s.agentName(s.ws, agent), size: size}
		if size.Had == size.Has && size.Before == size.After && size.Saw == size.Sees {
			same = append(same, row)
			continue
		}
		changed = append(changed, row)
	}
	slices.SortFunc(same, func(x, y seenRow) int { return cmp.Compare(x.name, y.name) })
	slices.SortFunc(changed, func(x, y seenRow) int {
		by := 0
		switch s.draft.Column {
		case columnAgent:
			by = cmp.Compare(x.name, y.name)
		case columnBefore:
			by = cmp.Or(cmp.Compare(x.size.Had, y.size.Had), cmp.Compare(x.size.Saw, y.size.Saw))
		case columnNow:
			by = cmp.Compare(x.size.Has, y.size.Has)
		default:
			by = cmp.Compare(y.size.Had-y.size.Has, x.size.Had-x.size.Has)
		}
		if s.draft.Desc {
			by = -by
		}
		return cmp.Or(by, cmp.Compare(x.name, y.name))
	})
	return changed, same
}

func (s dayScene) seenShown(changed []seenRow) (shown []seenRow, left int) {
	most := shownAgents
	if seenLine(s.day.Tidy) == "" {
		most = 0
	}
	if s.draft.Folds[rowMore] || len(changed) == most+1 {
		most = len(changed)
	}
	most = min(most, len(changed))
	return changed[:most], len(changed) - most
}

func (s dayScene) seenTable() []sdui.Node {
	changed, same := s.seenRows()
	shown, left := s.seenShown(changed)
	var nodes []sdui.Node
	if len(shown) > 0 {
		rows := make([]sdui.TableRow, 0, len(shown))
		for _, r := range shown {
			now := sdui.Cell{Text: seenText(r.size.Sees, r.size.Has)}
			if !s.mac && !s.day.Dropped {
				now.Link, now.Action, now.Label = true, actionDayTidy, "What changed"
			}
			rows = append(rows, sdui.TableRow{ID: rowAgent + r.agent, Cells: []sdui.Cell{{Text: r.name}, {Text: seenText(r.size.Saw, r.size.Had)}, now}})
		}
		columns := []sdui.Column{{ID: columnAgent, Title: "Agent"}, {ID: columnBefore, Title: "Saw before", Align: "right", Width: 110}, {ID: columnNow, Title: "Sees now", Align: "right", Width: 90}}
		sort := sdui.Sort{Column: s.draft.Column, Desc: s.draft.Desc}
		if !s.mac && sort.Column == "" {
			sort = sdui.Sort{Column: columnBefore, Desc: true}
		}
		selected := ""
		if slices.ContainsFunc(rows, func(r sdui.TableRow) bool { return r.ID == s.at }) {
			selected = s.at
		}
		nodes = append(nodes, sdui.WithColumnLayout(sdui.Table(s.id+"/seen", columns, rows, selected, sort)))
	}
	if left > 0 {
		label := "Show " + strconv.Itoa(left) + " more"
		if len(shown) == 0 {
			label = "Show " + countNoun(left, "agent")
		}
		nodes = append(nodes, s.rows(s.id+"/more", []sdui.Item{{ID: rowMore, Label: label, Icon: iconFold}}))
	}
	if len(same) > 0 && left == 0 {
		words := make([]string, 0, len(same))
		for _, r := range same {
			words = append(words, r.name+", "+countNoun(r.size.Has, "lesson"))
		}
		nodes = append(nodes, sdui.MutedText("Not changed: "+strings.Join(words, "; ")+"."))
	}
	return nodes
}

func (s dayScene) spent() (amount, map[string]amount) {
	price := s.dayPrice(s.ws, s.day)
	price[dayretro.StageTalk] += price[dayretro.StageWrite]
	whole, parts, by := amount{}, make([]*amount, 0, len(dayStages)), map[string]*amount{}
	for _, stage := range dayStages {
		by[stage] = &amount{USD: price[stage]}
		parts = append(parts, by[stage])
		whole.USD += price[stage]
	}
	whole = roundAmount(whole.USD)
	shareOut(whole, parts)
	out := map[string]amount{}
	for stage, a := range by {
		if a.USD > 0 {
			out[stage] = *a
		}
	}
	return whole, out
}

func (s dayScene) cost() string {
	whole, _ := s.spent()
	switch {
	case whole.USD == 0:
		return ""
	case s.day.Open():
		return whole.dollars() + " so far" + atRates
	}
	return whole.dollars() + atRates
}

func (s dayScene) totalTime() string {
	if s.day.Open() {
		return awayDuration(s.now.Sub(s.day.At))
	}
	return awayDuration(dayEnd(s.day).Sub(s.day.At))
}

func (s dayScene) stages() sdui.Node {
	whole, by := s.spent()
	var steps []sdui.RouteStep
	for _, st := range daySteps(s.day, s.now) {
		step := sdui.RouteStep{ID: st.Stage, Label: stageNames[st.Stage], State: sdui.StepAhead}
		if st.Done {
			step.State = sdui.StepDone
		}
		if st.Here {
			step.State, step.Note = sdui.StepHere, stageNow(s.day, 0, s.now).Tail
		}
		if st.Time > 0 {
			step.Time = awayDuration(st.Time)
		}
		if a, ok := by[st.Stage]; ok {
			step.Spend = a.money()
		}
		steps = append(steps, step)
	}
	nodes := []sdui.Node{sdui.RouteTable(s.id+"/stages", "Stages", []string{"Time", "API ($)"}, steps)}
	if cost := s.cost(); cost != "" {
		row := []sdui.Node{sdui.StrongText(cost)}
		if n := len(s.day.Cards); n > 0 && !s.day.Open() {
			row = append(row, sdui.MutedText("· "+roundAmount(whole.USD/float64(n)).dollars()+" a card"))
		}
		nodes = append(nodes, sdui.WithWrap(spaced(row...)))
	} else if !s.day.Open() {
		nodes = append(nodes, sdui.MutedText(textNoRecord))
	}
	return section(nodes...)
}

func (s dayScene) seats() (sdui.Node, bool) {
	seats := slices.Clone(daySeats(s.day))
	if len(seats) == 0 {
		return sdui.Node{}, false
	}
	slices.SortFunc(seats, func(x, y councils.Seat) int { return cmp.Compare(x.Name(), y.Name()) })
	items := make([]sdui.Item, 0, len(seats))
	for _, seat := range seats {
		row := sdui.Item{ID: rowSeat + seat.Role, Label: seat.Name(), Disabled: !talkOver(s.day) || s.day.Dropped}
		switch answer, ok := s.talk.alone[seat.Role]; {
		case ok:
			row.Detail = strconv.Itoa(len(answer.Points))
		case seat.State == councils.SeatMissing && !seat.Spoke:
			row.Detail, row.Faint = dayNoAnswer, true
		}
		items = append(items, row)
	}
	heading := spaced(sdui.StrongText("Agents"), sdui.Spacer(), sdui.MutedText("Problems named"))
	return section(heading, s.rows(s.id+"/seats", items)), true
}

func (s dayScene) answered() string {
	seats := daySeats(s.day)
	if len(seats) == 0 {
		return ""
	}
	n := 0
	for _, seat := range seats {
		if seat.Spoke {
			n++
		}
	}
	return fmt.Sprintf("%d of %d answered", n, len(seats))
}

func (s dayScene) foldTitle() string {
	if len(daySeats(s.day)) > 0 {
		return "Stages, spend and agents"
	}
	return "Stages, time and spend"
}

func (s dayScene) folds(side []sdui.Node) []sdui.Node {
	var out []sdui.Node
	for i, row := range []sdui.Item{{ID: rowStages, Label: "Stages, time and spend", Detail: s.cost()}, {ID: rowSeats, Label: "Agents", Detail: s.answered()}}[:len(side)] {
		row.Icon = iconFold
		if s.draft.Folds[row.ID] {
			row.Icon = iconUnfold
		}
		nodes := []sdui.Node{s.rows(s.id+"/fold/"+row.ID, []sdui.Item{row})}
		if s.draft.Folds[row.ID] {
			nodes = append(nodes, side[i])
		}
		out = append(out, sdui.WithGap(sdui.VStack(nodes...), dayDetailGap))
	}
	return out
}

func (s dayScene) stops() []string {
	var out []string
	if talkOver(s.day) {
		agreed, split, listed := topicGroups(s.day)
		for _, t := range agreed {
			out = append(out, rowTopic+t.ID)
			if t.ID == s.draft.Open {
				for _, c := range s.cardRows(t.Cards) {
					out = append(out, c.ID)
				}
			}
		}
		for _, t := range append(split, listed...) {
			out = append(out, rowTopic+t.ID)
		}
	}
	if s.day.Tidy.Stands() && !s.day.Open() {
		changed, _ := s.seenRows()
		shown, left := s.seenShown(changed)
		for _, r := range shown {
			out = append(out, rowAgent+r.agent)
		}
		if left > 0 {
			out = append(out, rowMore)
		}
	}
	return out
}

func nextStop(stops []string, at string, down bool) string {
	i := slices.Index(stops, at)
	switch {
	case len(stops) == 0:
		return ""
	case i < 0:
		return stops[0]
	case down:
		return stops[min(i+1, len(stops)-1)]
	}
	return stops[max(i-1, 0)]
}

func stepsDown(combo string) (down, ok bool) {
	switch combo {
	case "j", "down":
		return true, true
	case "k", "up":
		return false, true
	}
	return false, false
}

func (a *app) dayKeyLine(ws, ref string) string {
	base, _ := pageQuery(ref)
	d, ok := a.dayOf(ws, base)
	switch {
	case !ok:
		return "⌘N new idea"
	case !talkOver(d):
		return "[ ] day · ⌘N new idea"
	case len(d.Topics) == 0 || d.Dropped:
		return "j k row · ↩ open · [ ] day"
	}
	return "j k row · ↩ open · T discussion · [ ] day"
}

func (a *app) neighborDay(ws, day string, newer bool) string {
	all := a.days.Days(ws)
	i := slices.IndexFunc(all, func(d dayretro.Day) bool { return d.ID == day })
	if newer {
		i--
	} else if i >= 0 {
		i++
	}
	if i < 0 || i >= len(all) {
		return ""
	}
	return all[i].ID
}

func (a *app) keepKeys(ctx context.Context, ws, id string, mac bool) {
	if mac && a.uiHost != nil {
		logUI("give the keys back to "+id, a.uiHost.FocusNode(ctx, ws, factorySection, viewSlot(id), id+"/"+keysNode))
	}
}

func (a *app) turnTo(ctx context.Context, ws, target string, mac bool) (any, error) {
	if !mac {
		a.openAnew(ws, target)
		return replacePage(target), nil
	}
	return a.show(ctx, ws, target, mac)
}

func (a *app) dayAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	s, ok := a.dayScene(ws, id, ref, mac)
	if !ok {
		if ev.Action == actionKey {
			if combo, _ := stringValue(ev.Value); combo == "cmd+n" {
				return a.show(ctx, ws, pageIdea, mac)
			}
		}
		return nil, dayretro.ErrNoDay
	}
	switch ev.Action {
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.dayKey(ctx, ev, s, combo)
	case actionDayPick:
		day, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if _, ok := a.days.Day(ws, day); !ok {
			return nil, dayretro.ErrNoDay
		}
		return a.turnTo(ctx, ws, dayPage(day), mac)
	case actionDayRow, actionSelect, actionDayTidy:
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if mac {
			a.moveCursor(ws, id, func(string) string { return row })
		}
		out, err := a.openDayRow(ctx, s, row)
		if kind, _, _ := strings.Cut(row, "/"); kind+"/" == rowTopic || row == rowMore {
			a.keepKeys(ctx, ws, id, mac)
		}
		return out, err
	case actionDayTalk:
		_, topic, _ := strings.Cut(ev.NodeID, "/talk/")
		return a.show(ctx, ws, talkPage(s.day.ID, topic, ""), mac)
	case actionDayUndo:
		return a.run(ctx, ev, cmdid.FactoryTidyUndo, tidyUndoArgs{Day: s.day.ID})
	case actionDayRun:
		return a.run(ctx, ev, cmdid.FactoryTidyRun, tidyRunArgs{})
	case actionSort:
		var by sdui.Sort
		if err := json.Unmarshal(ev.Value, &by); err != nil || !slices.Contains([]string{"", columnAgent, columnBefore, columnNow}, by.Column) {
			return nil, fmt.Errorf("invalid_params: the table has no column %q", by.Column)
		}
		s.edit(func(d *dayDraft) { d.Column, d.Desc = by.Column, by.Desc })
		a.keepKeys(ctx, ws, id, mac)
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) openDayRow(ctx context.Context, s dayScene, row string) (any, error) {
	kind, ref, _ := strings.Cut(row, "/")
	switch kind + "/" {
	case rowTopic:
		t := talkTopic(s.day, ref)
		if t.State != councils.TopicAgreed {
			if s.day.Dropped {
				return nil, nil
			}
			return a.show(ctx, s.ws, talkPage(s.day.ID, ref, ""), s.mac)
		}
		s.edit(func(d *dayDraft) {
			if d.Open == ref {
				ref = ""
			}
			d.Open = ref
		})
		return nil, nil
	case rowCard:
		return a.show(ctx, s.ws, cardPage(ref), s.mac)
	case rowSeat:
		return a.show(ctx, s.ws, talkPage(s.day.ID, "", ref), s.mac)
	case rowAgent:
		if s.day.Dropped {
			return nil, nil
		}
		return a.show(ctx, s.ws, tidyPage(s.day.ID, s.pickOf(ctx, ref)), s.mac)
	}
	if !slices.Contains([]string{rowMore, rowStages, rowSeats}, row) {
		return nil, fmt.Errorf("invalid_params: the page has no row %q", row)
	}
	s.edit(func(d *dayDraft) { d.toggle(row) })
	return nil, nil
}

func (d *dayDraft) toggle(fold string) {
	next := map[string]bool{fold: !d.Folds[fold]}
	for k, v := range d.Folds {
		if k != fold {
			next[k] = v
		}
	}
	d.Folds = next
}

func (a *app) dayKey(ctx context.Context, ev pluginsdk.UIEvent, s dayScene, combo string) (any, error) {
	if down, ok := stepsDown(combo); ok {
		stops := s.stops()
		a.moveCursor(s.ws, s.id, func(at string) string { return nextStop(stops, at, down) })
		return nil, nil
	}
	switch combo {
	case "return":
		if slices.Contains(s.stops(), s.at) {
			return a.openDayRow(ctx, s, s.at)
		}
	case "t":
		if talkOver(s.day) && len(s.day.Topics) > 0 && !s.day.Dropped {
			return a.show(ctx, s.ws, talkPage(s.day.ID, s.talkTarget(), ""), s.mac)
		}
	case "r":
		if w, _ := tidyLines(s.day, s.tidyFacts(ctx)); w.Run {
			return a.run(ctx, ev, cmdid.FactoryTidyRun, tidyRunArgs{})
		}
	case "[", "]":
		if day := a.neighborDay(s.ws, s.day.ID, combo == "]"); day != "" {
			return a.show(ctx, s.ws, dayPage(day), s.mac)
		}
	case "cmd+n":
		return a.show(ctx, s.ws, pageIdea, s.mac)
	}
	return nil, nil
}

func (a *app) openTopic(ctx context.Context, ws, day, topic string, mac bool) (any, error) {
	page := dayPage(day)
	s, ok := a.dayScene(ws, page, day, mac)
	if !ok {
		return nil, dayretro.ErrNoDay
	}
	if topic != "" {
		s.edit(func(d *dayDraft) { d.Open = topic })
		if mac {
			a.moveCursor(ws, page, func(string) string { return rowTopic + topic })
		}
	}
	return a.show(ctx, ws, page, mac)
}
