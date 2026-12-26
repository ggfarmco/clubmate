package sdui

import (
	"maps"
	"slices"
)

const NewerProp = "newer"

var typesAfterStore = []string{"route", "timebar", "cardpaths", "parts", "shots", "decision", "timedays", "ask"}

type NewerNode struct {
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []Node         `json:"children,omitempty"`
}

func AfterStore(typ string) bool {
	return slices.Contains(typesAfterStore, typ)
}

func (n Node) ForSlot() Node {
	if !n.hasOlderForm() {
		return n
	}
	return n.older()
}

func (n Node) swapped() bool {
	return AfterStore(n.Type) && n.Fallback != nil && n.When == nil && len(n.On) == 0 && len(n.Bind) == 0 && n.ShowIf == "" && n.Right == ""
}

func (n Node) hasOlderForm() bool {
	return n.swapped() || slices.ContainsFunc(n.Children, Node.hasOlderForm)
}

func (n Node) older() Node {
	if len(n.Children) > 0 {
		n.Children = slices.Clone(n.Children)
		for i, c := range n.Children {
			n.Children[i] = c.older()
		}
	}
	if !n.swapped() {
		return n
	}
	out := n.Fallback.older()
	out.ID = n.ID
	out.Props = maps.Clone(out.Props)
	if out.Props == nil {
		out.Props = map[string]any{}
	}
	out.Props[NewerProp] = NewerNode{Type: n.Type, Props: n.Props, Children: n.Children}
	return out
}
