package testutil

import (
	"clubmate/pkg/sdui"
)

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
