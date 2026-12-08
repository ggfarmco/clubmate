package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"
)

const (
	rolesPath        = "design/system/tokens/roles.json"
	cssPath          = "design/system/tokens/roles.css"
	swiftRolesPath   = "client/ClubmateProtocol/Sources/ClubmateProtocol/Roles.generated.swift"
	documentPath     = "client/ClubmateDocument/Sources/ClubmateDocument/DocumentBase.generated.swift"
	accentPath       = "client/Companion/Assets.xcassets/AccentColor.colorset/Contents.json"
	tonesPath        = "pkg/sdui/tones_gen.go"
	palettePath      = "client/Companion/App/Palette.generated.swift"
	fallbackIdentity = "graphite"
	basePrefix       = "base:"
	tintSource       = "tint"
)

var hexPattern = regexp.MustCompile(`^#[0-9A-F]{6}$`)

var systemColours = []string{
	"label", "secondaryLabel", "tertiaryLabel", "quaternaryLabel", "placeholderText", "link", "separator", "opaqueSeparator",
	"systemFill", "secondarySystemFill", "tertiarySystemFill", "quaternarySystemFill",
	"systemBackground", "secondarySystemBackground", "tertiarySystemBackground",
	"systemGroupedBackground", "secondarySystemGroupedBackground", "tertiarySystemGroupedBackground",
}

var cssInks = map[string]string{"label": "--fg"}

type hex string

func (h *hex) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if !hexPattern.MatchString(value) {
		return fmt.Errorf("colour %q is not #RRGGBB in capitals", value)
	}
	*h = hex(value)
	return nil
}

type pair struct {
	Light hex `json:"light"`
	Dark  hex `json:"dark"`
}

type link string

func (l *link) UnmarshalJSON(data []byte) error {
	if !bytes.HasPrefix(data, []byte("{")) {
		return (*hex)(l).UnmarshalJSON(data)
	}
	var reference struct {
		Base string `json:"base"`
	}
	if err := decodeStrict(data, &reference); err != nil {
		return err
	}
	*l = link(basePrefix + reference.Base)
	return nil
}

type alpha struct {
	Role   string
	Amount float64
}

func (a *alpha) UnmarshalJSON(data []byte) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	if len(parts) != 2 {
		return fmt.Errorf("alpha %s is not [role, amount]", data)
	}
	return errors.Join(json.Unmarshal(parts[0], &a.Role), json.Unmarshal(parts[1], &a.Amount))
}

type phoneRole struct {
	pair
	Base   string `json:"base"`
	System string `json:"system"`
	Alpha  *alpha `json:"alpha"`
}

func (p phoneRole) Paired() bool { return p.pair != pair{} }

func (p phoneRole) check() error {
	shapes := 0
	for _, set := range []bool{p.Paired(), p.Base != "", p.System != "", p.Alpha != nil} {
		if set {
			shapes++
		}
	}
	switch {
	case shapes != 1:
		return errors.New("wants one of light and dark, base, system or alpha")
	case p.Paired() && (p.Light == "" || p.Dark == ""):
		return errors.New("wants both light and dark")
	case p.System != "" && !slices.Contains(systemColours, p.System):
		return fmt.Errorf("names the unknown system colour %q, known: %s", p.System, strings.Join(systemColours, ", "))
	case p.Alpha != nil && (p.Alpha.Amount <= 0 || p.Alpha.Amount >= 1):
		return errors.New("has an alpha that is not between 0 and 1")
	}
	return nil
}

type base struct {
	BG      hex `json:"bg"`
	FG      hex `json:"fg"`
	Accent  hex `json:"accent"`
	Success hex `json:"success"`
	Warning hex `json:"warning"`
	Danger  hex `json:"danger"`
}

func (b base) colour(name string) (hex, error) {
	value, ok := map[string]hex{"bg": b.BG, "fg": b.FG, "accent": b.Accent, "success": b.Success, "warning": b.Warning, "danger": b.Danger}[name]
	if !ok {
		return "", fmt.Errorf("points to %q, which base does not have", name)
	}
	return value, nil
}

