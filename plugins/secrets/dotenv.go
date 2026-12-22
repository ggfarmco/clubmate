package main

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	whyVariable   = "has a variable"
	whyOpenQuote  = "a quote does not end"
	whyHash       = "a # that some tools read as a note"
	whyEmpty      = "empty"
	whyBackslash  = `a \ that tools read in two ways`
	whyBacktick   = "backticks that tools read in two ways"
	whyAfterQuote = "text after the closing quote"
	whyName       = "a name that no secret can set"
	whyNotText    = "not plain text"
	whyLong       = "too long"
	whyTwice      = "the name is there twice"

	blanks = " \t"
)

var (
	assignPattern = regexp.MustCompile(`^[ \t]*(?:export[ \t]+)?([A-Za-z0-9_.-]+)[ \t]*=[ \t]*`)
	afterPattern  = regexp.MustCompile(`^(?:[ \t]*|[ \t]+#[^\r\n]*)(?:\r?\n|\r?$)`)
	barePattern   = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]+$`)

	bom = []byte("\ufeff")
)

type envLine struct {
	Name  string
	Value string
	Why   string
	start int
	end   int
}

type envPair struct {
	Env   string
	Value string
}

func parseDotenv(raw []byte) []envLine {
	var out []envLine
	seen := map[string]int{}
	at := 0
	if bytes.HasPrefix(raw, bom) {
		at = len(bom)
	}
	for at < len(raw) {
		end := lineEnd(raw, at)
		m := assignPattern.FindSubmatchIndex(raw[at:end])
		if m == nil {
			at = end
			continue
		}
		l := envLine{Name: string(raw[at+m[2] : at+m[3]]), start: at, end: end}
		l.read(raw, at+m[1])
		if l.Why == "" {
			l.Why = l.unfit()
		}
		seen[l.Name]++
		out = append(out, l)
		at = l.end
	}
	for i := range out {
		if seen[out[i].Name] > 1 {
			out[i].Why = whyTwice
		}
		if out[i].Why != "" {
			out[i].Value = ""
		}
	}
	return out
}

func lineEnd(raw []byte, at int) int {
	if i := bytes.IndexByte(raw[at:], '\n'); i >= 0 {
		return at + i + 1
	}
	return len(raw)
}

func (l *envLine) read(raw []byte, at int) {
	if at < l.end && (raw[at] == '"' || raw[at] == '\'') {
		l.readQuoted(raw, at+1, raw[at])
		return
	}
	text := strings.TrimRight(strings.TrimSuffix(string(raw[at:l.end]), "\n"), "\r")
	l.Value = strings.Trim(text, blanks)
	switch {
	case strings.HasPrefix(l.Value, "`"):
		l.Why = whyBacktick
	case strings.Contains(l.Value, "#"):
		l.Why = whyHash
	case strings.TrimSpace(l.Value) != l.Value || strings.Contains(l.Value, "\r"):
		l.Why = whyNotText
	}
}

func (l *envLine) readQuoted(raw []byte, at int, quote byte) {
	l.Why = whyOpenQuote
	size := bytes.IndexByte(raw[at:], quote)
	for size > 0 && raw[at+size-1] == '\\' && oddSlashes(raw[at:at+size]) {
		next := bytes.IndexByte(raw[at+size+1:], quote)
		if next < 0 {
			break
		}
		size += 1 + next
	}
	if size < 0 {
		return
	}
	rest := raw[at+size+1:]
	after := afterPattern.Find(rest)
	if after == nil && len(rest) > 0 {
		if at+size < l.end {
			l.Why = whyAfterQuote
		}
		return
	}
	l.end = at + size + 1 + len(after)
	l.Why = ""
	l.Value = strings.ReplaceAll(string(raw[at:at+size]), "\r\n", "\n")
	if strings.Contains(l.Value, "\r") {
		l.Why = whyNotText
		return
	}
	if quote == '\'' {
		if strings.Contains(l.Value, `\\`) || strings.Contains(l.Value, `\'`) || strings.HasSuffix(l.Value, `\`) {
			l.Why = whyBackslash
		}
		return
	}
	plain := strings.NewReplacer(`\n`, "", `\r`, "").Replace(l.Value)
	if strings.Contains(plain, `\`) || strings.Contains(l.Value, `\\`) {
		l.Why = whyBackslash
		return
	}
	l.Value = strings.NewReplacer(`\n`, "\n", `\r`, "\r").Replace(l.Value)
}

func oddSlashes(text []byte) bool {
	return (len(text)-len(bytes.TrimRight(text, `\`)))%2 == 1
}

func (l *envLine) unfit() string {
	at := strings.IndexByte(l.Value, '$')
	switch {
	case l.Value == "":
		return whyEmpty
	case at >= 0 && at < len(l.Value)-1:
		return whyVariable
	case !utf8.ValidString(l.Value) || strings.ContainsRune(l.Value, 0):
		return whyNotText
	case len(l.Value) > maxValue:
		return whyLong
	case checkEnvName(l.Name) != nil:
		return whyName
	}
	return ""
}

func dropLines(raw []byte, lines []envLine, drop map[string]bool) []byte {
	var out []byte
	at := 0
	for _, l := range lines {
		if drop[l.Name] && l.Why == "" {
			out = append(out, raw[at:l.start]...)
			at = l.end
		}
	}
	return append(out, raw[at:]...)
}

func writeDotenv(pairs []envPair) ([]byte, error) {
	var b bytes.Buffer
	for _, pair := range pairs {
		text, ok := quoteEnv(pair.Value)
		if !ok {
			return nil, fmt.Errorf("no .env line can hold the value of %s: it has quotes, a $, a \\ or a line break that tools read in more than one way. Run without --dotenv, the program has it in its environment", pair.Env)
		}
		b.WriteString(pair.Env + "=" + text + "\n")
	}
	return b.Bytes(), nil
}

func quoteEnv(v string) (string, bool) {
	switch {
	case strings.ContainsAny(v, "\r\x00") || !utf8.ValidString(v):
		return "", false
	case barePattern.MatchString(v):
		return v, true
	case !strings.Contains(v, "'") && !strings.Contains(v, `\\`) && !strings.HasSuffix(v, `\`):
		return "'" + v + "'", true
	case !strings.ContainsAny(v, "\"$\\"):
		return `"` + v + `"`, true
	case !strings.ContainsAny(v, "#$\n") && strings.TrimSpace(v) == v && !strings.ContainsAny(v[:1], "\"'`"):
		return v, true
	}
	return "", false
}
