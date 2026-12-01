package docrender

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func (p *askParser) cm(n *html.Node) string {
	switch n.Data {
	case "cm-ask":
		return p.ask(n)
	case "cm-remark":
		return p.remark(n)
	case "cm-code":
		return p.code(n)
	}
	return p.visual(n, nil, nil)
}

func (p *askParser) remark(n *html.Node) string {
	kept := p.attrs(n)
	quote := textOf(n, nil)
	if quote == "" {
		p.bad(n, "<cm-remark> is empty")
	}
	var id string
	for _, a := range kept {
		if a.Key == "id" {
			id = attr("id", a.Val)
		}
	}
	bid := p.take("remark", quote)
	p.nest++
	defer func() { p.nest-- }()
	return "<aside" + id + ` class="cm-remark"` + bid + ">" + p.blockFlow(children(n)) + "</aside>"
}

func (p *askParser) plain(n *html.Node, skip func(*html.Node) bool) string {
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			if k.Type != html.ElementNode || skip != nil && skip(k) {
				continue
			}
			if k.Data == "cm-ask" {
				p.bad(k, "<cm-ask> cannot be nested inside another <cm-ask>")
				continue
			}
			if !inlineTags[k.Data] && k.Data != "p" || k.Data == "img" || k.Data == "svg" {
				p.bad(k, "<%s> is not allowed inside <%s>: it holds the text only", k.Data, n.Data)
				continue
			}
			p.attrs(k)
			walk(k)
		}
	}
	walk(n)
	return textOf(n, skip)
}

func isOption(n *html.Node) bool {
	return n.Data == "cm-option"
}

func (p *askParser) ask(n *html.Node) string {
	var q AskQuestion
	id, _ := attrOf(n, "id")
	desc := fmt.Sprintf("<cm-ask id=%q>", id)
	for _, a := range n.Attr {
		if p.refused(n, a) {
			continue
		}
		if a.Key != "id" && !htmlTags["cm-ask"][attrKey(a)] {
			p.bad(n, "%s: attribute %q is not allowed", desc, a.Key)
		}
	}
	switch {
	case !askIDRe.MatchString(id):
		p.bad(n, "%s: id is required and takes a-z, 0-9 and - up to 32 characters", desc)
	case p.askIDs[id]:
		p.bad(n, "%s: id is used twice", desc)
	}
	p.askIDs[id] = true
	q.ID = id
	q.Number = len(p.doc.Questions) + 1
	header, _ := attrOf(n, "header")
	header = trimSpace(header)
	switch {
	case header == "":
		p.bad(n, "%s: header is required (a chip of up to %d characters)", desc, maxHeader)
	case len([]rune(header)) > maxHeader:
		p.bad(n, "%s: header %q has %d characters; the limit is %d", desc, header, len([]rune(header)), maxHeader)
	}
	q.Header = header
	_, multi := attrOf(n, "multi")
	_, free := attrOf(n, "text")
	q.Kind = "single"
	switch {
	case multi && free:
		p.bad(n, "%s: multi and text exclude each other", desc)
	case multi:
		q.Kind = "multi"
	case free:
		q.Kind = "text"
	}
	q.Text = p.plain(n, isOption)
	if q.Text == "" {
		p.bad(n, "%s: the question has no text", desc)
	}
	for _, o := range findAll(n, "cm-option") {
		q.Options = append(q.Options, p.option(o, desc, n))
	}
	p.checkOptions(n, desc, &q)
	if ref, ok := attrOf(n, "about"); ok {
		p.abouts = append(p.abouts, aboutRef{n: n, question: len(p.doc.Questions), ref: trimSpace(ref)})
	}
	if !p.text {
		p.noText = append(p.noText, aboutRef{n: n, question: len(p.doc.Questions)})
	}
	q.Block = p.block("question", q.Text, q.Header)
	p.doc.Questions = append(p.doc.Questions, q)
	return `<section class="cm-ask" data-q="` + escAttr(id) + `"` + attr("data-b", q.Block) + "></section>"
}

func (p *askParser) option(o *html.Node, desc string, owner *html.Node) AskOption {
	var opt AskOption
	for _, a := range o.Attr {
		if p.refused(o, a) {
			continue
		}
		if !htmlTags["cm-option"][attrKey(a)] {
			p.bad(o, "%s: <cm-option> attribute %q is not allowed", desc, a.Key)
		}
	}
	label, _ := attrOf(o, "label")
	opt.Label = trimSpace(collapse(label))
	if opt.Label == "" {
		p.bad(o, "%s: <cm-option> needs a label", desc)
	}
	_, opt.Recommended = attrOf(o, "recommended")
	opt.Description = p.plain(o, nil)
	return opt
}

