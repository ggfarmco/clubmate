package docrender_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/docrender"
)

const fixtures = "../../client/ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures"

func fixedExcerpt(src, ref string, from, to int) (docrender.Excerpt, error) {
	return docrender.Excerpt{
		Path:   src,
		Abs:    "/Users/me/clubmate/" + src,
		Commit: "3f9c2e1a0b7d",
		From:   from,
		Lines: []string{
			"func (c *Client) do(req *http.Request) (*http.Response, error) {",
			"\tfor try := 0; ; try++ {",
			"\t\tres, err := c.http.Do(req)",
			"\t\tif !c.retry.Should(res, err, try) {",
			"\t\t\treturn res, err",
			"\t\t}",
			"\t\ttime.Sleep(c.retry.Wait(res, try))",
		},
	}, nil
}

func TestParseAskGolden(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(fixtures, "askdoc-source.html"))
	require.NoError(t, err)
	want, err := os.ReadFile(filepath.Join(fixtures, "askdoc-body.html"))
	require.NoError(t, err)
	doc, err := docrender.ParseAsk(src, docrender.AskOptions{Path: "/r/pr-212.html", Excerpt: fixedExcerpt})
	require.NoError(t, err)
	assert.Equal(t, string(want), doc.Body)
	assert.Equal(t, "PR #212 · Retry on 429", doc.Title)
	assert.Empty(t, doc.Warnings)
}

const (
	context  = "<p>Context.</p>\n"
	question = `<cm-ask id="q" header="Pick">Which?<cm-option label="A">a</cm-option><cm-option label="B">b</cm-option></cm-ask>`
)

func parse(t *testing.T, src string) (docrender.AskDoc, error) {
	t.Helper()
	return docrender.ParseAsk([]byte(src), docrender.AskOptions{Path: "/r/doc.html", Excerpt: fixedExcerpt})
}

func problems(t *testing.T, src string) []string {
	t.Helper()
	_, err := parse(t, src)
	var ae *docrender.AskError
	require.ErrorAs(t, err, &ae)
	return ae.Problems
}

func TestParseAskFillsTheLists(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(fixtures, "askdoc-source.html"))
	require.NoError(t, err)
	doc, err := docrender.ParseAsk(src, docrender.AskOptions{Path: "/r/pr-212.html", Excerpt: fixedExcerpt})
	require.NoError(t, err)

	require.Len(t, doc.Questions, 5)
	approve, backport, note := doc.Questions[0], doc.Questions[3], doc.Questions[4]
	assert.Equal(t, docrender.AskQuestion{
		ID: "approve", Number: 1, Header: "Approve", Text: "Approve #212?", Kind: "single", About: "f1", Block: "b7",
		Options: []docrender.AskOption{
			{Label: "Approve and merge", Description: "Squash-merge once these answers are in", Recommended: true},
			{Label: "Request changes", Description: "Send mira-o your comments and the cap"},
			{Label: "Close", Description: "Out of scope, as #180 was"},
		},
	}, approve)
	assert.Equal(t, []string{"multi", "f2"}, []string{backport.Kind, backport.About})
	assert.Equal(t, "text", note.Kind)
	assert.Empty(t, note.Options)

	require.Len(t, doc.Figures, 2)
	assert.Equal(t, "Figure 2", doc.Figures[1].Label)
	assert.Equal(t, &docrender.AskChart{
		Type: "bar", Unit: "syncs per week", Series: []string{"0.9", "0.8 LTS"},
		Categories: []string{"W45", "W46", "W47", "W48"}, Values: [][]float64{{9, 14, 11, 17}, {1, 2, 0, 3}},
	}, doc.Figures[1].Chart)
	assert.Equal(t, "Only GET and HEAD retry; a POST still fails.", doc.Figures[0].Caption)

	require.Len(t, doc.Excerpts, 1)
	ex := doc.Excerpts[0]
	assert.Equal(t, []any{"x1", "b4", 40, 46, "3f9c2e1a0b7d"}, []any{ex.ID, ex.Block, ex.From, ex.To, ex.Commit})

	assert.Equal(t, docrender.AskBlock{ID: "b7", Kind: "question", Quote: "Approve #212?", Label: "Approve"}, doc.Blocks[6])
	assert.Equal(t, docrender.AskBlock{ID: "b5", Kind: "figure", Label: "Figure 1"}, doc.Blocks[4])
	assert.Equal(t, "b10", doc.Blocks[9].ID)
	assert.Equal(t, "remark", doc.Blocks[9].Kind)
}

