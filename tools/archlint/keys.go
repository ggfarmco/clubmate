package main

import (
	"go/ast"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const storageWrite = "StorageSet"

var screenKey = regexp.MustCompile(`^(selected|previous|askleft|collapsed|chat|code|shownSessions|flow/(mac|phone)|once|graph/selected|lastboard|historyperiod|selection|cursor|focus|viewer|device|phone|scroll|layout|sort|shown|view)([/A-Z@._-]|$)`)

type keyFinder struct {
	named map[string][]ast.Node
	seen  map[string]bool
	texts map[string]bool
}

func screenKeys(f files) map[string][]item {
	src, err := parse(f, pluginsDir)
	if err != nil {
		return nil
	}
	packages := map[string][]*source{}
	for _, s := range src.files {
		if !s.test {
			packages[path.Dir(s.path)] = append(packages[path.Dir(s.path)], s)
		}
	}
	out := map[string][]item{}
	for _, dir := range slices.Sorted(maps.Keys(packages)) {
		named := namedIn(packages[dir])
		place := path.Join(strings.SplitN(dir, "/", 3)[:2]...)
		for _, s := range packages[dir] {
			for _, d := range s.ast.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) < 2 {
						return true
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != storageWrite {
						return true
					}
					k := keyFinder{named: named, seen: map[string]bool{}, texts: map[string]bool{}}
					k.find(call.Args[1], locals(fn))
					for _, text := range slices.Sorted(maps.Keys(k.texts)) {
						key := place + " " + text
						if screenKey.MatchString(text) && !slices.ContainsFunc(out[place], func(i item) bool { return i.key == key }) {
							out[place] = append(out[place], item{key: key, file: s.path, line: src.line(call.Pos()), text: "the storage key " + strconv.Quote(text) + " has the name of a selection or a device"})
						}
					}
					return true
				})
			}
		}
	}
	return out
}

func namedIn(pkg []*source) map[string][]ast.Node {
	out := map[string][]ast.Node{}
	for _, s := range pkg {
		for _, d := range s.ast.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil && givesText(d.Type) {
					out[d.Name.Name] = append(out[d.Name.Name], d.Body)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok || (d.Tok != token.CONST && d.Tok != token.VAR) {
						continue
					}
					for i, name := range v.Names {
						if i < len(v.Values) {
							out[name.Name] = append(out[name.Name], v.Values[i])
						}
					}
				}
			}
		}
	}
	return out
}

func givesText(t *ast.FuncType) bool {
	if t.Results == nil || len(t.Results.List) == 0 {
		return false
	}
	first, ok := t.Results.List[0].Type.(*ast.Ident)
	return ok && first.Name == "string"
}

func locals(fn *ast.FuncDecl) map[string][]ast.Node {
	out := map[string][]ast.Node{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		set, ok := n.(*ast.AssignStmt)
		if !ok || len(set.Lhs) != len(set.Rhs) {
			return true
		}
		for i, left := range set.Lhs {
			if name, ok := left.(*ast.Ident); ok {
				out[name.Name] = append(out[name.Name], set.Rhs[i])
			}
		}
		return true
	})
	return out
}

func (k *keyFinder) find(n ast.Node, local map[string][]ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if text, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				k.texts[text] = true
			}
		case *ast.Ident:
			if k.seen[x.Name] {
				return true
			}
			k.seen[x.Name] = true
			for _, at := range local[x.Name] {
				k.find(at, local)
			}
			for _, at := range k.named[x.Name] {
				k.find(at, nil)
			}
		}
		return true
	})
}
