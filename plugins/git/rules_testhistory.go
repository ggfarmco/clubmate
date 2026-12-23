package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/internal/plural"
)

const (
	flakyMaxTests = 5
	flakyFact     = "%s failed and then passed on the same code on %s in the last %d days."
)

type failRecord struct {
	Repo      string       `json:"repo"`
	Tree      string       `json:"tree"`
	Script    string       `json:"script"`
	Base      string       `json:"base"`
	Copied    bool         `json:"copy,omitempty"`
	Untracked bool         `json:"untracked,omitempty"`
	At        time.Time    `json:"at"`
	TimedOut  bool         `json:"timedOut,omitempty"`
	Note      string       `json:"note,omitempty"`
	Session   string       `json:"session,omitempty"`
	TopTests  int          `json:"topTests"`
	Tests     []failedName `json:"tests"`
}

type flakyTest struct {
	failedName
	trees int
}

type runKey struct {
	key string
	id  string
	at  int64
}

func runKeys(prefix string, keys []string, now time.Time) ([]runKey, []string) {
	oldest := now.Add(-landTestKeep).Unix()
	var fresh []runKey
	var old []string
	for _, key := range keys {
		stamp, rest, _ := strings.Cut(strings.TrimPrefix(key, prefix), "-")
		at, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || at < oldest {
			old = append(old, key)
			continue
		}
		id, _, _ := strings.Cut(rest, "-")
		fresh = append(fresh, runKey{key: key, id: id, at: at})
	}
	return fresh, old
}

func historyKeys(fails, passes []runKey, own string) ([]string, []string) {
	lastPass := map[string]int64{}
	for _, pass := range passes {
		lastPass[pass.id] = max(lastPass[pass.id], pass.at)
	}
	paired := map[string]bool{}
	var failKeys, passKeys []string
	for _, fail := range fails {
		at, passed := lastPass[fail.id]
		if passed = passed && at >= fail.at; passed {
			paired[fail.id] = true
		}
		if passed || fail.id == own {
			failKeys = append(failKeys, fail.key)
		}
	}
	for _, pass := range passes {
		if paired[pass.id] {
			passKeys = append(passKeys, pass.key)
		}
	}
	return failKeys, passKeys
}

func failedBefore(repo, tree string, failed []failedName, fails []failRecord) []string {
	seen := map[failedName]bool{}
	for _, fail := range fails {
		if fail.Repo != repo || fail.Tree != tree {
			continue
		}
		for _, test := range fail.Tests {
			seen[failedName{Package: test.Package, Name: topName(test.Name)}] = true
		}
	}
	var names []string
	for _, test := range failed {
		name := topName(test.Name)
		if seen[failedName{Package: test.Package, Name: name}] && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func flakyTests(repo string, failed []failedName, fails []failRecord, passes []testReceipt, now time.Time) []flakyTest {
	trees := map[failedName]map[string]bool{}
	for _, fail := range fails {
		if fail.Repo != repo || !slices.ContainsFunc(passes, func(pass testReceipt) bool { return flakyPair(fail, pass, now) }) {
			continue
		}
		for _, test := range fail.Tests {
			if trees[test] == nil {
				trees[test] = map[string]bool{}
			}
			trees[test][fail.Tree] = true
		}
	}
	var flaky []flakyTest
	for _, test := range failed {
		if n := len(trees[test]); n > 0 {
			flaky = append(flaky, flakyTest{failedName: test, trees: n})
		}
	}
	return flaky
}

func flakyPair(fail failRecord, pass testReceipt, now time.Time) bool {
	return fail.TopTests <= flakyMaxTests && !fail.Untracked && !pass.Untracked &&
		fail.Repo == pass.Repo && fail.Tree == pass.Tree && fail.Script == pass.Script &&
		fail.Base == pass.Base && fail.Copied == pass.Copied &&
		pass.At.After(fail.At) && now.Sub(fail.At) <= landTestKeep
}

func flakyLines(flaky []flakyTest) string {
	lines := make([]string, len(flaky))
	sizes := make([]int, len(flaky))
	for i, test := range flaky {
		name := test.Name
		if test.Package != "" {
			name += " (" + test.Package + ")"
		}
		lines[i] = "\n" + fmt.Sprintf(flakyFact, name, plural.N(test.trees, "tree"), int(landTestKeep.Hours()/24))
		sizes[i] = len(lines[i])
	}
	shown := fitting(sizes)
	text := strings.Join(lines[:shown], "")
	if hidden := len(lines) - shown; hidden > 0 {
		text += fmt.Sprintf("\nThe same is true of %s.", plural.N(hidden, "more test"))
	}
	return text
}