func TestParseAskRefusesWhatIsNotAllowed(t *testing.T) {
	tests := []struct{ name, html, want string }{
		{"script", `<script>alert(1)</script>`, "<script> is not allowed"},
		{"style element", `<style>p{color:red}</style>`, "<style> is not allowed"},
		{"link", `<link rel="stylesheet" href="x.css">`, "<link> is not allowed"},
		{"iframe", `<iframe src="https://x.test"></iframe>`, "<iframe> is not allowed"},
		{"object", `<object data="x.swf"></object>`, "<object> is not allowed"},
		{"embed", `<embed src="x.swf">`, "<embed> is not allowed"},
		{"form control", `<form><input name="x"></form>`, "<form> is not allowed"},
		{"event handler", `<p onclick="x()">t</p>`, `event handler attribute "onclick"`},
		{"style attribute", `<p style="color:red">t</p>`, "style attribute is not allowed"},
		{"javascript url", `<p><a href="javascript:alert(1)">t</a></p>`, "javascript: URL"},
		{"external image", `<img src="https://evil.test/a.png">`, "external or data: image"},
		{"spoofed data-b", `<p data-b="b7">t</p>`, "data-* attributes belong to Clubmate"},
		{"spoofed class", `<p class="cm-ask">t</p>`, `class "cm-ask" is not allowed`},
		{"spoofed block id", `<p id="b7">t</p>`, `id "b7" is reserved`},
		{"spoofed cm id", `<p id="cm-ask">t</p>`, `id "cm-ask" is reserved`},
		{"spoofed section", `<section class="cm-ask" data-q="q"></section>`, "<section> is not allowed"},
		{"nested cm-ask", `<cm-ask id="a" header="A">x<cm-ask id="b" header="B">y</cm-ask><cm-option label="1">1</cm-option><cm-option label="2">2</cm-option></cm-ask>`, "cannot be nested"},
		{"svg foreignObject", `<svg><foreignObject><p>x</p></foreignObject></svg>`, "foreignObject is not allowed"},
		{"svg script", `<svg><script>alert(1)</script></svg>`, "<script> is not allowed"},
		{"svg style attribute", `<svg><rect style="fill:red"/></svg>`, "style attribute is not allowed"},
		{"svg event handler", `<svg onload="x()"></svg>`, `"onload"`},
		{"svg external href", `<svg><use href="https://x.test/a.svg#b"/></svg>`, "only as #id"},
		{"svg external url", `<svg><rect fill="url(https://x.test/a)"/></svg>`, "external url"},
		{"svg image", `<svg><image href="a.png"/></svg>`, "<image> is not allowed"},
		{"cm-ask in pre", `<pre><cm-ask id="x" header="X">y</cm-ask></pre>`, "<cm-ask> inside <pre>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Contains(t, strings.Join(problems(t, context+tt.html+question), "\n"), tt.want)
		})
	}
}

func TestParseAskListsEveryProblemWithItsLine(t *testing.T) {
	got := problems(t, context+"<script>x</script>\n<p onclick=\"y()\">t</p>\n"+question)
	require.Len(t, got, 2)
	assert.True(t, strings.HasPrefix(got[0], "line 2: "), got[0])
	assert.True(t, strings.HasPrefix(got[1], "line 3: "), got[1])
}

func TestParseAskCapsTheProblemList(t *testing.T) {
	got := problems(t, context+strings.Repeat("<x></x>", 60)+question)
	require.Len(t, got, 51)
	assert.Equal(t, "and 10 more", got[50])
}

func TestParseAskKeepsHeadingIDsUnique(t *testing.T) {
	doc, err := parse(t, strings.Repeat("<h2>x</h2>", 3)+`<h2 id="x-1">y</h2>`+context+question)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `<h2 id="x">`)
	assert.Contains(t, doc.Body, `<h2 id="x-2">`)
	assert.Contains(t, doc.Body, `<h2 id="x-3">`)
}

func TestParseAskRefusesACSSEscapeInSVG(t *testing.T) {
	for _, v := range []string{`\75 rl(https://x.test/a)`, `u\72l(https://x.test/a)`} {
		got := problems(t, context+`<svg><rect fill="`+v+`"/></svg>`+question)
		assert.Contains(t, strings.Join(got, "\n"), "backslash")
	}
}

