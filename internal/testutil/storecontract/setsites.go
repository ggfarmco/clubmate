package storecontract

import (
	"errors"
	"go/ast"
	"go/build"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type stubImporter struct{}

func (stubImporter) Import(importPath string) (*types.Package, error) {
	if importPath == "unsafe" {
		return types.Unsafe, nil
	}
	pkg := types.NewPackage(importPath, path.Base(importPath))
	pkg.MarkComplete()
	return pkg, nil
}

var platforms = [][2]string{
	{"darwin", "arm64"}, {"darwin", "amd64"}, {"ios", "arm64"},
	{"linux", "arm64"}, {"linux", "amd64"}, {"windows", "arm64"}, {"windows", "amd64"},
}

func SetSites(t *testing.T, dir, typeName, field string, allowed []string) {
	t.Helper()
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	parse := func(name string) *ast.File {
		if f, ok := parsed[name]; ok {
			return f
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		require.NoError(t, err)
		parsed[name] = f
		return f
	}
	read := map[string]bool{}
	seen := map[token.Pos]bool{}
	checked := map[string]bool{}
	var pkgName string
	var all []string
	for _, pl := range platforms {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = pl[0], pl[1], true
		bp, err := ctx.ImportDir(dir, 0)
		if _, ok := errors.AsType[*build.NoGoError](err); ok {
			continue
		}
		require.NoError(t, err)
		pkgName = bp.Name
		all = slices.Concat(bp.GoFiles, bp.CgoFiles, bp.IgnoredGoFiles)
		names := slices.Sorted(slices.Values(slices.Concat(bp.GoFiles, bp.CgoFiles)))
		key := strings.Join(names, "\n")
		if checked[key] {
			continue
		}
		checked[key] = true
		files := make([]*ast.File, 0, len(names))
		for _, name := range names {
			read[name] = true
			files = append(files, parse(name))
		}
		setSitesIn(t, fset, files, bp.ImportPath, typeName, field, allowed, seen)
	}
	for _, name := range all {
		if strings.HasSuffix(name, "_test.go") || read[name] || parse(name).Name.Name != pkgName {
			continue
		}
		require.Fail(t, "file not checked", "%s: its build constraint matches none of %v, so the store contract check does not read it; remove the constraint, or teach storecontract.SetSites its platform or tag", filepath.Join(dir, name), platforms)
	}
	require.NotEmpty(t, seen, "no place in %s sets %s.%s", dir, typeName, field)
}

func setSitesIn(t *testing.T, fset *token.FileSet, files []*ast.File, importPath, typeName, field string, allowed []string, seen map[token.Pos]bool) {
	t.Helper()
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	conf := types.Config{Importer: stubImporter{}, Error: func(error) {}}
	pkg, _ := conf.Check(importPath, fset, files, info)
	obj := pkg.Scope().Lookup(typeName)
	require.NotNil(t, obj, "type %s not found in %s", typeName, importPath)
	named := obj.Type()
	isType := func(tp types.Type) bool {
		if p, ok := tp.(*types.Pointer); ok {
			tp = p.Elem()
		}
		return tp != nil && types.Identical(tp, named)
	}
	check := func(value ast.Expr) {
		seen[value.Pos()] = true
		pos := fset.Position(value.Pos())
		tv := info.Types[value]
		require.True(t, tv.Type != nil && tv.Type != types.Typ[types.Invalid], "%s: %s.%s is set from a value this check cannot resolve (a constant from another package, or code that does not type-check); use a constant of this package that is in the store contract list", pos, typeName, field)
		require.NotNil(t, tv.Value, "%s: %s.%s is set from a value that is not a constant; set it from a constant in the store contract list", pos, typeName, field)
		require.Equal(t, constant.String, tv.Value.Kind(), "%s: %s.%s is not a string constant", pos, typeName, field)
		got := constant.StringVal(tv.Value)
		require.True(t, slices.Contains(allowed, got), "%s: %s.%s = %q is not in the store contract list %v; add it there and run make store-contract", pos, typeName, field, got, allowed)
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if !isType(info.Types[n].Type) {
					return true
				}
				for _, el := range n.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					require.True(t, ok, "%s: a %s literal without field names; name the fields so this check finds %s", fset.Position(n.Pos()), typeName, field)
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == field {
						check(kv.Value)
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					sel, ok := lhs.(*ast.SelectorExpr)
					if !ok || sel.Sel.Name != field {
						continue
					}
					s := info.Selections[sel]
					if s == nil || !isType(s.Recv()) {
						continue
					}
					require.Len(t, n.Rhs, len(n.Lhs), "%s: %s.%s is set from a call with many results", fset.Position(sel.Pos()), typeName, field)
					check(n.Rhs[i])
				}
			}
			return true
		})
	}
}
