package transcript

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
)

const (
	TestsPassed  = "passed"
	TestsFailed  = "failed"
	TestsTimeout = "timedOut"
	TestsPartly  = "partly"
	TestsStale   = "stale"
	TestsNotRun  = "notRun"
	TestsNone    = "none"

	MainYes  = "yes"
	MainNo   = "no"
	MainGone = "gone"
)

type Result struct {
	Turn     int
	Since    int
	Words    *Words
	Landings []ShownLanding
	Branch   *BranchWork
	Edited   int
	Files    []FileStat
	Tests    TestsWord
	UI       bool
	Changed  bool
}

type ShownLanding struct {
	Landing
	Fact *LandingFact
	Main string
}

type TestsWord struct {
	State   string
	Note    string
	Passed  int
	Missing int
}

type resultSpan struct {
	turns  []Turn
	last   int
	worked bool
	landed []Landing
}

type Turn struct {
	Turn         int
	UserPrompted bool
	Commits      []string
}

type Owner struct {
	Worktree string
	Card     bool
}

type workReader struct {
	*Log
	owner Owner
	late  *TurnFacts
}

func (w workReader) results(turns []Turn) []Result {
	var out []Result
	for _, span := range w.spans(turns) {
		if span.last > 0 {
			out = append(out, w.result(span))
		}
	}
	if n := len(out); n > 0 && w.late != nil && w.late.Turn == out[n-1].Turn {
		w.refresh(&out[n-1])
	}
	return out
}

func (w workReader) spans(turns []Turn) []resultSpan {
	turns = slices.Clone(turns)
	slices.SortStableFunc(turns, func(x, y Turn) int { return cmp.Compare(x.Turn, y.Turn) })
	var spans []resultSpan
	for _, t := range turns {
		if n := len(spans); n == 0 || t.UserPrompted && len(spans[n-1].landed) > 0 {
			spans = append(spans, resultSpan{})
		}
		span := &spans[len(spans)-1]
		span.turns = append(span.turns, t)
		landed := false
		for _, l := range w.landings {
			if l.turn == t.Turn {
				span.landed, landed = append(span.landed, l), true
			}
		}
		changed := landed || w.changed(t)
		span.worked = span.worked || changed
		if changed || slices.ContainsFunc(w.words, func(r Words) bool { return r.turn == t.Turn }) {
			span.last = t.Turn
		}
	}
	return spans
}

func (w workReader) changed(t Turn) bool {
	judged, changed := false, false
	for _, f := range w.facts {
		if f.Turn == t.Turn && f.Changed != nil {
			judged, changed = true, changed || *f.Changed
		}
	}
	if judged {
		return changed
	}
	branched := w.owner.Card || MainCheckout(w.owner.Worktree) != w.owner.Worktree
	return branched && len(t.Commits) > 0 || len(w.ownEdits(t.Turn)) > 0
}

func (w workReader) ownEdits(turn int) []string {
	var out []string
	for _, path := range w.edits[turn] {
		if w.placeOf(path) != "" {
			out = append(out, path)
		}
	}
	return out
}

func (w workReader) placeOf(path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(w.owner.Worktree, path)
	}
	place := ""
	for _, root := range append([]string{w.owner.Worktree}, w.treePaths()...) {
		if len(root) > len(place) && strings.HasPrefix(path, root+"/") {
			place = root
		}
	}
	if place == "" || MainCheckout(strings.TrimPrefix(path, place)) != strings.TrimPrefix(path, place) {
		return ""
	}
	return place
}

func (w *Log) treePaths() []string {
	out := make([]string, 0, len(w.trees))
	for _, t := range w.trees {
		out = append(out, t.Path)
	}
	return out
}

func (w workReader) result(span resultSpan) Result {
	r := Result{Turn: span.last, Since: span.turns[0].Turn, Changed: span.worked, Words: w.wordsOf(span), Landings: w.shown(span.landed)}
	landedAt := 0
	for _, l := range span.landed {
		landedAt = max(landedAt, l.turn)
	}
	var tests *TestFact
	edited := map[string]bool{}
	for _, t := range span.turns {
		judged := false
		for _, f := range w.facts {
			if f.Turn != t.Turn {
				continue
			}
			if f.Branch != nil {
				r.Branch = f.Branch
				if len(f.Branch.Files) == 0 || t.Turn <= landedAt {
					r.Branch = nil
				}
			}
			tests = cmp.Or(f.Tests, tests)
			judged = judged || f.Changed != nil
			for _, path := range f.Edited {
				edited[path] = true
			}
		}
		if !judged {
			for _, path := range w.ownEdits(t.Turn) {
				edited[path] = true
			}
		}
	}
	r.Edited = len(edited)
	r.settle(tests, w.runsOf(span))
	return r
}

func (w workReader) refresh(r *Result) {
	if w.late.Branch != nil && (r.Branch != nil || len(r.Landings) == 0) {
		r.Branch = w.late.Branch
	}
	if w.late.Tests != nil {
		runs := slices.DeleteFunc(slices.Clone(w.runs), func(run testRun) bool { return run.turn < r.Since })
		r.settle(w.late.Tests, runs)
	}
}

