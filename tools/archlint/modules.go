package main

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

const (
	mapName    = "MODULES.md"
	mapSection = "## Modules"
	rulesDoc   = "docs/code-structure.md"
	emptyList  = "-"
	sectionEnd = "Section"
)

var mapColumns = []string{"Module", "Owns", "Sections", "Packages", "Files"}

type module struct {
	name     string
	sections []string
	packages []string
	files    []string
	line     int
}

type moduleMap struct {
	path    string
	modules []module
}

func readMap(at string, raw []byte) (*moduleMap, error) {
	m := &moduleMap{path: at}
	inside, header := false, false
	line := 0
	for text := range strings.Lines(string(raw)) {
		line++
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "#") {
			inside = text == mapSection
			continue
		}
		if !inside || !strings.HasPrefix(text, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(text, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch {
		case !header:
			if !slices.Equal(cells, mapColumns) {
				return nil, fmt.Errorf("%s:%d: the columns are %s", at, line, strings.Join(mapColumns, ", "))
			}
			header = true
		case strings.Trim(strings.Join(cells, ""), "-: ") == "":
		case len(cells) != len(mapColumns):
			return nil, fmt.Errorf("%s:%d: a row has %d columns", at, line, len(mapColumns))
		default:
			m.modules = append(m.modules, module{name: plain(cells[0]), sections: list(cells[2]), packages: list(cells[3]), files: list(cells[4]), line: line})
		}
	}
	if !header {
		return nil, fmt.Errorf("%s: no table under %q", at, mapSection)
	}
	return m, nil
}

func plain(cell string) string {
	return strings.Trim(cell, "` ")
}

func list(cell string) []string {
	var out []string
	for item := range strings.SplitSeq(cell, ",") {
		if item = plain(item); item != "" && item != emptyList {
			out = append(out, item)
		}
	}
	return out
}

func (m *moduleMap) find(has func(module) bool) *module {
	if m == nil {
		return nil
	}
	if i := slices.IndexFunc(m.modules, has); i >= 0 {
		return &m.modules[i]
	}
	return nil
}

func (m *moduleMap) named(name string) *module {
	return m.find(func(x module) bool { return x.name == name })
}

func (m *moduleMap) ofSection(name string) *module {
	return m.find(func(x module) bool { return slices.Contains(x.sections, name) })
}

func (m *moduleMap) ofPackage(name string) *module {
	return m.find(func(x module) bool { return slices.Contains(x.packages, name) })
}

func (m *moduleMap) ofFile(name string) *module {
	return m.find(func(x module) bool { return slices.Contains(x.files, name) })
}

func (m module) home() string {
	return "the module package " + internal + "/" + m.name
}

func (m module) place() string {
	if len(m.sections) == 0 {
		return m.home()
	}
	return "the section " + strings.Join(m.sections, " or ") + " or in " + m.home()
}

func (m *moduleMap) check(plugin string, src sources) []item {
	var out []item
	there := map[string]bool{}
	folders := map[string]bool{}
	for _, f := range src.files {
		if f.test {
			continue
		}
		if path.Dir(f.path) == plugin && f.pkg == mainName {
			there[path.Base(f.path)] = true
		}
		if rest, ok := strings.CutPrefix(f.path, path.Join(plugin, internal)+"/"); ok && strings.Contains(rest, "/") {
			folder, _, _ := strings.Cut(rest, "/")
			folders[folder] = true
		}
	}
	rows := func(name, at, column string, lists func(module) []string) {
		var in []string
		for _, x := range m.modules {
			for _, listed := range lists(x) {
				if listed == name {
					in = append(in, x.name)
				}
			}
		}
		switch len(in) {
		case 0:
			out = append(out, item{key: name, file: at, line: 1, text: fmt.Sprintf("is in no row of %s. Add it to %s of the module that owns its data, or move its code to that module's package (%s)", m.path, column, rulesDoc)})
		case 1:
		default:
			out = append(out, item{key: name, file: at, line: 1, text: fmt.Sprintf("is in the rows %s of %s. Leave it in the one that owns its data", strings.Join(in, " and "), m.path)})
		}
	}
	for name := range there {
		rows(name, path.Join(plugin, name), "Files", func(x module) []string { return x.files })
	}
	for name := range folders {
		rows(name, path.Join(plugin, internal, name), "Packages", func(x module) []string { return x.packages })
	}
	for _, x := range m.modules {
		gone := func(name string) {
			out = append(out, item{key: name, file: m.path, line: x.line, text: fmt.Sprintf("names %s, which is not there. Take it out of the row of %s", name, x.name)})
		}
		for _, name := range x.files {
			if !there[name] {
				gone(name)
			}
		}
		for _, name := range x.packages {
			if !folders[name] {
				gone(internal + "/" + name)
			}
		}
	}
	return out
}
