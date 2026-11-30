package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/gitrepo"
)

const (
	placesBranchShown = 5

	placesWorktrees   = "Worktrees"
	placesIn          = "In"
	placesGated       = "Tool call gates"
	placesJoin        = " · "
	placesCurrent     = "current"
	placesCurrentMac  = "current on the Mac"
	placesDetached    = "detached"
	placesMissing     = "missing"
	placesAddWorktree = "+ worktree"

	placesMissingReason = "The folder %s is gone. Remove it from the title's switcher."
	placesAgentRefused  = "%s can't run here: %s has Tool call gates"
	placesNoneRefused   = "No agent can run here: %s has Tool call gates"
)

type placesArgs struct {
	Query string `json:"query"`
	Agent string `json:"agent"`
	all   bool
}

type placeRepo struct {
	Repo       string `json:"repo"`
	Name       string `json:"name"`
	Label      string `json:"label"`
	PhoneLabel string `json:"phoneLabel"`
	Gated      bool   `json:"gated,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Use        string `json:"use,omitempty"`
	UseLabel   string `json:"useLabel,omitempty"`
	primary    string
}

type placeWorktree struct {
	Path      string `json:"path"`
	Repo      string `json:"repo"`
	Branch    string `json:"branch,omitempty"`
	Label     string `json:"label"`
	Word      string `json:"word,omitempty"`
	PhoneWord string `json:"phoneWord,omitempty"`
	Current   bool   `json:"current,omitempty"`
	Detached  bool   `json:"detached,omitempty"`
	Missing   bool   `json:"missing,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Group     string `json:"listGroupKey,omitempty"`
}

type placeBranch struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
	Word string `json:"word"`
}

type placesResult struct {
	Repos     []placeRepo     `json:"repos"`
	Worktrees []placeWorktree `json:"worktrees"`
	Branches  []placeBranch   `json:"branches"`
	More      map[string]int  `json:"more"`
}

func (a *app) placesCommand(ctx context.Context, cmd pluginsdk.CommandRun, args placesArgs) (any, error) {
	return a.places(ctx, cmd.WorkspaceID, args)
}

func (a *app) places(ctx context.Context, workspaceID string, args placesArgs) (placesResult, error) {
	out := placesResult{Repos: []placeRepo{}, Worktrees: []placeWorktree{}, Branches: []placeBranch{}, More: map[string]int{}}
	p, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return out, err
	}
	home, _, err := workRoot(p)
	if err != nil {
		return out, nil
	}
	groups := map[string]string{gitrepo.Canonical(home): homeListGroup}
	for wt, key := range groupKeys(a.list(workspaceID), home) {
		groups[gitrepo.Canonical(wt)] = key
	}
	gated := toolGatedRepos(a.gatesOrLast(ctx))
	type opened struct {
		folder  *gitrepo.Folder
		current string
	}
	var folders []opened
	for _, f := range p.Folders {
		folder, err := gitrepo.OpenFolder(ctx, f.Path)
		if err != nil || len(folder.Trees) == 0 {
			continue
		}
		folders = append(folders, opened{folder: folder, current: gitrepo.Canonical(f.Root())})
	}
	for _, o := range folders {
		f := o.folder
		repo := placeRepo{Repo: f.Repo, Name: filepath.Base(f.Trees[0].Path), Label: placesWorktrees, PhoneLabel: placesIn, primary: f.Trees[0].Real}
		var words []string
		if len(folders) > 1 {
			words = append(words, repo.Name)
		}
		if slices.Contains(gated, repo.primary) {
			repo.Gated = true
			words = append(words, placesGated)
			repo.Reason, repo.Use, repo.UseLabel = gateRefusal(cmp.Or(args.Agent, agent.Default()), repo.Name)
		}
		if len(words) > 0 {
			repo.Label += placesJoin + strings.Join(words, placesJoin)
			repo.PhoneLabel += placesJoin + strings.Join(words, placesJoin)
		}
		out.Repos = append(out.Repos, repo)
		trees := placeTrees(f, o.current, groups)
		out.Worktrees = append(out.Worktrees, trees...)
		branches, more := placeBranches(ctx, f, args.Query, args.all)
		out.Branches = append(out.Branches, branches...)
		if more > 0 {
			out.More[f.Repo] = more
		}
	}
	return out, nil
}

func gateRefusal(agentID, repoName string) (string, string, string) {
	if ag, ok := agent.Get(agentID); ok && agent.Can(ag).CallGates {
		return "", "", ""
	}
	use := ""
	if ag, ok := agent.Get(agent.Default()); ok && agent.Can(ag).CallGates {
		use = ag.ID()
	}
	if use == "" {
		var labels []string
		byLabel := map[string]string{}
		for _, id := range agent.IDs() {
			if ag, ok := agent.Get(id); ok && agent.Can(ag).CallGates {
				labels = append(labels, ag.Label())
				byLabel[ag.Label()] = id
			}
		}
		slices.SortFunc(labels, func(x, y string) int { return cmp.Compare(strings.ToLower(x), strings.ToLower(y)) })
		if len(labels) > 0 {
			use = byLabel[labels[0]]
		}
	}
	if use == "" {
		return fmt.Sprintf(placesNoneRefused, repoName), "", ""
	}
	return fmt.Sprintf(placesAgentRefused, agentLabel(agentID), repoName), use, agentLabel(use)
}

func placeTrees(f *gitrepo.Folder, current string, groups map[string]string) []placeWorktree {
	var out []placeWorktree
	for _, t := range f.Trees {
		if t.Bare || f.GateTree(t) {
			continue
		}
		w := placeWorktree{Path: t.Path, Repo: f.Repo, Branch: t.Branch, Label: cmp.Or(t.Branch, filepath.Base(t.Path)), Group: groups[t.Real]}
		w.Detached = t.Branch == ""
		switch {
		case t.Real == current:
			w.Current, w.Word, w.PhoneWord = true, placesCurrent, placesCurrentMac
		case w.Detached:
			w.Word, w.PhoneWord = placesDetached, placesDetached
		}
		if _, err := os.Stat(t.Path); err != nil {
			rel, _ := filepath.Rel(f.Trees[0].Path, t.Path)
			w.Missing, w.Word, w.PhoneWord, w.Reason = true, placesMissing, placesMissing, fmt.Sprintf(placesMissingReason, rel)
		}
		out = append(out, w)
	}
	slices.SortStableFunc(out, func(x, y placeWorktree) int {
		switch {
		case x.Group != "" && y.Group != "":
			return cmp.Compare(x.Group, y.Group)
		case x.Group != "":
			return -1
		case y.Group != "":
			return 1
		}
		return cmp.Compare(strings.ToLower(x.Label), strings.ToLower(y.Label))
	})
	return out
}

func placeBranches(ctx context.Context, f *gitrepo.Folder, query string, all bool) ([]placeBranch, int) {
	local, _, err := gitrepo.RecentBranches(ctx, f.Trees[0].Path)
	if err != nil {
		return nil, 0
	}
	query = strings.ToLower(strings.TrimSpace(query))
	var out []placeBranch
	for _, name := range local {
		if slices.ContainsFunc(f.Trees, func(t gitrepo.Worktree) bool { return t.Branch == name }) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(name), query) {
			continue
		}
		out = append(out, placeBranch{Repo: f.Repo, Name: name, Word: placesAddWorktree})
	}
	if query != "" || all || len(out) <= placesBranchShown {
		return out, 0
	}
	return out[:placesBranchShown], len(out) - placesBranchShown
}
