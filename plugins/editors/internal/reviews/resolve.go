package reviews

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	defaultBase = "main"
	idBytes     = 4
)

var (
	errReviewCwd     = errors.New("review: cwd must be absolute")
	errReviewRev     = errors.New("review: base and head must be branch names or commits")
	errNoReviewTree  = errors.New("review: no worktree to review; pass cwd")
	errDiffviewCwd   = errors.New("diffview: cwd must be absolute")
	errDiffviewRev   = errors.New("diffview: rev and head must be commit shas")
	errDiffviewScope = errors.New("diffview: head needs a scope, and a scope needs an id, a rev and a card")
	errDiffviewBase  = errors.New("diffview: pass a commit sha as rev or a branch as base")
	errDiffviewCard  = errors.New("diffview: card needs an id and a board")

	revPattern = regexp.MustCompile(`^[A-Za-z0-9._/@^~][A-Za-z0-9._/@^~-]*$`)
)

type place struct {
	Worktree string
	BaseName string
	Base     string
	Head     string
	Left     string
}

func (p place) id(scope string) string {
	name := p.Worktree + "\x00" + p.BaseName + "\x00" + p.Head
	if scope != "" {
		name = p.Worktree + "\x00\x00\x00" + scope
	}
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("rv_%x", sum[:idBytes])
}

func resolve(ctx context.Context, from, base, head string) (place, error) {
	worktree, head, err := resolveHead(ctx, from, head)
	if err != nil {
		return place{}, err
	}
	return resolveBase(ctx, worktree, base, head)
}

func resolveHead(ctx context.Context, from, head string) (worktree, rev string, err error) {
	top, ok := gitrepo.RepoRoot(from)
	if !ok {
		return "", "", fmt.Errorf("%w: %s", gitrepo.ErrNotRepo, from)
	}
	trees, err := gitrepo.Worktrees(ctx, top)
	if err != nil {
		return "", "", err
	}
	caller := gitrepo.Canonical(top)
	if t := gitrepo.Longest(trees, gitrepo.Canonical(from)); t != nil {
		caller = t.Real
	}
	if head == "" {
		return caller, "", nil
	}
	for _, t := range trees {
		if !t.Bare && t.Branch == head {
			return t.Real, "", nil
		}
	}
	if _, err := gitrepo.ResolveCommit(ctx, caller, head); err != nil {
		return "", "", fmt.Errorf("review: unknown head %q: %w", head, err)
	}
	return caller, head, nil
}

func resolveBase(ctx context.Context, worktree, base, head string) (place, error) {
	p := place{Worktree: worktree, BaseName: base, Head: head}
	commit, err := gitrepo.ResolveCommit(ctx, worktree, base)
	if err != nil {
		return place{}, fmt.Errorf("review: unknown base %q: %w", base, err)
	}
	isCommit := shaPattern.MatchString(base)
	if !isCommit {
		p.Left = base
	}
	if isCommit && head == "" {
		p.Base = commit
		return p, nil
	}
	tip := head
	if tip == "" {
		tip = "HEAD"
	}
	out, err := gitrepo.Run(ctx, worktree, "merge-base", commit, tip)
	if err != nil {
		return place{}, fmt.Errorf("review: merge-base of %s and %s: %w", base, tip, err)
	}
	p.Base = strings.TrimSpace(string(out))
	return p, nil
}

func checkAsk(in Ask) error {
	if !revPattern.MatchString(in.Base) || in.Head != "" && !revPattern.MatchString(in.Head) {
		return errReviewRev
	}
	if in.Cwd != "" && !filepath.IsAbs(in.Cwd) {
		return errReviewCwd
	}
	return nil
}

func checkDiff(args editorapi.DiffviewArgs) error {
	if !filepath.IsAbs(args.Cwd) {
		return errDiffviewCwd
	}
	if (args.Rev == "") == (args.Base == "") || (args.Base != "" && !revPattern.MatchString(args.Base)) {
		return errDiffviewBase
	}
	if args.Rev != "" && !shaPattern.MatchString(args.Rev) || args.Head != "" && !shaPattern.MatchString(args.Head) {
		return errDiffviewRev
	}
	if (args.Head != "" || args.Scope != nil) && (args.Rev == "" || args.Scope == nil || args.Scope.ID == "" || args.Card == nil) {
		return errDiffviewScope
	}
	if args.Card != nil && (args.Card.ID == "" || args.Card.Board == "") {
		return errDiffviewCard
	}
	return nil
}
