package docrender_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/docrender"
)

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