func (r *Result) settle(tests *TestFact, runs []testRun) {
	r.Files, r.UI = nil, false
	switch {
	case len(r.Landings) > 0:
		r.Files, r.UI = landedFiles(r.Landings)
		r.Tests = landedTests(r.Landings, tests)
	default:
		if r.Branch != nil {
			r.Files, r.UI = r.Branch.Files, r.Branch.UI
		}
		r.Tests = branchTests(r.Branch, tests, runs)
	}
}

func (w workReader) runsOf(span resultSpan) []testRun {
	first, last := span.turns[0].Turn, span.turns[len(span.turns)-1].Turn
	var out []testRun
	for _, r := range w.runs {
		if r.turn >= first && r.turn <= last {
			out = append(out, r)
		}
	}
	return out
}

func (w workReader) wordsOf(span resultSpan) *Words {
	var words *Words
	for i := range w.words {
		if r := &w.words[i]; r.turn >= span.turns[0].Turn && r.turn <= span.turns[len(span.turns)-1].Turn {
			words = r
		}
	}
	if words == nil {
		return nil
	}
	for _, t := range span.turns {
		if t.Turn > words.turn && t.UserPrompted && w.changed(t) {
			return nil
		}
	}
	return words
}

func (w workReader) shown(landed []Landing) []ShownLanding {
	var out, side []ShownLanding
	for i, l := range landed {
		if slices.ContainsFunc(landed[i+1:], func(later Landing) bool { return later.Source != "" && later.Source == l.Into }) {
			continue
		}
		one := ShownLanding{Landing: l, Fact: w.landingFact(l.Commit)}
		if one.Fact != nil {
			one.Default = one.Default || one.Fact.Default
			one.Main = one.Fact.Main
		}
		if one.Default {
			one.Main = ""
			out = append(out, one)
			continue
		}
		if w.wentOn(l) {
			one.Main = MainYes
		}
		side = append(side, one)
	}
	return append(out, side...)
}

func (w workReader) wentOn(l Landing) bool {
	i := slices.IndexFunc(w.landings, func(o Landing) bool { return o.Commit == l.Commit })
	return slices.ContainsFunc(w.landings[i+1:], func(later Landing) bool {
		fact := w.landingFact(later.Commit)
		return later.Source == l.Into && (later.Default || fact != nil && fact.Default)
	})
}

func (w workReader) landingFact(commit string) *LandingFact {
	var found *LandingFact
	facts := w.facts
	if w.late != nil {
		facts = append(slices.Clip(facts), *w.late)
	}
	for i := range facts {
		for j := range facts[i].Landings {
			if facts[i].Landings[j].Commit == commit {
				found = &facts[i].Landings[j]
			}
		}
	}
	return found
}

func landedFiles(landings []ShownLanding) ([]FileStat, bool) {
	at := map[string]int{}
	var out []FileStat
	ui := false
	for _, l := range landings {
		if l.Fact == nil {
			return nil, false
		}
		ui = ui || l.Fact.UI
		for _, f := range l.Fact.Files {
			i, ok := at[f.Path]
			if !ok {
				i = len(out)
				at[f.Path] = i
				out = append(out, FileStat{Path: f.Path})
			}
			out[i].Added += f.Added
			out[i].Removed += f.Removed
		}
	}
	return out, ui
}

func landedTests(landings []ShownLanding, tests *TestFact) TestsWord {
	w := TestsWord{State: TestsPassed}
	for _, l := range landings {
		if l.Tested {
			w.Passed++
			w.Note = l.Note
			continue
		}
		w.Missing++
	}
	switch {
	case w.Passed == 0 && tests != nil && !tests.Script:
		return TestsWord{State: TestsNone}
	case w.Passed == 0:
		return TestsWord{State: TestsNotRun}
	case w.Missing > 0:
		w.State, w.Note = TestsPartly, ""
	case w.Passed > 1:
		w.Note = ""
	}
	return w
}

func branchTests(branch *BranchWork, tests *TestFact, runs []testRun) TestsWord {
	switch {
	case tests != nil && !tests.Script:
		return TestsWord{State: TestsNone}
	case tests != nil && tests.Outcome == TestsPassed:
		return TestsWord{State: TestsPassed, Note: tests.Note}
	case tests != nil && tests.Outcome != "":
		return TestsWord{State: TestsFailed}
	case tests != nil && tests.Before:
		return TestsWord{State: TestsStale}
	case branch == nil:
		return TestsWord{State: TestsNotRun}
	}
	state := TestsNotRun
	for _, run := range runs {
		switch same := strings.HasPrefix(branch.Tree, run.tree); {
		case same && run.passed:
			state = TestsPassed
		case same && state != TestsPassed:
			state = TestsFailed
		case !same && run.passed && state == TestsNotRun:
			state = TestsStale
		}
	}
	return TestsWord{State: state}
}
