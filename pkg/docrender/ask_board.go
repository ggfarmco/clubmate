package docrender

import (
	"cmp"
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

const (
	boardDefaultWidth = 1260
	boardMinWidth     = 320
	boardMaxWidth     = 4000
	boardMaxHeight    = 8000
	boardMaxFile      = 32 << 20
	maxBoards         = 6
)

func (p *askParser) boardFrame(n *html.Node, f *frame) bool {
	kept := p.attrs(n)
	p.frameIDs(n, f)
	var src, alt, title, width, height string
	for _, a := range kept {
		switch a.Key {
		case "src":
			src = a.Val
		case "alt":
			alt = a.Val
		case "title":
			title = a.Val
		case "width":
			width = a.Val
		case "height":
			height = a.Val
		}
	}
	w, okW := p.boardSize(n, "width", width, boardDefaultWidth, boardMinWidth, boardMaxWidth)
	h, okH := p.boardSize(n, "height", height, 0, 1, boardMaxHeight)
	abs, okF := p.boardFile(n, src)
	if !okW || !okH || !okF {
		return false
	}
	if p.opts.Board == nil {
		p.bad(n, "<cm-board>: no app is available here to draw a board: use an <img> of a screenshot")
		return false
	}
	if p.boards++; p.boards > maxBoards {
		p.bad(n, "<cm-board>: the doc has more than %d boards: keep the ones the answers depend on", maxBoards)
		return false
	}
	limit := int(min(MaxImage, MaxImages-p.res.images))
	if limit <= 0 {
		p.bad(n, "<cm-board>: the images of the doc are over the limit of %d MiB", MaxImages>>20)
		return false
	}
	board, err := p.opts.Board(abs, w, h, limit)
	if err != nil {
		p.bad(n, "<cm-board>: %q could not be drawn: %v", truncate(src, 60), err)
		return false
	}
	png := board.PNG
	if len(png) == 0 || len(png) > limit {
		p.bad(n, "<cm-board>: %q is too large as a picture (limit %d MiB each, %d MiB in all)", truncate(src, 60), MaxImage>>20, MaxImages>>20)
		return false
	}
	p.res.images += int64(len(png))
	if board.Broken > 0 {
		p.warn("<cm-board %q>: %d images did not load and are blank in the picture: the page reads only files in its own folder and below, so ../ and absolute paths draw blank: put the images next to the board or inline them", truncate(src, 60), board.Broken)
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	f.kind = "image"
	f.title = trimSpace(collapse(cmp.Or(title, alt)))
	f.body = "<img" + attr("src", uri) + attr("alt", cmp.Or(alt, title, filepath.Base(abs))) + ">"
	return true
}

func (p *askParser) boardSize(n *html.Node, name, value string, fallback, lo, hi int) (int, bool) {
	value = trimSpace(value)
	if value == "" {
		return fallback, true
	}
	v, err := strconv.Atoi(value)
	if err != nil || v < lo || v > hi {
		p.bad(n, "<cm-board>: %s=%q is not a whole number of %d to %d", name, truncate(value, 20), lo, hi)
		return 0, false
	}
	return v, true
}

func (p *askParser) boardFile(n *html.Node, src string) (string, bool) {
	src = cleanURL(src)
	if src == "" {
		p.bad(n, "<cm-board>: src is empty")
		return "", false
	}
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" {
		p.bad(n, "<cm-board>: %q is not allowed: use an .html file in the doc scope, never an external URL", truncate(src, 60))
		return "", false
	}
	abs, ok := p.res.local(u.Path)
	if !ok {
		p.bad(n, "<cm-board>: %q is not in the doc scope", truncate(src, 60))
		return "", false
	}
	if ext := strings.ToLower(filepath.Ext(abs)); ext != ".html" && ext != ".htm" {
		p.bad(n, "<cm-board>: %q is not an .html file", truncate(src, 60))
		return "", false
	}
	if strings.HasSuffix(strings.ToLower(abs), ".dc.html") {
		p.bad(n, "<cm-board>: %q is a raw Claude Design board: it loads its styles and icons from the canvas, so it draws as bare markup; build its page with `node scripts/design/boards-page/render.mjs <its folder>` and show that page", truncate(src, 60))
		return "", false
	}
	fi, err := os.Stat(abs)
	if err != nil || !fi.Mode().IsRegular() {
		p.bad(n, "<cm-board>: %q is not a file", truncate(src, 60))
		return "", false
	}
	if fi.Size() > boardMaxFile {
		p.bad(n, "<cm-board>: %q is %d MiB; the limit is %d MiB", truncate(src, 60), fi.Size()>>20, boardMaxFile>>20)
		return "", false
	}
	return abs, true
}
