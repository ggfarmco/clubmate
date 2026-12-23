package sdui

import "strconv"

const (
	InsetQuote = "quote"
	InsetIcon  = "icon"
	InsetRule  = "rule"

	StyleHeading   = "heading"
	StyleLead      = "lead"
	StyleSecondary = "secondary"
	StyleCaption   = "caption"

	shotBefore = "before"
	shotAfter  = "after"
)

type Shot struct {
	Label  string    `json:"label,omitempty"`
	Before *ImageRef `json:"before,omitempty"`
	After  ImageRef  `json:"after"`
}

func Shots(id, session string, shots []Shot) Node {
	items := make([]Item, 0, len(shots)+1)
	items = append(items, Item{ID: "title", Label: "Screenshots", Section: true})
	for i, s := range shots {
		label := s.Label
		if label == "" {
			label = "Screenshot " + strconv.Itoa(i+1)
		}
		pair := shotAfter
		if s.Before != nil {
			pair = shotBefore + " and " + shotAfter
		}
		items = append(items, Item{ID: strconv.Itoa(i + 1), Label: label, Detail: pair})
	}
	return withRows("shots", id, map[string]any{"session": session, "items": shots}, items)
}

func StyledText(text, style string) Node {
	return Node{Type: "text", Props: map[string]any{"text": text, "style": style}}
}

func WithWrap(stack Node) Node {
	return withProp(stack, "wrap", true)
}

func WithLabelled(stack Node) Node {
	return withProp(stack, "labelled", true)
}

func WithRowAction(id, action string, stack Node) Node {
	stack.ID = id
	return WithAction(stack, action)
}

func WithFold(transcript Node, action, shortcut string) Node {
	return withProp(withProp(transcript, "foldAction", action), "foldShortcut", shortcut)
}

func WithAnchorPinned(transcript Node) Node {
	return withProp(transcript, "anchorPinned", true)
}

func WithTop(transcript Node) Node {
	return withProp(transcript, "top", true)
}
