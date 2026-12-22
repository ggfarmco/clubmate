package testutil

import (
	"slices"

	"clubmate/pkg/sdui"
)

var controlTypes = []string{"button", "radio", "select", "textField", "toggle"}

func ControlActions(tree sdui.Node) []string {
	var out []string
	var walk func(sdui.Node)
	walk = func(n sdui.Node) {
		if slices.Contains(controlTypes, n.Type) {
			action, _ := n.Props["action"].(string)
			if action == "" {
				action = n.ID
			}
			out = append(out, n.Type+" "+n.ID+" "+action)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(tree)
	slices.Sort(out)
	return out
}

func Texts(tree sdui.Node) []string {
	var out []string
	if text, ok := tree.Props["text"].(string); ok && tree.Type == "text" {
		out = append(out, text)
	}
	for _, child := range tree.Children {
		out = append(out, Texts(child)...)
	}
	return out
}
