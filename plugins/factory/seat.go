package main

import (
	"maps"
	"slices"
	"strings"
	"time"
)

const seatRest = 10 * time.Minute

type app struct {
	*appState
	seat string
}

type seatUI struct {
	phone    map[string]int64
	left     time.Time
	last     string
	forms    map[string]pageForm
	hist     history
	front    string
	period   string
	shown    map[string]shownGate
	ends     map[string]gateSeen
	cursor   map[string]string
	unfolded map[string]bool
	answered []answeredNeed
}

func (a *app) at(seat string) *app {
	if a == nil || a.seat == seat {
		return a
	}
	return &app{appState: a.appState, seat: seat}
}

func (a *app) here(ws string) *seatUI {
	return a.ui.seat(ws, a.seat)
}

func (u *screenUI) seat(ws, viewer string) *seatUI {
	p := u.pages(ws)
	s := p.seats[viewer]
	if s == nil {
		s = &seatUI{phone: map[string]int64{}, forms: map[string]pageForm{}, shown: map[string]shownGate{}, ends: map[string]gateSeen{}, cursor: map[string]string{}, unfolded: map[string]bool{}}
		p.seats[viewer] = s
	}
	return s
}

func (a *app) enter(ws, page string, gen int64) (first bool) {
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	s := a.here(ws)
	if a.seat != "" && len(s.phone) == 0 {
		if !s.left.IsZero() && a.now().Sub(s.left) > seatRest {
			period, idea, kept := s.period, s.forms[pageIdea], page == pageIdea && s.last == pageIdea
			delete(a.ui.pages(ws).seats, a.seat)
			s = a.here(ws)
			s.period = period
			if kept && idea.Kind != "" {
				s.forms[pageIdea] = pageForm{Kind: idea.Kind, Board: idea.Board, Open: idea.Open}
			}
		}
		if s.last != page {
			s.drop(s.last)
		}
		s.last = ""
	}
	_, open := s.phone[page]
	s.phone[page] = max(gen, s.phone[page])
	return !open
}

func (s *seatUI) leave(page string, gen int64, now time.Time) bool {
	if gen < s.phone[page] {
		return false
	}
	delete(s.phone, page)
	s.left = now
	return true
}

func (s *seatUI) drop(page string) {
	kind, ref := pageOf(page)
	switch {
	case kind == pageNeeds:
		s.answered = nil
	case kind == pageLink || kind == pageIdea:
		delete(s.forms, page)
	case (kind == kindTeam || kind == kindHowto) && strings.Contains(ref, "?"):
		if base, _ := pageQuery(ref); page != mergeFormPage(base) || s.forms[rulePage(base)].Kind == "" {
			delete(s.forms, page)
		}
	}
}

func (p *pagesUI) phonePages() []string {
	open := map[string]int64{}
	for _, s := range p.seats {
		maps.Copy(open, s.phone)
	}
	return slices.Sorted(maps.Keys(open))
}
