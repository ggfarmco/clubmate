package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/gitrepo"
)

const (
	testStateCmd   = cmdid.GitTestState
	landingFactMax = 40
	grepPathsMax   = 400
	uiImports      = `^[[:space:]]*(@[A-Za-z_]+[[:space:]]+)?import[[:space:]]+(SwiftUI|AppKit|UIKit)`
)

var (
	uiExts     = []string{".css", ".scss", ".sass", ".less", ".tsx", ".jsx", ".vue", ".svelte", ".xib", ".storyboard"}
	sourceExts = []string{".go", ".swift", ".ts", ".js", ".mjs", ".kt", ".java", ".dart", ".py", ".rb", ".php", ".cs", ".cpp", ".m", ".mm", ".rs", ".ex", ".erb"}
	uiNameRe   = regexp.MustCompile(`(?i)(view|screen|page|sheet|panel|window|widget)`)
	testNameRe = regexp.MustCompile(`(?i)(_test\.|\.test\.|\.spec\.|tests?\.swift$|(^|/)(tests?|__tests__|[a-z]*uitests|[a-z]*tests)/)`)
)

type factsJob struct {
	transcript.Seen
	host    *pluginsdk.Host
	bases   *baseCache
	rec     record
	turn    turnInfo
	results []transcript.Result
}

func (a *app) recordFacts(s *session, ended bool) {
	if !mayHaveResult(s.snapshot()) {
		return
	}
	defer s.results.HoldFacts()()
	job, ok := s.factsJob(ended)
	if !ok {
		return
	}
	job.host, job.bases = a.host, &a.baseCache
	ctx, cancel := context.WithTimeout(a.host.Own("record the facts of a turn"), checkpointLimit)
	defer cancel()
	facts := transcript.TurnFacts{Turn: job.turn.Turn}
	untested := job.addLandings(ctx, &facts)
	ok = len(facts.Landings) > 0
	if ended {
		ok = job.judgeTurn(ctx, &facts) || ok
	}
	if facts.Tests == nil && untested {
		facts.Tests = testScript(ctx, job.host, job.rec)
	}
	if !ok {
		return
	}
	s.mu.Lock()
	s.recordTurnLocked(job.turn.Turn, actorClubmate, kindResultFacts, facts)
	s.results.TurnJudged()
	s.work.Stale()
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

// factsKept says if the journal has the facts of this end.
func factsKept(log *eventLog, t turnTail) bool {
	kept := false
	err := log.Scan(func(line []byte) bool { return bytes.Contains(line, []byte(kindResultFacts)) }, func(e envelope) {
		var f transcript.TurnFacts
		if e.Kind == kindResultFacts && !e.TS.Before(t.At) && json.Unmarshal(e.Payload, &f) == nil {
			kept = kept || f.Turn == t.Turn && f.Changed != nil
		}
	})
	logError("look for the facts of a turn", err)
	return kept
}

func (a *app) refreshResult(ctx context.Context, s *session) {
	if !mayHaveResult(s.snapshot()) {
		return
	}
	defer s.results.HoldFacts()()
	job, ok := s.factsJob(false)
	if !ok || len(job.results) == 0 {
		return
	}
	job.host, job.bases = a.host, &a.baseCache
	ctx, cancel := context.WithTimeout(ctx, checkpointLimit)
	defer cancel()
	facts := job.lateFacts(ctx)
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	changed := s.results.SetLate(facts)
	if changed {
		s.work.Stale()
	}
	s.mu.Unlock()
	if changed {
		s.changed(changeUpdate, false)
	}
}

func (s *session) factsJob(ended bool) (factsJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	turns := s.turns
	if ended {
		turns = slices.DeleteFunc(slices.Clone(turns), func(t turnInfo) bool { return !t.Ended })
	}
	if len(turns) == 0 {
		return factsJob{}, false
	}
	turn := turns[len(turns)-1]
	return factsJob{rec: s.rec, turn: turn, results: s.resultsLocked(), Seen: s.work.Seen(workOwner(s.rec), turn.Turn, s.results.Late())}, true
}

func (job factsJob) addLandings(ctx context.Context, f *transcript.TurnFacts) bool {
	untested := false
	for _, l := range job.Landings {
		if _, ok := job.Known[l.Commit]; ok {
			continue
		}
		if fact, err := landingFacts(ctx, job.repoOf(l), l); err == nil {
			f.Landings = append(f.Landings, fact)
			untested = untested || !l.Tested
		}
	}
	return untested
}

func (job factsJob) repoOf(l transcript.Landing) string {
	if _, err := os.Stat(l.Repo); l.Repo != "" && err == nil {
		return l.Repo
	}
	return transcript.MainCheckout(job.rec.Worktree)
}

func (job factsJob) judgeTurn(ctx context.Context, f *transcript.TurnFacts) bool {
	place, linked := job.place()
	changed := false
	if place != "" {
		branch, err := job.branchFacts(ctx, place)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: result:", err)
			return false
		}
		if branch != nil {
			changed = job.changedBranch(ctx, branch, linked)
			if job.Last == nil || job.Last.Path != branch.Path || job.Last.Tree != branch.Tree || job.Last.Head != branch.Head {
				f.Branch = branch
			}
			if len(branch.Files) > 0 {
				f.Tests = testState(ctx, job.host, job.rec.Workspace, place, job.rec.ID)
			}
		}
	}
	for root, paths := range job.Edits {
		if root == place && job.rec.Card == nil {
			continue
		}
		kept, err := unignored(ctx, root, paths)
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: result:", err)
			return false
		}
		changed = changed || len(kept) > 0
		if root != place {
			f.Edited = append(f.Edited, kept...)
		}
	}
	slices.Sort(f.Edited)
	if f.Tests == nil && len(f.Edited) > 0 {
		f.Tests = testState(ctx, job.host, job.rec.Workspace, job.rec.Worktree, job.rec.ID)
	}
	f.Changed = &changed
	retested := job.Last != nil && f.Tests != nil && (job.Tests == nil || *job.Tests != *f.Tests)
	return changed || len(job.Edits) > 0 || retested
}

