package main

import (
	"cmp"
	"slices"
	"strings"

	"clubmate/plugins/agents/internal/transcript"
)

type anchorSource int

const (
	anchoredByJump anchorSource = iota
	anchoredToResult
	anchoredByShow
)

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
	st := resultState{Results: s.resultsLocked(), Turns: len(s.turns)}
	if len(st.Results) == 0 {
		return st
	}
	newest := st.Results[len(st.Results)-1]
	last := slices.MaxFunc(s.turns, func(x, y turnInfo) int { return cmp.Compare(x.Turn, y.Turn) })
	st.Last = last.Turn == newest.Turn
	st.Running = st.Last && !last.Ended
	st.Foldable = foldable(s.rec, children, st.Results, s.turns)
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

func (u *uiState) foldResult(st *sessionUI, open bool) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
	if open {
		st.resultTurn, st.resultJump = 0, true
	} else {
		st.foldRev++
	}
}

func (u *uiState) toggleResult(st *sessionUI, key string) {
	u.uiMu.Lock()
	defer u.uiMu.Unlock()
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
