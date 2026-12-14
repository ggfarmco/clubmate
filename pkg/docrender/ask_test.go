package docrender_test

import (
	"errors"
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

func TestParseAskRefusesACSSEscapeInSVG(t *testing.T) {
	for _, v := range []string{`\75 rl(https://x.test/a)`, `u\72l(https://x.test/a)`} {
		got := problems(t, context+`<svg><rect fill="`+v+`"/></svg>`+question)
		assert.Contains(t, strings.Join(got, "\n"), "backslash")
	}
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

func TestParseAskRefusesElementsInTheHead(t *testing.T) {
	for _, el := range []string{`<script>alert(1)</script>`, `<style>p{}</style>`, `<link rel="stylesheet" href="x.css">`, `<base href="https://x.test/">`} {
		got := strings.Join(problems(t, el+context+question), "\n")
		assert.Contains(t, got, "line 1: <", el)
		assert.Contains(t, got, "is not allowed", el)
	}
}

func TestParseAskKeepsAHeadingIDOffTheReservedNames(t *testing.T) {
	doc, err := parse(t, `<h2>CM notes</h2><h2>F1</h2>`+context+question)
	require.NoError(t, err)
	assert.Contains(t, doc.Body, `<h2 id="h-cm-notes">`)
	assert.Contains(t, doc.Body, `<h2 id="h-f1">`)
}

func TestParseAskGivesEachTopHeadingABlockNamedByItsID(t *testing.T) {
	doc, err := parse(t, `<h1>Retry</h1><h2 id="why">Why it fails</h2><details><summary>More</summary><h3>Inside</h3></details><h2>Q</h2>`+context+question)
	require.NoError(t, err)
	var headings []docrender.AskBlock
	for _, b := range doc.Blocks {
		if b.Kind == "heading" {
			headings = append(headings, b)
		}
	}
	assert.Equal(t, []docrender.AskBlock{{ID: "retry", Kind: "heading", Quote: "Retry"}, {ID: "why", Kind: "heading", Quote: "Why it fails"}, {ID: "q-1", Kind: "heading", Quote: "Q"}}, headings)
	assert.Equal(t, "b1:details", doc.Blocks[2].ID+":"+doc.Blocks[2].Kind)
}

func TestParseAskKeepsLinesAfterANestedTable(t *testing.T) {
	got := problems(t, context+`<table><tr><td><table><tr><td>in</td></tr></table><b>after</b></td></tr></table><script>x</script>`+question)
	require.NotEmpty(t, got)
	assert.True(t, strings.HasPrefix(got[0], "line 2: "), got[0])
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
