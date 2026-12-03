package docrender

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const (
	MaxAskBytes   = 4 << 20
	maxProblems   = 50
	maxHeader     = 12
	maxChartRows  = 50
	maxExcerpt    = 200
	maxQuote      = 60
	maxAskOptions = 4
)

var (
	askIDRe      = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	reservedIDRe = regexp.MustCompile(`^(?:[bfx][0-9]+|cm-.*)$`)
	languageRe   = regexp.MustCompile(`^language-[A-Za-z0-9_+#.-]+$`)
	refRe        = regexp.MustCompile(`^[A-Za-z0-9._/~^@{}-]+$`)
	linesRe      = regexp.MustCompile(`^([0-9]{1,7})(?:-([0-9]{1,7}))?$`)
	spanRe       = regexp.MustCompile(`^[0-9]{1,3}$`)
	urlRe        = regexp.MustCompile(`(?i)url\(\s*['"]?([^)'"]*)`)
	plainClasses = []string{"num", "muted", "good", "warn", "bad"}
)

func set(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

func tagTable() map[string]map[string]bool {
	common := []string{"id", "class"}
	with := func(extra ...string) map[string]bool {
		return set(append(append([]string{}, common...), extra...)...)
	}
	t := map[string]map[string]bool{}
	for _, name := range []string{
		"h1", "h2", "h3", "h4", "p", "ul", "dl", "dt", "dd", "li", "table", "thead", "tbody", "tfoot",
		"tr", "caption", "blockquote", "figcaption", "hr", "br", "b", "strong", "i", "em", "code",
		"kbd", "mark", "sub", "sup", "del", "ins", "span", "summary", "figure", "cm-remark",
	} {
		t[name] = with()
	}
	t["pre"] = with("title")
	t["details"] = with("open")
	t["ol"] = with("start")
	t["th"] = with("colspan", "rowspan")
	t["td"] = with("colspan", "rowspan")
	t["a"] = with("href", "title")
	t["img"] = with("src", "alt", "title")
	t["cm-ask"] = set("header", "multi", "text", "about")
	t["cm-option"] = set("label", "recommended")
	t["cm-chart"] = with("type", "title", "unit")
	t["cm-code"] = with("src", "lines", "ref", "title")
	t["cm-board"] = with("src", "width", "height", "alt", "title")
	return t
}

var (
	htmlTags   = tagTable()
	inlineTags = set("a", "b", "strong", "i", "em", "code", "kbd", "mark", "sub", "sup", "del", "ins", "span", "br", "img", "svg")
	textTags   = set("b", "strong", "i", "em", "code", "kbd", "mark", "sub", "sup", "del", "ins", "span", "br")
	svgTags    = set("svg", "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "tspan", "title", "desc", "defs", "marker", "lineargradient", "stop", "use")
	svgText    = set("text", "tspan", "title", "desc")
	svgAttrs   = set(
		"id", "class", "width", "height", "viewbox", "preserveaspectratio", "role", "aria-label", "aria-hidden",
		"d", "x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "dx", "dy", "fx", "fy", "points", "transform",
		"fill", "fill-opacity", "fill-rule", "clip-rule", "stroke", "stroke-width", "stroke-opacity", "stroke-linecap",
		"stroke-linejoin", "stroke-dasharray", "stroke-dashoffset", "stroke-miterlimit", "opacity", "font-size",
		"font-family", "font-weight", "font-style", "text-anchor", "dominant-baseline", "letter-spacing",
		"text-decoration", "marker-start", "marker-mid", "marker-end", "markerwidth", "markerheight", "refx", "refy",
		"orient", "markerunits", "offset", "stop-color", "stop-opacity", "gradientunits", "gradienttransform",
		"spreadmethod", "textlength", "lengthadjust", "vector-effect", "href",
	)
	svgDropped  = set("xmlns", "xmlns:xlink", "version", "baseprofile")
	refusedHint = map[string]string{
		"script": "agent script is not allowed", "style": "CSS is not allowed", "link": "external resources are not allowed",
		"iframe": "frames are not allowed", "object": "embedded objects are not allowed", "embed": "embedded objects are not allowed",
		"form": "forms are not allowed: questions are <cm-ask>", "input": "form controls are not allowed: questions are <cm-ask>",
		"button": "form controls are not allowed: questions are <cm-ask>", "select": "form controls are not allowed: questions are <cm-ask>",
		"textarea": "form controls are not allowed: questions are <cm-ask>", "option": "form controls are not allowed: options are <cm-option> inside <cm-ask>",
		"foreignobject": "foreignObject is not allowed in svg", "image": "<image> is not allowed in svg: use an <img> of a file in scope",
		"div": "wrap nothing: put the blocks directly in the file", "section": "wrap nothing: put the blocks directly in the file",
		"base": "external resources are not allowed", "audio": "media is not allowed", "video": "media is not allowed",
		"canvas": "canvas is not allowed", "math": "math is not allowed", "noscript": "noscript is not allowed", "template": "template is not allowed",
	}
)

func (p *askParser) bad(n *html.Node, format string, args ...any) {
	p.found++
	if len(p.problems) >= maxProblems {
		return
	}
	msg := fmt.Sprintf(format, args...)
	if n != nil {
		if line, ok := p.lines[n]; ok {
			msg = fmt.Sprintf("line %d: %s", line, msg)
		}
	}
	p.problems = append(p.problems, msg)
}

func (p *askParser) warn(format string, args ...any) {
	p.warnings = append(p.warnings, fmt.Sprintf(format, args...))
}

func attrKey(a html.Attribute) string {
	key := strings.ToLower(a.Key)
	if a.Namespace != "" {
		key = a.Namespace + ":" + key
	}
	return key
}

func (p *askParser) refused(n *html.Node, a html.Attribute) bool {
	key := attrKey(a)
	switch {
	case strings.HasPrefix(key, "on"):
		p.bad(n, "<%s>: the event handler attribute %q is not allowed", n.Data, a.Key)
	case key == "style":
		p.bad(n, "<%s>: the style attribute is not allowed", n.Data)
	case strings.HasPrefix(key, "data-"):
		p.bad(n, "<%s>: %q is not allowed: data-* attributes belong to Clubmate", n.Data, a.Key)
	default:
		return false
	}
	return true
}

func (p *askParser) registerID(n *html.Node, id string) {
	switch {
	case reservedIDRe.MatchString(id):
		p.bad(n, "<%s>: id %q is reserved for Clubmate (b‹n›, f‹n›, x‹n› and cm-…)", n.Data, id)
	case p.seen[id]:
		p.bad(n, "<%s>: id %q is used twice", n.Data, id)
	}
	p.seen[id] = true
}

func (p *askParser) classes(n *html.Node, v string) string {
	var kept []string
	for _, c := range strings.Fields(v) {
		switch {
		case slices.Contains(plainClasses, c):
		case n.Data == "code" && languageRe.MatchString(c):
		case n.Data == "pre" && c == "mermaid":
		default:
			p.bad(n, "<%s>: class %q is not allowed (allowed: num, muted, good, warn, bad, language-… on code, mermaid on pre)", n.Data, c)
			continue
		}
		kept = append(kept, c)
	}
	return strings.Join(kept, " ")
}

func (p *askParser) attrs(n *html.Node) []html.Attribute {
	allowed := htmlTags[n.Data]
	var kept []html.Attribute
	for _, a := range n.Attr {
		if p.refused(n, a) {
			continue
		}
		key := attrKey(a)
		switch {
		case !allowed[key]:
			p.bad(n, "<%s>: attribute %q is not allowed", n.Data, a.Key)
		case key == "class":
			if v := p.classes(n, a.Val); v != "" {
				kept = append(kept, html.Attribute{Key: "class", Val: v})
			}
		case key == "id":
			if n.Data != "cm-ask" {
				p.registerID(n, a.Val)
			}
			kept = append(kept, a)
		case (key == "colspan" || key == "rowspan") && !spanRe.MatchString(a.Val):
			p.bad(n, "<%s>: %s must be a number", n.Data, key)
		case key == "start" && !spanRe.MatchString(a.Val):
			p.bad(n, "<ol>: start must be a number")
		default:
			kept = append(kept, a)
		}
	}
	return kept
}

func (p *askParser) wrapper(n *html.Node) {
	for _, a := range n.Attr {
		p.refused(n, a)
	}
}

func openTag(n *html.Node, kept []html.Attribute, extra ...string) string {
	var b strings.Builder
	b.WriteString("<" + n.Data)
	for _, a := range kept {
		if a.Key == "id" || a.Key == "class" {
			b.WriteString(attr(a.Key, a.Val))
		}
	}
	for _, e := range extra {
		b.WriteString(e)
	}
	b.WriteString(">")
	return b.String()
}

func cleanURL(v string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(v))
}

func (p *askParser) link(n *html.Node, v string) (string, bool) {
	v = cleanURL(v)
	if v == "" {
		p.warn("<a>: the href is empty; the link is shown as text")
		return "", false
	}
	if strings.HasPrefix(v, "#") {
		return v, true
	}
	u, err := url.Parse(v)
	if err != nil {
		p.bad(n, "<a>: href %q is not a valid URL", v)
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	switch {
	case scheme == "http" || scheme == "https":
		if u.Host == "" {
			p.bad(n, "<a>: href %q has no host", v)
			return "", false
		}
		return v, true
	case scheme != "":
		p.bad(n, "<a>: the %s: URL %q is not allowed (use http, https or a file in scope)", scheme, truncate(v, 40))
		return "", false
	case u.Host != "":
		p.bad(n, "<a>: href %q must start with http: or https:", v)
		return "", false
	}
	href, ok := p.res.href(v)
	if !ok {
		p.warn("<a href=%q>: the file is not in the doc scope; the link is shown as text", truncate(v, 60))
	}
	return href, ok
}

func (p *askParser) image(n *html.Node, src string) (string, bool) {
	src = cleanURL(src)
	if src == "" {
		p.bad(n, "<img>: src is empty")
		return "", false
	}
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "" || u.Host != "" {
		p.bad(n, "<img>: %q is not allowed: use a file in the doc scope, never an external or data: image", truncate(src, 60))
		return "", false
	}
	uri, tooLarge := p.res.load(src)
	switch {
	case uri != "":
		return uri, true
	case tooLarge:
		p.bad(n, "<img>: %q is too large (limit %d MiB each, %d MiB in all)", truncate(src, 60), MaxImage>>20, MaxImages>>20)
	default:
		p.bad(n, "<img>: %q is not an image file in the doc scope", truncate(src, 60))
	}
	return "", false
}
