package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// workFields are the fields of a reply that tell about code or sessions. The page of a person with no right to see the work hides the same.
var workFields = []string{
	"run", "runs", "ran", "deciderRun", "resultRun", "stepEndedRun", "revertRun", "landRuns", "askRuns", "execRequest", "session", "sessions",
	"repo", "branch", "base", "where", "worktree", "folder", "account", "landing", "landsIn", "commit", "pr", "revertPR",
	"path", "files", "diff", "patch", "reviews",
}

var (
	sessionAddress = regexp.MustCompile(`^` + addrSession + `:.+$`)
	markedFile     = regexp.MustCompile(` · [^,]+`)
)

// withoutWork takes the code and the sessions out of the reply of a command. It works on the reply alone: the stored card keeps them for the gate.
func withoutWork(reply any) (any, error) {
	if reply == nil {
		return nil, nil
	}
	raw, err := json.Marshal(reply)
	if err != nil {
		return nil, fmt.Errorf("read the reply: %w", err)
	}
	in := json.NewDecoder(bytes.NewReader(raw))
	in.UseNumber()
	var out any
	if err := in.Decode(&out); err != nil {
		return nil, fmt.Errorf("read the reply: %w", err)
	}
	return dropWork(out), nil
}

func dropWork(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = dropWork(v[i])
		}
	case map[string]any:
		for key, field := range v {
			text, _ := field.(string)
			switch {
			case key == "path" && strings.HasPrefix(text, paperPrefix):
			case slices.Contains(workFields, key), key == "ref" && strings.HasPrefix(text, "{"):
				delete(v, key)
			case key == "text" && v["kind"] == entryMark:
				v[key] = markWithoutWork(text)
			case key == "why" && text != "":
				v[key] = withoutPlaces(text)
			default:
				v[key] = dropWork(field)
			}
		}
	case string:
		return sessionAddress.ReplaceAllString(v, addrSession)
	}
	return v
}

// generatedPlaces are the lines that Factory writes with a branch, a commit or the words of git in them, and what stays of each for a person who may not read the work.
var generatedPlaces = []struct {
	with    *regexp.Regexp
	without string
}{
	{regexp.MustCompile(`(#\d+) was merged into \S+ as .*?, and then the user took it back`), "$1 was merged, and then the user took it back"},
	{regexp.MustCompile(`(#\d+) is in \S+ as .*?, not in \S+, where this card merges`), "$1 is in another branch than the one where this card merges"},
	{regexp.MustCompile(`(#\d+) is in \S+ as .*?\. Merge \S+ into your branch: \S+ may not have it`), "$1 is merged"},
	{regexp.MustCompile(`(#\d+) is in \S+ as [0-9a-f]+(?:(?:, | and )[0-9a-f]+)*`), "$1 is merged"},
	{regexp.MustCompile(` It reaches \S+ with (#\d+)`), " It comes with $1"},
	{regexp.MustCompile(`(?s)^(` + strings.TrimSuffix(whyNoEpicBranch, ": ") + `): .*`), "$1"},
	{regexp.MustCompile(`there is no branch \S+ on this Mac any more`), "its branch is not on this Mac any more"},
	{regexp.MustCompile(`(?s)Clubmate could not open \S+ in a folder of its own: .*`), "Clubmate could not open its branch in a folder of its own"},
	{regexp.MustCompile(`\bepic/\d+-[\w-]+`), "the shared branch"},
}

// markedPlaces are the marks that are only about a place. They never stand inside other words.
var markedPlaces = []struct {
	with    *regexp.Regexp
	without string
}{
	{regexp.MustCompile(`(?s)^made the branch .+`), "made the shared branch"},
	{regexp.MustCompile(`(?s)^set the branch: .+`), "set the branch"},
	{regexp.MustCompile(`(?s)^\S+ keeps its worktree: .*`), "the shared branch keeps its worktree"},
	{regexp.MustCompile(`(^|, )conflicts with [^,\s]+`), "${1}has conflicts"},
	{regexp.MustCompile(`^landed [0-9a-f]+`), "landed the change"},
	{regexp.MustCompile(`^revert landed [0-9a-f]+`), "revert landed"},
}

func withoutPlaces(text string) string {
	for _, p := range generatedPlaces {
		text = p.with.ReplaceAllString(text, p.without)
	}
	return text
}

func eachWithoutPlaces(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = withoutPlaces(l)
	}
	return out
}

func markWithoutWork(text string) string {
	for _, p := range markedPlaces {
		text = p.with.ReplaceAllString(text, p.without)
	}
	return withoutPlaces(markWithoutFiles(text))
}

// withoutWork is the entry for a person who may not read the work. What people and agents wrote in a post stays as it is.
func (e Entry) withoutWork() Entry {
	if e.Kind == entryMark {
		e.Text = markWithoutWork(e.Text)
	}
	e.Why = withoutPlaces(e.Why)
	return e
}

// withoutPlaces takes branches and commits out of why the card stands.
func (c Card) withoutPlaces() Card {
	c.Why = withoutPlaces(c.Why)
	if c.Stuck != nil {
		stuck := *c.Stuck
		stuck.Why = withoutPlaces(stuck.Why)
		c.Stuck = &stuck
	}
	if g := c.YesGone; g != nil {
		gone := *g
		gone.Why = withoutPlaces(gone.Why)
		c.YesGone = &gone
	}
	c.PR, c.RevertPR = c.PR.withoutBase(), c.RevertPR.withoutBase()
	return c
}

func (p *PullRequest) withoutBase() *PullRequest {
	if p == nil {
		return nil
	}
	out := *p
	out.Base = ""
	return &out
}

// markWithoutFiles leaves the labels of a risk mark and takes out the file that each one was found in.
func markWithoutFiles(text string) string {
	rest, ok := strings.CutPrefix(text, markOnlyYou)
	if !ok {
		return text
	}
	return markOnlyYou + markedFile.ReplaceAllString(rest, "")
}
