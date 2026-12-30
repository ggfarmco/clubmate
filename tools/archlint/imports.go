package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// importRule keeps a package behind its port.
type importRule struct {
	pkg    string
	from   []string
	advice string
}

var importRules = []importRule{{
	pkg:    pluginsDir + "/agents/acp",
	from:   []string{pluginsDir + "/agents/acp", pluginsDir + "/agents/agent", pluginsDir + "/agents/internal/fakeagent"},
	advice: "Speak to an agent through plugins/agents/harness. Only an adapter under plugins/agents/agent knows its protocol",
}}

// imports checks which package may import which, also in the tests.
func (c *comparison) imports() {
	for _, name := range slices.Sorted(maps.Keys(c.tree)) {
		if path.Ext(name) != ".go" {
			continue
		}
		for _, r := range importRules {
			if !slices.ContainsFunc(r.from, func(dir string) bool { return strings.HasPrefix(name, dir+"/") }) {
				c.importsOf(name, r)
			}
		}
	}
}

func (c *comparison) importsOf(name string, r importRule) {
	at := modulePath + r.pkg
	if !strings.Contains(string(c.tree[name]), strconv.Quote(at)) {
		return
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, c.tree[name], parser.ImportsOnly)
	if err != nil {
		return
	}
	for _, i := range file.Imports {
		if i.Path.Value == strconv.Quote(at) {
			c.fail(name, fset.Position(i.Pos()).Line, fmt.Sprintf("imports %s. %s", r.pkg, r.advice))
		}
	}
}
