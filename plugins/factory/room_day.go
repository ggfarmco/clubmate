package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// dayRoom is a daily retro with the talk of its agents and its tidy.
type dayRoom struct {
	roomPicks
	Day *dayDraft `json:"day,omitempty"`
}

func (r *dayRoom) open(ctx context.Context, s *roomScene, p sdui.Params) error {
	d, ok := s.dayOf(s.ws, p["day"])
	if !ok || !s.seesDay(s.ws) {
		return pluginsdk.ErrGone
	}
	s.stamp = revisionOf(d)
	switch p[paramView] {
	case "":
		s.id = dayPage(d.ID)
	case kindDayTalk:
		s.id = talkPage(d.ID, p["problem"], p[paramAgent])
	case kindDayTopic:
		s.id = topicPage(d.ID, p["problem"])
	case kindDayTidy:
		s.id = tidyPage(d.ID, p["role"])
	default:
		return errNoPage
	}
	f := pageForm{Kind: kindDay}
	if r.Day != nil {
		f.Day = *r.Day
	}
	s.visit.Forms[phoneForm+s.id] = f
	if !r.names(ctx, s, p) {
		return pluginsdk.ErrGone
	}
	s.show(f, r.roomPicks)
	return nil
}

// names says that the role, the talk and the decision of the address are in this retro.
func (r *dayRoom) names(ctx context.Context, s *roomScene, p sdui.Params) bool {
	if p["role"] != "" {
		day, _ := s.dayScene(s.ws, s.id, strings.TrimPrefix(s.id, kindDayTidy+":"), true)
		if !slices.ContainsFunc(day.tidyPicks(ctx), func(pick tidyPick) bool { return pick.id == p["role"] }) {
			return false
		}
	}
	switch p[paramView] {
	case kindDayTopic:
		day, _ := s.dayScene(s.ws, s.id, p["day"], false)
		_, ok := agreedTopic(day.day, p["problem"])
		return ok
	case kindDayTalk:
	default:
		return true
	}
	_, ref := pageOf(s.id)
	talk, ok := s.talkScene(s.ws, s.id, ref, true)
	return ok && talk.problem == p["problem"] && talk.agent == p[paramAgent]
}

func (r *dayRoom) draw(ctx context.Context, s roomScene, mac bool) sdui.Node {
	kind, ref := pageOf(s.id)
	switch kind {
	case kindDayTalk:
		return s.dayTalkView(ctx, s.ws, s.id, ref, mac)
	case kindDayTopic:
		return s.dayTopicView(ctx, s.ws, s.id, ref, mac)
	case kindDayTidy:
		return s.dayTidyView(ctx, s.ws, s.id, ref, mac)
	}
	return s.dayView(ctx, s.ws, s.id, ref, mac)
}

// place keeps the address and changes only the picks. The Mac and a phone have their own picks of the same day.
func (r *dayRoom) place(s roomScene, p sdui.Params, mac bool) (place, room) {
	f, x := s.shown()
	if !mac {
		f = s.visit.Forms[phoneForm+s.id]
	}
	params := maps.Clone(p)
	if params == nil {
		params = sdui.Params{}
	}
	return place{s.route, params}, &dayRoom{roomPicks: x, Day: &f.Day}
}

func (r *dayRoom) send(roomScene, sdui.Node, string, map[string]any) {}

func (r *dayRoom) submit(roomScene, pluginsdk.UIEvent) error { return nil }

func (r *dayRoom) act(ctx context.Context, s roomScene, ev pluginsdk.UIEvent, mac bool) (any, error) {
	kind, ref := pageOf(s.id)
	switch kind {
	case kindDayTalk:
		return s.dayTalkAct(ctx, ev, s.id, ref, mac)
	case kindDayTidy:
		return s.dayTidyAct(ctx, ev, s.id, ref, mac)
	}
	return s.dayAct(ctx, ev, s.id, ref, mac)
}
