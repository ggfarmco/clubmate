package docrender

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

func (p *askParser) code(n *html.Node) string {
	kept := p.attrs(n)
	for _, c := range children(n) {
		if !(c.Type == html.TextNode && blank(c.Data)) {
			p.bad(n, "<cm-code> has no content: write <cm-code src=… lines=…></cm-code>")
			break
		}
	}
	var src, lines, ref, title, id string
	for _, a := range kept {
		switch a.Key {
		case "src":
			src = trimSpace(a.Val)
		case "lines":
			lines = trimSpace(a.Val)
		case "ref":
			ref = trimSpace(a.Val)
		case "title":
			title = trimSpace(collapse(a.Val))
		case "id":
			id = attr("id", a.Val)
		}
	}
	if ref == "" {
		ref = "HEAD"
	}
	from, to, ok := p.checkCode(n, src, lines, ref)
	if !ok {
		return ""
	}
	p.excerpts++
	p.content = true
	xid := fmt.Sprintf("x%d", p.excerpts)
	if title == "" {
		title = src + ":" + strconv.Itoa(from)
	}
	bid := p.block("excerpt", "", title)
	ex := AskExcerpt{ID: xid, Title: title, Block: bid, Path: src, Ref: ref, From: from, To: to}
	head := "<figure" + id + ` class="cm-excerpt"` + attr("data-b", bid) + attr("data-x", xid)
	var got Excerpt
	var err error
	if p.opts.Excerpt != nil {
		got, err = p.opts.Excerpt(src, ref, from, to)
	} else {
		err = fmt.Errorf("the file cannot be read here")
	}
	if err == nil && len(got.Lines) == 0 {
		err = fmt.Errorf("no lines in this range")
	}
	if err != nil {
		reason := strings.TrimSpace(strings.SplitN(err.Error(), "\n", 2)[0])
		if reason == "" {
			reason = "The file could not be read."
		}
		reason = sentence(reason)
		ex.Missing = fmt.Sprintf("Couldn't read %s at %s.", span(src, from, to), ref)
		ex.Reason = reason
		p.doc.Excerpts = append(p.doc.Excerpts, ex)
		p.warn("<cm-code %s at %s> could not be read (%s); the doc shows a not-found frame", span(src, from, to), ref, reason)
		return head + attr("data-path", src) + attr("data-line", strconv.Itoa(from)) + attr("data-title", title) +
			attr("data-missing", ex.Missing) + attr("data-reason", reason) + "></figure>"
	}
	ex.Abs, ex.Commit, ex.Lines = got.Abs, got.Commit, got.Lines
	if got.Path != "" {
		ex.Path = got.Path
	}
	if got.From > 0 {
		ex.From = got.From
	}
	ex.To = ex.From + len(got.Lines) - 1
	p.doc.Excerpts = append(p.doc.Excerpts, ex)
	var b strings.Builder
	b.WriteString(head + attr("data-path", ex.Path))
	if ex.Abs != "" {
		b.WriteString(attr("data-abs", ex.Abs))
	}
	b.WriteString(attr("data-line", strconv.Itoa(ex.From)) + attr("data-title", title) + attr("data-range", rangeLabel(ex)))
	b.WriteString(`><pre class="chroma"><code>`)
	for i, l := range highlightLines(got.Lines, ex.Path) {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(`<span class="line"` + attr("data-n", strconv.Itoa(ex.From+i)) + ">" + l + "</span>")
	}
	b.WriteString("</code></pre></figure>")
	return b.String()
}

func (p *askParser) checkCode(n *html.Node, src, lines, ref string) (int, int, bool) {
	ok := true
	fail := func(format string, args ...any) {
		p.bad(n, "<cm-code>: "+format, args...)
		ok = false
	}
	switch {
	case src == "":
		fail("src is required: a path relative to the session's worktree")
	case path.IsAbs(src) || strings.HasPrefix(src, "~") || strings.Contains(src, "\\") || slicesHasDotDot(src):
		fail("src %q must be a path inside the worktree, without .. or a leading /", src)
	}
	if !refRe.MatchString(ref) || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") {
		fail("ref %q is not a git ref", ref)
	}
	m := linesRe.FindStringSubmatch(lines)
	if m == nil {
		fail(`lines is required, as "40-62" or "40"`)
		return 0, 0, false
	}
	from, _ := strconv.Atoi(m[1])
	to := from
	if m[2] != "" {
		to, _ = strconv.Atoi(m[2])
	}
	switch {
	case from < 1 || to < from:
		fail("lines %q is not a range from 1", lines)
	case to-from+1 > maxExcerpt:
		fail("lines %q is %d lines; the limit is %d", lines, to-from+1, maxExcerpt)
	}
	return from, to, ok
}

func slicesHasDotDot(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func span(file string, from, to int) string {
	if from == to {
		return fmt.Sprintf("%s:%d", file, from)
	}
	return fmt.Sprintf("%s:%d–%d", file, from, to)
}

func rangeLabel(e AskExcerpt) string {
	label := fmt.Sprintf("lines %d–%d", e.From, e.To)
	if e.From == e.To {
		label = fmt.Sprintf("line %d", e.From)
	}
	if e.Commit != "" {
		label += " · " + e.Commit[:min(7, len(e.Commit))]
	}
	return label
}

func sentence(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
