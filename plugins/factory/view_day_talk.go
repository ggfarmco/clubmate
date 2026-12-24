package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
)

const (
	actionPickProblem = "pickProblem"
	actionPickAgent   = "pickAgent"
	actionDaySession  = "daySession"

	allProblems = "all"
	allAgents   = "all"

	mostSays = 600

	dayTalkKeyHints = "j/k next or previous problem · O open the session of the agent · Esc back · ⌘N new card or idea"
	textNoSays      = "Nobody wrote about this problem."
)

var (
	dayTalkKeys = []string{"j", "k", "down", "up", "o", "esc", "cmd+[", "cmd+n"}

	errNoTalkSeat = errors.New("this agent took no part in the discussion")
)

type talkScene struct {
	dayScene
	problem string
	agent   string
}

type talkEntry struct {
	Who    string
	Stance string
	Text   string
	Fact   string
}

func talkPage(day, problem, agent string) string {
	q := url.Values{}
	if problem != "" {
		q.Set(problemParam, problem)
	}
	if agent != "" {
		q.Set(agentParam, agent)
	}
	page := kindDayTalk + ":" + day
	if len(q) > 0 {
		page += "?" + q.Encode()
	}
	return page
}

func (a *app) talkScene(ws, id, ref string, mac bool) (talkScene, bool) {
	s, ok := a.dayScene(ws, id, ref, mac)
	_, q := pageQuery(ref)
	out := talkScene{dayScene: s, problem: q.Get(problemParam), agent: q.Get(agentParam)}
	if !slices.ContainsFunc(s.day.Topics, func(t dayretro.Topic) bool { return t.ID == out.problem }) {
		out.problem = ""
	}
	if _, seated := out.seat(); !seated {
		out.agent = ""
	}
	return out, ok
}

func (s talkScene) seat() (councils.Seat, bool) {
	seats := daySeats(s.day)
	i := slices.IndexFunc(seats, func(seat councils.Seat) bool { return s.agent != "" && seat.Role == s.agent })
	if i < 0 {
		return councils.Seat{}, false
	}
	return seats[i], true
}

func (a *app) dayTalkLine(ws, ref string) string {
	s, _ := a.talkScene(ws, "", ref, true)
	if seat, ok := s.seat(); ok && seat.Run != "" {
		return "j k problem · O session · Esc back"
	}
	return "j k problem · Esc back"
}

func (a *app) dayTalkView(ctx context.Context, ws, id, ref string, mac bool) sdui.Node {
	s, ok := a.talkScene(ws, id, ref, mac)
	if !ok {
		return sdui.Empty(textGone)
	}
	body := []sdui.Node{s.picks()}
	if mac {
		body = append(body, sdui.Divider())
	}
	var err error
	if talkOver(s.day) {
		s.talk, err = a.readTalk(ctx, ws, s.day)
	}
	if err != nil {
		logUI("read the discussion of "+s.day.ID, err)
		body = append(body, sdui.MutedText(textDayLost))
	} else {
		body = append(body, s.body()...)
	}
	return pageKeys(id, dayTalkKeys, dayTalkKeyHints, sdui.VStack(dayHeader(nameDayTalk, "", dayName(s.day)), s.reading(dayDetailGap, body)))
}

func (s talkScene) body() []sdui.Node {
	seat, one := s.seat()
	switch {
	case s.day.Dropped:
		return []sdui.Node{sdui.MutedText(textTalkGone)}
	case !talkOver(s.day):
		return []sdui.Node{sdui.MutedText(textTalkLater)}
	case one:
		return s.byAgent(seat)
	case s.problem != "":
		return s.byProblem(s.day.Topics[slices.IndexFunc(s.day.Topics, func(t dayretro.Topic) bool { return t.ID == s.problem })])
	}
	var out []sdui.Node
	said := 0
	for i, t := range s.day.Topics {
		if said > mostSays {
			return append(out, sdui.Divider(), sdui.MutedText("Pick a problem to read the other "+strconv.Itoa(len(s.day.Topics)-i)+"."))
		}
		if i > 0 {
			out = append(out, sdui.Divider())
		}
		said += len(s.alone(t)) + len(s.talk.says(t.ID))
		out = append(append(out, sdui.StrongText(t.Title)), s.byProblem(t)...)
	}
	if len(out) == 0 {
		return []sdui.Node{sdui.MutedText(textNoProblem)}
	}
	return out
}

