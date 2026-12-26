package sdui

import (
	"maps"
	"slices"
)

var (
	bindTypes = map[string]ExprType{
		"disabled": TypeBool, "loading": TypeString, "text": TypeString, "label": TypeString,
		"detail": TypeString, "caption": TypeString, "badge": TypeString, "placeholder": TypeString,
		"title": TypeString, "meta": TypeString, "note": TypeString, "error": TypeString,
		"tone": TypeString, "selected": TypeString, "value": TypeString, "total": TypeNumber,
		"tag": TypeString,
	}
	bindOverrides = map[string]map[string]ExprType{
		"toggle":   {"value": TypeBool},
		"progress": {"value": TypeNumber},
	}
)

func withWindow(props map[string]propCheck) map[string]propCheck {
	props["windowed"] = isBool
	props["more"] = actionCheck
	props["total"] = countNumber
	props["hasBefore"] = isBool
	props["hasAfter"] = isBool
	return props
}

func completeCatalog(specs map[string]spec) map[string]spec {
	for name, sp := range specs {
		if sp.version == 0 {
			sp.version = 1
		}
		sp.bind = map[string]ExprType{}
		for prop := range sp.props {
			t, ok := bindTypes[prop]
			if !ok || AfterStore(name) || (prop == "total" && name != "progress") {
				continue
			}
			if o, ok := bindOverrides[name][prop]; ok {
				t = o
			}
			sp.bind[prop] = t
		}
		specs[name] = sp
	}
	return specs
}

type Catalog struct {
	Types     map[string]TypeSchema `json:"types"`
	Functions []FunctionSchema      `json:"functions"`
	ExprOps   int                   `json:"exprOps"`
}

type TypeSchema struct {
	Version     int               `json:"version"`
	Props       []string          `json:"props"`
	Required    []string          `json:"required,omitempty"`
	Children    ChildrenSchema    `json:"children"`
	Interactive bool              `json:"interactive,omitempty"`
	Bind        map[string]string `json:"bind,omitempty"`
}

type ChildrenSchema struct {
	Min  int      `json:"min"`
	Max  int      `json:"max"`
	Only []string `json:"only,omitempty"`
	Once []string `json:"once,omitempty"`
}

type FunctionSchema struct {
	Name     string     `json:"name"`
	Version  int        `json:"version"`
	Args     [][]string `json:"args"`
	Variadic bool       `json:"variadic,omitempty"`
	Result   string     `json:"result"`
	TickMS   int64      `json:"tickMs,omitempty"`
}

func Export() Catalog {
	out := Catalog{Types: make(map[string]TypeSchema, len(catalog)), ExprOps: ExprOps}
	for name, sp := range catalog {
		ts := TypeSchema{
			Version:     sp.version,
			Props:       slices.Sorted(maps.Keys(sp.props)),
			Required:    slices.Sorted(slices.Values(sp.required)),
			Children:    ChildrenSchema{Min: sp.children.min, Max: sp.children.max, Only: sp.children.only, Once: sp.children.once},
			Interactive: sp.interactive,
		}
		if len(sp.bind) > 0 {
			ts.Bind = make(map[string]string, len(sp.bind))
			for prop, t := range sp.bind {
				ts.Bind[prop] = t.String()
			}
		}
		out.Types[name] = ts
	}
	for _, f := range Functions() {
		fs := FunctionSchema{Name: f.Name, Version: f.Version, Variadic: f.Variadic, Result: f.Result.String(), TickMS: f.Tick.Milliseconds()}
		fs.Args = make([][]string, len(f.Args))
		for i, types := range f.Args {
			fs.Args[i] = make([]string, len(types))
			for j, t := range types {
				fs.Args[i][j] = t.String()
			}
		}
		out.Functions = append(out.Functions, fs)
	}
	return out
}

func BindFits(typ, prop string, v any) bool {
	want, ok := catalog[typ].bind[prop]
	return ok && v != nil && literalFits(v, want)
}

func HasProp(typ, prop string) bool {
	_, ok := catalog[typ].props[prop]
	return ok
}

func IsCollection(typ string) bool {
	return slices.Contains(collections, typ)
}
