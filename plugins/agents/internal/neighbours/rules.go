// Package neighbours knows which open sessions change the same files, and what each of them was told about it.
package neighbours

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

const (
	// TouchedAge is how long the changed files of a worktree count when nothing says that they changed.
	TouchedAge = 2 * time.Minute

	overlapsAge    = 10 * time.Second
	viewAge        = 2 * time.Second
	listRefreshAge = time.Second

	sessionsShown = 4
	filesShown    = 10

	keySep = "\x00"
)

// Session is what the module must know about an open session. Above holds the ids of its ancestors.
type Session struct {
	ID       string
	Title    string
	Worktree string
	Created  time.Time
	Above    []string
}

// Facts are the reasons why a session is nobody's neighbour.
type Facts struct {
	Closed   bool
	Aside    bool
	Gate     bool // it reviews a landing
	Unlisted bool
	GateRun  bool // it is a node of an open gate run
}

// Work says where a session works: the main checkout of the repo, the worktree, its branch and the base of that branch.
type Work struct {
	Repo    string
	Tree    string
	Branch  string
	Default string
	Base    string
}

type stateKey struct {
	head    string
	branch  string
	base    string
	baseTip string
	index   string
	moves   uint64
}

// State is a worktree at one moment, before its files are compared.
type State struct {
	Work
	OK   bool
	path string
	key  stateKey
}

// Touched holds the files that a worktree changes against its base.
type Touched struct {
	Work
	OK        bool
	Files     []string
	at        time.Time
	key       stateKey
	head      string
	baseTip   string
	mergeBase string
	untracked []string
}

type Member struct {
	Session Session
	State   State
	Touched Touched
}

// Set holds the open sessions that are compared with each other.
type Set []Member

// Neighbour is a session that changes the same Files.
type Neighbour struct {
	Session
	Branch    string
	Files     []string
	mergeBase string
	untracked []string
}

// Entry is a neighbour as a record and the session list keep it.
type Entry struct {
	Session string   `json:"session"`
	Branch  string   `json:"branch,omitempty"`
	Files   []string `json:"files"`
	More    int      `json:"more,omitempty"`
}

type ages struct {
	touched  time.Duration
	overlaps time.Duration
	view     time.Duration
}

type candidate struct {
	Neighbour
	touched Touched
}

func agesFor(touched time.Duration) ages {
	return ages{touched: touched, overlaps: min(touched, overlapsAge), view: min(touched, viewAge)}
}

func (k stateKey) git() stateKey {
	k.moves = 0
	return k
}

func (a ages) fresh(t Touched, key stateKey, exact bool, now time.Time) bool {
	age := now.Sub(t.at)
	if age >= a.touched || !t.OK && age >= a.overlaps {
		return false
	}
	return t.key == key || !exact && age < a.overlaps && t.key.git() == key.git()
}

func (a ages) viewFresh(at, moved time.Time, exact bool, now time.Time) bool {
	return now.Sub(at) < a.view && (!exact || at.After(moved))
}

func (a ages) viewKept(at, now time.Time) bool {
	return now.Sub(at) < max(a.view, overlapsAge)
}

func (a ages) listStale(passed, now time.Time) bool {
	return now.Sub(passed) >= max(a.overlaps, listRefreshAge)
}

func Candidate(f Facts) bool {
	return f == Facts{}
}

// SameRepo leaves out only a session that is known to work in another repo.
func SameRepo(own, repo string) bool {
	return repo == "" || own == "" || own == repo
}

func (w Work) OnBranch() bool {
	return w.Branch != "" && w.Branch != w.Default
}

// beside says that the other one works in the same repo, in its own worktree, on a branch that does not start from ours.
func (w Work) beside(other Work) bool {
	return other.Repo == w.Repo && other.Tree != w.Tree && other.OnBranch() && other.Base != w.Branch
}

// Pairs says that the session can have a neighbour at all, before any files are compared.
func (set Set) Pairs(self State) bool {
	return slices.ContainsFunc(set, func(m Member) bool { return m.State.OK && self.beside(m.State.Work) })
}

func (set Set) Of(id string) (Member, bool) {
	i := slices.IndexFunc(set, func(m Member) bool { return m.Session.ID == id })
	if i < 0 {
		return Member{}, false
	}
	return set[i], true
}

func related(a, b Session) bool {
	return slices.Contains(a.Above, b.ID) || slices.Contains(b.Above, a.ID)
}

