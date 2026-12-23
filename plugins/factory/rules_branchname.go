package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"clubmate/plugins/internal/gitrepo"
)

const (
	defaultBranchName = "factory/{number}-{slug}"
	fieldNumber       = "{number}"
	fieldSlug         = "{slug}"
	maxTemplate       = 100
	maxSlug           = 40
	maxTailWord       = 2
	minHeadWords      = 2
	emptySlug         = "card"
	revertSlug        = "revert-"
)

var (
	errNoNumber     = errors.New("invalid_params: Add {number}. Without it, two cards with the same title would get one branch.")
	errTwice        = errors.New("invalid_params: Use {number} and {slug} once each.")
	errTemplateLong = fmt.Errorf("invalid_params: The name of a branch is at most %d characters here.", maxTemplate)
	errTemplateName = errors.New("invalid_params: Git doesn't allow this as a branch name.")

	templateField = regexp.MustCompile(`\{[^{}]*\}|[{}]`)
	titleBreak    = regexp.MustCompile(`[:;.](?:\s|$)| — `)

	latin = map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
		'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
		'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
		'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g", 'ў': "u",
		'ß': "ss", 'ø': "o", 'ł': "l", 'æ': "ae", 'œ': "oe", 'đ': "d", 'ı': "i",
		'\'': "", '’': "", 'ʼ': "",
	}
)

func branchName(b Board, c Card, taken []string) string {
	return freeName(renderBranch(branchTemplate(b), cardNo(c), slugOf(c.Title)), taken)
}

func revertBranch(b Board, c Card, commit string) string {
	slug := revertSlug + short(commit)
	if commit == "" {
		slug = revertSlug + "pr-" + strconv.Itoa(c.PR.Number)
	}
	name := renderBranch(branchTemplate(b), cardNo(c), slug)
	if !strings.Contains(branchTemplate(b), fieldSlug) {
		name += "-" + slug
	}
	return name
}

func branchTemplate(b Board) string {
	if b.BranchName == "" {
		return defaultBranchName
	}
	return b.BranchName
}

func checkTemplate(t string) error {
	if len([]rune(t)) > maxTemplate {
		return errTemplateLong
	}
	for _, field := range templateField.FindAllString(t, -1) {
		if field != fieldNumber && field != fieldSlug {
			return fmt.Errorf("invalid_params: %s is not known here. Use {number} and {slug}.", field)
		}
	}
	switch {
	case !strings.Contains(t, fieldNumber):
		return errNoNumber
	case strings.Count(t, fieldNumber) > 1 || strings.Count(t, fieldSlug) > 1:
		return errTwice
	}
	for _, number := range []string{"1", "31.1"} {
		for _, slug := range []string{emptySlug, "lock"} {
			if !gitrepo.ValidBranchName(renderBranch(t, number, slug)) {
				return errTemplateName
			}
		}
	}
	return nil
}

func renderBranch(template, number, slug string) string {
	return strings.NewReplacer(fieldNumber, number, fieldSlug, slug).Replace(template)
}

func freeName(name string, taken []string) string {
	free := func(name string) bool {
		return !slices.ContainsFunc(taken, func(other string) bool {
			return strings.EqualFold(other, name) || len(other) > len(name) && strings.EqualFold(other[:len(name)+1], name+"/")
		})
	}
	out := name
	for n := 2; !free(out); n++ {
		out = name + "-" + strconv.Itoa(n)
	}
	return out
}

func slugOf(title string) string {
	words := slugWords(title)
	if at := titleBreak.FindStringIndex(title); at != nil {
		if head := slugWords(title[:at[0]]); withLetters(head) >= minHeadWords {
			words = head
		}
	}
	if len(words) == 0 {
		return emptySlug
	}
	kept, length := 0, -1
	for kept < len(words) && length+1+len(words[kept]) <= maxSlug {
		length += 1 + len(words[kept])
		kept++
	}
	if kept == 0 {
		return words[0][:maxSlug]
	}
	if kept < len(words) {
		for kept > 1 && len(words[kept-1]) <= maxTailWord {
			kept--
		}
	}
	return strings.Join(words[:kept], "-")
}

func slugWords(text string) []string {
	var out strings.Builder
	for _, r := range strings.ToLower(norm.NFC.String(text)) {
		if s, ok := latin[r]; ok {
			out.WriteString(s)
			continue
		}
		for _, d := range norm.NFKD.String(string(r)) {
			switch {
			case d >= 'a' && d <= 'z' || d >= '0' && d <= '9':
				out.WriteRune(d)
			case !unicode.Is(unicode.Mn, d):
				out.WriteByte(' ')
			}
		}
	}
	return strings.Fields(out.String())
}

func withLetters(words []string) int {
	n := 0
	for _, w := range words {
		if strings.ContainsFunc(w, unicode.IsLetter) {
			n++
		}
	}
	return n
}
