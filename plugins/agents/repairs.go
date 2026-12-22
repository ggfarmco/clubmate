package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/agents/internal/repairs"
)

func landingRepo(l landingOutcome) string {
	if l.Repo != "" {
		return l.Repo
	}
	sep := string(filepath.Separator)
	if i := strings.Index(l.Worktree, sep+worktreesDir+sep); i >= 0 {
		return l.Worktree[:i]
	}
	return l.Worktree
}

func repairScopes(landings []outcomeEntry) []repairs.Scope {
	first := map[[2]string]time.Time{}
	for _, e := range landings {
		repo := landingRepo(*e.Landing)
		if repo == "" || e.Landing.Into == "" {
			continue
		}
		key := [2]string{repo, e.Landing.Into}
		if at, ok := first[key]; !ok || e.At.Before(at) {
			first[key] = e.At
		}
	}
	var out []repairs.Scope
	for key, at := range first {
		if _, err := os.Stat(key[0]); errors.Is(err, os.ErrNotExist) {
			continue
		}
		out = append(out, repairs.Scope{Repo: key[0], Into: key[1], Since: at.Add(-time.Hour)})
	}
	slices.SortFunc(out, func(x, y repairs.Scope) int { return strings.Compare(x.Repo+x.Into, y.Repo+y.Into) })
	return out
}

func (a *app) refreshRepairs(landings []outcomeEntry) bool {
	if a.repairs == nil {
		return false
	}
	scopes := repairScopes(landings)
	if len(scopes) == 0 {
		return false
	}
	started, running := a.repairs.Start(time.Now())
	if started {
		go a.repairs.Scan(scopes)
	}
	return running
}
