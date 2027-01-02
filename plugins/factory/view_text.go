package main

import (
	"regexp"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	sectionGap = 20
	headingGap = 6
	labelGap   = 16
)

var (
	blockMark = regexp.MustCompile("(?m)^\\s*(?:[-*+] |[0-9]+[.)] |#{1,6} |>|```|\\|)")
	codeSpan  = regexp.MustCompile("(?s)```.*?```|`[^`\\n]*`")
	toolWord  = regexp.MustCompile(`(^|[\s(,;:"'])([a-z][a-z0-9]*(?:_[a-z0-9]+)+)\b`)
	atMention = regexp.MustCompile(`(^|[\s(,;:"'])(@[\p{L}][\p{L}\p{N}-]*)`)
)

var plain = strings.NewReplacer("**", "", "`", "").Replace

func section(nodes ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.VStack(nodes...), headingGap)
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func headingNote(title, note string) sdui.Node {
	return spaced(sdui.StrongText(title), sdui.MutedText(note))
}

// touchPage is a page of the phone: the body scrolls, and a line stands over the foot when there is one.
func touchPage(header, body sdui.Node, foot ...sdui.Node) sdui.Node {
	nodes := []sdui.Node{header, sdui.Scroll(body)}
	if len(foot) > 0 {
		nodes = append(nodes, sdui.VStack(append([]sdui.Node{sdui.Divider()}, foot...)...))
	}
	return sdui.VStack(nodes...)
}

func spaced(nodes ...sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.HStack(nodes...), buttonGap)
}

func prose(text string) string {
	var out strings.Builder
	mark := func(s string) {
		s = toolWord.ReplaceAllString(s, "$1`$2`")
		out.WriteString(atMention.ReplaceAllString(s, "$1**$2**"))
	}
	from := 0
	for _, at := range codeSpan.FindAllStringIndex(text, -1) {
		mark(text[from:at[0]])
		out.WriteString(text[at[0]:at[1]])
		from = at[1]
	}
	mark(text[from:])
	return out.String()
}
