package main

import (
	"cmp"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/boardwire"
)

const (
	hiddenPath    = "…"
	secretRemoved = "‹secret removed›"
	treesDir      = ".worktrees/"
	pathChars     = `(?:\\ |[^\s"'` + "`" + `<>()\[\]{}|,;«»*?\\])`
)

var (
	inlineData = regexp.MustCompile(`data:[\w/+.-]+(?:;[\w=-]+)*;base64,[A-Za-z0-9+/=]+`)
	webURL     = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>` + "`" + `]+`)
	anyPath    = regexp.MustCompile(`(?:file://)?(?:/Users/|/home/|/private/|/tmp/|/var/|/Volumes/|/root/|/srv/|/mnt/|/opt/|~/)` + pathChars + `*`)
	dashPath   = regexp.MustCompile(`-(?:private-|Users-|Volumes-)[\w.-]+`)
	treePath   = regexp.MustCompile(`(?:\./)?\.worktrees(?:/` + pathChars + `*)?`)

	branchKinds = []string{"factory", "feat", "feature", "fix", "chore", "docs", "exp", "design", "backlog", "test", "refactor", "release", "hotfix", "perf", "build", "ci"}

	pathHints = []string{"/Users/", "/home/", "/private/", "/tmp/", "/var/", "/Volumes/", "/root/", "/srv/", "/mnt/", "/opt/", "~/"}
	dashHints = []string{"-private-", "-Users-", "-Volumes-"}

	secretForms = []secretForm{
		{"PRIVATE KEY", regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(?:.*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|(?:(?:\\n|\s)*[A-Za-z0-9+/=]{20,})+)`)},
		{"gh", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}`)},
		{"github_pat_", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`)},
		{"glpat-", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
		{"IA", regexp.MustCompile(`\bA[KS]IA[0-9A-Z]{16}\b`)},
		{"AIza", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
		{"cmt_", regexp.MustCompile(`\bcmt_[A-Za-z0-9_-]{16,}`)},
		{"cmb_", regexp.MustCompile(`\bcmb_[A-Za-z0-9_-]{16,}`)},
		{"cmr_", regexp.MustCompile(`\bcmr_[A-Za-z0-9_-]{16,}`)},
		{"xox", regexp.MustCompile(`\bxox[a-z]-[A-Za-z0-9-]{10,}`)},
		{"k_", regexp.MustCompile(`\b[sr]k_(?:live|test)_[A-Za-z0-9]{16,}`)},
		{"npm_", regexp.MustCompile(`\bnpm_[A-Za-z0-9]{30,}`)},
		{"://", regexp.MustCompile(`(\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s/:@"'<>]*:)[^\s/@"'<>‹]+(@)`)},
		{"#", regexp.MustCompile(`((?:/join|/host|://board\?[^\s#"'<>]*)#)[A-Za-z0-9_-]{22}\b`)},
		{"eyJ", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
	}
	skKey = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)
)

type secretForm struct {
	hint string
	form *regexp.Regexp
}

type scrubber struct {
	repos    []string
	known    []string
	literal  *regexp.Regexp
	branches []string
	stored   hider
}

func newScrubber(home, repo string, folders []string) scrubber {
	s := scrubber{}
	if repo = strings.TrimSuffix(repo, "/"); repo != "" {
		s.repos = append(s.repos, repo)
	}
	known := append([]string{home}, append(slices.Clone(folders), s.repos...)...)
	known = slices.DeleteFunc(known, func(dir string) bool { return !filepath.IsAbs(dir) || dir == "/" })
	slices.SortFunc(known, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	quoted := make([]string, 0, len(known))
	for _, dir := range slices.Compact(known) {
		s.known = append(s.known, strings.ToLower(dir))
		quoted = append(quoted, regexp.QuoteMeta(dir))
	}
	if len(quoted) > 0 {
		s.literal = regexp.MustCompile(`(?i:(?:file://)?(?:` + strings.Join(quoted, "|") + `))(?:/` + pathChars + `*)?`)
	}
	return s
}

func (s scrubber) withBranches(branches []string) scrubber {
	s.branches = slices.DeleteFunc(slices.Clone(branches), func(b string) bool { return b == "" })
	slices.SortFunc(s.branches, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	s.branches = slices.Compact(s.branches)
	return s
}

func (s scrubber) text(in string) string {
	if in == "" {
		return in
	}
	if !strings.Contains(in, ";base64,") {
		return s.paths(secrets(in))
	}
	return outside(in, inlineData, func(part string) string { return s.paths(secrets(part)) })
}

func (s scrubber) paths(in string) string {
	if s.literal != nil && hasAny(strings.ToLower(in), s.known) {
		in = replaceAt(in, s.literal, func(before rune, m string) string { return s.short(m) })
	}
	if !hasAny(in, pathHints) && !hasAny(in, dashHints) && !strings.Contains(in, ".worktrees") {
		return in
	}
	return outside(in, webURL, func(part string) string {
		if hasAny(part, pathHints) {
			part = replaceAt(part, anyPath, func(before rune, m string) string {
				if inWord(before) && !strings.HasPrefix(m, "/Users/") {
					return m
				}
				return s.short(m)
			})
		}
		if strings.Contains(part, strings.TrimSuffix(treesDir, "/")) {
			part = replaceAt(part, treePath, func(before rune, m string) string {
				if inWord(before) {
					return m
				}
				return s.inTree(strings.TrimPrefix(m, "./"))
			})
		}
		if !hasAny(part, dashHints) {
			return part
		}
		return replaceAt(part, dashPath, func(before rune, m string) string {
			if inWord(before) {
				return m
			}
			return hiddenPath
		})
	})
}

func (s scrubber) short(m string) string {
	m = strings.TrimPrefix(m, "file://")
	for _, repo := range s.repos {
		if len(m) >= len(repo) && strings.EqualFold(m[:len(repo)], repo) && (len(m) == len(repo) || m[len(repo)] == '/') {
			rest := strings.TrimPrefix(m[len(repo):], "/")
			switch {
			case rest == "":
				return path.Base(repo)
			case strings.HasPrefix(rest, treesDir) || rest == strings.TrimSuffix(treesDir, "/"):
				return s.inTree(rest)
			}
			return rest
		}
	}
	clean := strings.Trim(m, "/")
	name := path.Base(clean)
	if parts := strings.Split(clean, "/"); len(parts) < 2 || len(parts) == 2 && slices.Contains([]string{"Users", "home"}, parts[0]) {
		return hiddenPath
	}
	if dashPath.MatchString("-" + strings.TrimPrefix(name, "-")) {
		return hiddenPath
	}
	return hiddenPath + "/" + name
}

func (s scrubber) inTree(m string) string {
	rest := strings.TrimPrefix(strings.TrimPrefix(m, strings.TrimSuffix(treesDir, "/")), "/")
	for _, branch := range s.branches {
		if in, ok := strings.CutPrefix(rest+"/", branch+"/"); ok {
			return cmp.Or(strings.Trim(in, "/"), hiddenPath)
		}
	}
	first, in, _ := strings.Cut(rest, "/")
	if slices.Contains(branchKinds, first) {
		_, in, _ = strings.Cut(in, "/")
	}
	return cmp.Or(strings.Trim(in, "/"), hiddenPath)
}

func (s scrubber) hide(texts []string) ([]string, error) {
	if s.stored == nil || len(texts) == 0 {
		return texts, nil
	}
	return s.stored(texts)
}

func (s scrubber) clean(bodies []boardwire.Body) ([]boardwire.Body, error) {
	copies := make([]reflect.Value, len(bodies))
	var found []reflect.Value
	for i, body := range bodies {
		copies[i] = reflect.New(reflect.TypeOf(body)).Elem()
		copies[i].Set(reflect.ValueOf(body))
		switch body := body.(type) {
		case boardwire.Person, boardwire.StepDocs:
			continue
		case boardwire.Dossier:
			dossierTexts(body, func(text *string) { found = append(found, reflect.ValueOf(text).Elem()) })
			continue
		}
		eachText(copies[i], func(v reflect.Value) { found = append(found, v) })
	}
	texts := make([]string, len(found))
	for i, v := range found {
		texts[i] = v.String()
	}
	texts, err := s.hide(texts)
	if err != nil {
		return nil, err
	}
	for i, v := range found {
		v.SetString(s.text(texts[i]))
	}
	out := make([]boardwire.Body, len(copies))
	for i, v := range copies {
		out[i] = v.Interface().(boardwire.Body)
	}
	return out, nil
}

func eachText(v reflect.Value, fn func(reflect.Value)) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			eachText(v.Elem(), fn)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				eachText(v.Field(i), fn)
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			eachText(v.Index(i), fn)
		}
	case reflect.String:
		if v.CanSet() && v.String() != "" {
			fn(v)
		}
	}
}

