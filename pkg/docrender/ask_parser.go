package docrender

import (
	"bytes"
	"fmt"
	"strings"

	"golang.org/x/net/html"

	"clubmate/pkg/docext"
)

type aboutRef struct {
	n        *html.Node
	question int
	ref      string
}

type askParser struct {
	opts     AskOptions
	res      *state
	lines    map[*html.Node]int
	seen     map[string]bool
	askIDs   map[string]bool
	slugs    map[string]bool
	slugNext map[string]int
	found    int
	figByRef map[string]string
	abouts   []aboutRef
	noText   []aboutRef
	problems []string
	warnings []string
	doc      AskDoc
	nest     int
	blocks   int
	figures  int
	boards   int
	excerpts int
	text     bool
	content  bool
	h1       string
	liOuter  []int
}

func newAskParser(src []byte, root *html.Node, opts AskOptions) *askParser {
	return &askParser{
		opts:     opts,
		res:      &state{opts: Options{Path: opts.Path, Allowed: opts.Allowed, IsDoc: viewable}},
		lines:    lineMap(src, root),
		seen:     map[string]bool{},
		askIDs:   map[string]bool{},
		slugs:    map[string]bool{},
		slugNext: map[string]int{},
		figByRef: map[string]string{},
	}
}

func lineMap(src []byte, root *html.Node) map[*html.Node]int {
	byName := map[string][]int{}
	z := html.NewTokenizer(bytes.NewReader(src))
	line, cell := 1, false
	var outer []bool
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		raw := z.Raw()
		name, _ := z.TagName()
		key := string(name)
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			byName[key] = append(byName[key], line)
			switch key {
			case "table":
				outer = append(outer, cell)
				cell = false
			case "td", "th", "caption":
				cell = true
			case "tr", "thead", "tbody", "tfoot", "colgroup", "col":
				cell = false
			default:
				if len(outer) > 0 && !cell {
					return nil
				}
			}
		case html.EndTagToken:
			switch key {
			case "table":
				if k := len(outer); k > 0 {
					cell = outer[k-1]
					outer = outer[:k-1]
				}
			case "td", "th", "caption", "tr":
				cell = false
			}
		}
		line += bytes.Count(raw, []byte("\n"))
	}
	counts := map[string]int{}
	var count func(*html.Node)
	count = func(n *html.Node) {
		if n.Type == html.ElementNode {
			counts[strings.ToLower(n.Data)]++
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			count(c)
		}
	}
	count(root)
	out := map[*html.Node]int{}
	seen := map[string]int{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			key := strings.ToLower(n.Data)
			if counts[key] == len(byName[key]) {
				out[n] = byName[key][seen[key]]
			}
			seen[key]++
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func (p *askParser) run(root *html.Node) (AskDoc, error) {
	body := findAll(root, "body")[0]
	p.collectIDs(root)
	for _, w := range findAll(root, "html") {
		p.wrapper(w)
	}
	for _, w := range findAll(root, "head") {
		p.wrapper(w)
		for _, c := range elems(w) {
			if c.Data != "title" && c.Data != "meta" {
				p.notAllowed(c)
			}
		}
	}
	p.wrapper(body)
	for _, m := range findAll(root, "meta") {
		p.wrapper(m)
	}
	title := p.docTitle(root)

	pieces := p.flow(children(body), true)
	if len(pieces) > 0 {
		p.doc.Body = strings.Join(pieces, "\n") + "\n"
	}
	p.finish()
	if p.found > 0 {
		if more := p.found - len(p.problems); more > 0 {
			p.problems = append(p.problems, fmt.Sprintf("and %d more", more))
		}
		return AskDoc{}, &AskError{Problems: p.problems}
	}
	if title == "" {
		title = p.h1
	}
	if title == "" {
		title = docext.FileTitle(p.opts.Path)
	}
	p.doc.Title = title
	p.doc.Warnings = p.warnings
	return p.doc, nil
}

func (p *askParser) collectIDs(root *html.Node) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data != "cm-ask" {
			if v, ok := attrOf(n, "id"); ok {
				p.slugs[v] = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

func (p *askParser) docTitle(root *html.Node) string {
	for _, t := range findAll(root, "title") {
		if t.Namespace == "" {
			p.wrapper(t)
			return textOf(t, nil)
		}
	}
	return ""
}

func (p *askParser) finish() {
	qs := p.doc.Questions
	switch {
	case len(qs) == 0:
		p.bad(nil, "the doc has no <cm-ask>: add at least one question")
	case len(qs) > MaxAskQuestions:
		p.bad(nil, "the doc has %d questions; the limit is %d: split it or decide some yourself", len(qs), MaxAskQuestions)
	}
	for _, a := range p.abouts {
		fig, ok := p.figByRef[a.ref]
		if !ok {
			p.bad(a.n, `<cm-ask id=%q>: about=%q names no figure; give the chart, diagram, drawing or image that id`, p.doc.Questions[a.question].ID, a.ref)
			continue
		}
		p.doc.Questions[a.question].About = fig
	}
	for _, a := range p.noText {
		if len(qs) == 1 && !p.content {
			continue
		}
		p.bad(a.n, "<cm-ask id=%q>: no text comes before the question; add a few lines of context first", qs[a.question].ID)
	}
	if len(p.doc.Figures) > 3 {
		p.warn("the doc has %d figures; more than 3 is long for a phone: keep the ones the answers depend on", len(p.doc.Figures))
	}
	if len(qs) == 1 && !p.content {
		p.warn("the doc is one question and no other text: use AskUserQuestion instead")
	}
}

func (p *askParser) block(kind, quote, label string) string {
	p.blocks++
	id := fmt.Sprintf("b%d", p.blocks)
	p.doc.Blocks = append(p.doc.Blocks, AskBlock{ID: id, Kind: kind, Quote: truncate(quote, maxQuote), Label: label})
	return id
}

func (p *askParser) take(kind, quote string) string {
	if p.nest > 0 {
		return ""
	}
	p.content = true
	switch kind {
	case "p", "li", "tr", "pre", "blockquote", "dt", "details", "remark":
		p.text = true
	}
	return attr("data-b", p.block(kind, quote, ""))
}