func (job factsJob) lateFacts(ctx context.Context) transcript.TurnFacts {
	newest := job.results[len(job.results)-1]
	f := transcript.TurnFacts{Turn: newest.Turn}
	landings := job.Landings[max(0, len(job.Landings)-landingFactMax):]
	shown, untested := map[string]bool{}, false
	for _, r := range job.results {
		for _, l := range r.Landings {
			shown[l.Commit] = true
		}
	}
	for _, l := range newest.Landings {
		untested = untested || !l.Tested
	}
	for _, l := range landings {
		fact, ok := job.Known[l.Commit]
		if !ok {
			var err error
			if fact, err = landingFacts(ctx, job.repoOf(l), l); err != nil {
				continue
			}
		}
		if !fact.Default && !l.Default && shown[l.Commit] {
			fact.Main = branchInMain(ctx, job.repoOf(l), l.Into)
		}
		f.Landings = append(f.Landings, fact)
	}
	if len(newest.Landings) > 0 && newest.Branch == nil {
		if untested {
			f.Tests = testScript(ctx, job.host, job.rec)
		}
		return f
	}
	place, _ := job.place()
	switch {
	case place == "" && newest.Branch != nil:
		f.Branch = goneBranch(ctx, transcript.MainCheckout(job.rec.Worktree), newest.Branch)
	case place == "":
		f.Tests = testState(ctx, job.host, job.rec.Workspace, job.rec.Worktree, job.rec.ID)
	default:
		branch, err := job.branchFacts(ctx, place)
		if err != nil || branch == nil {
			return f
		}
		if len(branch.Files) == 0 && newest.Branch != nil {
			branch = new(*newest.Branch)
		}
		if branchLanded(ctx, branch, place, branch.Head) {
			branch.Main = transcript.MainYes
		}
		f.Branch, f.Tests = branch, testState(ctx, job.host, job.rec.Workspace, place, job.rec.ID)
	}
	return f
}

