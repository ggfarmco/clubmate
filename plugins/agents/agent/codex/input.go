package codex

import (
	"path"
	"slices"
	"strings"

	"clubmate/plugins/agents/harness"
)

const compactCommand = "/compact"

// inputOf turns the blocks of a prompt into the input of a turn.
func inputOf(blocks []harness.ContentBlock) []userInput {
	out := make([]userInput, 0, len(blocks))
	for _, b := range blocks {
		switch b.Type {
		case "text":
			out = append(out, textInput(b.Text))
		case "image":
			url := b.URI
			if !strings.HasPrefix(url, "http:") && !strings.HasPrefix(url, "https:") && !strings.HasPrefix(url, "data:") {
				url = "data:" + b.MimeType + ";base64," + b.Data
			}
			out = append(out, userInput{Type: "image", URL: url})
		case "resource_link":
			out = append(out, textInput(linkText(b.Name, b.URI)))
		case "resource":
			if b.Resource != nil {
				out = append(out, textInput(linkText("", b.Resource.URI)+"\n<context ref=\""+b.Resource.URI+"\">\n"+b.Resource.Text+"\n</context>"))
			}
		}
	}
	return out
}

func textInput(text string) userInput { return userInput{Type: "text", Text: text} }

func linkText(name, uri string) string {
	if name == "" {
		file, ok := strings.CutPrefix(uri, "file://")
		if !ok {
			return uri
		}
		name = path.Base(file)
	}
	return "[@" + name + "](" + uri + ")"
}

// asksCompaction finds the command in a block of its own: Clubmate can put more blocks around the words of the user.
func asksCompaction(blocks []harness.ContentBlock) bool {
	return slices.ContainsFunc(blocks, func(b harness.ContentBlock) bool {
		return b.Type == "text" && strings.TrimSpace(b.Text) == compactCommand
	})
}
