package reviews

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	factoryPlugin       = "factory"
	progressTimeout     = 8 * time.Second
	progressItemTimeout = 3 * time.Second
	progressErrorMax    = 80
)

var (
	errOnlyFactory  = errors.New("only the Factory asks for this")
	errProgressItem = errors.New("review-progress: an item needs an absolute cwd and commit shas")
)

func (s *Service) Progress(ctx context.Context, who launch.Who, args editorapi.ProgressArgs) (editorapi.ProgressReply, error) {
	if forAgent(who) || who.Via != factoryPlugin {
		return editorapi.ProgressReply{}, errOnlyFactory
	}
	for _, item := range args.Items {
		if !filepath.IsAbs(item.Cwd) || !shaPattern.MatchString(item.Rev) || item.Head != "" && !shaPattern.MatchString(item.Head) {
			return editorapi.ProgressReply{}, errProgressItem
		}
	}
	ctx, cancel := context.WithTimeout(ctx, progressTimeout)
	defer cancel()
	reply := editorapi.ProgressReply{Items: make([]editorapi.Progress, len(args.Items))}
	for i, item := range args.Items {
		q := s.cardQuery(item)
		rows, err := s.nrev.Files(ctx, q, progressItemTimeout)
		if err != nil {
			logError("review progress", err)
			reply.Items[i] = editorapi.Progress{Error: texts.Clip(texts.FirstLine(err.Error()), progressErrorMax)}
			continue
		}
		reply.Items[i] = totals(rows, q.Shown)
	}
	return reply, nil
}

func (s *Service) cardQuery(item editorapi.ProgressItem) query {
	q := query{Worktree: gitrepo.Canonical(filepath.Clean(item.Cwd)), Base: item.Rev, Head: item.Head, Scope: item.Scope}
	if top, ok := gitrepo.RepoRoot(q.Worktree); ok {
		q.Worktree = top
	}
	for _, rec := range s.records.ByWorktree(q.Worktree) {
		if rec.Card != nil && rec.scopeID() == item.Scope {
			q.Shown, q.Tests, q.Generated = rec.Shown, rec.Tests, rec.Generated
			break
		}
	}
	return q
}