func secrets(in string) string {
	for _, f := range secretForms {
		if strings.Contains(in, f.hint) {
			in = f.form.ReplaceAllString(in, "${1}"+secretRemoved+"${2}")
		}
	}
	if !strings.Contains(in, "sk-") {
		return in
	}
	return skKey.ReplaceAllStringFunc(in, func(m string) string {
		if strings.ContainsFunc(m, unicode.IsDigit) && strings.ContainsFunc(m, unicode.IsUpper) {
			return secretRemoved
		}
		return m
	})
}

func outside(in string, skip *regexp.Regexp, fn func(string) string) string {
	var out strings.Builder
	at := 0
	for _, loc := range skip.FindAllStringIndex(in, -1) {
		if skip == webURL && strings.HasPrefix(in[loc[0]:], "file://") {
			continue
		}
		out.WriteString(fn(in[at:loc[0]]))
		out.WriteString(in[loc[0]:loc[1]])
		at = loc[1]
	}
	out.WriteString(fn(in[at:]))
	return out.String()
}

func replaceAt(in string, form *regexp.Regexp, fn func(before rune, m string) string) string {
	var out strings.Builder
	at := 0
	for _, loc := range form.FindAllStringIndex(in, -1) {
		before, _ := utf8.DecodeLastRuneInString(in[:loc[0]])
		out.WriteString(in[at:loc[0]])
		out.WriteString(fn(before, in[loc[0]:loc[1]]))
		at = loc[1]
	}
	out.WriteString(in[at:])
	return out.String()
}

func hasAny(in string, hints []string) bool {
	return slices.ContainsFunc(hints, func(hint string) bool { return strings.Contains(in, hint) })
}

func inWord(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./~", r))
}
