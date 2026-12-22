package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	allowPath   = "tools/colourlint/allow.txt"
	webPath     = "client/ClubmateDocument/Sources/ClubmateDocument/Web"
	boardPath   = "design/features"
	macSettings = "client/Clubmate/App/*Settings*.swift"
)

var swiftRoleFiles = []string{"client/Clubmate/Theme/Theme.swift", "client/Companion/App/Palette.swift", "client/Companion/App/ListColumn.swift"}

var scopes = []struct {
	dirs, extensions []string
	scan             func(file string, data []byte) ([]finding, error)
}{
	{[]string{"client/Clubmate", "client/Companion", "client/CompanionKit/Sources", "client/ClubmateKit/Sources", "client/ClubmateShared/Sources", "client/ClubmateDocument/Sources"}, []string{".swift"}, swiftFindings},
	{[]string{webPath}, []string{".css", ".js"}, webFindings},
	{[]string{"plugins", "pkg"}, []string{".go"}, goFindings},
}

var (
	swiftColour = regexp.MustCompile(strings.Join([]string{
		`Color\(\.`,
		`Color\((?:ui|ns)Color:\s*\.`,
		`Color\.(?:red|green|orange|yellow|blue|gray)\b`,
		`(?:\bColor|\B)\.tint\.opacity\(`,
		`\.foregroundStyle\(\.(?:secondary|tertiary|red|green|orange)\b`,
		`\.fill\(\.(?:quaternary|tertiary)\b`,
		`(?:NS|UI)Color\.[a-z]\w*`,
		`Color\(red:`,
		`\b0x(?:[0-9A-Fa-f]{8}|[0-9A-Fa-f]{6})\b`,
	}, "|"))
	accentName = regexp.MustCompile(`\.accentColor\b`)
	fillAsText = regexp.MustCompile(`(?:\.foreground(?:Style|Color)\((?:[^(),]|\([^()]*\))*?|\b(?:tone|ink|color|colour|tint):\s*)\btheme\.(?:success|warning|danger)\b`)
	listChrome = regexp.MustCompile(`\.(?:listStyle|scrollContentBackground|listRowBackground)\(`)
	hexColour  = regexp.MustCompile(`#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b`)
	webColour  = regexp.MustCompile(hexColour.String() + `|\b(?:rgba?|hsla?)\(`)
	goColour   = regexp.MustCompile(`#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6})\b`)
	cssToken   = regexp.MustCompile(`--[\w-]+[ \t]*:[^;}\n]*`)
)

type finding struct {
	path   string
	line   int
	source string
	match  string
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s", f.path, f.line, f.match) }

type allowance struct {
	path, pattern, reason string
	hits                  int
}

func readAllow(file string) ([]allowance, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var allowed []allowance
	for number, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		hits := 1
		if len(fields) == 4 {
			if hits, err = strconv.Atoi(fields[3]); err != nil || hits < 1 {
				return nil, fmt.Errorf("%s:%d: count %q is not a positive number", allowPath, number+1, fields[3])
			}
		}
		if len(fields) < 3 || len(fields) > 4 || slices.Contains(fields, "") {
			return nil, fmt.Errorf("%s:%d: want path<TAB>pattern<TAB>reason[<TAB>count]", allowPath, number+1)
		}
		allowed = append(allowed, allowance{fields[0], fields[1], fields[2], hits})
	}
	return allowed, nil
}

func walk(root, dir string, extensions []string, visit func(file string, data []byte) error) error {
	err := filepath.WalkDir(filepath.Join(root, dir), func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); name == "dist" || name == "testdata" || name == "node_modules" || name == ".build" {
				return filepath.SkipDir
			}
			return nil
		}
		if !slices.Contains(extensions, filepath.Ext(full)) {
			return nil
		}
		relative, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		return visit(filepath.ToSlash(relative), data)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func matchLines(file string, data []byte, patterns ...*regexp.Regexp) []finding {
	var found []finding
	for number, line := range strings.Split(string(data), "\n") {
		for _, pattern := range patterns {
			if match := pattern.FindString(line); match != "" {
				found = append(found, finding{file, number + 1, line, match})
				break
			}
		}
	}
	return found
}