func (p *askParser) checkOptions(n *html.Node, desc string, q *AskQuestion) {
	count := len(q.Options)
	switch {
	case q.Kind == "text" && count > 0:
		p.bad(n, "%s: a text question takes no <cm-option>", desc)
	case q.Kind != "text" && (count < 2 || count > maxAskOptions):
		p.bad(n, "%s: has %d options; give 2 to %d (Other is always offered)", desc, count, maxAskOptions)
	}
	rec := 0
	for _, o := range q.Options {
		if q.Kind == "multi" && strings.EqualFold(o.Label, "none of these") {
			p.bad(n, "%s: do not add the option %q to a multi question: Clubmate adds it", desc, o.Label)
		}
		if o.Recommended {
			rec++
		}
	}
	if q.Kind == "single" && rec > 1 {
		p.bad(n, "%s: only one option of a single question can be recommended", desc)
	}
}

func (p *askParser) visual(n *html.Node, caption *html.Node, ids []string) string {
	p.nest++
	defer func() { p.nest-- }()
	var f frame
	f.refs = ids
	if caption != nil {
		p.attrs(caption)
		f.caption = p.mixed(children(caption))
		f.captionText = textOf(caption, nil)
	}
	switch {
	case n.Data == "cm-chart":
		if !p.chartFrame(n, &f) {
			return ""
		}
	case n.Data == "pre":
		if !p.diagramFrame(n, &f) {
			return ""
		}
	case n.Data == "svg":
		p.frameIDs(n, &f)
		html, title, ok := p.svgFrame(n)
		if !ok {
			return ""
		}
		f.kind, f.body, f.title = "drawing", html, title
	case n.Data == "img":
		if !p.imageFrame(n, &f) {
			return ""
		}
	}
	if len(f.refs) > 1 {
		p.bad(n, "<%s> and its <figure> both have an id (%q, %q): give the id to one of them", n.Data, f.refs[0], f.refs[1])
		return ""
	}
	return p.frame(f)
}

type frame struct {
	kind        string
	body        string
	title       string
	caption     string
	captionText string
	refs        []string
	chart       *AskChart
}

func (p *askParser) frame(f frame) string {
	p.figures++
	p.content = true
	fid := fmt.Sprintf("f%d", p.figures)
	label := fmt.Sprintf("Figure %d", p.figures)
	bid := p.block("figure", "", label)
	var b strings.Builder
	b.WriteString("<figure")
	ref := ""
	if len(f.refs) > 0 {
		ref = f.refs[0]
		b.WriteString(attr("id", ref))
	}
	for _, r := range f.refs {
		p.figByRef[r] = fid
	}
	b.WriteString(` class="cm-figure"` + attr("data-b", bid) + attr("data-fig", fid) + attr("data-kind", f.kind) + attr("data-label", label) + attr("data-kind-word", f.kind))
	if f.title != "" {
		b.WriteString(attr("data-title", f.title))
	}
	if f.chart != nil {
		raw, _ := json.Marshal(f.chart)
		b.WriteString(` data-chart='` + jsonEscaper.Replace(string(raw)) + `'`)
	}
	b.WriteString(">" + f.body)
	if f.caption != "" {
		b.WriteString("<figcaption>" + f.caption + "</figcaption>")
	}
	b.WriteString("</figure>")
	p.doc.Figures = append(p.doc.Figures, AskFigure{
		ID: fid, Ref: ref, Number: p.figures, Label: label, Kind: f.kind, Title: f.title,
		Caption: f.captionText, Block: bid, Chart: f.chart,
	})
	return b.String()
}

func (p *askParser) frameIDs(n *html.Node, f *frame) {
	for _, a := range n.Attr {
		if a.Key == "id" {
			f.refs = append(f.refs, a.Val)
		}
	}
}

func (p *askParser) diagramFrame(n *html.Node, f *frame) bool {
	kept := p.attrs(n)
	p.frameIDs(n, f)
	for _, a := range kept {
		if a.Key == "title" {
			f.title = trimSpace(collapse(a.Val))
		}
	}
	src := strings.TrimRight(p.diagramSource(n), "\r\n")
	if blank(src) {
		p.bad(n, `<pre class="mermaid"> is empty`)
		return false
	}
	f.kind = "diagram"
	f.body = `<pre class="mermaid">` + escText(src) + "</pre>"
	return true
}

func (p *askParser) diagramSource(n *html.Node) string {
	for _, c := range findAllElems(n) {
		p.textOnly(c, "<pre>")
	}
	return rawText(n)
}

func (p *askParser) textOnly(c *html.Node, parent string) {
	switch {
	case textTags[c.Data]:
		p.attrs(c)
	case htmlTags[c.Data] != nil:
		p.bad(c, "<%s> inside %s: it holds text only", c.Data, parent)
	default:
		p.notAllowed(c)
	}
}

func findAllElems(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
		out = append(out, findAllElems(c)...)
	}
	return out
}