func ask(attrs, body string) string {
	return fmt.Sprintf(`<cm-ask %s>Which?%s</cm-ask>`, attrs, body)
}

func TestParseAskChecksTheQuestions(t *testing.T) {
	opt := func(l string) string { return fmt.Sprintf(`<cm-option label="%s">d</cm-option>`, l) }
	two := opt("A") + opt("B")
	tests := []struct{ name, html, want string }{
		{"no header", ask(`id="q"`, two), "header is required"},
		{"long header", ask(`id="q" header="Thirteen char"`, two), "has 13 characters; the limit is 12"},
		{"bad id", ask(`id="Q_1" header="H"`, two), "id is required"},
		{"duplicate id", ask(`id="q" header="H"`, two) + ask(`id="q" header="H"`, two), "id is used twice"},
		{"one option", ask(`id="q" header="H"`, opt("A")), "has 1 options"},
		{"five options", ask(`id="q" header="H"`, two+opt("C")+opt("D")+opt("E")), "has 5 options"},
		{"text with options", ask(`id="q" header="H" text`, two), "a text question takes no <cm-option>"},
		{"multi and text", ask(`id="q" header="H" multi text`, ""), "exclude each other"},
		{"none of these", ask(`id="q" header="H" multi`, opt("A")+opt("none of these")), "Clubmate adds it"},
		{"unknown figure", ask(`id="q" header="H" about="nope"`, two), `about="nope" names no figure`},
		{"no text before", ask(`id="q" header="H"`, two), "no text comes before the question"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := context + tt.html
			if tt.name == "no text before" {
				src = `<figure><svg viewBox="0 0 1 1"></svg></figure>` + tt.html
			}
			assert.Contains(t, strings.Join(problems(t, src), "\n"), tt.want)
		})
	}
}

func TestParseAskRefusesMoreThanEightQuestions(t *testing.T) {
	var b strings.Builder
	b.WriteString(context)
	for i := range docrender.MaxAskQuestions + 1 {
		b.WriteString(ask(fmt.Sprintf(`id="q%d" header="H"`, i), `<cm-option label="A">a</cm-option><cm-option label="B">b</cm-option>`))
	}
	assert.Contains(t, strings.Join(problems(t, b.String()), "\n"), "9 questions; the limit is 8")
}

func TestParseAskRefusesADocWithNoQuestion(t *testing.T) {
	assert.Contains(t, strings.Join(problems(t, context), "\n"), "no <cm-ask>")
}

func TestParseAskChecksTheChartTable(t *testing.T) {
	chart := func(rows string) string {
		return context + `<cm-chart type="bar" title="T" unit="u"><table>` + rows + `</table></cm-chart>` + question
	}
	tests := []struct{ name, rows, want string }{
		{"not a number", `<tr><th></th><th>A</th></tr><tr><th>W1</th><td>many</td></tr>`, `"many" in row "W1" is not a number`},
		{"five series", `<tr><th></th><th>A</th><th>B</th><th>C</th><th>D</th><th>E</th></tr><tr><th>W1</th><td>1</td><td>1</td><td>1</td><td>1</td><td>1</td></tr>`, "5 series; the limit is 4"},
		{"no rows", `<tr><th></th><th>A</th></tr>`, "at least one data row"},
		{"spoofed attribute", `<tr><th></th><th data-x="1" onclick="x()">A</th></tr><tr><th>W1</th><td style="color:red">1</td></tr>`, "data-* attributes belong to Clubmate"},
		{"class in cell", `<tr><th></th><th>A</th></tr><tr><th>W1</th><td class="evil">1</td></tr>`, `<td> takes no attributes ("class")`},
		{"markup in cell", `<tr><th></th><th>A</th></tr><tr><th>W1</th><td><i>1</i></td></tr>`, "<i> is not allowed; cells hold plain text"},
		{"caption", `<caption>c</caption><tr><th></th><th>A</th></tr><tr><th>W1</th><td>1</td></tr>`, "<caption> is not allowed"},
		{"short row", `<tr><th></th><th>A</th><th>B</th></tr><tr><th>W1</th><td>1</td></tr>`, "one number per series (2)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Contains(t, strings.Join(problems(t, chart(tt.rows)), "\n"), tt.want)
		})
	}
}

