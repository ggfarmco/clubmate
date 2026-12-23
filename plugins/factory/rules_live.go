package main

import (
	"bytes"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	maxPhrase = 80
	lineEvery = 10 * time.Second

	insightOpen  = "★ Insight"
	insightClose = "───"
	phraseEnds   = " \t:;,."
)

var phraseParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

type liveLine struct {
	Text string
	Turn int
	Over int
	Shut bool
}

func (l liveLine) heard(turn int, phrase string) liveLine {
	if turn <= l.Over || turn < l.Turn || turn == l.Turn && l.Shut {
		return l
	}
	if turn > l.Turn {
		l = liveLine{Turn: turn, Over: l.Over}
	}
	if phrase != "" {
		l.Text = phrase
	}
	return l
}

func (l liveLine) waits(turn int) liveLine {
	if turn != 0 && turn < l.Turn {
		return l
	}
	l.Turn, l.Text, l.Shut = max(turn, l.Turn), "", true
	return l
}

func (l liveLine) runs() liveLine {
	l.Shut = false
	return l
}

func (l liveLine) follows(running bool) liveLine {
	if running {
		return l.runs()
	}
	return l.waits(0)
}

func (l liveLine) ended(turn int) liveLine {
	l.Over = max(turn, l.Over)
	if l.Turn <= l.Over {
		l.Text = ""
	}
	return l
}

func (l liveLine) goesOn(turn int) liveLine {
	l = l.ended(turn - 1)
	if l.Turn <= turn {
		l.Text = ""
	}
	return l
}

func (l liveLine) worksIn(turn int) liveLine {
	if turn > 0 {
		l.Over = min(l.Over, turn-1)
	}
	return l.runs()
}

func lineWait(last, now time.Time) time.Duration {
	since := now.Sub(last)
	if since < 0 {
		return 0
	}
	return max(lineEvery-since, 0)
}

func livePhrase(markdown string) string {
	src := []byte(withoutInsights(markdown))
	for n := phraseParser.Parse(text.NewReader(src)).LastChild(); n != nil; n = n.PreviousSibling() {
		if n.Kind() != ast.KindParagraph {
			continue
		}
		if said := plainWords(inlineText(n, src)); said != "" {
			return shortPhrase(lastSentence(said))
		}
	}
	return ""
}

func withoutInsights(markdown string) string {
	var kept []string
	inside := false
	for line := range strings.Lines(markdown) {
		bare := strings.TrimLeft(line, "` \t")
		switch {
		case inside:
			inside = !strings.HasPrefix(bare, insightClose)
		case strings.HasPrefix(bare, insightOpen):
			inside = true
		default:
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}

func inlineText(n ast.Node, src []byte) string {
	var out bytes.Buffer
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			said := n.Segment.Value(src)
			if n.Parent().Kind() != ast.KindCodeSpan {
				said = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(said)))
			}
			out.Write(said)
			if n.SoftLineBreak() || n.HardLineBreak() {
				out.WriteByte(' ')
			}
		case *ast.String:
			out.Write(n.Value)
		case *ast.AutoLink:
			out.Write(n.Label(src))
		}
		return ast.WalkContinue, nil
	})
	return out.String()
}

func plainWords(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf) {
			return -1
		}
		return r
	}, s)
}

func lastSentence(s string) string {
	runes := []rune(s)
	for i := len(runes) - 2; i > 0; i-- {
		if runes[i] != ' ' || !startsSentence(runes[i+1]) || !slices.ContainsFunc(runes[i+1:], unicode.IsLetter) {
			continue
		}
		end := i - 1
		if end > 0 && strings.ContainsRune(`»")]`, runes[end]) {
			end--
		}
		if strings.ContainsRune(".!?…", runes[end]) {
			return string(runes[i+1:])
		}
	}
	return s
}

func startsSentence(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune(`«"(#`, r)
}

func shortPhrase(s string) string {
	s = strings.TrimRight(s, phraseEnds)
	if utf8.RuneCountInString(s) > maxPhrase {
		if at := strings.LastIndex(s, "; "); at >= 0 {
			s = s[at+len("; "):]
		}
	}
	if runes := []rune(s); len(runes) > maxPhrase {
		cut := string(runes[:maxPhrase-1])
		if at := strings.LastIndex(string(runes[:maxPhrase]), " "); at > 0 {
			cut = s[:at]
		}
		s = strings.TrimRight(cut, phraseEnds) + "…"
	}
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return ""
	}
	return string(unicode.ToUpper(first)) + s[size:]
}