type document struct {
	Background     link `json:"background"`
	Text           link `json:"text"`
	Muted          link `json:"muted"`
	Accent         link `json:"accent"`
	Border         link `json:"border"`
	CodeBackground link `json:"codeBackground"`
	Success        link `json:"success"`
	Warning        link `json:"warning"`
	Danger         link `json:"danger"`
}

func (d *document) resolve(b base) error {
	for _, l := range []*link{&d.Background, &d.Text, &d.Muted, &d.Accent, &d.Border, &d.CodeBackground, &d.Success, &d.Warning, &d.Danger} {
		name, found := strings.CutPrefix(string(*l), basePrefix)
		if !found {
			continue
		}
		value, err := b.colour(name)
		if err != nil {
			return err
		}
		*l = link(value)
	}
	return nil
}

type identity struct {
	Token string `json:"token"`
	pair
}

type roles struct {
	Base struct {
		Mate struct {
			Dark  base `json:"dark"`
			Light base `json:"light"`
		} `json:"mate"`
	} `json:"base"`
	Document struct {
		System struct {
			Dark  document `json:"dark"`
			Light document `json:"light"`
		} `json:"system"`
		Mate struct {
			Dark  document `json:"dark"`
			Light document `json:"light"`
		} `json:"mate"`
	} `json:"document"`
	Identity []identity `json:"identity"`
	Mac      struct {
		Mix      map[string]float64 `json:"mix"`
		Contrast map[string]float64 `json:"contrast"`
	} `json:"mac"`
	Phone map[string]phoneRole `json:"phone"`
	Tones struct {
		Names   []string          `json:"names"`
		Aliases map[string]string `json:"aliases"`
	} `json:"tones"`
}

func (r roles) Fallback() pair {
	for _, i := range r.Identity {
		if i.Token == fallbackIdentity {
			return i.pair
		}
	}
	return pair{}
}

type alphaSource struct{ Swift, CSS string }

func (r roles) Source(name string) (alphaSource, error) {
	if name == tintSource {
		return alphaSource{"accentColor", "--p-accent"}, nil
	}
	role := r.Phone[name]
	if role.Paired() {
		return alphaSource{name, "--p-" + kebab(name)}, nil
	}
	if variable, ok := cssInks[role.System]; ok {
		return alphaSource{name, variable}, nil
	}
	return alphaSource{}, fmt.Errorf("has an alpha of %q, which is not %q, a phone role with light and dark or the system label", name, tintSource)
}

func (r roles) AliasNames() []string { return slices.Sorted(maps.Keys(r.Tones.Aliases)) }

var functions = template.FuncMap{
	"swift":   func(h hex) string { return "0x" + strings.TrimPrefix(string(h), "#") },
	"number":  func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) },
	"percent": func(v float64) string { return strconv.FormatFloat(math.Round(v*10000)/100, 'f', -1, 64) + "%" },
	"quoted": func(values []string) string {
		quoted := make([]string, len(values))
		for i, v := range values {
			quoted[i] = strconv.Quote(v)
		}
		return strings.Join(quoted, ", ")
	},
	"component": func(h hex, shift int) (string, error) {
		value, err := strconv.ParseUint(strings.TrimPrefix(string(h), "#"), 16, 32)
		return strconv.FormatFloat(float64(value>>shift&0xFF)/255, 'f', 3, 64), err
	},
	"constant": func(tone string) string { return "Tone" + strings.ToUpper(tone[:1]) + tone[1:] },
	"kebab":    kebab,
}