// candidates finds the neighbours, but does not know yet whose branch is landed. A branch that is our own base is none, which Pairs does not check.
func (set Set) candidates(self Session, work Work, files []string) []candidate {
	var out []candidate
	for _, m := range set {
		t := m.Touched
		if m.Session.ID == self.ID || !t.OK || !work.beside(t.Work) || t.Branch == work.Base || related(self, m.Session) {
			continue
		}
		if shared := common(files, t.Files); len(shared) > 0 {
			n := Neighbour{Session: m.Session, Branch: t.Branch, Files: shared, mergeBase: t.mergeBase, untracked: common(shared, t.untracked)}
			out = append(out, candidate{n, t})
		}
	}
	return out
}

// unlanded drops the neighbours whose branch is landed and puts the oldest session first.
func unlanded(found []candidate, landed []bool) []Neighbour {
	var out []Neighbour
	for i, c := range found {
		if !landed[i] {
			out = append(out, c.Neighbour)
		}
	}
	slices.SortFunc(out, func(x, y Neighbour) int {
		return cmp.Or(x.Created.Compare(y.Created), strings.Compare(x.ID, y.ID))
	})
	return out
}

// common needs the other list sorted.
func common(files, other []string) []string {
	var out []string
	for _, f := range files {
		if _, found := slices.BinarySearch(other, f); found {
			out = append(out, f)
		}
	}
	return out
}

type pairKey func(n Neighbour, file string) string

func sessionPairKey(n Neighbour, file string) string {
	return n.ID + keySep + file
}

// childPairKey is the same for both sessions of a pair, so their parent hears about it once.
func childPairKey(child string) pairKey {
	return func(n Neighbour, file string) string {
		return min(child, n.ID) + keySep + max(child, n.ID) + keySep + file
	}
}

func newPairs(told []string, key pairKey, ns []Neighbour) []Neighbour {
	var out []Neighbour
	for _, n := range ns {
		files := slices.DeleteFunc(slices.Clone(n.Files), func(f string) bool { return slices.Contains(told, key(n, f)) })
		if len(files) == 0 {
			continue
		}
		n.Files, n.untracked = files, common(files, n.untracked)
		out = append(out, n)
	}
	return out
}

func shownPairs(ns []Neighbour) (shown []Neighbour, more int) {
	shown = slices.Clone(ns[:min(len(ns), sessionsShown)])
	for i, n := range shown {
		files := clipFiles(n.Files)
		shown[i].Files, shown[i].untracked = files, common(files, n.untracked)
	}
	return shown, len(ns) - len(shown)
}

func clipFiles(files []string) []string {
	return files[:min(len(files), filesShown)]
}

func toldKeys(ns []Neighbour, key pairKey) []string {
	var out []string
	for _, n := range ns {
		for _, f := range n.Files {
			out = append(out, key(n, f))
		}
	}
	return out
}

func keyIDs(key string) []string {
	parts := strings.Split(key, keySep)
	return parts[:len(parts)-1]
}

// ToldIDs lists the sessions that the told pairs name.
func ToldIDs(keys []string) []string {
	var out []string
	for _, key := range keys {
		out = append(out, keyIDs(key)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Told adds the pairs of keys to the told ones and drops the pairs of sessions that are gone.
func Told(told, keys []string, gone map[string]bool) []string {
	all := slices.Concat(told, keys)
	slices.Sort(all)
	return slices.DeleteFunc(slices.Compact(all), func(key string) bool {
		return slices.ContainsFunc(keyIDs(key), func(id string) bool { return gone[id] })
	})
}

// Entries keep all files of each neighbour.
func Entries(ns []Neighbour) []Entry {
	var out []Entry
	for _, n := range ns {
		out = append(out, Entry{Session: n.ID, Branch: n.Branch, Files: n.Files})
	}
	return out
}

func clipEntries(all []Entry) []Entry {
	out := slices.Clone(all)
	for i, e := range out {
		out[i].Files = clipFiles(e.Files)
		out[i].More = len(e.Files) - len(out[i].Files)
	}
	return out
}

func sameEntries(a, b []Entry) bool {
	return slices.EqualFunc(a, b, func(x, y Entry) bool {
		return x.Session == y.Session && x.Branch == y.Branch && x.More == y.More && slices.Equal(x.Files, y.Files)
	})
}
