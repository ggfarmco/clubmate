package main

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	allowFile     = "tools/duplint/allow.txt"
	minBodyLines  = 7
	minWireFields = 4
	advice        = "define it once: a type in the plugin's plugins/internal/<name>api or pkg/contract, a function in the package both sides import"
)

var skippedDirs = []string{"third_party", "testdata", "build", "dist", "node_modules"}

type place struct {
	name string
	file string
	line int
}

type copies struct {
	bodies  map[string][]place
	structs map[string][]place
}

func main() {
	problems, err := check(".", allowFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "duplint:", err)
		os.Exit(2)
	}
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
}

func check(root, allowPath string) ([]string, error) {
	found, err := collect(root)
	if err != nil {
		return nil, err
	}
	allowed, err := readAllowed(allowPath)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	var problems []string
	report := func(what string, groups map[string][]place) {
		for _, group := range groups {
			if len(group) < 2 {
				continue
			}
			key := keyOf(group)
			if allowed[key] {
				used[key] = true
				continue
			}
			problems = append(problems, describe(what, group))
		}
	}
	report("the same function body", found.bodies)
	report("the same wire struct", found.structs)
	for key := range allowed {
		if !used[key] {
			problems = append(problems, fmt.Sprintf("%s: %q is not a copy any more, remove the line", allowPath, key))
		}
	}
	slices.Sort(problems)
	return problems, nil
}

func collect(root string) (copies, error) {
	out := copies{bodies: map[string][]place{}, structs: map[string][]place{}}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			hidden := strings.HasPrefix(e.Name(), ".") && path != root
			if hidden || slices.Contains(skippedDirs, e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, d := range file.Decls {
			out.add(fset, filepath.ToSlash(rel), d)
		}
		return nil
	})
	return out, err
}

func (c copies) add(fset *token.FileSet, file string, d ast.Decl) {
	at := func(name string, pos token.Pos) place {
		return place{name: name, file: file, line: fset.Position(pos).Line}
	}
	switch d := d.(type) {
	case *ast.FuncDecl:
		if key, ok := bodyKey(d); ok {
			c.bodies[key] = append(c.bodies[key], at(d.Name.Name, d.Pos()))
		}
	case *ast.GenDecl:
		for _, s := range d.Specs {
			ts, ok := s.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if key, ok := wireKey(ts); ok {
				c.structs[key] = append(c.structs[key], at(ts.Name.Name, ts.Pos()))
			}
		}
	}
}

func bodyKey(f *ast.FuncDecl) (string, bool) {
	if f.Body == nil {
		return "", false
	}
	body := source(f.Body)
	if strings.Count(body, "\n")+1 < minBodyLines {
		return "", false
	}
	return source(f.Type.Params) + body, true
}

func wireKey(ts *ast.TypeSpec) (string, bool) {
	st, ok := ts.Type.(*ast.StructType)
	if !ok {
		return "", false
	}
	var fields []string
	for _, f := range st.Fields.List {
		if f.Tag == nil {
			return "", false
		}
		raw, err := strconv.Unquote(f.Tag.Value)
		if err != nil {
			return "", false
		}
		name, _, _ := strings.Cut(reflect.StructTag(raw).Get("json"), ",")
		if name == "" {
			return "", false
		}
		fields = append(fields, name+" "+source(f.Type))
	}
	if len(fields) < minWireFields {
		return "", false
	}
	slices.Sort(fields)
	return strings.Join(fields, "\n"), true
}

func source(n any) string {
	var out bytes.Buffer
	switch n := n.(type) {
	case *ast.FieldList:
		for _, f := range n.List {
			for _, name := range f.Names {
				fmt.Fprintf(&out, "%s ", name.Name)
			}
			out.WriteString(source(f.Type) + "\n")
		}
	default:
		_ = printer.Fprint(&out, token.NewFileSet(), n)
	}
	return out.String()
}

func keyOf(group []place) string {
	names := make([]string, len(group))
	for i, p := range group {
		names[i] = filepath.ToSlash(filepath.Dir(p.file)) + "." + p.name
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

func describe(what string, group []place) string {
	slices.SortFunc(group, func(x, y place) int { return cmp.Or(cmp.Compare(x.file, y.file), cmp.Compare(x.line, y.line)) })
	places := make([]string, len(group))
	for i, p := range group {
		places[i] = fmt.Sprintf("%s:%d %s", p.file, p.line, p.name)
	}
	return fmt.Sprintf("%s is written %d times: %s; %s", what, len(group), strings.Join(places, ", "), advice)
}

func readAllowed(path string) (map[string]bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for line := range strings.Lines(string(raw)) {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line != "" {
			out[line] = true
		}
	}
	return out, nil
}
