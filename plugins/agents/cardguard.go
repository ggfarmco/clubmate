package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
)

const (
	runsHereTimeout = 15 * time.Second
	runsHereFirst   = time.Second
	runsHereAgain   = 30 * time.Second
	runsHereEnv     = "CLUBMATE_AGENTS_RUNS_HERE_AGAIN"
	runsHereText    = "[Clubmate] This card runs on this Mac now; continue from where you stopped."
	anotherMac      = "another Mac"
	maxAncestors    = 16
)

type cardPlace int

const (
	placeHere cardPlace = iota
	placeElsewhere
	placeUnknown
)

func (a *app) cardOf(rec record) *agentsapi.Card {
	for range maxAncestors {
		if rec.Card != nil {
			return rec.Card
		}
		parent := a.session(rec.ParentSession)
		if parent == nil {
			return nil
		}
		rec = parent.snapshot()
	}
	return nil
}

type runsHere struct {
	Here  bool   `json:"here"`
	Mac   string `json:"mac"`
	Known *bool  `json:"known"`
}

type shownCard struct {
	id     string
	asked  bool
	theirs bool
}

func (a *app) askFactory(workspace, card string) (runsHere, error) {
	ctx, cancel := context.WithTimeout(context.Background(), runsHereTimeout)
	defer cancel()
	var out runsHere
	err := a.host.RunCommand(ctx, cmdid.FactoryRunsHere, workspace, map[string]string{"card": card}, &out)
	return out, err
}

func (a *app) mayHaveSession(p *workspaceUI, workspace, card string) bool {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	if p.shownCard.id != card {
		p.shownCard = shownCard{id: card}
		go a.askWhose(p, workspace, card)
	}
	return p.shownCard.asked && !p.shownCard.theirs
}

func (a *app) askWhose(p *workspaceUI, workspace, card string) {
	out, err := a.askFactory(workspace, card)
	a.uiMu.Lock()
	still := p.shownCard.id == card
	if still {
		p.shownCard.asked, p.shownCard.theirs = true, err == nil && out.Known != nil && !*out.Known
	}
	a.uiMu.Unlock()
	if still {
		a.kick(workspace)
	}
}

func (a *app) cardRuns(s *session) cardPlace {
	rec := s.snapshot()
	card := a.cardOf(rec)
	if card == nil || rec.closed() {
		return placeHere
	}
	out, err := a.askFactory(rec.Workspace, card.ID)
	switch {
	case err == nil && out.Here, err != nil && strings.Contains(err.Error(), unknownCommand):
		return placeHere
	case err == nil:
		s.noticeOnce("This card runs on "+cmp.Or(out.Mac, anotherMac), "The agent does not go on here, so no work is done twice.")
		return placeElsewhere
	}
	fmt.Fprintf(os.Stderr, "agents: ask the Factory about card %s: %v\n", card.ID, err)
	return placeUnknown
}

func (a *app) mayGoOn(s *session, args promptArgs) (goes, later bool) {
	switch a.cardRuns(s) {
	case placeElsewhere:
		if s.setElsewhere() {
			go a.waitHere(s, promptArgs{Text: runsHereText}, envDelay(runsHereEnv, runsHereAgain))
		}
		return false, false
	case placeUnknown:
		if !s.setElsewhere() {
			return false, false
		}
		go a.waitHere(s, args, runsHereFirst)
		return false, true
	}
	return true, false
}

func (a *app) waitHere(s *session, args promptArgs, wait time.Duration) {
	again := envDelay(runsHereEnv, runsHereAgain)
	for ; ; wait = min(wait*2, again) {
		select {
		case <-a.quit:
			return
		case <-time.After(min(wait, again)):
		}
		if rec := s.snapshot(); !rec.Elsewhere || rec.closed() {
			return
		}
		if a.runIdle(s, args, (*session).requeueLocked) {
			return
		}
	}
}

func (s *session) setElsewhere() bool {
	s.mu.Lock()
	was := s.rec.Elsewhere
	s.rec.Elsewhere = true
	s.mu.Unlock()
	if !was {
		s.changed(changeUpdate, true)
	}
	return !was
}
