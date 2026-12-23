package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"
)

const (
	bagApp     = "app"
	bagSession = "session"
	bagRecord  = "record"
	recordName = "rec"
	rulesStart = "rules"
)

var (
	bags          = []string{bagApp, bagSession, bagRecord}
	lockPackages  = []string{"sync", "sync/atomic"}
	impurePackage = []string{"context", "os", "os/exec", "net", "net/http", "sync", "sync/atomic", "clubmate/pkg/pluginsdk"}
	clockCalls    = []string{"Now", "Since", "Until", "Sleep"}
	fullStart     = []string{"restart_*_test.go", "contract_*_test.go", "protocol_*_test.go", "store_contract*_test.go"}
)

type item struct {
	key   string
	file  string
	line  int
	text  string
	owner *module
}

type declared struct {
	expr ast.Expr
	in   *source
}

type field struct {
	section string
	owner   *module
}

type counter struct {
	plugin  string
	src     sources
	modules *moduleMap
	older   *moduleMap
	guess   bool
	types   map[string]declared
	inBags  map[string]bool
}

func newCounter(plugin string, src sources, modules, older *moduleMap) *counter {
	c := &counter{plugin: plugin, src: src, modules: modules, older: older, types: map[string]declared{}, inBags: map[string]bool{}}
	for _, f := range c.src.files {
		if f.test {
			continue
		}
		for _, d := range f.ast.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range g.Specs {
				if t, ok := s.(*ast.TypeSpec); ok {
					c.types[path.Dir(f.path)+"."+t.Name.Name] = declared{expr: t.Type, in: f}
				}
			}
		}
	}
	return c
}

func (c *counter) main() []*source {
	var out []*source
	for _, f := range c.src.files {
		if !f.test && f.pkg == mainName && path.Dir(f.path) == c.plugin {
			out = append(out, f)
		}
	}
	return out
}

func (c *counter) moduleOf(file string) *module {
	name := path.Base(file)
	if m := c.modules.ofFile(name); m != nil {
		return m
	}
	return c.older.ofFile(name)
}

func (c *counter) at(f *source, pos token.Pos, key, text string) item {
	return item{key: key, file: f.path, line: c.src.line(pos), text: text, owner: c.moduleOf(f.path)}
}

func bare(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.StarExpr:
			e = x.X
		case *ast.ParenExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		default:
			return e
		}
	}
}

func (c *counter) resolve(e ast.Expr, in *source) (dir, name string) {
	for range len(c.types) + 1 {
		switch x := bare(e).(type) {
		case *ast.Ident:
			dir, name = path.Dir(in.path), x.Name
		case *ast.SelectorExpr:
			pkg, ok := x.X.(*ast.Ident)
			if !ok {
				return "", ""
			}
			dir, name = strings.TrimPrefix(in.imports[pkg.Name], modulePath), x.Sel.Name
		default:
			return dir, name
		}
		t, ok := c.types[dir+"."+name]
		if !ok {
			return dir, name
		}
		e, in = t.expr, t.in
	}
	return dir, name
}

func (c *counter) packageModule(dir string) *module {
	rest, ok := strings.CutPrefix(dir, path.Join(c.plugin, internal)+"/")
	if !ok {
		return nil
	}
	name, _, _ := strings.Cut(rest, "/")
	return c.modules.ofPackage(name)
}

func (c *counter) loose() []item {
	var out []item
	for _, bag := range bags {
		t, ok := c.types[c.plugin+"."+bag]
		if !ok || t.in.pkg != mainName {
			continue
		}
		c.inBags[bag] = true
		c.flatten(bag, bag, t, map[string]bool{bag: true}, &out)
	}
	return out
}

func (c *counter) flatten(bag, name string, t declared, seen map[string]bool, out *[]item) {
	st, ok := t.expr.(*ast.StructType)
	if !ok {
		return
	}
	add := func(pos token.Pos, name, why string) {
		*out = append(*out, c.at(t.in, pos, bag+"."+name, fmt.Sprintf("%q is loose in %s%s", name, bag, why)))
	}
	for _, f := range st.Fields.List {
		dir, last := c.resolve(f.Type, t.in)
		if c.packageModule(dir) != nil {
			continue
		}
		for _, n := range f.Names {
			why := ""
			if section, ok := strings.CutSuffix(name, sectionEnd); ok {
				why = fmt.Sprintf(" (%s is no section of a module on the map)", section)
			}
			add(n.Pos(), n.Name, why)
		}
		if len(f.Names) > 0 {
			continue
		}
		embedded, ok := bare(f.Type).(*ast.Ident)
		if !ok {
			add(f.Pos(), last, "")
			continue
		}
		if section, ok := strings.CutSuffix(embedded.Name, sectionEnd); ok && c.modules.ofSection(section) != nil {
			continue
		}
		inner, ok := c.types[c.plugin+"."+embedded.Name]
		if _, isStruct := inner.expr.(*ast.StructType); !ok || !isStruct {
			add(f.Pos(), embedded.Name, "")
			continue
		}
		if !seen[embedded.Name] {
			seen[embedded.Name], c.inBags[embedded.Name] = true, true
			c.flatten(bag, embedded.Name, inner, seen, out)
		}
	}
}

