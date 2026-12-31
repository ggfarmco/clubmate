package main

import (
	"path/filepath"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/gitrepo"
)

const (
	keptEvery = time.Minute
	keptAfter = 10 * time.Minute
)

func keptDue(last time.Time, onScreen bool, now time.Time) (time.Time, bool) {
	if onScreen || last.IsZero() {
		return now, false
	}
	return last, now.Sub(last) >= keptAfter
}

func showsTree(screens []contract.ClientScreen, dir string, sessions map[string]bool) bool {
	for _, s := range screens {
		for _, v := range s.Params {
			if sessions[v] || filepath.IsAbs(v) && gitrepo.Within(gitrepo.Canonical(v), dir) {
				return true
			}
		}
	}
	return false
}
