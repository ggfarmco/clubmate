package sdui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

var toneArgs = map[string]int{"Badge": 1, "Card": 0, "Progress": 3, "WithPill": 2, "WithTimer": 1, "WithTone": 1}

func TestEveryToneLiteralInPluginsIsValid(t *testing.T) {
	files := token.NewFileSet()
	found := 0
	check := func(expr ast.Expr) {
		literal, ok := expr.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return
		}
		tone, err := strconv.Unquote(literal.Value)
		require.NoError(t, err)
		found++
		assert.True(t, sdui.ValidTone(tone), "%s: unknown tone %q", files.Position(literal.Pos()), tone)
	}
	for _, root := range []string{"../../plugins", "../../pkg"} {
		require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			sdk := file.Name.Name == "sdui"
			ast.Inspect(file, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.KeyValueExpr:
					if isToneField(nameOf(node.Key)) {
						check(node.Value)
					}
				case *ast.ValueSpec:
					for i, name := range node.Names {
						if i < len(node.Values) && isToneVariable(name.Name) {
							check(node.Values[i])
						}
					}
				case *ast.AssignStmt:
					if len(node.Lhs) != len(node.Rhs) {
						return true
					}
					for i, target := range node.Lhs {
						tone := false
						switch target := target.(type) {
						case *ast.Ident:
							tone = isToneVariable(target.Name)
						case *ast.SelectorExpr:
							tone = isToneField(target.Sel.Name)
						case *ast.IndexExpr:
							key, ok := target.Index.(*ast.BasicLit)
							tone = ok && isToneField(nameOf(key))
						}
						if tone {
							check(node.Rhs[i])
						}
					}
				case *ast.CallExpr:
					name := ""
					switch fun := node.Fun.(type) {
					case *ast.SelectorExpr:
						if nameOf(fun.X) == "sdui" {
							name = fun.Sel.Name
						}
					case *ast.Ident:
						if sdk {
							name = fun.Name
						}
					}
					if i, ok := toneArgs[name]; ok && i < len(node.Args) {
						check(node.Args[i])
					}
				}
				return true
			})
			return nil
		}))
	}
	require.NotZero(t, found)
}

func isToneField(name string) bool {
	return name == "tone" || strings.HasSuffix(name, "Tone")
}

func isToneVariable(name string) bool {
	rest, prefixed := strings.CutPrefix(name, "tone")
	return isToneField(name) || prefixed && rest != "" && unicode.IsUpper(rune(rest[0]))
}

func nameOf(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.BasicLit:
		name, err := strconv.Unquote(expr.Value)
		if err != nil {
			return ""
		}
		return name
	}
	return ""
}