func (c *counter) locks() []item {
	var out []item
	for _, f := range c.main() {
		add := func(pos token.Pos, key string) {
			out = append(out, c.at(f, pos, key, fmt.Sprintf("%q is a lock in package main", key)))
		}
		inside := func(name string, e ast.Expr) {
			ast.Inspect(e, func(n ast.Node) bool {
				st, ok := n.(*ast.StructType)
				if !ok {
					_, isFunc := n.(*ast.FuncLit)
					return !isFunc
				}
				for _, x := range st.Fields.List {
					lock, ok := lockType(x.Type, f)
					if !ok {
						continue
					}
					if len(x.Names) == 0 {
						add(x.Pos(), name+"."+lock)
					}
					for _, n := range x.Names {
						add(n.Pos(), name+"."+n.Name)
					}
				}
				return true
			})
		}
		for _, d := range f.ast.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range g.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if _, ok := lockType(s.Type, f); ok {
						add(s.Pos(), s.Name.Name)
					}
					inside(s.Name.Name, s.Type)
				case *ast.ValueSpec:
					for i, n := range s.Names {
						e := s.Type
						if e == nil && i < len(s.Values) {
							e = s.Values[i]
						}
						if e == nil {
							continue
						}
						if _, ok := lockType(e, f); ok {
							add(n.Pos(), n.Name)
						}
						inside(n.Name, e)
					}
				}
			}
		}
	}
	return out
}

func lockType(e ast.Expr, f *source) (string, bool) {
	found := ""
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.StructType, *ast.FuncType, *ast.FuncLit, *ast.InterfaceType:
			return false
		case *ast.SelectorExpr:
			pkg, ok := x.X.(*ast.Ident)
			if ok && found == "" && slices.Contains(lockPackages, f.imports[pkg.Name]) && !strings.HasPrefix(x.Sel.Name, "OnceFunc") && !strings.HasPrefix(x.Sel.Name, "OnceValue") {
				found = x.Sel.Name
			}
		}
		return found == ""
	})
	return found, found != ""
}

func (c *counter) sectionFields() map[string]field {
	out := map[string]field{}
	t, ok := c.types[c.plugin+"."+bagRecord]
	st, isStruct := t.expr.(*ast.StructType)
	if !ok || !isStruct {
		return out
	}
	for _, f := range st.Fields.List {
		if len(f.Names) > 0 {
			continue
		}
		dir, name := "", ""
		switch x := bare(f.Type).(type) {
		case *ast.Ident:
			dir, name = c.plugin, x.Name
		case *ast.SelectorExpr:
			dir, name = c.resolve(x, t.in)
		}
		section := strings.TrimSuffix(name, sectionEnd)
		owner := c.packageModule(dir)
		if dir == c.plugin && section != name {
			owner = c.modules.ofSection(section)
		}
		if owner == nil {
			continue
		}
		if section == "" {
			section = owner.name
		}
		inner, ok := c.types[dir+"."+name].expr.(*ast.StructType)
		if !ok {
			continue
		}
		for _, x := range inner.Fields.List {
			for _, n := range x.Names {
				out[n.Name] = field{section: section, owner: owner}
			}
		}
	}
	return out
}

func (c *counter) outside(fields map[string]field) []item {
	var out []item
	for _, f := range c.main() {
		in := c.moduleOf(f.path)
		if in == nil && !c.guess {
			continue
		}
		fresh := false
		write := func(e ast.Expr) {
			name, local, ok := recordField(e)
			if !ok || local && fresh {
				return
			}
			to, ok := fields[name]
			if !ok || in != nil && in.name == to.owner.name {
				return
			}
			from := "no module"
			if in != nil {
				from = "the module " + in.name
			}
			i := c.at(f, e.Pos(), f.path+" "+name, fmt.Sprintf("%s writes %q of the section %s (module %s)", from, name, to.section, to.owner.name))
			i.owner = to.owner
			out = append(out, i)
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				fresh = makesRecord(n)
			case *ast.AssignStmt:
				for _, e := range n.Lhs {
					write(e)
				}
			case *ast.IncDecStmt:
				write(n.X)
			}
			return true
		})
	}
	return out
}

func makesRecord(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || a.Tok != token.DEFINE || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return !found
		}
		name, isName := a.Lhs[0].(*ast.Ident)
		lit, isLit := a.Rhs[0].(*ast.CompositeLit)
		if !isName || !isLit {
			return !found
		}
		of, ok := lit.Type.(*ast.Ident)
		found = found || ok && name.Name == recordName && of.Name == bagRecord
		return !found
	})
	return found
}