func (s talkScene) picks() sdui.Node {
	problems := []sdui.Option{{Value: allProblems, Label: "All problems"}}
	for _, t := range s.day.Topics {
		problems = append(problems, sdui.Option{Value: t.ID, Label: t.Title})
	}
	agents := []sdui.Option{{Value: allAgents, Label: "All agents"}}
	for _, seat := range daySeats(s.day) {
		agents = append(agents, sdui.Option{Value: seat.Role, Label: seat.Name()})
	}
	slices.SortFunc(agents[1:], func(x, y sdui.Option) int { return cmp.Compare(x.Label, y.Label) })
	picks := spaced(
		sdui.WithAction(sdui.Select(s.id+"/problem", problems, cmp.Or(s.problem, allProblems)), actionPickProblem),
		sdui.WithAction(sdui.Select(s.id+"/agent", agents, cmp.Or(s.agent, allAgents)), actionPickAgent),
	)
	if s.mac {
		picks = sdui.VStack(sdui.WithWrap(picks))
	}
	return picks
}

func (s talkScene) alone(t dayretro.Topic) []talkEntry {
	var out []talkEntry
	for _, seat := range daySeats(s.day) {
		for _, p := range s.talk.alone[seat.Role].Points {
			if !slices.Contains(t.Points, p.ID) {
				continue
			}
			e := talkEntry{Who: seat.Role, Text: p.Text, Fact: s.refWords(p.Refs)}
			if p.Proposal != nil {
				e.Stance = "proposes"
				e.Text = joinWith(" ", p.Text, p.Proposal.Text)
			}
			out = append(out, e)
		}
	}
	return out
}

func (s talkScene) refWords(refs []string) string {
	shown := map[string]bool{}
	for _, ref := range refs {
		if signal, ok := s.talk.signals[ref]; ok {
			shown[strings.TrimPrefix(s.cardTags([]string{signal.Card}), "#")] = true
		}
	}
	var facts []string
	for _, ref := range refs {
		if !shown[ref] {
			facts = append(facts, s.factWords(ref))
		}
	}
	return strings.Join(facts, " · ")
}

func (s talkScene) said(t councils.Topic, say councils.Say) talkEntry {
	return talkEntry{Who: say.Seat, Stance: stanceWords(s.day, t, say), Text: say.Text, Fact: s.factWords(say.Fact)}
}

func (e talkEntry) node(name string) sdui.Node {
	head := []sdui.Node{sdui.StrongText(name)}
	if e.Stance != "" {
		head = append(head, sdui.MutedText(e.Stance))
	}
	nodes := []sdui.Node{sdui.WithWrap(spaced(head...))}
	if e.Text != "" {
		nodes = append(nodes, sdui.Markdown(prose(e.Text)))
	}
	if e.Fact != "" {
		nodes = append(nodes, sdui.MutedText(e.Fact))
	}
	return sdui.WithGap(sdui.VStack(nodes...), 2)
}

func (s talkScene) byProblem(t dayretro.Topic) []sdui.Node {
	talk := talkTopic(s.day, t.ID)
	spoke := map[string]bool{}
	var out []sdui.Node
	add := func(title string, entries []talkEntry) {
		if len(entries) == 0 {
			return
		}
		if len(out) > 0 {
			out = append(out, sdui.Divider())
		}
		out = append(out, sdui.MutedText(title))
		for _, e := range entries {
			spoke[e.Who] = true
			out = append(out, e.node(seatName(s.day, e.Who)))
		}
	}
	add("On their own, before anyone saw the others", s.alone(t))
	says := s.talk.says(t.ID)
	last := 0
	if len(says) > 0 {
		last = says[len(says)-1].Round
	}
	for round := 1; round <= last; round++ {
		var entries []talkEntry
		for _, say := range says {
			if say.Round == round && !say.Silent() {
				entries = append(entries, s.said(talk, say))
			}
		}
		add(roundTitle(s.day, talk, round, last), entries)
	}
	if t.Listed {
		return append(out, sdui.MutedText(fmt.Sprintf("Not discussed: the limit is %d problems a night, most cards first.", dayretro.MostDiscussed)))
	}
	silent := 0
	for _, seat := range daySeats(s.day) {
		if seat.Spoke && !spoke[seat.Role] {
			silent++
		}
	}
	switch {
	case len(out) == 0:
		return []sdui.Node{sdui.MutedText(textNoSays)}
	case silent > 0:
		out = append(out, sdui.MutedText(countNoun(silent, "agent")+" had nothing to add."))
	}
	return out
}

