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
	anchor string
	kind   string
	html   string
	gone   bool
	from   string
	grants map[string]string
}

func (v docView) tree() sdui.Node {
	var props sdui.HeaderProps
	if v.from != "" {
		props.Meta = "From " + v.from
	}
	copyPath := sdui.WithOverflow(sdui.WithCopy(sdui.Button("copyPath", "Copy path", "doc.on.doc"), v.path))
	copyPath.When = &sdui.When{Input: "touch"}
	header := sdui.Header(filepath.Base(v.path), props, copyPath)
	if v.gone {
		return sdui.VStack(header, sdui.EmptyState(goneText, sdui.EmptyProps{Icon: "doc.questionmark", Hint: v.path}))
	}
	rev := int(crc32.ChecksumIEEE([]byte(v.html)) & 0x7fffffff)
	doc := sdui.Document("doc", sdui.DocumentProps{HTML: v.html, Path: v.path, Rev: rev, Size: sdui.SizeFill, Anchor: v.anchor, Kind: v.kind, Offline: v.from != ""})
	if len(v.grants) != 0 {
		doc.Props["grants"] = v.grants
	}
	doc.On = map[string]sdui.Action{sdui.OnSelect: sdui.Event(actionOpenDoc), sdui.OnMenu: sdui.Event(actionOpenFile)}
	return sdui.VStack(header, doc)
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