func swiftFindings(file string, data []byte) ([]finding, error) {
	if strings.HasSuffix(file, ".generated.swift") || slices.Contains(swiftRoleFiles, file) {
		return nil, nil
	}
	patterns := []*regexp.Regexp{swiftColour}
	settings, err := path.Match(macSettings, file)
	if err != nil {
		return nil, err
	}
	if !settings {
		patterns = append(patterns, listChrome)
	}
	found := append(matchLines(file, data, patterns...), everyMatch(file, data, accentName)...)
	for _, f := range everyMatch(file, data, fillAsText) {
		f.match += ": use successInk/warningInk/dangerInk for text"
		found = append(found, f)
	}
	return found, nil
}

func everyMatch(file string, data []byte, pattern *regexp.Regexp) []finding {
	var found []finding
	for number, line := range strings.Split(string(data), "\n") {
		for _, match := range pattern.FindAllString(line, -1) {
			found = append(found, finding{file, number + 1, line, match})
		}
	}
	return found
}

func webFindings(file string, data []byte) ([]finding, error) {
	if strings.HasSuffix(file, ".min.js") {
		return nil, nil
	}
	return matchLines(file, data, webColour), nil
}

func goFindings(file string, data []byte) ([]finding, error) {
	if strings.HasSuffix(file, "_test.go") || file == "pkg/sdui/tones_gen.go" {
		return nil, nil
	}
	files := token.NewFileSet()
	parsed, err := parser.ParseFile(files, file, data, 0)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	var found []finding
	ast.Inspect(parsed, func(n ast.Node) bool {
		literal, ok := n.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		for _, at := range goColour.FindAllStringIndex(literal.Value, -1) {
			line := files.Position(literal.Pos()).Line + strings.Count(literal.Value[:at[0]], "\n")
			found = append(found, finding{file, line, lines[line-1], literal.Value[at[0]:at[1]]})
		}
		return true
	})
	return found, nil
}

func findings(root string) ([]finding, error) {
	var found []finding
	for _, scope := range scopes {
		for _, dir := range scope.dirs {
			if err := walk(root, dir, scope.extensions, func(file string, data []byte) error {
				hits, err := scope.scan(file, data)
				found = append(found, hits...)
				return err
			}); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

func boardWarnings(root string) ([]string, error) {
	var warnings []string
	err := walk(root, boardPath, []string{".css"}, func(file string, data []byte) error {
		hits := matchLines(file, []byte(cssToken.ReplaceAllString(string(data), "")), hexColour)
		if len(hits) > 0 {
			warnings = append(warnings, file+": "+strconv.Itoa(len(hits))+" lines with a raw hex outside a --token, first is line "+strconv.Itoa(hits[0].line))
		}
		return nil
	})
	return warnings, err
}

func run(root string) ([]string, error) {
	allowed, err := readAllow(filepath.Join(root, allowPath))
	if err != nil {
		return nil, err
	}
	found, err := findings(root)
	if err != nil {
		return nil, err
	}
	warnings, err := boardWarnings(root)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, f := range found {
		i := slices.IndexFunc(allowed, func(a allowance) bool { return a.hits > 0 && a.path == f.path && strings.Contains(f.source, a.pattern) })
		if i < 0 {
			problems = append(problems, f.String())
			continue
		}
		allowed[i].hits--
	}
	for _, a := range allowed {
		if a.hits > 0 {
			problems = append(problems, fmt.Sprintf("%s: no hit left for %d of %s %q, remove the line or lower its count", allowPath, a.hits, a.path, a.pattern))
		}
	}
	if len(problems) > 0 {
		return warnings, fmt.Errorf("raw colours or list chrome outside the role files:\n%s\nuse a role from design/system/tokens/roles.json, on the phone a list helper from App/ListColumn.swift, or add path<TAB>pattern<TAB>reason to %s; on the phone the accent is Color.accent, not .accentColor", strings.Join(problems, "\n"), allowPath)
	}
	return warnings, nil
}

func main() {
	warnings, err := run(".")
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "colourlint: warning:", warning)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "colourlint:", err)
		os.Exit(1)
	}
}
