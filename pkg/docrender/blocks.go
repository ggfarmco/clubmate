package docrender

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

// Block is a child of the document on the page, with its lines in the source: First and Last, counted from zero. Text is what the page shows,
// and for a diagram its source. Parts are the items of a list, the rows of a table, the lines of a code
// block and the footnotes.
type Block struct {
	First, Last int
	Text        string
	Parts       []Block
}

// Blocks gives each block under its number on the page. Raw HTML and the address of a reference link are on no page, so they only end the block
// before them. Footnotes stand last on the page: those in the middle of the source are left out. It is false when a block has no sure lines.
func Blocks(src []byte) ([]Block, bool) {
	ctx := parser.NewContext()
	ctx.Set(stateKey, &state{opts: Options{IsDoc: viewable}, blind: true})
	root := markdown.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	at := sourceLines(src)
	var out []Block
	// ends are the lines where something else begins.
	ends := []int{len(at.starts)}
	last := -1
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		pos := startOf(n)
		if pos < 0 {
			return nil, false
		}
		first := at.line(pos)
		ends = append(ends, first)
		switch n.Kind() {
		case ast.KindHTMLBlock, ast.KindLinkReferenceDefinition:
			continue
		case extast.KindFootnoteList:
			for note := n.FirstChild(); note != nil; note = note.NextSibling() {
				ends = append(ends, at.line(note.Pos()))
			}
			if first <= last {
				continue
			}
		}
		if first <= last {
			return nil, false
		}
		last = first
		out = append(out, Block{First: first, Text: at.text(n), Parts: at.parts(n)})
	}
	slices.Sort(ends)
	for i := range out {
		out[i].Last = at.end(out[i], ends)
	}
	return out, true
}

// end is the last line of the block with words in it.
func (s source) end(b Block, ends []int) int {
	next, _ := slices.BinarySearch(ends, b.First+1)
	end := ends[next]
	if len(b.Parts) > 0 {
		end = max(end, b.Parts[len(b.Parts)-1].Last+1)
	}
	for end > b.First+1 && s.blank(end-1) {
		end--
	}
	return end - 1
}

// startOf corrects the parser: a table that follows a paragraph with no empty line has the position of the paragraph.
func startOf(n ast.Node) int {
	switch n.(type) {
	case *extast.Table, *extast.FootnoteList:
		return n.FirstChild().Pos()
	}
	return n.Pos()
}

type source struct {
	src    []byte
	starts []int
}

func sourceLines(src []byte) source {
	s := source{src: src}
	for at := 0; at < len(src); {
		s.starts = append(s.starts, at)
		end := bytes.IndexByte(src[at:], '\n')
		if end < 0 {
			break
		}
		at += end + 1
	}
	return s
}

func (s source) line(pos int) int {
	i, found := slices.BinarySearch(s.starts, pos)
	if found {
		return i
	}
	return i - 1
}

func (s source) blank(line int) bool {
	end := len(s.src)
	if line+1 < len(s.starts) {
		end = s.starts[line+1]
	}
	return len(bytes.TrimSpace(s.src[s.starts[line]:end])) == 0
}

func (s source) parts(n ast.Node) []Block {
	var out []Block
	switch n := n.(type) {
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		for i := range n.Lines().Len() {
			seg := n.Lines().At(i)
			line := s.line(seg.Start)
			out = append(out, Block{First: line, Last: line, Text: string(seg.Value(s.src))})
		}
	case *extast.Table:
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			line := s.line(row.Pos())
			out = append(out, Block{First: line, Last: line, Text: s.text(row)})
		}
	case *ast.List, *extast.FootnoteList:
		return s.leaves(n)
	}
	return out
}

// leaves are the pieces of a list: each text, table row and code block in it.
func (s source) leaves(list ast.Node) []Block {
	var out []Block
	_ = ast.Walk(list, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if table, ok := c.(*extast.Table); ok {
			out = append(out, s.parts(table)...)
			return ast.WalkSkipChildren, nil
		}
		if c.Type() != ast.TypeBlock || c.Kind() == ast.KindHTMLBlock || c.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		lines := c.Lines()
		out = append(out, Block{First: s.line(lines.At(0).Start), Last: s.line(lines.At(lines.Len() - 1).Start), Text: s.text(c)})
		return ast.WalkSkipChildren, nil
	})
	return out
}

// text is what the browser has as the text of the node.
func (s source) text(n ast.Node) string {
	switch n := n.(type) {
	case *mermaidBlock:
		return strings.TrimRight(string(n.source), "\r\n")
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		return string(lines(n, s.src))
	}
	var page bytes.Buffer
	if err := markdown.Renderer().Render(&page, s.src, n); err != nil {
		return ""
	}
	var out strings.Builder
	for z := html.NewTokenizer(&page); ; {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF {
				return ""
			}
			return out.String()
		case html.TextToken:
			out.Write(z.Text())
		}
	}
}
