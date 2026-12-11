package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

const (
	repo              = "../.."
	lightEditorAccent = "#2E6B22"
	lightEditorReason = "the light editor accent is darker than base, so that accent text reaches 4.5:1 on the nvim light selection fill"
)

func TestIdentityTokensMatchTheRemotePlugin(t *testing.T) {
	r, err := load(repo)
	if err != nil {
		t.Fatal(err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repo, "plugins/remote/identity.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var plugin []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || spec.Names[0].Name != "colourOrder" {
			return true
		}
		for _, element := range spec.Values[0].(*ast.CompositeLit).Elts {
			name, err := strconv.Unquote(element.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			plugin = append(plugin, name)
		}
		return false
	})
	var tokens []string
	for _, identity := range r.Identity {
		tokens = append(tokens, identity.Token)
	}
	slices.Sort(plugin)
	slices.Sort(tokens)
	if !slices.Equal(plugin, tokens) {
		t.Fatalf("plugins/remote has %v, roles.json has %v", plugin, tokens)
	}
}
