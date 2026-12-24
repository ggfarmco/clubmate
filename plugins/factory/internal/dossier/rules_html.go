package dossier

import (
	"bytes"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssURL     = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)"'\s]*))\s*\)`)

	imageExts = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".avif", ".bmp", ".ico", ".heic", ".tif", ".tiff"}
)

func localImages(src []byte) []string {
	var out []string
	add := func(refs ...string) {
		for _, ref := range refs {
			if path := localPath(ref); path != "" && !slices.Contains(out, path) {
				out = append(out, path)
			}
		}
	}
	inStyle := false
	for z := html.NewTokenizer(bytes.NewReader(src)); ; {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.TextToken:
			if inStyle {
				add(cssImages(string(z.Text()))...)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := z.Token()
			inStyle = tag.Data == "style"
			for _, at := range tag.Attr {
				switch {
				case at.Key == "style":
					add(cssImages(at.Val)...)
				case at.Key == "srcset":
					add(srcset(at.Val)...)
				case at.Key == "src" && (tag.Data == "img" || tag.Data == "input"), at.Key == "poster", at.Key == "href" && tag.Data == "image", at.Key == "xlink:href" && tag.Data == "image":
					add(at.Val)
				}
			}
		case html.EndTagToken:
			inStyle = false
		}
	}
}

func cssImages(css string) []string {
	var out []string
	for _, m := range cssURL.FindAllStringSubmatch(cssComment.ReplaceAllString(css, ""), -1) {
		out = append(out, m[1]+m[2]+m[3])
	}
	return out
}

func srcset(list string) []string {
	var out []string
	for {
		list = strings.TrimLeft(list, ", \t\r\n\f")
		if list == "" {
			return out
		}
		ref, rest := list, ""
		if end := strings.IndexAny(list, " \t\r\n\f"); end >= 0 {
			ref, rest = list[:end], list[end:]
		}
		if cut := strings.TrimRight(ref, ","); cut != ref {
			ref = cut
		} else {
			_, rest, _ = strings.Cut(rest, ",")
		}
		out, list = append(out, ref), rest
	}
}

func localPath(ref string) string {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil || u.Path == "" || u.Scheme != "file" && (u.Scheme != "" || u.Host != "") {
		return ""
	}
	if !slices.Contains(imageExts, strings.ToLower(filepath.Ext(u.Path))) {
		return ""
	}
	return u.Path
}
