package main

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"

	"clubmate/plugins/agents/internal/transcript"
)

const (
	kindLanded      = "landed"
	kindWorkTree    = "work-tree"
	kindResult      = "result"
	kindResultFacts = "result-facts"

	resultTool      = "mcp__" + mcpName + "__agents_result"
	landTool        = "mcp__" + mcpName + "__git_land"
	testTool        = "mcp__" + mcpName + "__git_test"
	worktreeNewTool = "mcp__" + mcpName + "__git_worktree_new"
)

var failedTreeRe = regexp.MustCompile(`failed on tree ([0-9a-f]{7,40})`)

func applyWork(w *transcript.Log, e envelope) (kept bool) {
	switch e.Kind {
	case kindLanded:
		var l transcript.Landing
		if json.Unmarshal(e.Payload, &l) == nil && l.Commit != "" {
			w.Landed(e.Turn, l)
			return true
		}
	case kindWorkTree:
		var t transcript.Tree
		if json.Unmarshal(e.Payload, &t) == nil && t.Path != "" {
			w.Made(t)
		}
	case kindResult:
		var r transcript.Words
		if json.Unmarshal(e.Payload, &r) == nil {
			w.Wrote(e.Turn, r)
			return true
		}
	case kindResultFacts:
		var f transcript.TurnFacts
		if json.Unmarshal(e.Payload, &f) == nil {
			w.Noted(f)
		}
	}
	return false
}

func deriveWork(w *transcript.Log, worktree string, en *entry) {
	name := en.toolName
	if name != landTool && name != testTool && name != worktreeNewTool {
		return
	}
	f, _, _ := parseTool(en.Tool)
	if f.Status != "completed" && f.Status != "failed" {
		return
	}
	var text string
	for _, c := range f.Content {
		text = cmp.Or(text, c.Content.Text)
	}
	done := f.Status == "completed"
	switch {
	case name == testTool:
		deriveTest(w, en.Turn, text, done)
	case !done:
	case name == landTool:
		deriveLanding(w, worktree, en.Turn, text)
	default:
		branch, _ := f.RawInput["branch"].(string)
		if repo := transcript.MainCheckout(worktree); repo != "" && branch != "" {
			w.MadeByTool(transcript.Tree{Path: filepath.Join(repo, worktreesDir, branch), Branch: branch})
		}
	}
}

func deriveTest(w *transcript.Log, turn int, text string, done bool) {
	if done {
		var out struct {
			Tree string `json:"tree"`
		}
		if json.Unmarshal([]byte(text), &out) == nil && out.Tree != "" {
			w.Ran(turn, out.Tree, true)
		}
		return
	}
	if m := failedTreeRe.FindStringSubmatch(text); m != nil {
		w.Ran(turn, m[1], false)
	}
}

func deriveLanding(w *transcript.Log, worktree string, turn int, text string) {
	var out struct {
		Commit string `json:"commit"`
		Into   string `json:"into"`
		Source string `json:"source"`
	}
	if json.Unmarshal([]byte(text), &out) != nil || out.Commit == "" || out.Into == "" {
		return
	}
	w.LandedByTool(turn, transcript.Landing{Commit: out.Commit, Into: out.Into, Source: out.Source, Repo: transcript.MainCheckout(worktree)})
}