func TestParseAskWarns(t *testing.T) {
	svg := `<svg viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	doc, err := parse(t, context+svg+svg+svg+svg+question)
	require.NoError(t, err)
	require.Len(t, doc.Warnings, 1)
	assert.Contains(t, doc.Warnings[0], "4 figures")

	doc, err = parse(t, question)
	require.NoError(t, err)
	require.Len(t, doc.Warnings, 1)
	assert.Contains(t, doc.Warnings[0], "use AskUserQuestion")
}

func TestParseAskShowsAnUnreadableExcerptAsNotFound(t *testing.T) {
	read := func(string, string, int, int) (docrender.Excerpt, error) {
		return docrender.Excerpt{}, fmt.Errorf("the file has 48 lines at this commit")
	}
	doc, err := docrender.ParseAsk([]byte(context+`<cm-code src="sync/client.go" lines="40-62" ref="3f9c2e1"></cm-code>`+question), docrender.AskOptions{Excerpt: read})
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `data-missing="Couldn't read sync/client.go:40–62 at 3f9c2e1."`)
	assert.Contains(t, doc.Body, `data-reason="The file has 48 lines at this commit."`)
	assert.NotContains(t, doc.Body, `class="line"`)
	require.Len(t, doc.Warnings, 1)
	assert.Contains(t, doc.Warnings[0], "sync/client.go:40–62")
	assert.NotEmpty(t, doc.Excerpts[0].Missing)
}

func TestParseAskRefusesABadExcerptReference(t *testing.T) {
	got := strings.Join(problems(t, context+`<cm-code src="../secret" lines="9-3"></cm-code>`+question), "\n")
	assert.Contains(t, got, `src "../secret" must be a path inside the worktree`)
	assert.Contains(t, got, `lines "9-3" is not a range`)
}

func TestParseAskKeepsLinksAndInlinesImages(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.png"), png, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package x"), 0o600))
	opts := docrender.AskOptions{Path: filepath.Join(dir, "doc.html"), Allowed: func(abs string) bool { return strings.HasPrefix(abs, resolved(t, dir)) }}
	src := context + `<p><a href="https://x.test/a?b=1">web</a> <a href="notes.md#top">doc</a> <a href="main.go">file</a> <a href="../out.md">out</a> <a href="#flow">anchor</a></p>` +
		`<img src="a.png" alt="dot">` + question
	doc, err := docrender.ParseAsk([]byte(src), opts)
	require.NoError(t, err)
	abs := resolved(t, dir)
	assert.Contains(t, doc.Body, `<a href="https://x.test/a?b=1">web</a>`)
	assert.Contains(t, doc.Body, `<a href="clubmate-doc:`+abs+`/notes.md#top">doc</a>`)
	assert.Contains(t, doc.Body, `<a href="clubmate-file:`+abs+`/main.go">file</a>`)
	assert.Contains(t, doc.Body, ` out `)
	assert.Contains(t, doc.Body, `<a href="#flow">anchor</a>`)
	assert.Contains(t, doc.Body, `data-kind="image"`)
	assert.Contains(t, doc.Body, `<img src="data:image/png;base64,`)
	require.Len(t, doc.Warnings, 1)
	assert.Contains(t, doc.Warnings[0], "../out.md")
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return abs
}

func TestParseAskTakesTheSVGSubset(t *testing.T) {
	doc, err := parse(t, context+`<svg viewBox="0 0 10 10" xmlns="http://www.w3.org/2000/svg"><title>Dot</title><defs><linearGradient id="g"><stop offset="0" stop-color="red"/></linearGradient></defs><circle cx="5" cy="5" r="4" fill="url(#g)" stroke="currentColor"/><text x="1" y="9">hi</text></svg>`+question)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `data-kind="drawing"`)
	assert.Contains(t, doc.Body, `data-title="Dot"`)
	assert.Contains(t, doc.Body, `<svg viewBox="0 0 10 10"><title>Dot</title><defs><linearGradient id="g"><stop offset="0" stop-color="red"></stop></linearGradient></defs><circle cx="5" cy="5" r="4" fill="url(#g)" stroke="currentColor"></circle><text x="1" y="9">hi</text></svg>`)
}

