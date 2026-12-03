package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	repo              = "../.."
	lightEditorAccent = "#2E6B22"
	lightEditorReason = "the light editor accent is darker than base, so that accent text reaches 4.5:1 on the nvim light selection fill"
)

func TestCheckNamesAHandEditedFile(t *testing.T) {
	root := t.TempDir()
	source, err := os.ReadFile(filepath.Join(repo, rolesPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(root, rolesPath), source); err != nil {
		t.Fatal(err)
	}
	if err := run(root, false); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err != nil {
		t.Fatalf("check of fresh output: %v", err)
	}
	edited := filepath.Join(root, swiftRolesPath)
	data, err := os.ReadFile(edited)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-2] ^= 1
	if err := writeFile(edited, data); err != nil {
		t.Fatal(err)
	}
	if err := run(root, true); err == nil || !strings.Contains(err.Error(), swiftRolesPath) {
		t.Fatalf("check = %v, want an error that names %s", err, swiftRolesPath)
	}
}

func loadEdited(t *testing.T, old, new string) error {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(repo, rolesPath))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(source), old, new, 1)
	if edited == string(source) {
		t.Fatalf("%s has no %s", rolesPath, old)
	}
	root := t.TempDir()
	if err := writeFile(filepath.Join(root, rolesPath), []byte(edited)); err != nil {
		t.Fatal(err)
	}
	_, err = load(root)
	return err
}

func TestLoadRefusesAPhoneRoleWithoutOneShape(t *testing.T) {
	for _, broken := range []string{`{}`, `{ "light": "#000000" }`, `{ "system": "label", "alpha": ["accent", 0.5] }`} {
		if err := loadEdited(t, `"phone": {`, `"phone": { "broken": `+broken+`,`); err == nil || !strings.Contains(err.Error(), `"broken"`) {
			t.Errorf("load with %s = %v, want an error that names the role", broken, err)
		}
	}
}

func TestLoadRefusesAToneAliasToAnUnknownTone(t *testing.T) {
	if err := loadEdited(t, `"warn": "warning"`, `"warn": "amber"`); err == nil || !strings.Contains(err.Error(), `unknown tone "amber"`) {
		t.Fatalf("load = %v, want the unknown tone named", err)
	}
}

func TestLoadRefusesAnUnknownSystemColour(t *testing.T) {
	if err := loadEdited(t, `"system": "separator"`, `"system": "seperator"`); err == nil || !strings.Contains(err.Error(), `unknown system colour "seperator"`) {
		t.Fatalf("load = %v, want the unknown system colour named", err)
	}
}

func TestLoadRefusesAReferenceToNothing(t *testing.T) {
	for _, c := range []struct{ old, new, want string }{
		{`"accent": { "base": "accent" }, "border"`, `"accent": { "base": "acent" }, "border"`, `document system.dark points to "acent"`},
		{`"danger": { "base": "danger" },`, `"danger": { "base": "dnager" },`, `phone role "danger" points to "dnager"`},
		{`["tint", 0.18]`, `["tnit", 0.18]`, `alpha of "tnit"`},
	} {
		if err := loadEdited(t, c.old, c.new); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("load with %s = %v, want %s", c.new, err, c.want)
		}
	}
}

func TestBoardCopiesCarryTheRoleBlock(t *testing.T) {
	r, err := load(repo)
	if err != nil {
		t.Fatal(err)
	}
	folders := []string{"design/language/source", "design/language/html/assets", "design/companion/source", "design/companion/html/assets"}
	for _, sheet := range []struct {
		name, block string
		folders     []string
	}{
		{"cm.css", cssMac, append(folders, "design/features/backlog-cleanup/source")},
		{"c.css", cssPhone, folders},
	} {
		block, err := render(sheet.name, sheet.block, r)
		if err != nil {
			t.Fatal(err)
		}
		for _, folder := range sheet.folders {
			path := filepath.Join(folder, sheet.name)
			data, err := os.ReadFile(filepath.Join(repo, path))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), strings.TrimSpace(string(block))) {
				t.Errorf("%s does not carry the %s role block, copy it from %s", path, sheet.name, cssPath)
			}
		}
	}
}

func TestGhosttyAndNvimMateMatchTheBase(t *testing.T) {
	r, err := load(repo)
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		data, err := os.ReadFile(filepath.Join(repo, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	value := func(text, pattern string) string {
		match := regexp.MustCompile(`(?m)^\s*` + pattern + `\s*=\s*"?(#[0-9a-fA-F]{6})`).FindStringSubmatch(text)
		if match == nil {
			t.Fatalf("no %s", pattern)
		}
		return strings.ToUpper(match[1])
	}
	mate := read("nvim-distro/lua/clubmate/mate.lua")
	dark, light, found := strings.Cut(mate, `["Clubmate Light"]`)
	if !found {
		t.Fatal("no light variant in mate.lua")
	}
	for _, variant := range []struct {
		ghostty, nvim string
		base          base
		editorAccent  hex
		why           string
	}{
		{"Clubmate", dark, r.Base.Mate.Dark, r.Base.Mate.Dark.Accent, "base accent"},
		{"Clubmate Light", light, r.Base.Mate.Light, lightEditorAccent, lightEditorReason},
	} {
		theme := read("client/ghostty-themes/" + variant.ghostty)
		for _, c := range []struct {
			what, got string
			want      hex
		}{
			{"ghostty background", value(theme, "background"), variant.base.BG},
			{"ghostty foreground", value(theme, "foreground"), variant.base.FG},
			{"ghostty accent", value(theme, "palette = 2"), variant.base.Accent},
			{"nvim bg", value(variant.nvim, "bg"), variant.base.BG},
			{"nvim fg", value(variant.nvim, "fg"), variant.base.FG},
			{"nvim accent (" + variant.why + ")", value(variant.nvim, "accent"), variant.editorAccent},
			{"ghostty cursor", value(theme, "cursor-color"), variant.editorAccent},
		} {
			if c.got != string(c.want) {
				t.Errorf("%s %s = %s, want %s", variant.ghostty, c.what, c.got, c.want)
			}
		}
	}
}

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
