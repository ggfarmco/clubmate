package texts

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const shortRunes = 20

var (
	cardLead     = regexp.MustCompile(`(?i)^(карточка|card)\s+(#\d+|№\s?\d+|«[^»]*»)[^.:?]*[.:]\s*`)
	questionLead = regexp.MustCompile(`(?i)^(вопрос|question):\s*`)
	topicLead    = regexp.MustCompile(`^[^.:?«]{3,40}:\s+(\S.*\?)$`)
	marks        = strings.NewReplacer("**", "", "`", "")
)

func Headline(text, title string, more int) string {
	q := ask(text)
	if q == "" {
		return title
	}
	if utf8.RuneCountInString(q) < shortRunes && title != "" {
		q = title + ": " + q
	}
	if more > 0 {
		q += fmt.Sprintf(" +%d", more)
	}
	return q
}

func ask(text string) string {
	all := sentences(cardLead.ReplaceAllString(plain(text), ""))
	if len(all) == 0 {
		return ""
	}
	pick := all[max(0, slices.IndexFunc(all, func(s string) bool { return strings.HasSuffix(s, "?") }))]
	pick = cardLead.ReplaceAllString(questionLead.ReplaceAllString(pick, ""), "")
	return Upper(topicLead.ReplaceAllString(pick, "$1"))
}

func plain(text string) string {
	return strings.Join(strings.Fields(marks.Replace(text)), " ")
}

func sentences(text string) []string {
	var out []string
	runes := []rune(text)
	start := 0
	for i := 0; i < len(runes); i++ {
		if end := quoteEnd(runes, i); end > i {
			i = end
			continue
		}
		if strings.ContainsRune(".!?", runes[i]) && (i+1 == len(runes) || runes[i+1] == ' ') {
			out = append(out, strings.TrimSpace(string(runes[start:i+1])))
			start = i + 1
		}
	}
	if rest := strings.TrimSpace(string(runes[start:])); rest != "" {
		out = append(out, rest)
	}
	return out
}

func quoteEnd(runes []rune, i int) int {
	closing := map[rune]rune{'«': '»', '"': '"'}[runes[i]]
	if closing == 0 {
		return i
	}
	n := slices.Index(runes[i+1:], closing)
	return i + 1 + n
}

// Upper makes the first letter a capital one.
func Upper(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