func recordField(e ast.Expr) (field string, local, ok bool) {
	var names []string
	for {
		switch x := e.(type) {
		case *ast.SelectorExpr:
			names = append(names, x.Sel.Name)
			e = x.X
			continue
		case *ast.IndexExpr:
			e = x.X
			continue
		case *ast.StarExpr:
			e = x.X
			continue
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.Ident:
			names = append(names, x.Name)
		}
		break
	}
	slices.Reverse(names)
	i := slices.Index(names, recordName)
	if i < 0 {
		return "", false, false
	}
	rest := names[i+1:]
	if len(rest) > 1 && strings.HasSuffix(rest[0], sectionEnd) {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return "", false, false
	}
	return rest[0], i == 0, true
}

func (c *counter) bag() []item {
	var out []item
	takes := func(list *ast.FieldList) bool {
		return list != nil && slices.ContainsFunc(list.List, func(f *ast.Field) bool {
			star, ok := f.Type.(*ast.StarExpr)
			if !ok {
				return false
			}
			id, ok := star.X.(*ast.Ident)
			return ok && (id.Name == bagApp || id.Name == bagSession)
		})
	}
	for _, f := range c.main() {
		for _, d := range f.ast.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !takes(fn.Recv) && !takes(fn.Type.Params) {
				continue
			}
			key := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				if id, ok := bare(fn.Recv.List[0].Type).(*ast.Ident); ok {
					key = id.Name + "." + key
				}
			}
			out = append(out, c.at(f, fn.Pos(), key, key+" takes *app or *session"))
		}
	}
	return out
}

func (c *counter) pure() []item {
	var out []item
	for _, f := range c.src.files {
		if f.test || !strings.HasPrefix(path.Base(f.path), rulesStart) {
			continue
		}
		add := func(pos token.Pos, text, instead string) {
			out = append(out, c.at(f, pos, text, "a decision "+text+". "+instead+" ("+rulesDoc+")"))
		}
		for _, i := range f.ast.Imports {
			if at := strings.Trim(i.Path.Value, "\"`"); slices.Contains(impurePackage, at) {
				add(i.Pos(), "imports "+at, "Gather the facts in an action, in a file that is no "+rulesStart+"*.go, and pass them as arguments")
			}
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				pkg, ok := x.X.(*ast.Ident)
				if ok && f.imports[pkg.Name] == "time" && slices.Contains(clockCalls, x.Sel.Name) {
					add(x.Pos(), "reads the clock with time."+x.Sel.Name, "Take now as an argument")
				}
			case *ast.FuncDecl:
				for _, p := range x.Type.Params.List {
					t := p.Type
					if e, ok := t.(*ast.Ellipsis); ok {
						t = e.Elt
					}
					id, ok := bare(t).(*ast.Ident)
					if !ok {
						continue
					}
					if _, ok := c.types[path.Dir(f.path)+"."+id.Name].expr.(*ast.InterfaceType); ok {
						add(p.Pos(), "takes the port "+id.Name, "Call the port in an action and pass its result")
					}
				}
			}
			return true
		})
	}
	return out
}

func (c *counter) starts() []item {
	var out []item
	for _, f := range c.src.files {
		name := path.Base(f.path)
		if !f.test || f.pkg != mainName+"_test" || path.Dir(f.path) != c.plugin || slices.ContainsFunc(fullStart, func(p string) bool { ok, _ := path.Match(p, name); return ok }) {
			continue
		}
		for _, d := range f.ast.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") && fn.Name.Name != "TestMain" {
				out = append(out, c.at(f, fn.Pos(), fn.Name.Name, fn.Name.Name+" starts the plugin"))
			}
		}
	}
	return out
}

func (c *counter) uses(name string) map[string]int {
	out := map[string]int{}
	for _, f := range c.main() {
		m := c.moduleOf(f.path)
		if m == nil {
			continue
		}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if x, ok := n.(*ast.SelectorExpr); ok && x.Sel.Name == name {
				out[m.name]++
			}
			return true
		})
	}
	return out
}

func (c *counter) newUsers(name string, was *counter) (most *module, names []string) {
	uses, before, all := c.uses(name), was.uses(name), 0
	for m, n := range uses {
		uses[m] = max(0, n-before[m])
		all += uses[m]
	}
	for _, m := range slices.Sorted(maps.Keys(uses)) {
		if uses[m] == 0 {
			continue
		}
		names = append(names, m)
		if 2*uses[m] > all {
			most = c.modules.named(m)
		}
	}
	return most, names
}

func (c *counter) keeper(name string, m *module) string {
	file, most := "", 0
	for _, f := range c.main() {
		if !slices.Contains(m.files, path.Base(f.path)) {
			continue
		}
		n := 0
		ast.Inspect(f.ast, func(x ast.Node) bool {
			if s, ok := x.(*ast.SelectorExpr); ok && s.Sel.Name == name {
				n++
			}
			return true
		})
		if n > most {
			file, most = path.Base(f.path), n
		}
	}
	return file
}
