package transcript

import (
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	worktreesDir       = ".worktrees"
	claudeWorktreesDir = ".claude/worktrees"
)

type Landing struct {
	Commit     string `json:"commit"`
	Into       string `json:"into"`
	Default    bool   `json:"default,omitempty"`
	Source     string `json:"source,omitempty"`
	Repo       string `json:"repo,omitempty"`
	SourceTree string `json:"sourceTree,omitempty"`
	Tested     bool   `json:"tested,omitempty"`
	Note       string `json:"note,omitempty"`

	turn    int
	derived bool
}

type Tree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`

	derived bool
}

type Words struct {
	Changed string      `json:"changed"`
	Check   []string    `json:"check,omitempty"`
	NotDone []string    `json:"notDone,omitempty"`
	Shots   []sdui.Shot `json:"shots,omitempty"`

	turn int
}

type TurnFacts struct {
	Turn     int           `json:"turn"`
	Changed  *bool         `json:"changed,omitempty"`
	Landings []LandingFact `json:"landings,omitempty"`
	Branch   *BranchWork   `json:"branch,omitempty"`
	Edited   []string      `json:"edited,omitempty"`
	Tests    *TestFact     `json:"tests,omitempty"`
}

type LandingFact struct {
	Commit  string     `json:"commit"`
	Subject string     `json:"subject"`
	Files   []FileStat `json:"files,omitempty"`
	Default bool       `json:"default,omitempty"`
	Main    string     `json:"main,omitempty"`
	UI      bool       `json:"ui,omitempty"`
}

type BranchWork struct {
	Path  string     `json:"path"`
	Name  string     `json:"name"`
	Head  string     `json:"head"`
	Tree  string     `json:"tree"`
	Files []FileStat `json:"files,omitempty"`
	Own   bool       `json:"own,omitempty"`
	Main  string     `json:"main,omitempty"`
	UI    bool       `json:"ui,omitempty"`
}

type TestFact struct {
	Script  bool   `json:"script,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Note    string `json:"note,omitempty"`
	Before  bool   `json:"before,omitempty"`
}

type FileStat struct {
	Path    string `json:"path"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

type testRun struct {
	turn   int
	tree   string
	passed bool
}

type Log struct {
	landings []Landing
	trees    []Tree
	words    []Words
	facts    []TurnFacts
	edits    map[int][]string
	runs     []testRun

	landedRuns int

	results []Result
	ready   bool
}

type Seen struct {
	Landings []Landing
	Trees    []Tree
	Last     *BranchWork
	Tests    *TestFact
	Edits    map[string][]string
	Known    map[string]LandingFact
}

func (w *Log) Landed(turn int, l Landing) {
	l.turn = turn
	w.land(l)
}

func (w *Log) LandedByTool(turn int, l Landing) {
	fresh := w.runs[w.landedRuns:]
	l.turn, l.derived = turn, true
	l.Tested = len(fresh) > 0 && fresh[len(fresh)-1].passed
	w.land(l)
	w.landedRuns = len(w.runs)
}

func (w *Log) Made(t Tree) {
	w.addTree(t)
}

func (w *Log) MadeByTool(t Tree) {
	t.derived = true
	w.addTree(t)
}

func (w *Log) Wrote(turn int, r Words) {
	r.turn = turn
	w.words = append(w.words, r)
}

func (w *Log) Noted(f TurnFacts) {
	w.facts = append(w.facts, f)
}

func (w *Log) Ran(turn int, tree string, passed bool) {
	w.runs = append(w.runs, testRun{turn: turn, tree: tree, passed: passed})
}

func (w *Log) Edited(turn int, paths []string) {
	for _, path := range paths {
		if w.edits == nil {
			w.edits = map[int][]string{}
		}
		if !slices.Contains(w.edits[turn], path) {
			w.edits[turn] = append(w.edits[turn], path)
		}
	}
}

func (w *Log) Rewind(from int) {
	w.landings = slices.DeleteFunc(slices.Clone(w.landings), func(l Landing) bool { return l.turn >= from })
	w.words = slices.DeleteFunc(slices.Clone(w.words), func(r Words) bool { return r.turn >= from })
	w.facts = slices.DeleteFunc(slices.Clone(w.facts), func(f TurnFacts) bool { return f.Turn >= from })
	w.runs = slices.DeleteFunc(slices.Clone(w.runs), func(r testRun) bool { return r.turn >= from })
	w.landedRuns = min(w.landedRuns, len(w.runs))
	maps.DeleteFunc(w.edits, func(turn int, _ []string) bool { return turn >= from })
}

func (w *Log) Stale() {
	w.ready = false
}

func (w *Log) Ready() bool {
	return w.ready
}

func (w *Log) Read(o Owner, turns []Turn, late *TurnFacts) {
	w.results, w.ready = workReader{Log: w, owner: o, late: late}.results(turns), true
}

func (w *Log) Results() []Result {
	return w.results
}

func (w *Log) ShotFiles() []string {
	var out []string
	for _, r := range w.words {
		for _, shot := range r.Shots {
			out = append(out, shot.After.Path)
			if shot.Before != nil {
				out = append(out, shot.Before.Path)
			}
		}
	}
	return out
}

func (w *Log) Seen(o Owner, turn int, late *TurnFacts) Seen {
	r := workReader{Log: w, owner: o}
	seen := Seen{Landings: slices.Clone(w.landings), Trees: slices.Clone(w.trees), Edits: map[string][]string{}, Known: map[string]LandingFact{}}
	for _, path := range r.ownEdits(turn) {
		place := r.placeOf(path)
		seen.Edits[place] = append(seen.Edits[place], path)
	}
	facts := w.facts
	if late != nil {
		facts = append(slices.Clip(facts), TurnFacts{Landings: late.Landings})
	}
	for _, f := range facts {
		if f.Branch != nil {
			seen.Last = f.Branch
		}
		if f.Tests != nil {
			seen.Tests = f.Tests
		}
		for _, l := range f.Landings {
			seen.Known[l.Commit] = l
		}
	}
	return seen
}

func (w *Log) land(l Landing) {
	i := slices.IndexFunc(w.landings, func(o Landing) bool { return o.Commit == l.Commit })
	switch {
	case i < 0:
		w.landings = append(w.landings, l)
	case w.landings[i].derived && !l.derived:
		l.turn = w.landings[i].turn
		w.landings[i] = l
	}
}

func (w *Log) addTree(t Tree) {
	i := slices.IndexFunc(w.trees, func(o Tree) bool { return o.Path == t.Path })
	if i >= 0 && t.derived {
		return
	}
	if i >= 0 {
		w.trees = slices.Delete(w.trees, i, i+1)
	}
	w.trees = append(w.trees, t)
}

func MainCheckout(dir string) string {
	for _, nested := range []string{claudeWorktreesDir, worktreesDir} {
		if repo, _, ok := strings.Cut(dir, "/"+nested+"/"); ok {
			return repo
		}
	}
	return dir
}
