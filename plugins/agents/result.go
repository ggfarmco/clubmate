package main

import (
	"cmp"
	"slices"

	"clubmate/plugins/agents/internal/transcript"
)

func (s *session) resultsLocked() []transcript.Result {
	if s.work.Ready() {
		return s.work.Results()
	}
	var turns []transcript.Turn
	if mayHaveResult(s.rec) {
		for _, t := range s.turns {
			turns = append(turns, transcript.Turn{Turn: t.Turn, UserPrompted: t.userPrompted, Commits: t.Commits})
		}
	}
	s.work.Read(workOwner(s.rec), turns, s.results.Late())
	return s.work.Results()
}

func workOwner(rec record) transcript.Owner {
	return transcript.Owner{Worktree: rec.Worktree, Card: rec.Card != nil}
}

func mayHaveResult(rec record) bool {
	return rec.ParentSession == "" && !rec.restricted() && !rec.isAside() && rec.Run == nil && rec.GateFor == nil
}

func foldable(rec record, children string, results []transcript.Result, turns []turnInfo) bool {
	if len(results) == 0 || len(turns) == 0 || rec.HandoffTo != "" && len(results[len(results)-1].Landings) == 0 {
		return false
	}
	if rec.closed() {
		rec, children = rec.beforeClose(), ""
	}
	if rec.Asks || !slices.Contains([]string{statusDone, statusIdle, statusReview}, displayStatus(rec, children)) {
		return false
	}
	newest := results[len(results)-1]
	last := slices.MaxFunc(turns, func(x, y turnInfo) int { return cmp.Compare(x.Turn, y.Turn) })
	return newest.Changed && last.Turn == newest.Turn && last.Ended && !last.failed
}
