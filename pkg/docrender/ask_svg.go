package docrender

import (
	"strings"

	"golang.org/x/net/html"
)

func (p *askParser) svgFrame(n *html.Node) (string, string, bool) {
	before := p.found
	out, title := p.svgOut(n, true)
	return out, title, p.found == before
}

func (p *askParser) svg(n *html.Node) (string, string) {
	return p.svgOut(n, false)
}

func (p *askParser) svgOut(n *html.Node, frameID bool) (string, string) {
	var title string
	var b strings.Builder
	var walk func(*html.Node, bool)
	walk = func(c *html.Node, root bool) {
		key := strings.ToLower(c.Data)
		if c.Namespace != "svg" || !svgTags[key] {
			p.notAllowed(c)
			return
		}
		b.WriteString("<" + c.Data)
		for _, a := range p.svgAttrs(c) {
			if root && frameID && a.Key == "id" {
				continue
			}
			b.WriteString(attr(a.Key, a.Val))
		}
		b.WriteString(">")
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			switch k.Type {
			case html.TextNode:
				switch {
				case svgText[key]:
					b.WriteString(escText(collapse(k.Data)))
				case !blank(k.Data):
					p.bad(c, "<%s> in svg holds no text: put it in <text>", c.Data)
				}
			case html.ElementNode:
				if key == "title" || key == "desc" {
					p.bad(k, "<%s> in svg holds only text", c.Data)
					continue
				}
				if root && key == "svg" && k.Data == "title" && title == "" {
					title = textOf(k, nil)
				}
				walk(k, false)
			}
		}
		b.WriteString("</" + c.Data + ">")
	}
	walk(n, true)
	return b.String(), title
}

func (p *askParser) svgAttrs(n *html.Node) []html.Attribute {
	var kept []html.Attribute
	for _, a := range n.Attr {
		if p.refused(n, a) {
			continue
		}
		key := attrKey(a)
		val := a.Val
		switch {
		case svgDropped[key]:
			continue
		case key == "xlink:href" || key == "href":
			if strings.ToLower(n.Data) != "use" || !strings.HasPrefix(trimSpace(val), "#") {
				p.bad(n, "<%s> in svg: href is allowed only on <use>, and only as #id", n.Data)
				continue
			}
			kept = append(kept, html.Attribute{Key: "href", Val: trimSpace(val)})
			continue
		case !svgAttrs[key]:
			p.bad(n, "<%s> in svg: attribute %q is not allowed", n.Data, a.Key)
			continue
		case key == "class":
			if v := p.classes(n, val); v != "" {
				kept = append(kept, html.Attribute{Key: "class", Val: v})
			}
			continue
		case key == "id":
			p.registerID(n, val)
		}
		if p.badValue(n, a.Key, val) {
			continue
		}
		kept = append(kept, a)
	}
	return kept
}

func (p *askParser) badValue(n *html.Node, key, val string) bool {
	if strings.Contains(val, `\`) {
		p.bad(n, "<%s> in svg: %s holds a backslash", n.Data, key)
		return true
	}
	lower := strings.ToLower(val)
	if strings.Contains(lower, "javascript:") || strings.Contains(lower, "data:") {
		p.bad(n, "<%s> in svg: %s holds a script or data: URL", n.Data, key)
		return true
	}
	for _, m := range urlRe.FindAllStringSubmatch(val, -1) {
		if !strings.HasPrefix(strings.TrimSpace(m[1]), "#") {
			p.bad(n, "<%s> in svg: %s holds an external url(…); only url(#id) is allowed", n.Data, key)
			return true
		}
	}
	return false
}
