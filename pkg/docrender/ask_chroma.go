package docrender

import (
	"bytes"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

var chromaFormatter = chromahtml.New(chromahtml.WithClasses(true), chromahtml.PreventSurroundingPre(true))

func lexerFor(lang, file string) chroma.Lexer {
	var lx chroma.Lexer
	if lang != "" {
		lx = lexers.Get(lang)
	}
	if lx == nil && file != "" {
		lx = lexers.Match(file)
	}
	if lx == nil {
		lx = lexers.Fallback
	}
	return chroma.Coalesce(lx)
}

func lighten(tokens []chroma.Token) []chroma.Token {
	out := make([]chroma.Token, 0, len(tokens))
	for _, t := range tokens {
		switch t.Type {
		case chroma.Punctuation, chroma.Name, chroma.NameOther, chroma.TextWhitespace:
			t.Type = chroma.Text
		}
		if k := len(out); k > 0 && out[k-1].Type == t.Type && t.Type == chroma.Text {
			out[k-1].Value += t.Value
			continue
		}
		out = append(out, t)
	}
	return out
}

func format(tokens []chroma.Token) string {
	tokens = lighten(tokens)
	var buf bytes.Buffer
	if err := chromaFormatter.Format(&buf, styles.Get("github"), chroma.Literator(tokens...)); err != nil {
		return escText(joinTokens(tokens))
	}
	return buf.String()
}

func joinTokens(tokens []chroma.Token) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteString(t.Value)
	}
	return b.String()
}

func highlight(src, lang, file string) string {
	it, err := lexerFor(lang, file).Tokenise(nil, src)
	if err != nil {
		return escText(src)
	}
	return format(it.Tokens())
}

func highlightLines(lines []string, file string) []string {
	src := strings.Join(lines, "\n") + "\n"
	it, err := lexerFor("", file).Tokenise(nil, src)
	out := make([]string, len(lines))
	if err != nil {
		for i, l := range lines {
			out[i] = escText(l)
		}
		return out
	}
	split := chroma.SplitTokensIntoLines(it.Tokens())
	for i := range out {
		if i >= len(split) {
			break
		}
		toks := split[i]
		if k := len(toks); k > 0 {
			toks[k-1].Value = strings.TrimRight(toks[k-1].Value, "\n")
			if toks[k-1].Value == "" {
				toks = toks[:k-1]
			}
		}
		out[i] = format(toks)
	}
	return out
}
