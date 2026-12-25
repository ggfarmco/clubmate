package wikiapi

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	PluginID     = "wiki"
	PageLocal    = "page/"
	TopicPage    = "wiki.page"
	TopicChanged = "wiki.changed"
	TopicReady   = "wiki.ready"
)

type Page struct {
	Workspace string `json:"workspace"`
	Page      string `json:"page"`
	Title     string `json:"title"`
}

type Name struct {
	ID   string
	Path string
}

func Names(ids []string) []Name {
	paths := map[string]int{}
	for _, id := range ids {
		_, path, _ := strings.Cut(id, "/")
		paths[path]++
	}
	names := make([]Name, 0, len(ids))
	for _, id := range ids {
		n := Name{ID: id}
		if _, path, _ := strings.Cut(id, "/"); paths[path] == 1 && strings.Contains(path, "/") {
			n.Path = path
		}
		names = append(names, n)
	}
	return names
}

func (n Name) In(texts ...string) bool {
	return slices.ContainsFunc(texts, func(text string) bool {
		return names(text, n.ID, "") || names(text, n.Path, "/.")
	})
}

func names(text, page, not string) bool {
	for rest := text; page != ""; {
		i := strings.Index(rest, page)
		if i < 0 {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(text[:len(text)-len(rest)+i])
		after, _ := utf8.DecodeRuneInString(rest[i+len(page):])
		if !inName(before) && !inName(after) && !strings.ContainsRune(not, before) {
			return true
		}
		rest = rest[i+len(page):]
	}
	return false
}

func inName(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-')
}
