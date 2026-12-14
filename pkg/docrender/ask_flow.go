package docrender

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func (p *askParser) flow(nodes []*html.Node, top bool) []string {
	var out []string
	var run []*html.Node
	flush := func() {
		if s := p.run2(run, top); s != "" {
			out = append(out, s)
		}
		run = nil
	}
	for _, n := range nodes {
		switch {
		case n.Type == html.TextNode:
			run = append(run, n)
		case n.Type != html.ElementNode:
		case inlineTags[n.Data]:
			run = append(run, n)
		default:
			flush()
			if s := p.blockEl(n, top); s != "" {
				out = append(out, s)
			}
		}
	}
	flush()
	return out
}

func (p *askParser) run2(run []*html.Node, top bool) string {
	var real []*html.Node
	for _, n := range run {
		if n.Type == html.TextNode && blank(n.Data) || n.Type == html.ElementNode && n.Data == "br" {
			continue
		}
		real = append(real, n)
	}
	if len(real) == 0 {
		return ""
	}
	if top && onlyVisuals(real) {
		var frames []string
		for _, n := range real {
			frames = append(frames, p.visual(n, nil, nil))
		}
		return strings.Join(frames, "\n")
	}
	id := p.take("p", textOfNodes(run, nil))
	p.nest++
	defer func() { p.nest-- }()
	return "<p" + id + ">" + p.mixed(run) + "</p>"
}

func onlyVisuals(nodes []*html.Node) bool {
	for _, n := range nodes {
		if n.Type != html.ElementNode || n.Data != "img" && n.Data != "svg" {
			return false
		}
	}
	return true
}

func (p *askParser) mixed(nodes []*html.Node) string {
	var b strings.Builder
	for i, n := range nodes {
		switch n.Type {
		case html.TextNode:
			if blank(n.Data) && (i == 0 || i == len(nodes)-1 || p.isBlockNode(nodes[i-1]) || p.isBlockNode(nodes[i+1])) {
				continue
			}
			b.WriteString(escText(collapse(n.Data)))
		case html.ElementNode:
			if inlineTags[n.Data] {
				b.WriteString(p.inline(n))
			} else {
				b.WriteString(p.blockEl(n, false))
			}
		}
	}
	return b.String()
}

func (p *askParser) isBlockNode(n *html.Node) bool {
	return n.Type == html.ElementNode && !inlineTags[n.Data]
}

func (p *askParser) blockFlow(nodes []*html.Node) string {
	return strings.Join(p.flow(nodes, false), "")
}

func (p *askParser) inline(n *html.Node) string {
	switch n.Data {
	case "br":
		p.attrs(n)
		return "<br>"
	case "img":
		return p.inlineImage(n)
	case "svg":
		s, _ := p.svg(n)
		return s
	case "a":
		return p.anchor(n)
	}
	kept := p.attrs(n)
	return openTag(n, kept) + p.mixed(children(n)) + "</" + n.Data + ">"
}

func (p *askParser) anchor(n *html.Node) string {
	kept := p.attrs(n)
	var extra []string
	href := ""
	linked := false
	for _, a := range kept {
		switch a.Key {
		case "href":
			href, linked = p.link(n, a.Val)
		case "title":
			extra = append(extra, attr("title", a.Val))
		}
	}
	inner := p.mixed(children(n))
	if !linked {
		return inner
	}
	return openTag(n, kept, append([]string{attr("href", href)}, extra...)...) + inner + "</a>"
}

func (p *askParser) inlineImage(n *html.Node) string {
	kept := p.attrs(n)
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
		return ""
	}
	extra := []string{attr("src", uri), attr("alt", alt)}
	if title != "" {
		extra = append(extra, attr("title", title))
	}
	return openTag(n, kept, extra...)
}

