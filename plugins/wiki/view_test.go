package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func findNode(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := findNode(c, id); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func TestMarkMatchesOnlyText(t *testing.T) {
	body := `<h2 id="node">Node &amp; tree</h2><p><a href="node.md">a NODE</a></p><pre class="mermaid">node --> b</pre><script>node()</script><p>node</p>`

	got, ok := markMatches(body, "node", "m1")

	require.True(t, ok)
	assert.Equal(t, `<h2 id="node"><mark id="m1">Node</mark> &amp; tree</h2><p><a href="node.md">a <mark>NODE</mark></a></p><pre class="mermaid">node --> b</pre><script>node()</script><p><mark>node</mark></p>`, got)
	_, ok = markMatches(body, "absent", "m1")
	assert.False(t, ok)
}

func TestRenderKeepsSelectionMadeMeanwhile(t *testing.T) {
	w := newWiki()
	u := w.workspace("ws")
	u.selected = "app/b.md"

	w.settleSelection(u, "app/a.md", "app/a.md")
	assert.Equal(t, "app/b.md", u.selected)

	w.settleSelection(u, "app/b.md", "app/c.md")
	assert.Equal(t, "app/c.md", u.selected)
}

func TestReadErrorIsEscaped(t *testing.T) {
	p, _ := newProject(t)
	m := newWiki().pageData(t.Context(), contract.Workspace{}, nil, Open(p, time.Now), recentRow{Project: p.Name, Page: Page{Path: "<i>x</i>.md"}}, nil, false, find{})

	assert.NotContains(t, m.HTML, "<i>")
	assert.Contains(t, m.HTML, "&lt;i&gt;")
}

func TestDiffHTMLEscapesAndNumbersLines(t *testing.T) {
	diff := "diff --git a/a.md b/a.md\n--- a/a.md\n+++ b/a.md\n@@ -2,3 +2,3 @@\n \n ## Setup\n-<b>old</b>\n+new & better\n\\ No newline at end of file\n"

	got := diffHTML(Change{Summary: "<i>fix</i>", By: "Agent", Added: 1, Removed: 1}, "Nov 16 10:05", diff, []string{"## Intro", "", "## Setup", "new & better"})

	assert.Contains(t, got, `<p class="diff-title">&lt;i&gt;fix&lt;/i&gt;</p>`)
	assert.Contains(t, got, `<p class="diff-at">Setup</p>`)
	assert.Contains(t, got, `<span class="line del"><span class="ln">4</span><span class="sign">−</span>&lt;b&gt;old&lt;/b&gt;`)
	assert.Contains(t, got, `<span class="line add"><span class="ln">4</span><span class="sign">+</span>new &amp; better`)
	assert.NotContains(t, got, "No newline")
}
