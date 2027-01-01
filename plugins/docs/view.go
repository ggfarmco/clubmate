package main

import (
	"hash/crc32"
	"path/filepath"

	"clubmate/pkg/docext"
	"clubmate/pkg/sdui"
)

const goneText = "File no longer exists"

type docView struct {
	path   string
	name   string
	anchor string
	kind   string
	html   string
	gone   bool
	review *sdui.ReviewOf
	// asks offers to put a question about this document to a person.
	asks bool
	// guest hides the paths of the owner's computer.
	guest bool
}

func (v docView) tree() sdui.Node {
	copyPath := sdui.WithOverflow(sdui.WithCopy(sdui.Button("copyPath", "Copy path", "doc.on.doc"), v.path))
	copyPath.When = &sdui.When{Input: "touch"}
	header, hint := sdui.Header(v.name, sdui.HeaderProps{}, copyPath), v.path
	if v.guest {
		header, hint = sdui.Header(v.name, sdui.HeaderProps{}), ""
	}
	if v.gone {
		return sdui.VStack(header, sdui.EmptyState(goneText, sdui.EmptyProps{Icon: "doc.questionmark", Hint: hint}))
	}
	rev := int(crc32.ChecksumIEEE([]byte(v.html)) & 0x7fffffff)
	doc := sdui.Document("doc", sdui.DocumentProps{HTML: v.html, Path: v.path, Rev: rev, Size: sdui.SizeFill, Anchor: v.anchor, Kind: v.kind, Column: columnOf(v.kind), Review: v.review})
	if v.asks {
		doc = sdui.WithAskPerson(doc, "", v.path)
	}
	doc.On = map[string]sdui.Action{sdui.OnSelect: sdui.Event(actionOpenDoc), sdui.OnMenu: sdui.Event(actionOpenFile)}
	return sdui.VStack(header, doc)
}

// columnOf is the text column of a document: an artifact lays itself out.
func columnOf(kind string) int {
	if kind == sdui.DocumentArtifact {
		return 0
	}
	return sdui.PageColumn
}

func recentView(docs []listItem) sdui.Node {
	if len(docs) == 0 {
		return sdui.Empty("No docs yet")
	}
	items := make([]sdui.Item, 0, len(docs))
	for _, doc := range docs {
		icon := "doc.text"
		if docext.IsArtifact(doc.Path) {
			icon = "play.rectangle"
		}
		items = append(items, sdui.Item{ID: doc.Path, Label: filepath.Base(doc.Path), Detail: folderOf(doc.Rel), Icon: icon, Truncate: "tail"})
	}
	list := sdui.List("docs", items, "").WithFilter("Filter docs", 10)
	list.On = map[string]sdui.Action{sdui.OnSelect: sdui.Push(routeDoc, map[string]any{"path": sdui.X("item.id")}, sdui.X("item.label"))}
	return sdui.Scroll(list)
}