func (p *askParser) blockEl(n *html.Node, top bool) string {
	switch n.Data {
	case "p":
		return p.para(n, top)
	case "h1", "h2", "h3", "h4":
		return p.heading(n)
	case "ul", "ol":
		return p.list(n)
	case "dl":
		return p.defs(n)
	case "table":
		return p.table(n)
	case "pre":
		return p.pre(n, top)
	case "blockquote":
		return p.quote(n)
	case "details":
		return p.details(n)
	case "figure":
		return p.figure(n, top)
	case "hr":
		p.attrs(n)
		return "<hr>"
	case "cm-ask", "cm-remark", "cm-chart", "cm-code", "cm-board":
		if !top {
			p.bad(n, "<%s> must stand directly in the document, not inside <%s>: close the open element first", n.Data, n.Parent.Data)
			return ""
		}
		return p.cm(n)
	case "li", "dt", "dd", "tr", "td", "th", "thead", "tbody", "tfoot", "caption", "summary", "cm-option":
		p.bad(n, "<%s> is not allowed here: it belongs inside its parent element", n.Data)
		return ""
	case "figcaption":
		if n.Parent != nil && n.Parent.Data == "figure" {
			kept := p.attrs(n)
			p.nest++
			defer func() { p.nest-- }()
			return openTag(n, kept) + p.mixed(children(n)) + "</figcaption>"
		}
	case "title", "meta":
		p.wrapper(n)
		return ""
	}
	p.notAllowed(n)
	return ""
}

func (p *askParser) notAllowed(n *html.Node) {
	hint := refusedHint[strings.ToLower(n.Data)]
	if hint == "" {
		hint = "see the allowed elements in the ask doc format"
	}
	p.bad(n, "<%s> is not allowed: %s", n.Data, hint)
	for _, a := range n.Attr {
		p.refused(n, a)
	}
}

func (p *askParser) para(n *html.Node, top bool) string {
	if top {
		var real []*html.Node
		for _, c := range children(n) {
			if !(c.Type == html.TextNode && blank(c.Data)) {
				real = append(real, c)
			}
		}
		if len(real) == 1 && (real[0].Data == "img" || real[0].Data == "svg") && real[0].Type == html.ElementNode {
			p.attrs(n)
			return p.visual(real[0], nil, nil)
		}
	}
	kept := p.attrs(n)
	id := p.take("p", textOf(n, nil))
	p.nest++
	defer func() { p.nest-- }()
	return openTag(n, kept, id) + p.mixed(children(n)) + "</p>"
}

func (p *askParser) heading(n *html.Node) string {
	kept := p.attrs(n)
	text := textOf(n, nil)
	if n.Data == "h1" && p.h1 == "" {
		p.h1 = text
	}
	id := ""
	for _, a := range kept {
		if a.Key == "id" {
			id = a.Val
		}
	}
	if id == "" {
		base := slug(text)
		if reservedIDRe.MatchString(base) {
			base = "h-" + base
		}
		id = base
		if p.slugs[id] {
			i := max(p.slugNext[base], 1)
			for p.slugs[base+"-"+strconv.Itoa(i)] {
				i++
			}
			p.slugNext[base] = i + 1
			id = base + "-" + strconv.Itoa(i)
		}
		p.slugs[id] = true
		kept = append([]html.Attribute{{Key: "id", Val: id}}, kept...)
	}
	if p.nest == 0 {
		p.doc.Blocks = append(p.doc.Blocks, AskBlock{ID: id, Kind: "heading", Quote: truncate(text, maxQuote)})
	}
	p.nest++
	defer func() { p.nest-- }()
	return openTag(n, kept) + p.mixed(children(n)) + "</" + n.Data + ">"
}

func (p *askParser) list(n *html.Node) string {
	kept := p.attrs(n)
	saved := p.nest
	if k := len(p.liOuter); k > 0 && p.nest == p.liOuter[k-1]+1 {
		p.nest--
	}
	defer func() { p.nest = saved }()
	var extra []string
	if v, ok := attrOf(n, "start"); ok {
		extra = append(extra, attr("start", v))
	}
	var b strings.Builder
	b.WriteString(openTag(n, kept, extra...) + "\n")
	for _, c := range children(n) {
		switch {
		case c.Type == html.ElementNode && c.Data == "li":
			b.WriteString(p.item(c) + "\n")
		case c.Type == html.ElementNode:
			p.bad(c, "<%s> inside <%s>: a list holds only <li>", c.Data, n.Data)
		case c.Type == html.TextNode && !blank(c.Data):
			p.bad(n, "<%s> holds text outside <li>", n.Data)
		}
	}
	b.WriteString("</" + n.Data + ">")
	return b.String()
}

