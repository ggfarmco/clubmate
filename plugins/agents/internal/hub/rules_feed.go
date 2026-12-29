package hub

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"clubmate/pkg/texts"
)

const (
	feedDir     = ".clubmate/hub"
	excludeLine = "/.clubmate/hub/"
	slugMax     = 32

	feedTitle      = "# Hub · %s\n"
	feedDay        = "\n## %s\n"
	feedEntry      = "\n**%s** (%s) · %s\n\n%s\n"
	familyFeedName = "family-%s.md"
)

func familyRoot(channel string) (string, bool) {
	return strings.CutPrefix(channel, familyChannel+":")
}

func familyFeed(root, title string) (heading, name string) {
	name = fmt.Sprintf(familyFeedName, root)
	if s := slug(title); s != "" {
		name = fmt.Sprintf(familyFeedName, s+"-"+root)
	}
	return familyChannel + " · " + cmp.Or(title, root), name
}

func oldFeeds(names []string, name, root string) []string {
	var out []string
	for _, n := range names {
		if n != name && strings.HasPrefix(n, familyChannel+"-") && strings.HasSuffix(n, "-"+root+".md") {
			out = append(out, n)
		}
	}
	return out
}

func feedText(entries []Entry, channel, heading string) string {
	var b strings.Builder
	fmt.Fprintf(&b, feedTitle, texts.OneLine(heading, math.MaxInt))
	day := ""
	for _, e := range entries {
		if e.Channel != channel {
			continue
		}
		at := e.At.Local()
		if d := at.Format(time.DateOnly); d != day {
			day = d
			fmt.Fprintf(&b, feedDay, d)
		}
		fmt.Fprintf(&b, feedEntry, texts.OneLine(cmp.Or(e.FromTitle, e.From), math.MaxInt), e.From, at.Format("15:04"), quote(e.Text))
	}
	return b.String()
}

func quote(text string) string {
	return "> " + strings.ReplaceAll(Indent(text), "\n    ", "\n> ")
}

func slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := []rune(strings.TrimRight(b.String(), "-"))
	return strings.TrimRight(string(s[:min(len(s), slugMax)]), "-")
}