func (s talkScene) byAgent(seat councils.Seat) []sdui.Node {
	var out []sdui.Node
	if seat.State == councils.SeatMissing {
		out = append(out, sdui.Text(silentWords(seat, s.now)))
	}
	answer, answered := s.talk.alone[seat.Role]
	if answered && len(answer.Points) == 0 {
		out = append(out, sdui.Markdown(prose(joinWith(" ", "Named no problem.", answer.None))))
	}
	for _, t := range s.day.Topics {
		if s.problem != "" && t.ID != s.problem {
			continue
		}
		talk := talkTopic(s.day, t.ID)
		var entries []sdui.Node
		for _, e := range s.alone(t) {
			if e.Who == seat.Role {
				entries = append(entries, e.node("On its own"))
			}
		}
		for _, say := range s.talk.says(t.ID) {
			if say.Seat == seat.Role && !say.Silent() {
				entries = append(entries, s.said(talk, say).node("Round "+strconv.Itoa(say.Round)))
			}
		}
		if len(entries) > 0 {
			out = append(append(out, sdui.StrongText(t.Title)), entries...)
		}
	}
	if len(out) == 0 {
		out = append(out, sdui.MutedText(textNoSays))
	}
	if seat.Run != "" {
		open := sdui.WithVariant(sdui.WithAction(sdui.Button(s.id+"/session", "Open session", ""), actionDaySession), sdui.VariantGhost)
		out = append(out, sdui.HStack(sdui.WithHint(open, "o")))
	}
	return out
}

func (a *app) dayTalkAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	s, ok := a.talkScene(ws, id, ref, mac)
	if !ok {
		return nil, dayretro.ErrNoDay
	}
	pick := func(want, all string) (string, error) {
		v, err := stringValue(ev.Value)
		if v == all {
			v = want
		}
		return v, err
	}
	switch ev.Action {
	case actionPickProblem:
		problem, err := pick("", allProblems)
		if err != nil {
			return nil, err
		}
		return a.turnTo(ctx, ws, talkPage(s.day.ID, problem, s.agent), mac)
	case actionPickAgent:
		agent, err := pick("", allAgents)
		if err != nil {
			return nil, err
		}
		return a.turnTo(ctx, ws, talkPage(s.day.ID, s.problem, agent), mac)
	case actionDaySession:
		return a.openTalkSeat(ctx, ev, s, mac)
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if down, ok := stepsDown(combo); ok {
			stops := []string{allProblems}
			for _, t := range s.day.Topics {
				stops = append(stops, t.ID)
			}
			next := nextStop(stops, cmp.Or(s.problem, allProblems), down)
			if next == cmp.Or(s.problem, allProblems) {
				return nil, nil
			}
			if next == allProblems {
				next = ""
			}
			return a.turnTo(ctx, ws, talkPage(s.day.ID, next, s.agent), mac)
		}
		switch combo {
		case "o":
			if seat, ok := s.seat(); ok && seat.Run != "" {
				return a.openTalkSeat(ctx, ev, s, mac)
			}
		case "esc", "cmd+[":
			if mac {
				return a.goBack(ctx, ws, id)
			}
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) openTalkSeat(ctx context.Context, ev pluginsdk.UIEvent, s talkScene, mac bool) (any, error) {
	seat, ok := s.seat()
	if !ok || seat.Run == "" {
		return nil, errNoTalkSeat
	}
	return a.openTranscript(ctx, ev, seat.Run, mac)
}