func (p *askParser) item(n *html.Node) string {
	kept := p.attrs(n)
	var own []*html.Node
	for _, c := range children(n) {
		if c.Type == html.ElementNode && (c.Data == "ul" || c.Data == "ol") {
			continue
		}
		if c.Type == html.TextNode && blank(c.Data) {
			continue
		}
		own = append(own, c)
	}
	id := ""
	if len(own) > 0 {
		id = p.take("li", textOfNodes(own, nil))
	}
	p.liOuter = append(p.liOuter, p.nest)
	p.nest++
	defer func() {
		p.nest--
		p.liOuter = p.liOuter[:len(p.liOuter)-1]
	}()
	return openTag(n, kept, id) + p.mixed(children(n)) + "</li>"
}

func (p *askParser) defs(n *html.Node) string {
	kept := p.attrs(n)
	var b strings.Builder
	b.WriteString(openTag(n, kept) + "\n")
	for _, c := range children(n) {
		switch {
		case c.Type == html.ElementNode && (c.Data == "dt" || c.Data == "dd"):
			ck := p.attrs(c)
			id := ""
			if c.Data == "dt" {
				id = p.take("dt", textOf(c, nil))
			}
			p.nest++
			b.WriteString(openTag(c, ck, id) + p.mixed(children(c)) + "</" + c.Data + ">\n")
			p.nest--
		case c.Type == html.ElementNode:
			p.bad(c, "<%s> inside <dl>: a definition list holds only <dt> and <dd>", c.Data)
		}
	}
	b.WriteString("</dl>")
	return b.String()
}

func (p *askParser) quote(n *html.Node) string {
	kept := p.attrs(n)
	id := p.take("blockquote", textOf(n, nil))
	p.nest++
	defer func() { p.nest-- }()
	return openTag(n, kept, id) + p.blockFlow(children(n)) + "</blockquote>"
}

func (p *askParser) details(n *html.Node) string {
	kept := p.attrs(n)
	var summary *html.Node
	var rest []*html.Node
	for _, c := range children(n) {
		if summary == nil && c.Type == html.ElementNode && c.Data == "summary" {
			summary = c
			continue
		}
		rest = append(rest, c)
	}
	quote := textOf(n, nil)
	if summary != nil {
		quote = textOf(summary, nil)
	}
	var extra []string
	for _, a := range kept {
		if a.Key == "open" {
			extra = append(extra, " open")
		}
	}
	id := p.take("details", quote)
	p.nest++
	defer func() { p.nest-- }()
	head := ""
	if summary != nil {
		sk := p.attrs(summary)
		head = openTag(summary, sk) + p.mixed(children(summary)) + "</summary>"
	}
	return openTag(n, kept, append(extra, id)...) + head + p.blockFlow(rest) + "</details>"
}

func (p *askParser) table(n *html.Node) string {
	kept := p.attrs(n)
	var b strings.Builder
	b.WriteString(openTag(n, kept))
	hasHead := len(findDirect(n, "thead")) > 0
	first := true
	row := func(tr *html.Node, section string) {
		header := section == "thead" || section == "tfoot"
		if section == "tbody" && first && !hasHead && allHeaderCells(tr) {
			header = true
		}
		first = false
		b.WriteString(p.row(tr, header))
	}
	for _, c := range children(n) {
		if c.Type != html.ElementNode {
			if c.Type == html.TextNode && !blank(c.Data) {
				p.bad(n, "<table> holds text outside a cell")
			}
			continue
		}
		switch c.Data {
		case "caption":
			ck := p.attrs(c)
			p.nest++
			b.WriteString(openTag(c, ck) + p.mixed(children(c)) + "</caption>")
			p.nest--
		case "thead", "tfoot":
			ck := p.attrs(c)
			b.WriteString(openTag(c, ck))
			for _, tr := range findDirect(c, "tr") {
				row(tr, c.Data)
			}
			b.WriteString("</" + c.Data + ">")
		case "tbody":
			p.attrs(c)
			for _, tr := range findDirect(c, "tr") {
				row(tr, "tbody")
			}
		case "tr":
			row(c, "tbody")
		default:
			p.bad(c, "<%s> inside <table> is not allowed", c.Data)
		}
	}
	b.WriteString("</table>")
	return b.String()
}

func findDirect(n *html.Node, name string) []*html.Node {
	var out []*html.Node
	for _, c := range elems(n) {
		if c.Data == name {
			out = append(out, c)
		}
	}
	return out
}

