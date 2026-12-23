package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/agents/internal/transcript"
)

const shownKey = "shownSessions/"

type anchorSource int

const (
	anchoredByJump anchorSource = iota
	anchoredToResult
	anchoredByShow
)

type sessionsOnScreen struct {
	Launch   string   `json:"launch,omitempty"`
	Sessions []string `json:"sessions"`
}

type resultState struct {
	Results  []transcript.Result
	Running  bool
	Last     bool
	Foldable bool
	Folded   bool
	Quote    string
	Rest     bool
	Turns    int
}

func (s *session) resultState(children string) resultState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.resultStateLocked(children)
}

func (s *session) resultStateLocked(children string) resultState {
	st := resultState{Results: s.resultsLocked(), Turns: len(s.turns)}
	if len(st.Results) == 0 {
		return st
	}
	newest := st.Results[len(st.Results)-1]
	last := slices.MaxFunc(s.turns, func(x, y turnInfo) int { return cmp.Compare(x.Turn, y.Turn) })
	st.Last = last.Turn == newest.Turn
	st.Running = st.Last && !last.Ended
	st.Foldable = foldable(s.rec, children, st.Results, s.turns)
	st.Folded = st.Foldable && s.rec.ResultFold != nil && s.rec.ResultFold.Opened == newest.Turn && s.rec.ResultFold.Shown != newest.Turn
	st.Quote, st.Rest = quoteOf(lastWords(s.entries, newest.Turn))
	return st
}

func (st resultState) ended() []transcript.Result {
	if st.Running {
		return st.Results[:len(st.Results)-1]
	}
	return st.Results
}

func (st resultState) has(turn int) bool {
	return slices.ContainsFunc(st.ended(), func(r transcript.Result) bool { return r.Turn == turn })
}

func (st resultState) replaceNotes(notes map[int]string, turns []turnInfo) {
	for _, t := range turns {
		if !st.has(t.Turn) {
			continue
		}
		delete(notes, t.Turn)
		if note := turnNote(t, 0); note != "" {
			notes[t.Turn] = note
		}
	}
}

func (st resultState) newest() (transcript.Result, bool) {
	if len(st.Results) == 0 {
		return transcript.Result{}, false
	}
	return st.Results[len(st.Results)-1], true
}

func (st resultState) view(session string) (resultView, bool) {
	r, ok := st.newest()
	if !ok {
		return resultView{}, false
	}
	return resultView{Session: session, Result: r, Earlier: st.Results[:len(st.Results)-1], Quote: st.Quote, Rest: st.Rest}, true
}

func (s *session) newestResult() (resultView, bool) {
	return s.resultState("").view(s.snapshot().ID)
}

