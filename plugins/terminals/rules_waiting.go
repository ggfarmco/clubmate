package main

import (
	"maps"

	"clubmate/pkg/contract"
)

type editorLink struct {
	Session string `json:"session"`
	Root    string `json:"root"`
	From    string `json:"-"`
	Nvim    bool   `json:"-"`
}

type asks struct {
	seq   int64
	roots map[string]bool
}

func workFrom(r record, session string, links []editorLink) (path string, linked bool) {
	for _, l := range links {
		if l.Session == session && l.Root != "" {
			return l.Root, true
		}
	}
	return r.Root, false
}

func waitingRoots(list []contract.Activity, real func(string) string) map[string]bool {
	out := map[string]bool{}
	for _, act := range list {
		if act.Kind != contract.ActivitySession || act.State != contract.StateNeedsYou {
			continue
		}
		root := act.Root
		if root != "" {
			root = real(root)
		}
		out[root] = true
	}
	return out
}

func dottedRoots(waiting map[string]bool, home string) map[string]bool {
	if !waiting[""] || home == "" {
		return waiting
	}
	out := maps.Clone(waiting)
	out[home] = true
	return out
}
