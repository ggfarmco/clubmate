package docrender

import (
	"bytes"
	"strconv"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// Items draws the lines first to last of a document when they are items of one list. The whole document is read, so an item has the number, the
// level and the links that it has on the page; data-level counts the lists around it. It is false for a part of an item without the beginning, and for
// anything but a list.
func Items(src []byte, first, last int, opts Options) (string, bool) {
	root := parse(src, opts)
	in, out, ok := sourceLines(src).split(root, first, last)
	if !ok {
		return "", false
	}
	list := listOf(in)
	if list == nil || !begins(list, in) {
		return "", false
	}
	for _, n := range out {
		if within(list, n) {
			drop(list, n)
		}
	}
	if level := levelOf(list); level > 0 {
		list.SetAttributeString("data-level", []byte(strconv.Itoa(level)))
	}
	var page bytes.Buffer
	if err := markdown.Renderer().Render(&page, src, list); err != nil {
		return "", false
	}
	return page.String(), true
}

// split sorts the smallest blocks of a document: those on these lines, and the others. It is false when the lines cut a block, or hold none.
func (s source) split(root ast.Node, first, last int) (in, out []ast.Node, ok bool) {
	ok = true
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Type() != ast.TypeBlock {
			return ast.WalkContinue, nil
		}
		from, to, isLeaf := s.leaf(n)
		if !isLeaf {
			return ast.WalkContinue, nil
		}
		switch {
		case from >= first && to <= last:
			in = append(in, n)
		case to < first || from > last:
			out = append(out, n)
		default:
			ok = false
			return ast.WalkStop, nil
		}
		return ast.WalkSkipChildren, nil
	})
	return in, out, ok && len(in) > 0
}

// leaf gives the lines of a block that has no blocks in it.
func (s source) leaf(n ast.Node) (from, to int, ok bool) {
	if table, isTable := n.(*extast.Table); isTable {
		rows := s.parts(table)
		return rows[0].First, rows[len(rows)-1].Last, true
	}
	if lines := n.Lines(); lines != nil && lines.Len() > 0 {
		return s.line(lines.At(0).Start), s.line(lines.At(lines.Len() - 1).Start), true
	}
	if n.HasChildren() || n.Kind() == ast.KindDocument {
		return 0, 0, false
	}
	from = s.line(max(0, n.Pos()))
	return from, from, true
}

// listOf is the smallest list with all these blocks.
func listOf(in []ast.Node) *ast.List {
	for n := in[0].Parent(); n != nil; n = n.Parent() {
		if list, ok := n.(*ast.List); ok && within(list, in[len(in)-1]) {
			return list
		}
	}
	return nil
}

// levelOf counts the lists around a list.
func levelOf(list *ast.List) int {
	level := 0
	for n := list.Parent(); n != nil; n = n.Parent() {
		if n.Kind() == ast.KindList {
			level++
		}
	}
	return level
}

func within(list *ast.List, n ast.Node) bool {
	for ; n != nil; n = n.Parent() {
		if n == ast.Node(list) {
			return true
		}
	}
	return false
}

// begins says that each item with one of these blocks has its own beginning among them.
func begins(list *ast.List, in []ast.Node) bool {
	has := make(map[ast.Node]bool, len(in))
	for _, n := range in {
		for at := n; at != ast.Node(list); at = at.Parent() {
			// A block counts for the item that it begins, and so on up to the list.
			if has[at] = true; at.PreviousSibling() != nil {
				break
			}
		}
	}
	for _, n := range in {
		for at := n; at != ast.Node(list); at = at.Parent() {
			if at.Kind() == ast.KindListItem && at.HasChildren() && !has[at.FirstChild()] {
				return false
			}
		}
	}
	return true
}

// drop takes a block out of the list, with the items that are empty then. The items after it keep their numbers.
func drop(list *ast.List, n ast.Node) {
	for n != ast.Node(list) {
		parent := n.Parent()
		if parent == ast.Node(list) && list.IsOrdered() && n == list.FirstChild() {
			list.Start++
		}
		parent.RemoveChild(parent, n)
		if parent.HasChildren() {
			return
		}
		n = parent
	}
}