func (job factsJob) place() (string, bool) {
	if linkedWorktree(job.rec.Worktree) {
		return job.rec.Worktree, true
	}
	for _, t := range slices.Backward(job.Trees) {
		if linkedWorktree(t.Path) {
			return t.Path, false
		}
	}
	return "", false
}

func (job factsJob) changedBranch(ctx context.Context, branch *transcript.BranchWork, linked bool) bool {
	switch {
	case job.rec.Card != nil:
		return len(job.turn.Commits) > 0
	case linked && job.turn.CheckpointSha != "":
		if tree, err := gitrepo.TreeOf(ctx, branch.Path, job.turn.CheckpointSha); err == nil {
			return tree != branch.Tree
		}
	}
	if job.Last == nil || job.Last.Path != branch.Path {
		return len(branch.Files) > 0
	}
	return job.Last.Tree != branch.Tree
}

func (job factsJob) branchFacts(ctx context.Context, path string) (*transcript.BranchWork, error) {
	name, err := gitrepo.Branch(ctx, path)
	if err != nil || name == "" || repocache.Detached(name) {
		return nil, err
	}
	base := job.bases.of(ctx, job.host, job.rec.Workspace, path, name)
	if base == "" {
		if base, err = localDefault(ctx, path); err != nil {
			return nil, err
		}
	}
	if base == name {
		return nil, nil
	}
	tree, head, err := gitrepo.Snapshot(ctx, path)
	if err != nil {
		return nil, err
	}
	out, err := gitrepo.Run(ctx, path, "merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("merge-base %s: %w", base, err)
	}
	fork := strings.TrimSpace(string(out))
	clean, err := gitrepo.TreeOf(ctx, path, head)
	if err != nil {
		return nil, err
	}
	b := &transcript.BranchWork{Path: path, Name: name, Head: head, Tree: tree, Own: head != fork && clean == tree}
	if b.Files, err = numstat(ctx, path, fork, tree); err != nil {
		return nil, err
	}
	for _, l := range slices.Backward(job.Landings) {
		if l.Source != name || l.SourceTree == "" {
			continue
		}
		if since, err := numstat(ctx, path, l.SourceTree, tree); err == nil && len(since) < len(b.Files) {
			b.Files = since
		}
		break
	}
	b.UI = changesUI(ctx, path, tree, b.Files)
	return b, nil
}

func localDefault(ctx context.Context, dir string) (string, error) {
	name, err := gitrepo.DefaultBranch(ctx, dir)
	if err != nil {
		return "", err
	}
	if tips, err := gitrepo.Tips(ctx, dir, "refs/heads/"+name); err == nil && tips[0] != "" {
		return name, nil
	}
	return gitrepo.DefaultBase(ctx, dir)
}

func landingFacts(ctx context.Context, repo string, l transcript.Landing) (transcript.LandingFact, error) {
	out, err := gitrepo.Run(ctx, repo, "show", "-z", "--numstat", "-M", "--no-ext-diff", "--format=%s%x00", l.Commit, "--")
	if err != nil {
		return transcript.LandingFact{}, fmt.Errorf("show %s: %w", l.Commit, err)
	}
	subject, rest, _ := strings.Cut(string(out), "\x00")
	fact := transcript.LandingFact{Commit: l.Commit, Subject: strings.TrimSpace(subject), Files: parseNumstat(strings.TrimLeft(rest, "\x00\n"))}
	name, err := gitrepo.DefaultBranch(ctx, repo)
	fact.Default = l.Default || err == nil && name == l.Into
	fact.UI = changesUI(ctx, repo, l.Commit, fact.Files)
	return fact, nil
}