func kebab(name string) string {
	var b strings.Builder
	for _, c := range name {
		if unicode.IsUpper(c) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}

const swiftRoles = `// Code generated by tools/colourgen; DO NOT EDIT.

public struct RolePair: Sendable, Equatable {
    public let light: UInt32
    public let dark: UInt32
}

public struct RoleBase: Sendable, Equatable {
    public let bg: UInt32
    public let fg: UInt32
    public let accent: UInt32
    public let success: UInt32
    public let warning: UInt32
    public let danger: UInt32
}

public enum Roles {
{{- with .Base.Mate.Dark}}
    public static let mateDark = RoleBase(bg: {{swift .BG}}, fg: {{swift .FG}}, accent: {{swift .Accent}}, success: {{swift .Success}}, warning: {{swift .Warning}}, danger: {{swift .Danger}})
{{- end}}
{{- with .Base.Mate.Light}}
    public static let mateLight = RoleBase(bg: {{swift .BG}}, fg: {{swift .FG}}, accent: {{swift .Accent}}, success: {{swift .Success}}, warning: {{swift .Warning}}, danger: {{swift .Danger}})
{{- end}}

    public enum Mix {
{{- range $name, $value := .Mac.Mix}}
        public static let {{$name}}: Double = {{number $value}}
{{- end}}
    }

    public enum Contrast {
{{- range $name, $value := .Mac.Contrast}}
        public static let {{$name}}: Double = {{number $value}}
{{- end}}
    }

    public enum Phone {
{{- range $name, $value := .Phone}}
{{- if $value.Paired}}
        public static let {{$name}} = RolePair(light: {{swift $value.Light}}, dark: {{swift $value.Dark}})
{{- end}}
{{- end}}
    }

    public static let identityTokens = [{{range $i, $value := .Identity}}{{if $i}}, {{end}}"{{$value.Token}}"{{end}}]

    public static func identity(_ token: String?) -> RolePair {
        switch token {
{{- range .Identity}}
        case "{{.Token}}": RolePair(light: {{swift .Light}}, dark: {{swift .Dark}})
{{- end}}
{{- with .Fallback}}
        default: RolePair(light: {{swift .Light}}, dark: {{swift .Dark}})
{{- end}}
        }
    }

    public static let toneNames = [{{quoted .Tones.Names}}]

    public static func canonicalTone(_ name: String?) -> String? {
        switch name {
{{- range $alias, $tone := .Tones.Aliases}}
        case "{{$alias}}": "{{$tone}}"
{{- end}}
        default: name.flatMap { toneNames.contains($0) ? $0 : nil }
        }
    }
}
`

const swiftDocument = `// Code generated by tools/colourgen; DO NOT EDIT.

struct DocumentColours: Sendable {
    let background: String
    let text: String
    let muted: String
    let accent: String
    let border: String
    let codeBackground: String
    let success: String
    let warning: String
    let danger: String
}

enum DocumentBase {
{{- template "colours" (named "systemDark" .Document.System.Dark)}}
{{- template "colours" (named "systemLight" .Document.System.Light)}}
{{- template "colours" (named "mateDark" .Document.Mate.Dark)}}
{{- template "colours" (named "mateLight" .Document.Mate.Light)}}
}
{{define "colours"}}
    static let {{.Name}} = DocumentColours(
{{- with .Colours}}
        background: "{{.Background}}", text: "{{.Text}}", muted: "{{.Muted}}", accent: "{{.Accent}}", border: "{{.Border}}",
        codeBackground: "{{.CodeBackground}}", success: "{{.Success}}", warning: "{{.Warning}}", danger: "{{.Danger}}"
{{- end}}
    )
{{- end}}`

const css = `/* Code generated by tools/colourgen; DO NOT EDIT. */` + cssMac + cssPhone + "\n"

const cssMac = `{{- with .Base.Mate.Dark}}
.th-mate{--bg:{{.BG}};--fg:{{.FG}};--ac:{{.Accent}};--ok:{{.Success}};--wa:{{.Warning}};--er:{{.Danger}}}
{{- end}}
{{- with .Base.Mate.Light}}
.th-matelight{--bg:{{.BG}};--fg:{{.FG}};--ac:{{.Accent}};--ok:{{.Success}};--wa:{{.Warning}};--er:{{.Danger}}}
{{- end}}
.th-kanagawa,.th-onedark,.th-mate,.th-cdark{ {{- range $i, $value := .Identity}}{{if $i}};{{end}}--id-{{$value.Token}}:{{$value.Dark}}{{end -}} }
.th-latte,.th-matelight,.th-clight{ {{- range $i, $value := .Identity}}{{if $i}};{{end}}--id-{{$value.Token}}:{{$value.Light}}{{end -}} }
{{- with .Mac.Mix}}
.cm{
  --s1:color-mix(in srgb,var(--fg) {{percent .surface1}},var(--bg));
  --s2:color-mix(in srgb,var(--fg) {{percent .surface2}},var(--bg));
  --s3:color-mix(in srgb,var(--fg) {{percent .surface3}},var(--bg));
  --hov:color-mix(in srgb,var(--fg) {{percent .hover}},transparent);
  --prs:color-mix(in srgb,var(--fg) {{percent .pressed}},transparent);
  --sel:color-mix(in srgb,var(--ac) {{percent .selected}},transparent);
  --seli:color-mix(in srgb,var(--fg) {{percent .selectedIdle}},transparent);
  --bd:color-mix(in srgb,var(--fg) {{percent .border}},transparent);
  --bd2:color-mix(in srgb,var(--fg) {{percent .borderStrong}},transparent);
  --ac-bg:color-mix(in srgb,var(--ac) {{percent .toneBg}},transparent);
  --ok-bg:color-mix(in srgb,var(--ok) {{percent .toneBg}},transparent);
  --wa-bg:color-mix(in srgb,var(--wa) {{percent .toneBg}},transparent);
  --er-bg:color-mix(in srgb,var(--er) {{percent .toneBg}},transparent);
  --ac-bd:color-mix(in srgb,var(--ac) {{percent .toneBorder}},transparent);
  --ok-bd:color-mix(in srgb,var(--ok) {{percent .toneBorder}},transparent);
  --wa-bd:color-mix(in srgb,var(--wa) {{percent .toneBorder}},transparent);
  --er-bd:color-mix(in srgb,var(--er) {{percent .toneBorder}},transparent);
}
{{- end}}`

const cssPhone = `
.cm.comp.th-cdark{ {{- range $name, $value := .Phone}}{{if $value.Paired}}--p-{{kebab $name}}:{{$value.Dark}};{{else if $value.Alpha}}--p-{{kebab $name}}:color-mix(in srgb,var({{($.Source $value.Alpha.Role).CSS}}) {{percent $value.Alpha.Amount}},transparent);{{end}}{{end -}} }
.cm.comp.th-clight{ {{- range $name, $value := .Phone}}{{if $value.Paired}}--p-{{kebab $name}}:{{$value.Light}};{{else if $value.Alpha}}--p-{{kebab $name}}:color-mix(in srgb,var({{($.Source $value.Alpha.Role).CSS}}) {{percent $value.Alpha.Amount}},transparent);{{end}}{{end -}} }`

const accent = `{
  "colors" : [
    {
{{- with .Phone.accent.Light}}
      "color" : {
        "color-space" : "srgb",
        "components" : { "alpha" : "1.000", "blue" : "{{component . 0}}", "green" : "{{component . 8}}", "red" : "{{component . 16}}" }
      },
{{- end}}
      "idiom" : "universal"
    },
    {
      "appearances" : [ { "appearance" : "luminosity", "value" : "dark" } ],
{{- with .Phone.accent.Dark}}
      "color" : {
        "color-space" : "srgb",
        "components" : { "alpha" : "1.000", "blue" : "{{component . 0}}", "green" : "{{component . 8}}", "red" : "{{component . 16}}" }
      },
{{- end}}
      "idiom" : "universal"
    }
  ],
  "info" : { "author" : "xcode", "version" : 1 }
}
`

const tones = `// Code generated by tools/colourgen; DO NOT EDIT.

package sdui

const (
{{- range .Tones.Names}}
	{{constant .}} = "{{.}}"
{{- end}}
)

func ValidTone(name string) bool {
	switch name {
	case ""{{range .Tones.Names}}, {{constant .}}{{end}}{{range .AliasNames}}, "{{.}}"{{end}}:
		return true
	}
	return false
}
`

const palette = `// Code generated by tools/colourgen; DO NOT EDIT.

import SwiftUI
import UIKit

import CompanionKit

extension Color {
{{- range $name, $value := .Phone}}
{{- if $value.Paired}}
    static let {{$name}} = Color(Roles.Phone.{{$name}})
{{- else if $value.System}}
    static let {{$name}} = Color(uiColor: .{{$value.System}})
{{- else}}
    static let {{$name}} = Color.{{($.Source $value.Alpha.Role).Swift}}.opacity({{number $value.Alpha.Amount}})
{{- end}}
{{- end}}
}
`

type namedColours struct {
	Name    string
	Colours document
}

func decodeStrict(data []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(into)
}

func (r *roles) check() error {
	if r.Fallback() == (pair{}) {
		return fmt.Errorf("no identity %q", fallbackIdentity)
	}
	for _, alias := range r.AliasNames() {
		if tone := r.Tones.Aliases[alias]; !slices.Contains(r.Tones.Names, tone) {
			return fmt.Errorf("tone alias %q points to the unknown tone %q", alias, tone)
		}
	}
	for _, d := range []struct {
		name    string
		colours *document
		base    base
	}{
		{"system.dark", &r.Document.System.Dark, r.Base.Mate.Dark},
		{"system.light", &r.Document.System.Light, r.Base.Mate.Light},
		{"mate.dark", &r.Document.Mate.Dark, r.Base.Mate.Dark},
		{"mate.light", &r.Document.Mate.Light, r.Base.Mate.Light},
	} {
		if err := d.colours.resolve(d.base); err != nil {
			return fmt.Errorf("document %s %w", d.name, err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Phone)) {
		role := r.Phone[name]
		if err := role.check(); err != nil {
			return fmt.Errorf("phone role %q %w", name, err)
		}
		if role.Base != "" {
			light, err := r.Base.Mate.Light.colour(role.Base)
			if err != nil {
				return fmt.Errorf("phone role %q %w", name, err)
			}
			dark, err := r.Base.Mate.Dark.colour(role.Base)
			if err != nil {
				return fmt.Errorf("phone role %q %w", name, err)
			}
			role.pair = pair{light, dark}
			r.Phone[name] = role
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Phone)) {
		if a := r.Phone[name].Alpha; a != nil {
			if _, err := r.Source(a.Role); err != nil {
				return fmt.Errorf("phone role %q %w", name, err)
			}
		}
	}
	return nil
}

func load(root string) (roles, error) {
	var r roles
	data, err := os.ReadFile(filepath.Join(root, rolesPath))
	if err != nil {
		return r, err
	}
	if err := decodeStrict(data, &r); err != nil {
		return r, fmt.Errorf("%s: %w", rolesPath, err)
	}
	if err := r.check(); err != nil {
		return r, fmt.Errorf("%s: %w", rolesPath, err)
	}
	return r, nil
}

func render(name, text string, r roles) ([]byte, error) {
	t, err := template.New(name).Option("missingkey=error").Funcs(functions).Funcs(template.FuncMap{
		"named": func(name string, colours document) namedColours { return namedColours{name, colours} },
	}).Parse(text)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, r); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func generate(r roles) (map[string][]byte, error) {
	files := map[string][]byte{}
	for path, text := range map[string]string{cssPath: css, swiftRolesPath: swiftRoles, documentPath: swiftDocument, accentPath: accent, tonesPath: tones, palettePath: palette} {
		out, err := render(path, text, r)
		if err != nil {
			return nil, err
		}
		files[path] = out
		if strings.HasSuffix(path, ".go") {
			if files[path], err = format.Source(out); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		if !bytes.HasSuffix(files[path], []byte("\n")) {
			files[path] = append(files[path], '\n')
		}
	}
	return files, nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func run(root string, check bool) error {
	r, err := load(root)
	if err != nil {
		return err
	}
	files, err := generate(r)
	if err != nil {
		return err
	}
	var differing []string
	for _, path := range slices.Sorted(maps.Keys(files)) {
		current, err := os.ReadFile(filepath.Join(root, path))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		switch {
		case err == nil && bytes.Equal(current, files[path]):
		case check:
			differing = append(differing, path)
		default:
			if err := writeFile(filepath.Join(root, path), files[path]); err != nil {
				return err
			}
		}
	}
	if len(differing) > 0 {
		return fmt.Errorf("these files differ from %s, run make colours:\n%s", rolesPath, strings.Join(differing, "\n"))
	}
	return nil
}

func main() {
	check := flag.Bool("check", false, "fail when a generated file differs")
	flag.Parse()
	if err := run(".", *check); err != nil {
		fmt.Fprintln(os.Stderr, "colourgen:", err)
		os.Exit(1)
	}
}
