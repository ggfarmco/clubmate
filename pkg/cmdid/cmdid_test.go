package cmdid_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
)

const (
	repoDir      = "../.."
	agentsImport = "clubmate/plugins/agents"
)

var (
	busTopicsNamedLikeCommands = []string{
		"plugins/internal/agentsapi/agentsapi.go agents.usage",
		"plugins/remote/events.go agents.usage",
		"plugins/triggers/help.go editor-nvim.review",
		"plugins/internal/editorapi/editorapi.go editor-nvim.review",
	}
	walked  = []string{"plugins", "internal", "cmd", "pkg"}
	idWords = regexp.MustCompile(`[.-]`)
)

func TestEveryConstantIsACommandOfThePluginItNames(t *testing.T) {
	d := declared(t)
	file, err := parser.ParseFile(token.NewFileSet(), "cmdid.go", nil, 0)
	require.NoError(t, err)
	consts := constants(t, file)
	require.NotEmpty(t, consts)
	for name, value := range consts {
		assert.Equal(t, constName(value), name, "the constant for %s", value)
		if _, ok := d.capabilities[value]; ok {
			continue
		}
		prefix, _, _ := strings.Cut(value, ".")
		owner, ok := d.commands[value]
		if !ok {
			owner, ok = d.aliases[value]
		}
		assert.True(t, ok, "%s is not declared in any plugin.json", value)
		assert.Equal(t, prefix, owner, "%s is declared by %s", value, owner)
	}
}

func TestCodeNamesOtherPluginsCommandsOnlyThroughCmdid(t *testing.T) {
	d := declared(t)
	self, err := filepath.Abs(".")
	require.NoError(t, err)
	fset := token.NewFileSet()
	for _, dir := range walked {
		err = filepath.WalkDir(filepath.Join(repoDir, dir), func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() && (e.Name() == "testdata" || e.Name() == "node_modules" || sameDir(path, self)) {
				return filepath.SkipDir
			}
			if e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			rel := relative(path)
			owner := pluginOf(rel)
			for _, imp := range file.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if owner != "agents" && (p == agentsImport || strings.HasPrefix(p, agentsImport+"/")) {
					t.Errorf("%s imports %s; use plugins/internal/agentsapi", fset.Position(imp.Pos()), p)
				}
			}
			for _, lit := range stringLiterals(file) {
				by, ok := d.otherThan(owner, lit.value)
				if !ok || slices.Contains(busTopicsNamedLikeCommands, rel+" "+lit.value) {
					continue
				}
				t.Errorf("%s names %s's command %q; use the cmdid constant", fset.Position(lit.pos), by, lit.value)
			}
			return nil
		})
		require.NoError(t, err)
	}
}

type literal struct {
	value string
	pos   token.Pos
}

type manifests struct {
	commands     map[string]string
	aliases      map[string]string
	capabilities map[string][]string
}

func (m manifests) otherThan(owner, id string) (string, bool) {
	if by, ok := m.commands[id]; ok && by != owner {
		return by, true
	}
	providers, ok := m.capabilities[id]
	if ok && !slices.Contains(providers, owner) {
		return strings.Join(providers, ", "), true
	}
	return "", false
}

func declared(t *testing.T) manifests {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(repoDir, "plugins", "*", plugin.ManifestFile))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	d := manifests{commands: map[string]string{}, aliases: map[string]string{}, capabilities: map[string][]string{}}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var m plugin.Manifest
		require.NoError(t, json.Unmarshal(raw, &m), path)
		for _, c := range m.Contributes.Commands {
			d.commands[c.ID] = m.ID
			for _, a := range c.Aliases {
				d.aliases[a] = m.ID
			}
			for _, p := range c.Provides {
				d.capabilities[p] = append(d.capabilities[p], m.ID)
			}
		}
	}
	return d
}

func constants(t *testing.T, file *ast.File) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			require.True(t, ok)
			require.Len(t, vs.Values, len(vs.Names))
			for i, n := range vs.Names {
				lit, ok := vs.Values[i].(*ast.BasicLit)
				require.True(t, ok, "%s is not a string literal", n.Name)
				value, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				out[n.Name] = value
			}
		}
	}
	return out
}

func stringLiterals(file *ast.File) []literal {
	var out []literal
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if value, err := strconv.Unquote(lit.Value); err == nil {
			out = append(out, literal{value: value, pos: lit.Pos()})
		}
		return true
	})
	return out
}

func constName(id string) string {
	var b strings.Builder
	for _, w := range idWords.Split(id, -1) {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

func relative(path string) string {
	rel, err := filepath.Rel(repoDir, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func pluginOf(rel string) string {
	name, ok := strings.CutPrefix(rel, "plugins/")
	if !ok {
		return ""
	}
	owner, _, _ := strings.Cut(name, "/")
	return owner
}

func sameDir(path, abs string) bool {
	p, err := filepath.Abs(path)
	return err == nil && p == abs
}