func numstat(ctx context.Context, dir, from, to string) ([]transcript.FileStat, error) {
	out, err := gitrepo.Run(ctx, dir, "diff", "-z", "--numstat", "-M", "--no-ext-diff", from, to, "--")
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", from, err)
	}
	return parseNumstat(string(out)), nil
}

func parseNumstat(out string) []transcript.FileStat {
	var files []transcript.FileStat
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(strings.TrimLeft(fields[i], "\n"), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		f := transcript.FileStat{Path: parts[2]}
		f.Added, _ = strconv.Atoi(parts[0])
		f.Removed, _ = strconv.Atoi(parts[1])
		if f.Path == "" && i+2 < len(fields) {
			f.Path = fields[i+2]
			i += 2
		}
		files = append(files, f)
	}
	return files
}

func unignored(ctx context.Context, dir string, paths []string) ([]string, error) {
	out, err := gitrepo.RunInput(ctx, dir, strings.Join(paths, "\x00"), "check-ignore", "-z", "--stdin")
	if ee, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || ee.ExitCode() != 1) {
		return nil, fmt.Errorf("check-ignore: %w", err)
	}
	ignored := strings.Split(string(out), "\x00")
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return slices.Contains(ignored, p) }), nil
}

func changesUI(ctx context.Context, dir, tree string, files []transcript.FileStat) bool {
	var swift []string
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Path))
		if testNameRe.MatchString(f.Path) {
			continue
		}
		if slices.Contains(uiExts, ext) || slices.Contains(sourceExts, ext) && uiNameRe.MatchString(filepath.Base(f.Path)) {
			return true
		}
		if ext == ".swift" {
			swift = append(swift, ":(top,literal)"+f.Path)
		}
	}
	if len(swift) == 0 {
		return false
	}
	out, err := gitrepo.Run(ctx, dir, append([]string{"grep", "-l", "-E", "-e", uiImports, tree, "--"}, swift[:min(len(swift), grepPathsMax)]...)...)
	return err == nil && len(out) > 0
}

func branchInMain(ctx context.Context, repo, branch string) string {
	tips, err := gitrepo.Tips(ctx, repo, "refs/heads/"+branch)
	if err != nil || tips[0] == "" {
		return ""
	}
	landed, err := gitrepo.Landed(ctx, repo, tips[0])
	switch {
	case err != nil:
		return ""
	case landed:
		return transcript.MainYes
	}
	return transcript.MainNo
}

func goneBranch(ctx context.Context, repo string, b *transcript.BranchWork) *transcript.BranchWork {
	tips, err := gitrepo.Tips(ctx, repo, "refs/heads/"+b.Name)
	if err != nil {
		return b
	}
	gone := *b
	switch {
	case branchLanded(ctx, b, repo, cmp.Or(tips[0], b.Head)):
		gone.Main = transcript.MainYes
	case tips[0] == "":
		gone.Main = transcript.MainGone
	}
	return &gone
}

func branchLanded(ctx context.Context, b *transcript.BranchWork, dir, tip string) bool {
	if !b.Own {
		return false
	}
	landed, err := gitrepo.Landed(ctx, dir, tip)
	return err == nil && landed
}

func testScript(ctx context.Context, h *pluginsdk.Host, rec record) *transcript.TestFact {
	t := testState(ctx, h, rec.Workspace, transcript.MainCheckout(rec.Worktree), "")
	if t == nil {
		return nil
	}
	return &transcript.TestFact{Script: t.Script}
}

func testState(ctx context.Context, h *pluginsdk.Host, workspace, path, session string) *transcript.TestFact {
	var out transcript.TestFact
	if err := h.RunCommand(ctx, testStateCmd, workspace, map[string]string{"path": path, "session": session}, &out); err != nil {
		return nil
	}
	return &out
}