func (p *askParser) imageFrame(n *html.Node, f *frame) bool {
	kept := p.attrs(n)
	p.frameIDs(n, f)
	var src, alt, title string
	for _, a := range kept {
		switch a.Key {
		case "src":
			src = a.Val
		case "alt":
			alt = a.Val
		case "title":
			title = a.Val
		}
	}
	uri, ok := p.image(n, src)
	if !ok {
		return false
	}
	f.kind = "image"
	f.title = trimSpace(collapse(title))
	if f.title == "" {
		f.title = trimSpace(collapse(alt))
	}
	f.body = "<img" + attr("src", uri) + attr("alt", alt) + ">"
	return true
}

func (p *askParser) chartFrame(n *html.Node, f *frame) bool {
	kept := p.attrs(n)
	p.frameIDs(n, f)
	before := len(p.problems)
	chart := &AskChart{}
	for _, a := range kept {
		switch a.Key {
		case "type":
			chart.Type = a.Val
		case "title":
			f.title = trimSpace(collapse(a.Val))
		case "unit":
			chart.Unit = trimSpace(collapse(a.Val))
		}
	}
	if chart.Type != "bar" && chart.Type != "line" {
		p.bad(n, `<cm-chart>: type is required and is "bar" or "line"`)
	}
	var tables []*html.Node
	for _, c := range children(n) {
		switch {
		case c.Type == html.TextNode && blank(c.Data):
		case c.Type == html.ElementNode && c.Data == "table":
			tables = append(tables, c)
		case c.Type == html.ElementNode && c.Data == "figcaption":
			if f.caption == "" {
				p.attrs(c)
				f.caption = p.mixed(children(c))
				f.captionText = textOf(c, nil)
			}
		default:
			p.bad(c, "<cm-chart> holds one <table> and an optional <figcaption>")
		}
	}
	if len(tables) != 1 {
		p.bad(n, "<cm-chart> needs exactly one <table> with the data")
		return false
	}
	body := p.chartTable(tables[0], chart)
	if len(p.problems) > before {
		return false
	}
	f.kind = "chart"
	f.body = body
	f.chart = chart
	return true
}

func (p *askParser) checkChartTable(t *html.Node) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for _, a := range n.Attr {
			if !p.refused(n, a) {
				p.bad(n, "<cm-chart> table: <%s> takes no attributes (%q)", n.Data, a.Key)
			}
		}
		for _, c := range elems(n) {
			switch c.Data {
			case "thead", "tbody", "tfoot", "tr", "th", "td":
				walk(c)
			case "caption":
				p.bad(c, "<cm-chart> table: <caption> is not allowed; use the <figcaption> of the chart")
			default:
				if htmlTags[c.Data] != nil {
					p.bad(c, "<cm-chart> table: <%s> is not allowed; cells hold plain text and numbers", c.Data)
				} else {
					p.notAllowed(c)
				}
			}
		}
	}
	walk(t)
}

func (p *askParser) chartTable(t *html.Node, chart *AskChart) string {
	p.checkChartTable(t)
	rows := findAll(t, "tr")
	cells := func(tr *html.Node) []string {
		var out []string
		for _, c := range elems(tr) {
			if c.Data != "th" && c.Data != "td" {
				p.bad(c, "<cm-chart> table: <%s> inside a row", c.Data)
				continue
			}
			out = append(out, textOf(c, nil))
		}
		return out
	}
	if len(rows) < 2 {
		p.bad(t, "<cm-chart> table needs a header row and at least one data row")
		return ""
	}
	head := cells(rows[0])
	if len(head) < 2 || head[0] != "" {
		p.bad(rows[0], "<cm-chart> table: the first row is an empty cell and then the series names")
		return ""
	}
	series := head[1:]
	if len(series) > 4 {
		p.bad(rows[0], "<cm-chart> table has %d series; the limit is 4", len(series))
		return ""
	}
	for _, s := range series {
		if s == "" {
			p.bad(rows[0], "<cm-chart> table: a series name is empty")
			return ""
		}
	}
	if len(rows)-1 > maxChartRows {
		p.bad(t, "<cm-chart> table has %d rows; the limit is %d", len(rows)-1, maxChartRows)
		return ""
	}
	chart.Series = series
	chart.Values = make([][]float64, len(series))
	var b strings.Builder
	b.WriteString("<table><tr><th></th>")
	for _, s := range series {
		b.WriteString("<th>" + escText(s) + "</th>")
	}
	b.WriteString("</tr>")
	for _, tr := range rows[1:] {
		row := cells(tr)
		if len(row) != len(series)+1 || row[0] == "" {
			p.bad(tr, "<cm-chart> table: each row is a category name and one number per series (%d)", len(series))
			return ""
		}
		chart.Categories = append(chart.Categories, row[0])
		b.WriteString("<tr><th>" + escText(row[0]) + "</th>")
		for i, v := range row[1:] {
			num, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
				p.bad(tr, "<cm-chart> table: %q in row %q is not a number", v, row[0])
				return ""
			}
			chart.Values[i] = append(chart.Values[i], num)
			b.WriteString("<td>" + escText(v) + "</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</table>")
	return b.String()
}
