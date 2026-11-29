package main

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/landgate"
)

const (
	carryFilesShown = 10
	carryMoreFormat = "%s and %d more"
)

func carryMove(ctx context.Context, repo, old0, tree0, old1, tree1 string) ([]string, bool, error) {
	moved, overlap, err := movedOverlap(ctx, repo, old0, old1, old1, tree1)
	if err != nil {
		return nil, false, err
	}
	if overlap {
		return moved, false, nil
	}
	before, err := patchOf(ctx, repo, old0, tree0)
	if err != nil {
		return nil, false, err
	}
	after, err := patchOf(ctx, repo, old1, tree1)
	if err != nil {
		return nil, false, err
	}
	return moved, bytes.Equal(before, after), nil
}

func movedOverlap(ctx context.Context, repo, movedFrom, movedTo, landFrom, landTo string) ([]string, bool, error) {
	moved, err := changedNames(ctx, repo, movedFrom, movedTo)
	if err != nil {
		return nil, false, err
	}
	landing, err := changedNames(ctx, repo, landFrom, landTo)
	if err != nil {
		return nil, false, err
	}
	return moved, slices.ContainsFunc(landing, func(f string) bool { return slices.Contains(moved, f) }), nil
}

func changedNames(ctx context.Context, repo, from, to string) ([]string, error) {
	out, err := gitrepo.Run(ctx, repo, "diff", "--name-only", "--no-renames", "-z", from, to, "--")
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

func patchOf(ctx context.Context, repo, from, to string) ([]byte, error) {
	return gitrepo.Run(ctx, repo, "diff", "--no-renames", "--no-ext-diff", "--no-textconv", "--full-index", "--binary", from, to, "--")
}

func (a *app) carriedMove(ctx context.Context, made landReview, args landGateArgs) (string, bool) {
	if made.Old == "" || made.Tree == "" || made.Old == args.Old {
		return "", false
	}
	if v, ok := a.verdictOf(ctx, made.Gate, made.Old, made.Tree); !ok || !reviewedApproval(v) {
		return "", false
	}
	moved, ok, err := carryMove(ctx, args.Target, made.Old, made.Tree, args.Old, args.Tree)
	logError("carry land review", err)
	if !ok || len(moved) == 0 {
		return "", false
	}
	return fmt.Sprintf(gateCarryFormat, shownFiles(moved), made.Old, args.Old, args.Old, args.Tree), true
}

func (a *app) carryTree(ctx context.Context, workspaceID string, g gateConfig, args landGateArgs) (landGateResult, bool, error) {
	prior, ok := a.treeVerdict(ctx, args.Target, args.Old, args.Tree)
	if !ok || prior.Gate != g.ID || prior.Old == args.Old || !reviewedApproval(prior) {
		return landGateResult{}, false, nil
	}
	v := landgate.Verdict{Gate: g.ID, Old: args.Old, OldTree: prior.OldTree, Tree: args.Tree, Outcome: gateApproved, By: landgate.ByCarried, Reviewer: prior.Reviewer, Summary: prior.Summary, At: time.Now().UTC()}
	if err := a.writeVerdict(ctx, args.Target, v); err != nil {
		return landGateResult{}, false, err
	}
	round := 1
	if lander := a.session(args.Session); lander != nil {
		a.gateMu.Lock()
		st := lander.landReview(args.Into, args.Source)
		round = st.Rounds + 1
		if st.Old != "" {
			st.Carried, st.Old, st.Tree, st.Reason, st.Ahead, st.Last = prior.Old, args.Old, args.Tree, reasonBaseMoved, false, gateApproved
			lander.putLandReview(st)
		}
		a.gateMu.Unlock()
		a.saveNow(ctx, lander)
	}
	a.logGateVerdict(ctx, gateVerdict{Gate: g.ID, Workspace: workspaceID, Outcome: gateApproved, By: landgate.ByCarried, Lander: args.Session, Title: a.titleOf(args.Session), Into: args.Into, Source: args.Source, Round: round, Reviewer: v.Reviewer, Summary: v.Summary, Old: args.Old, OldTree: v.OldTree, Tree: args.Tree, Reason: reasonBaseMoved, CarriedFrom: prior.Old, At: v.At})
	a.gatesChanged()
	return landGateResult{State: gateApproved, Summary: reviewedSummary(v, true)}, true, nil
}

func (a *app) carryUserYes(ctx context.Context, workspaceID string, g gateConfig, args landGateArgs) (landGateResult, bool, error) {
	lander := a.session(args.Session)
	if lander == nil {
		return landGateResult{}, false, nil
	}
	a.gateMu.Lock()
	st := lander.landReview(args.Into, args.Source)
	a.gateMu.Unlock()
	old0, tree0, ok := strings.Cut(st.Answered, "-")
	if !ok || old0 == args.Old || st.Request != "" {
		return landGateResult{}, false, nil
	}
	yes, ok := a.verdictOf(ctx, g.ID, old0, tree0)
	if !ok || yes.Outcome != gateApproved || yes.By != landgate.ByUser {
		return landGateResult{}, false, nil
	}
	_, same, err := carryMove(ctx, args.Target, old0, tree0, args.Old, args.Tree)
	logError("carry the user's yes", err)
	if !same {
		return landGateResult{}, false, nil
	}
	v := landgate.Verdict{Gate: g.ID, Old: args.Old, OldTree: oldTree(ctx, args.Target, args.Old), Tree: args.Tree, Outcome: gateApproved, By: landgate.ByUser, At: time.Now().UTC()}
	if err := a.writeVerdict(ctx, args.Target, v); err != nil {
		return landGateResult{}, false, err
	}
	a.logGateVerdict(ctx, gateVerdict{Gate: g.ID, Workspace: workspaceID, Outcome: gateApproved, By: landgate.ByUser, Lander: args.Session, Title: a.titleOf(args.Session), Into: args.Into, Source: args.Source, Round: st.Rounds + 1, Old: args.Old, OldTree: v.OldTree, Tree: args.Tree, Reason: reasonBaseMoved, CarriedFrom: old0, At: v.At})
	a.gatesChanged()
	return landGateResult{State: gateApproved}, true, nil
}

func reviewedApproval(v landgate.Verdict) bool {
	return v.Outcome == gateApproved && (v.By == landgate.ByReviewer || v.By == landgate.ByCheck || v.By == landgate.ByCarried)
}

func shownFiles(files []string) string {
	if len(files) <= carryFilesShown {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf(carryMoreFormat, strings.Join(files[:carryFilesShown], ", "), len(files)-carryFilesShown)
}

func carriedBy(st landReview, gf gateFor, v landgate.Verdict) string {
	if st.Carried == "" || v.Outcome != gateApproved || v.By != landgate.ByReviewer && v.By != landgate.ByCheck || gf.Old != st.Old || gf.Tree != st.Tree {
		return v.By
	}
	return landgate.ByCarried
}

type landingMove struct {
	tip     string
	tree    string
	changed bool
	reqOld  string
	reqTree string
}

func movedOnLanding(ctx context.Context, st landReview) (landingMove, bool) {
	if st.Repo == "" || st.ReqOld == "" || st.ReqTree == "" {
		return landingMove{}, false
	}
	out, err := gitrepo.Run(ctx, st.Repo, "rev-parse", "--verify", "-q", "--end-of-options", headsPrefix+st.Into+"^{commit}")
	tip := strings.TrimSpace(string(out))
	if err != nil || tip == st.ReqOld {
		return landingMove{}, false
	}
	if _, overlap, err := movedOverlap(ctx, st.Repo, st.ReqOld, tip, st.ReqOld, st.ReqTree); err != nil || !overlap {
		return landingMove{}, false
	}
	m := landingMove{tip: tip}
	if st.Source == "" {
		return m, true
	}
	m.tree = mergedTree(ctx, st.Repo, tip, headsPrefix+st.Source)
	m.changed = m.tree != "" && mergedTree(ctx, st.Repo, st.ReqOld, headsPrefix+st.Source) != st.ReqTree
	return m, true
}

func mergedTree(ctx context.Context, repo, old, head string) string {
	out, err := gitrepo.Run(ctx, repo, "merge-tree", "--write-tree", "--no-messages", old, head)
	if err != nil {
		return ""
	}
	tree, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return tree
}
