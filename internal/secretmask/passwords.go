package secretmask

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	namedValue  = regexp.MustCompile("([A-Za-z0-9_.-]+)[\"'`]?[ \t]*(?::=|=>|[:=])[ \t]*")
	quotedValue = regexp.MustCompile("^(?:\"((?:[^\"\\\\\n]|\\\\.)*)\"|'([^'\n]*)'|`([^`\n]*)`)")
	lineComment = regexp.MustCompile(`[ \t]+(#|//).*$`)
	nextSetting = regexp.MustCompile(`(;[ \t]*([A-Za-z][A-Za-z0-9 _-]*=.*)?|[ \t]+[A-Za-z][A-Za-z0-9_]*=.*)$`)
	yamlBlock   = regexp.MustCompile(`^[|>][+-]?[1-9]?[+-]?$`)
	longLetters = regexp.MustCompile(`^[A-Za-z][a-z]{23,}$|^[A-Z]{24,}$`)
	authScheme  = regexp.MustCompile(`(?i)^(bearer|basic|token|bot)[ \t]+`)

	netrcFile     = regexp.MustCompile(`(?m)^[ \t]*(machine[ \t]+\S+|default)([ \t]|\r?$)`)
	netrcPassword = regexp.MustCompile(`(?m)(?:^|[ \t])password[ \t]+(\S+)`)
	pgpassLine    = regexp.MustCompile(`(?m)^(?:[^:\\\s]|\\.)+:(?:\d{1,5}|\*):(?:[^:\\\n]|\\.)+:((?:[^:\\\n]|\\.)+):(.+)$`)
	pgpassEscape  = regexp.MustCompile(`\\(.)`)
	urlPassword   = regexp.MustCompile("://([^\\s/@:\"'`]*):([^\\s/@\"'`]+)@")

	secretWords   = regexp.MustCompile(`secret|token|apikey|accesskey|privatekey|accountkey|clientkeydata|credential|auth`)
	passwordWords = regexp.MustCompile(`password|passwd|passphrase|pwd`)
	otherWords    = strings.NewReplacer("authoriz", "auth", "author", "", "tokeniz", "")
	plainNames    = regexp.MustCompile(`(id|uri|url|name|type|file|path|expiry|provider|method|host|mode|scopes?|issuer|audience|env|ref|passwordkey)$|expires`)

	plainValue = regexp.MustCompile(`^(true|false|null|[+-]?\d[\d_.,]*|\d{4}-\d\d-\d\d([T ][\d:.,Z+-]*)?|\$\{.*\}|\$\([^)]*\)|\$[A-Z_][A-Z0-9_]*|<[^>]*>|%\([^)]*\)s|\{\{.*\}\}|[A-Za-z][A-Za-z0-9+.-]*://.*|[A-Z]+[0-9]*(_[A-Z]+[0-9]*)+)$`)
	filePath   = regexp.MustCompile(`^((~|\.\.?)/.*|[A-Za-z]:\\.*|/[A-Za-z0-9._ @-]+(/[A-Za-z0-9._ @-]*)+)$`)
	plainWord  = regexp.MustCompile(`^([A-Z]?[a-z]+|[A-Z]+|[a-z]+([_-][a-z]+)+|([a-z]+|[A-Z][a-z]{2,})([A-Z][a-z]{2,})+|\*[A-Za-z0-9_-]+|.*\s.*)$`)

	commonWords = []string{
		"required", "optional", "disabled", "enabled", "default", "undefined", "password", "passwords", "passphrase", "username",
		"postgres", "postgresql", "mongodb", "rabbitmq", "localhost", "redacted", "placeholder", "external", "internal", "generated",
	}
)

func passwords(v string) []string {
	if !manyLines(v) {
		return nil
	}
	var out []string
	add := func(strong bool, texts ...string) {
		for _, text := range texts {
			if len(text) >= MinValue && !isPlain(text, strong) {
				out = append(out, text)
			}
		}
	}
	lines := strings.Split(strings.ReplaceAll(v, "\r\n", "\n"), "\n")
	for i, line := range lines {
		for at := 0; ; {
			m := namedValue.FindStringSubmatchIndex(line[at:])
			if m == nil {
				break
			}
			name, start := line[at+m[2]:at+m[3]], at+m[1]
			at = start
			secret, strong := namesSecret(name)
			if !secret {
				continue
			}
			texts, used := valueAt(line[start:], strings.ContainsRune(line[:start], '{'))
			at += used
			for _, text := range texts {
				add(strong, text, authScheme.ReplaceAllString(text, ""))
			}
			if len(texts) > 0 && yamlBlock.MatchString(texts[0]) {
				add(strong, blockOf(line, lines[i+1:])...)
			}
		}
	}
	if netrcFile.MatchString(v) {
		for _, m := range netrcPassword.FindAllStringSubmatch(v, -1) {
			add(true, m[1])
		}
	}
	for _, m := range pgpassLine.FindAllStringSubmatch(v, -1) {
		if text := strings.TrimRight(m[2], "\r"); text != m[1] {
			add(true, text, pgpassEscape.ReplaceAllString(text, "$1"))
		}
	}
	for _, m := range urlPassword.FindAllStringSubmatch(v, -1) {
		if m[1] == m[2] {
			continue
		}
		add(true, m[2])
		if text, err := url.PathUnescape(m[2]); err == nil {
			add(true, text)
		}
	}
	return out
}

func manyLines(v string) bool { return strings.Contains(v, "\n") || strings.Contains(v, `\n`) }

func namesSecret(name string) (secret, strong bool) {
	name = strings.ToLower(name[strings.LastIndexByte(name, '.')+1:])
	name = otherWords.Replace(strings.NewReplacer("-", "", "_", "").Replace(name))
	if plainNames.MatchString(name) {
		return false, false
	}
	strong = passwordWords.MatchString(name)
	return strong || secretWords.MatchString(name), strong
}

func valueAt(rest string, inBraces bool) (texts []string, used int) {
	if m := quotedValue.FindStringSubmatch(rest); m != nil {
		text := m[1] + m[2] + m[3]
		if m[1] != "" {
			var decoded string
			if json.Unmarshal([]byte(m[0]), &decoded) == nil {
				return []string{text, decoded}, len(m[0])
			}
		}
		return []string{text}, len(m[0])
	}
	raw := rest
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "{") {
		return nil, 0
	}
	if inBraces {
		if at := strings.IndexAny(raw, ",}"); at >= 0 {
			raw = raw[:at]
		}
	}
	first := raw
	if at := nextSetting.FindStringIndex(raw); at != nil {
		first = raw[:at[0]]
	}
	first = lineComment.ReplaceAllString(first, "")
	for _, text := range []string{first, raw} {
		texts = append(texts, strings.Trim(text, "\"'` \t"))
	}
	return texts, len(first)
}

func blockOf(line string, below []string) []string {
	indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
	var out []string
	for _, next := range below {
		if strings.TrimSpace(next) != "" && indent(next) <= indent(line) {
			break
		}
		out = append(out, strings.TrimSpace(next))
	}
	if strings.Contains(strings.Join(out, "\n"), "-----BEGIN ") {
		return nil
	}
	return out
}

func isPlain(text string, strong bool) bool {
	return plainValue.MatchString(text) || filePath.MatchString(text) || slices.Contains(commonWords, strings.ToLower(text)) || !strong && plainWord.MatchString(text) && !longLetters.MatchString(text)
}
