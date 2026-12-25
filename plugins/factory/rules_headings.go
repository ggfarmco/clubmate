package main

import (
	"regexp"
	"slices"
	"strings"
)

const boldLevel = 7

var (
	hashHeading = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.+?)\s*#*\s*$`)
	boldHeading = regexp.MustCompile(`^\*\*([^*]+)\*\*:?\s*$`)
	codeFence   = regexp.MustCompile("^ {0,3}(```+|~~~+)")
)

type headedPart struct {
	Title string
	Text  string
}

type headingAt struct {
	line  int
	level int
	title string
}

func headingsOf(lines []string) []headingAt {
	var out []headingAt
	fence := ""
	for i, line := range lines {
		if m := codeFence.FindStringSubmatch(line); m != nil {
			switch {
			case fence == "":
				fence = m[1]
			case strings.HasPrefix(m[1], fence) && strings.Trim(line, " `~") == "":
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if m := hashHeading.FindStringSubmatch(line); m != nil {
			out = append(out, headingAt{line: i, level: len(m[1]), title: plain(m[2])})
			continue
		}
		if m := boldHeading.FindStringSubmatch(line); m != nil && (i == 0 || strings.TrimSpace(lines[i-1]) == "") {
			out = append(out, headingAt{line: i, level: boldLevel, title: strings.TrimSuffix(plain(m[1]), ":")})
		}
	}
	return out
}

func headedParts(text string) (lead string, parts []headedPart) {
	text = strings.TrimSpace(text)
	lines := strings.Split(text, "\n")
	all := headingsOf(lines)
	if len(all) > 0 && all[0].line == 0 {
		all = all[1:]
	}
	if len(all) == 0 {
		return text, nil
	}
	top := slices.MinFunc(all, func(x, y headingAt) int { return x.level - y.level }).level
	all = slices.DeleteFunc(all, func(h headingAt) bool { return h.level != top })
	block := func(from, to int) string { return strings.TrimSpace(strings.Join(lines[from:to], "\n")) }
	for i, h := range all {
		end := len(lines)
		if i+1 < len(all) {
			end = all[i+1].line
		}
		parts = append(parts, headedPart{Title: h.title, Text: block(h.line+1, end)})
	}
	return block(0, all[0].line), parts
}
