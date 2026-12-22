package provenance

import (
	"context"
	"fmt"
	"strconv"

	"clubmate/plugins/internal/gitrepo"
)

const (
	CheckpointRefs  = "refs/clubmate/cp/"
	endSuffix       = ".end"
	reviewedSuffix  = "reviewed"
	worktreeTrailer = "Clubmate-Worktree"
)

func Checkpoint(ctx context.Context, root, session string, turn int) (string, error) {
	return pin(ctx, root, checkpointRef(session, turn), fmt.Sprintf("clubmate checkpoint %s turn %d", session, turn))
}

func EndCheckpoint(ctx context.Context, root, session string, turn int) (string, error) {
	return pin(ctx, root, checkpointRef(session, turn)+endSuffix, fmt.Sprintf("clubmate turn end %s turn %d", session, turn))
}

func checkpointRef(session string, turn int) string {
	return CheckpointRefs + session + "/" + strconv.Itoa(turn)
}

func pin(ctx context.Context, root, ref, title string) (string, error) {
	top, ok := gitrepo.RepoRoot(root)
	if !ok {
		return "", nil
	}
	tree, head, err := gitrepo.Snapshot(ctx, root)
	if err != nil {
		return "", err
	}
	sha, err := gitrepo.CommitTree(ctx, root, tree, head, title, worktreeTrailer+": "+top)
	if err != nil {
		return "", err
	}
	if err := gitrepo.UpdateRef(ctx, root, ref, sha); err != nil {
		return "", err
	}
	return sha, nil
}

func Reviewed(ctx context.Context, root, session, tree string) (string, error) {
	top, ok := gitrepo.RepoRoot(root)
	if !ok || tree == "" {
		return "", nil
	}
	sha, err := gitrepo.CommitTree(ctx, root, tree, "", "clubmate reviewed done "+session, worktreeTrailer+": "+top)
	if err != nil {
		return "", err
	}
	if err := gitrepo.UpdateRef(ctx, root, CheckpointRefs+session+"/"+reviewedSuffix, sha); err != nil {
		return "", err
	}
	return sha, nil
}

func ChangedSince(ctx context.Context, root, sha string) (bool, error) {
	tree, _, err := gitrepo.Snapshot(ctx, root)
	if err != nil {
		return false, err
	}
	base, err := gitrepo.TreeOf(ctx, root, sha)
	if err != nil {
		return false, err
	}
	return tree != base, nil
}

func DeleteCheckpoints(ctx context.Context, repo, session string) error {
	if _, ok := gitrepo.RepoRoot(repo); !ok {
		return nil
	}
	refs, err := gitrepo.Refs(ctx, repo, CheckpointRefs+session+"/", worktreeTrailer)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if err := gitrepo.DeleteRef(ctx, repo, ref.Name); err != nil {
			return err
		}
	}
	return nil
}