func TestParseAskHighlightsTypedCode(t *testing.T) {
	doc, err := parse(t, context+"<pre><code class=\"language-go\">func main() {}\n</code></pre>"+question)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `<pre class="chroma cm-typed" data-b="b2"><code><span class="kd">func</span> <span class="nf">main</span>() {}</code></pre>`)
}

func TestParseAskNumbersOnlyTheOutermostBlocks(t *testing.T) {
	doc, err := parse(t, `<p>Intro.</p><ul><li>one<ul><li>nested</li></ul></li></ul><blockquote><p>quoted</p></blockquote>`+
		`<table><tr><th>H</th></tr><tr><td>cell</td></tr></table><dl><dt>term</dt><dd>def</dd></dl><details><summary>More</summary><p>inside</p></details>`+question)
	require.NoError(t, err)
	var kinds []string
	for _, b := range doc.Blocks {
		kinds = append(kinds, b.ID+":"+b.Kind)
	}
	assert.Equal(t, []string{"b1:p", "b2:li", "b3:li", "b4:blockquote", "b5:tr", "b6:dt", "b7:details", "b8:question"}, kinds)
	assert.Contains(t, doc.Body, `<blockquote data-b="b4"><p>quoted</p></blockquote>`)
	assert.Contains(t, doc.Body, `<tr><th>H</th></tr><tr data-b="b5"><td>cell</td></tr>`)
}

func TestParseAskWritesTheQuestionAsPlainText(t *testing.T) {
	doc, err := parse(t, context+`<cm-ask id="q" header="Pick"><b>Which</b> <a href="https://x.test">one</a>?<cm-option label="A">the <em>first</em></cm-option><cm-option label="B">b</cm-option></cm-ask>`)
	require.NoError(t, err)
	assert.Equal(t, "Which one?", doc.Questions[0].Text)
	assert.Equal(t, "the first", doc.Questions[0].Options[0].Description)
}

func TestParseAskTitle(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"title element", `<title>From title</title><h1>Heading</h1>`, "From title"},
		{"first h1", `<h1>Heading</h1><h1>Other</h1>`, "Heading"},
		{"file name", `<h2>Sub</h2>`, "doc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := parse(t, tt.src+context+question)
			require.NoError(t, err)
			assert.Equal(t, tt.want, doc.Title)
		})
	}
}

func TestParseAskRefusesElementsInTheHead(t *testing.T) {
	for _, el := range []string{`<script>alert(1)</script>`, `<style>p{}</style>`, `<link rel="stylesheet" href="x.css">`, `<base href="https://x.test/">`} {
		got := strings.Join(problems(t, el+context+question), "\n")
		assert.Contains(t, got, "line 1: <", el)
		assert.Contains(t, got, "is not allowed", el)
	}
}

func TestParseAskTakesTheIDOfADrawingForAbout(t *testing.T) {
	doc, err := parse(t, context+`<svg id="arch" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`+
		`<cm-ask id="q" header="Pick" about="arch">Which?<cm-option label="A">a</cm-option><cm-option label="B">b</cm-option></cm-ask>`)
	require.NoError(t, err)
	assert.Equal(t, "f1", doc.Questions[0].About)
	assert.Contains(t, doc.Body, `<figure id="arch" class="cm-figure"`)
	assert.Equal(t, 1, strings.Count(doc.Body, `id="arch"`))
}

func TestParseAskRefusesAnIDOnTheFigureAndItsDrawing(t *testing.T) {
	got := problems(t, context+`<figure id="o"><svg id="i" viewBox="0 0 1 1"><rect width="1" height="1"/></svg></figure>`+question)
	assert.Contains(t, strings.Join(got, "\n"), "both have an id")
}

func TestParseAskKeepsAHeadingIDOffTheReservedNames(t *testing.T) {
	doc, err := parse(t, `<h2>CM notes</h2><h2>F1</h2>`+context+question)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `<h2 id="h-cm-notes">`)
	assert.Contains(t, doc.Body, `<h2 id="h-f1">`)
}

func TestParseAskDropsLinesItCannotPlace(t *testing.T) {
	got := problems(t, context+`<table><script>x</script><tr><td>1</td></tr></table>`+question)
	require.NotEmpty(t, got)
	for _, p := range got {
		assert.NotContains(t, p, "line ")
	}
}

