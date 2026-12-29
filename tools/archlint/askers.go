package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"path"
	"slices"
)

const (
	sdkPath     = "clubmate/pkg/pluginsdk"
	asPlugin    = "AsPlugin"
	contextPath = "context"
	// fakeAgent is a program for tests. It stands in for an agent and calls no plugin.
	fakeAgent = pluginsDir + "/agents/internal/fakeagent"
)

var emptyRoots = []string{"Background", "TODO"}

// asPluginPlace is a function that may go on with the rights of the plugin in the middle of a request of a person.
// A wrapper passes the right on: each function of its package that calls it needs a line of its own.
type asPluginPlace struct {
	file    string
	fn      string
	wrapper bool
	why     string
}

// asPluginPlaces is the closed list. A line is right in two cases only: the result is due by a role and not by the right of
// this person, or the plugin reads for its own decision and shows nothing of it to the one who asked.
var asPluginPlaces = []asPluginPlace{
	{file: "plugins/agents/graphs/steps.go", fn: "approveStep", why: "a run goes on after the answer to its step"},
	{file: "plugins/backlog/top.go", fn: "discussWays", why: "the ways are stored for all who see the discussion"},

	{file: "plugins/factory/access.go", fn: "byRole", wrapper: true, why: "one call that the right of a guest covered in Factory"},
	{file: "plugins/factory/access.go", fn: "recheck", why: "the core looks again at the open pages of everybody"},
	{file: "plugins/factory/backlogsync.go", fn: "endCardBy", why: "the cards that waited for this one go on"},
	{file: "plugins/factory/backlogsync.go", fn: "freeTask", why: "the task follows the card"},
	{file: "plugins/factory/cardwait.go", fn: "tellOther", why: "a mark on the other card"},
	{file: "plugins/factory/discussion.go", fn: "settleTalks", why: "the pass over all cards"},
	{file: "plugins/factory/gate.go", fn: "finish", why: "the cards that waited for this one go on"},
	{file: "plugins/factory/swarm_pass.go", fn: "tellParent", why: "a mark on the whole card"},

	{file: "plugins/factory/analyst.go", fn: "readTask", why: "the card is made from the task"},
	{file: "plugins/factory/executor_local.go", fn: "Answer", why: "the person who was asked answers the session"},
	{file: "plugins/factory/executor_local.go", fn: "question", why: "which question of the run is open"},
	{file: "plugins/factory/executor_local.go", fn: "row", why: "whether the session of the run still works"},
	{file: "plugins/factory/executor_local.go", fn: "Stop", why: "the session of a run that is over"},
	{file: "plugins/factory/executor_local.go", fn: "CloseDone", why: "the session of a run that is over"},
	{file: "plugins/factory/executor_local.go", fn: "worktrees", why: "where the card works"},
	{file: "plugins/factory/executor_local.go", fn: "Runtimes", why: "which models a step can take"},
	{file: "plugins/factory/executor_pr.go", fn: "dirOf", why: "where the pull request lives"},
	{file: "plugins/factory/view_docs.go", fn: "hostDocDirs", why: "in which folders a document of the card may be"},
}

// askers finds work of a plugin that loses the person who asked for it.
func (c *comparison) askers() error {
	src, err := parse(c.tree, pluginsDir)
	if err != nil {
		return err
	}
	used := map[asPluginPlace]bool{}
	for _, s := range src.files {
		if s.test || path.Dir(s.path) == fakeAgent {
			continue
		}
		for _, d := range s.ast.Decls {
			fn := ""
			if f, ok := d.(*ast.FuncDecl); ok {
				fn = f.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				switch from, name := s.uses(n); {
				case from == contextPath && slices.Contains(emptyRoots, name):
					c.fail(s.path, src.line(n.Pos()), fmt.Sprintf("context.%s names nobody, so the core refuses what it asks for. Pass on the context of the handler, with pluginsdk.After when the work outlives it, or begin with Own(reason) (%s)", name, rulesDoc))
				case from == sdkPath && name == asPlugin || from == path.Dir(s.path) && isWrapper(from, name) && name != fn:
					at, ok := placeOf(s.path, fn)
					if !ok {
						c.fail(s.path, src.line(n.Pos()), fmt.Sprintf("%s in %s takes the rights of the plugin in the middle of a request of a person. Keep the person, or, when it is one of the two cases of the rules, add the place to asPluginPlaces in %s/askers.go (%s)", name, cmp.Or(fn, "a variable"), ownDir, rulesDoc))
					}
					used[at] = true
				}
				return true
			})
		}
	}
	for _, p := range asPluginPlaces {
		if _, there := c.tree[p.file]; there && !used[p] {
			c.fail(p.file, 1, fmt.Sprintf("%s does not use %s any more. Remove its line from asPluginPlaces in %s/askers.go", p.fn, asPlugin, ownDir))
		}
	}
	return nil
}

// uses gives the import path and the name of what a node takes from another package, or the folder of the file and the name of a function called there.
func (s *source) uses(n ast.Node) (from, name string) {
	switch x := n.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok {
			return s.imports[pkg.Name], x.Sel.Name
		}
	case *ast.CallExpr:
		if fn, ok := x.Fun.(*ast.Ident); ok {
			return path.Dir(s.path), fn.Name
		}
	}
	return "", ""
}

func isWrapper(dir, fn string) bool {
	return slices.ContainsFunc(asPluginPlaces, func(p asPluginPlace) bool { return p.wrapper && p.fn == fn && path.Dir(p.file) == dir })
}

func placeOf(file, fn string) (asPluginPlace, bool) {
	i := slices.IndexFunc(asPluginPlaces, func(p asPluginPlace) bool { return p.file == file && p.fn == fn })
	if i < 0 {
		return asPluginPlace{}, false
	}
	return asPluginPlaces[i], true
}