func allHeaderCells(tr *html.Node) bool {
	cells := elems(tr)
	for _, c := range cells {
		if c.Data != "th" {
			return false
		}
	}
	return len(cells) > 0
}

func (p *askParser) row(tr *html.Node, header bool) string {
	kept := p.attrs(tr)
	id := ""
	if !header {
		var cells []string
		for _, c := range elems(tr) {
			cells = append(cells, textOf(c, nil))
		}
		id = p.take("tr", strings.Join(cells, " | "))
	}
	p.nest++
	defer func() { p.nest-- }()
	var b strings.Builder
	b.WriteString(openTag(tr, kept, id))
	for _, c := range children(tr) {
		switch {
		case c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th"):
			ck := p.attrs(c)
			var extra []string
			for _, a := range ck {
				if a.Key == "colspan" || a.Key == "rowspan" {
					extra = append(extra, attr(a.Key, a.Val))
				}
			}
			b.WriteString(openTag(c, ck, extra...) + p.mixed(children(c)) + "</" + c.Data + ">")
		case c.Type == html.ElementNode:
			p.bad(c, "<%s> inside <tr>: a row holds only <td> and <th>", c.Data)
		}
	}
	b.WriteString("</tr>")
	return b.String()
}

func (p *askParser) pre(n *html.Node, top bool) string {
	if hasClass(n, "mermaid") {
		if !top {
			p.bad(n, `<pre class="mermaid"> must stand directly in the document or in a <figure>`)
			return ""
		}
		return p.visual(n, nil, nil)
	}
	kept := p.attrs(n)
	lang := ""
	code := n
	if es := elems(n); len(es) == 1 && es[0].Data == "code" {
		code = es[0]
		for _, a := range p.attrs(code) {
			if a.Key == "class" {
				for _, c := range strings.Fields(a.Val) {
					if languageRe.MatchString(c) {
						lang = strings.TrimPrefix(c, "language-")
					}
				}
			}
		}
	}
	src := strings.TrimRight(p.codeText(code), "\r\n")
	id := p.take("pre", src)
	var idAttr string
	for _, a := range kept {
		if a.Key == "id" {
			idAttr = attr("id", a.Val)
		}
	}
	return "<pre" + idAttr + ` class="chroma cm-typed"` + id + "><code>" + highlight(src, lang, "") + "</code></pre>"
}

func (p *askParser) codeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		switch c.Type {
		case html.TextNode:
			b.WriteString(c.Data)
		case html.ElementNode:
			if c != n && c.Data != "code" {
				p.textOnly(c, "<pre>")
			}
			if c.Data == "br" {
				b.WriteByte('\n')
			}
			for k := c.FirstChild; k != nil; k = k.NextSibling {
				walk(k)
			}
		}
	}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		walk(k)
	}
	return b.String()
}

func (p *askParser) figure(n *html.Node, top bool) string {
	kept := p.attrs(n)
	var visuals, rest []*html.Node
	var caption *html.Node
	for _, c := range children(n) {
		switch {
		case c.Type == html.TextNode && blank(c.Data):
		case c.Type == html.ElementNode && c.Data == "figcaption":
			caption = c
		case c.Type == html.ElementNode && (c.Data == "cm-chart" || c.Data == "cm-board" || c.Data == "svg" || c.Data == "img" || c.Data == "pre" && hasClass(c, "mermaid")):
			visuals = append(visuals, c)
		default:
			rest = append(rest, c)
		}
	}
	outer := ""
	for _, a := range kept {
		if a.Key == "id" {
			outer = a.Val
		}
	}
	switch {
	case len(visuals) == 1 && len(rest) == 0:
		if !top {
			p.bad(n, "<figure> with a chart, diagram, drawing, board or image must stand directly in the document")
			return ""
		}
		var ids []string
		if outer != "" {
			ids = []string{outer}
		}
		return p.visual(visuals[0], caption, ids)
	case len(visuals) > 0:
		p.bad(n, "<figure> holds one chart, diagram, drawing, board or image and a <figcaption>, nothing else")
		return ""
	}
	id := p.take("figure", textOf(n, nil))
	p.nest++
	defer func() { p.nest-- }()
	return openTag(n, kept, id) + p.mixed(children(n)) + "</figure>"
}