func (s *session) showTranscript(open, screen bool) {
	s.mu.Lock()
	s.loadLocked()
	results := s.resultsLocked()
	if len(results) == 0 {
		s.mu.Unlock()
		return
	}
	turn := results[len(results)-1].Turn
	var fold resultFold
	if s.rec.ResultFold != nil {
		fold = *s.rec.ResultFold
	}
	switch {
	case open:
		fold.Shown = turn
	case screen:
		fold = resultFold{Opened: turn}
	default:
		fold.Shown = 0
	}
	s.rec.ResultFold = &fold
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (s *session) settleFold(children string, due bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var fold resultFold
	if s.rec.ResultFold != nil {
		fold = *s.rec.ResultFold
	}
	results := s.resultsLocked()
	opened := fold.Opened
	switch {
	case !foldable(s.rec, children, results, s.turns):
		opened = 0
	case due:
		opened = results[len(results)-1].Turn
	}
	if opened == fold.Opened {
		return false
	}
	fold.Opened = opened
	s.rec.ResultFold = &fold
	return true
}

func screenKnown(ui contract.UIScreen) bool {
	return (ui.Known() || ui.HasViews()) && !slices.Contains(ui.ViewLocals(sectionID), nothingLocal)
}

func openSessions(ui contract.UIScreen) []string {
	var ids []string
	for _, local := range ui.ViewLocals(sectionID) {
		if id, ok := strings.CutPrefix(local, sessionLocal); ok && id != "" && id != ui.ScratchSession {
			ids = append(ids, id)
		}
	}
	return ids
}

func newlyShown(saved sessionsOnScreen, ui contract.UIScreen) (sessionsOnScreen, []string) {
	if !screenKnown(ui) {
		return saved, nil
	}
	now := sessionsOnScreen{Launch: ui.Launch, Sessions: openSessions(ui)}
	if now.Launch != saved.Launch {
		return now, now.Sessions
	}
	opened := slices.DeleteFunc(slices.Clone(now.Sessions), func(id string) bool { return slices.Contains(saved.Sessions, id) })
	return now, opened
}

func (a *app) loadShown(ctx context.Context, workspaceID string) {
	a.uiMu.Lock()
	gone := a.goneWorkspaces[workspaceID]
	a.uiMu.Unlock()
	if gone {
		return
	}
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	loaded := p.shownSet
	a.uiMu.Unlock()
	if loaded {
		return
	}
	var stored sessionsOnScreen
	if _, err := a.saved().Get(ctx, shownKey+workspaceID, &stored); err != nil {
		fmt.Fprintln(os.Stderr, "agents: read the sessions on screen:", err)
		return
	}
	a.uiMu.Lock()
	if !p.shownSet {
		p.shown, p.shownSet = stored, true
	}
	a.uiMu.Unlock()
}

func (a *app) openedLocked(workspaceID string, ui contract.UIScreen) []string {
	p := a.ui[workspaceID]
	if p == nil || !p.shownSet {
		return nil
	}
	now, opened := newlyShown(p.shown, ui)
	if now.Launch == p.shown.Launch && slices.Equal(now.Sessions, p.shown.Sessions) {
		return nil
	}
	p.shown = now
	if err := a.saved().Set(shownKey+workspaceID, now); err != nil {
		fmt.Fprintln(os.Stderr, "agents: keep the sessions on screen:", err)
	}
	if p.foldDue == nil {
		p.foldDue = map[string]bool{}
	}
	for _, id := range opened {
		p.foldDue[id] = true
	}
	return opened
}

func (a *app) sessionsOpened(ids []string) {
	for _, id := range ids {
		if s := a.session(id); s != nil {
			go a.refreshResult(context.Background(), s)
		}
	}
}

func (a *app) settleOnDraw(p *workspaceUI, s *session, children string) {
	rec := s.snapshot()
	st := a.sessionState(rec.Workspace, rec.ID)
	a.uiMu.Lock()
	due := p.foldDue[rec.ID]
	delete(p.foldDue, rec.ID)
	if due {
		st.resultTurn = 0
		st.foldRev++
	}
	a.uiMu.Unlock()
	if s.settleFold(children, due) {
		a.saveFold(s)
	}
}

func (a *app) saveFold(s *session) {
	go s.changed(changeUpdate, true)
}

func (a *app) foldResult(st *sessionUI, s *session, open bool) {
	a.uiMu.Lock()
	if open {
		st.resultTurn, st.resultJump = 0, true
	} else {
		st.foldRev++
	}
	a.uiMu.Unlock()
	s.showTranscript(open, true)
}

func (a *app) toggleResult(st *sessionUI, key string) {
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	st.expanded[key] = !st.expanded[key]
}

func (st *sessionUI) anchorResult(sc *screen, current int) {
	sc.FoldRev = st.foldRev
	if !sc.folded() {
		st.anchorNewest(sc, current)
	}
	sc.Anchor, sc.AnchorRev, sc.AnchorPinned = st.anchor, st.anchorRev, st.anchorBy == anchoredToResult
}

func (st *sessionUI) anchorNewest(sc *screen, current int) {
	r, ok := sc.Result.newest()
	if !ok || sc.Result.Running || !sc.Result.Last || st.resultTurn == r.Turn {
		return
	}
	by := anchoredToResult
	if st.resultJump {
		by = anchoredByShow
	}
	st.resultTurn, st.resultJump = r.Turn, false
	if by == anchoredToResult && st.anchor != "" && st.anchorBy == anchoredByJump {
		return
	}
	for _, en := range slices.Backward(sc.View.Entries) {
		if en.Kind == entryAgent && en.Turn == r.Turn && strings.TrimSpace(en.Text) != "" {
			st.anchor, st.anchorTurn, st.anchorBy = sc.View.Session.ID+"/msg/"+en.Kind+"/"+en.ID, current, by
			st.anchorRev++
			return
		}
	}
}
