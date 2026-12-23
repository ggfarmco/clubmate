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

func (s *session) applyWork(e envelope) {
	w := &s.work
	switch e.Kind {
	case kindLanded:
		var l transcript.Landing
		if json.Unmarshal(e.Payload, &l) == nil && l.Commit != "" {
			w.Landed(e.Turn, l)
			s.turnInfo(e.Turn)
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
			s.rec.HasResult = true
			s.turnInfo(e.Turn)
		}
	case kindResultFacts:
		var f transcript.TurnFacts
		if json.Unmarshal(e.Payload, &f) == nil {
			w.Noted(f)
		}
	}
}

func (s *session) deriveWork(en *entry) {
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
		s.deriveTest(en.Turn, text, done)
	case !done:
	case name == landTool:
		s.deriveLanding(en.Turn, text)
	default:
		branch, _ := f.RawInput["branch"].(string)
		if repo := transcript.MainCheckout(s.rec.Worktree); repo != "" && branch != "" {
			s.work.MadeByTool(transcript.Tree{Path: filepath.Join(repo, worktreesDir, branch), Branch: branch})
		}
	}
}

func (s *session) deriveTest(turn int, text string, done bool) {
	if done {
		var out struct {
			Tree string `json:"tree"`
		}
		if json.Unmarshal([]byte(text), &out) == nil && out.Tree != "" {
			s.work.Ran(turn, out.Tree, true)
		}
		return
	}
	if m := failedTreeRe.FindStringSubmatch(text); m != nil {
		s.work.Ran(turn, m[1], false)
	}
}

func (s *session) deriveLanding(turn int, text string) {
	var out struct {
		Commit string `json:"commit"`
		Into   string `json:"into"`
		Source string `json:"source"`
	}
	if json.Unmarshal([]byte(text), &out) != nil || out.Commit == "" || out.Into == "" {
		return
	}
	s.work.LandedByTool(turn, transcript.Landing{Commit: out.Commit, Into: out.Into, Source: out.Source, Repo: transcript.MainCheckout(s.rec.Worktree)})
}