func TestParseAskKeepsLinesAfterANestedTable(t *testing.T) {
	got := problems(t, context+`<table><tr><td><table><tr><td>in</td></tr></table><b>after</b></td></tr></table><script>x</script>`+question)
	require.NotEmpty(t, got)
	assert.True(t, strings.HasPrefix(got[0], "line 2: "), got[0])
}

type boardCall struct {
	abs                     string
	width, height, maxBytes int
}

func boardDoc(t *testing.T, src string, draw func(abs string, width, height, maxBytes int) (docrender.Board, error)) (docrender.AskDoc, string, error) {
	t.Helper()
	dir := resolved(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "board.html"), []byte("<p>board</p>"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "board.txt"), []byte("x"), 0o600))
	opts := docrender.AskOptions{Path: filepath.Join(dir, "doc.html"), Allowed: func(abs string) bool { return strings.HasPrefix(abs, dir) }, Board: draw}
	doc, err := docrender.ParseAsk([]byte(src), opts)
	return doc, dir, err
}

func TestParseAskDrawsABoardAsAnImageFigure(t *testing.T) {
	var got []boardCall
	draw := func(abs string, width, height, maxBytes int) (docrender.Board, error) {
		got = append(got, boardCall{abs, width, height, maxBytes})
		return docrender.Board{PNG: []byte("\x89PNG\r\n\x1a\nboard"), Broken: len(got) - 1}, nil
	}
	src := context + `<figure><cm-board id="hero" src="board.html" width="1600" title="Hero A"></cm-board><figcaption>Variant A</figcaption></figure>` +
		`<cm-board src="board.html" height="900" alt="Variant B"></cm-board>` +
		`<cm-ask id="q" header="Pick" about="hero">Which?<cm-option label="A">a</cm-option><cm-option label="B">b</cm-option></cm-ask>`

	doc, dir, err := boardDoc(t, src, draw)

	require.NoError(t, err)
	assert.Equal(t, []boardCall{
		{filepath.Join(dir, "board.html"), 1600, 0, docrender.MaxImage},
		{filepath.Join(dir, "board.html"), 1260, 900, docrender.MaxImage},
	}, got)
	assert.Equal(t, "f1", doc.Questions[0].About)
	assert.Equal(t, 2, strings.Count(doc.Body, `data-kind="image"`))
	assert.Contains(t, doc.Body, `<img src="data:image/png;base64,iVBORw0KGgpib2FyZA==" alt="Hero A">`)
	assert.Contains(t, doc.Body, `<figcaption>Variant A</figcaption>`)
	assert.Equal(t, []string{"Hero A", "Variant B"}, []string{doc.Figures[0].Title, doc.Figures[1].Title})
	require.Len(t, doc.Warnings, 1)
	assert.Contains(t, doc.Warnings[0], "1 images did not load")
}

func TestParseAskRefusesABoardItCannotDraw(t *testing.T) {
	png := docrender.Board{PNG: []byte("\x89PNG\r\n\x1a\n")}
	fine := func(string, int, int, int) (docrender.Board, error) { return png, nil }
	for name, tc := range map[string]struct {
		tag  string
		draw func(string, int, int, int) (docrender.Board, error)
		want string
	}{
		"outside the scope":  {`<cm-board src="../other.html">`, fine, "is not in the doc scope"},
		"an external URL":    {`<cm-board src="https://x.test/b.html">`, fine, "never an external URL"},
		"not an html file":   {`<cm-board src="board.txt">`, fine, "is not an .html file"},
		"a missing file":     {`<cm-board src="gone.html">`, fine, "is not a file"},
		"a raw design board": {`<cm-board src="r1-A.dc.html">`, fine, "build its page with `node scripts/design/boards-page/render.mjs <its folder>`"},
		"a bad width":        {`<cm-board src="board.html" width="50">`, fine, `width="50" is not a whole number of 320 to 4000`},
		"no app to draw":     {`<cm-board src="board.html">`, nil, "no app is available here"},
		"a drawing failure": {`<cm-board src="board.html">`, func(string, int, int, int) (docrender.Board, error) {
			return docrender.Board{}, errors.New("page did not load")
		}, "could not be drawn: page did not load"},
		"a picture too large": {`<cm-board src="board.html">`, func(_ string, _, _, limit int) (docrender.Board, error) {
			return docrender.Board{PNG: make([]byte, limit+1)}, nil
		}, "is too large as a picture"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := boardDoc(t, context+tc.tag+"</cm-board>"+question, tc.draw)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
