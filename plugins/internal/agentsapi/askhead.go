package agentsapi

import (
	"encoding/json"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	askDocBackKey = "cmd+["
	askDocOpenKey = "opt+q"

	askRejectOp   = "reject"
	askSkipRestOp = "skipRest"
	askRejectKey  = "opt+x"
)

type askHead struct {
	Title string `json:"title"`
	Badge struct {
		Text string `json:"text"`
		Tone string `json:"tone"`
	} `json:"badge"`
	Meta   string `json:"meta"`
	Reject *struct {
		Label string `json:"label"`
	} `json:"reject"`
	Menu []struct {
		Op    string `json:"op"`
		Label string `json:"label"`
	} `json:"menu"`
	Asides struct {
		Count int     `json:"count"`
		Label string  `json:"label"`
		Next  *string `json:"next"`
	} `json:"asides"`
}

// AskDocument gives all entry points the same edit and replay contract.
func AskDocument(n sdui.Node) sdui.Node {
	n.On = map[string]sdui.Action{
		sdui.OnChange: sdui.Event("ask"),
		sdui.OnSubmit: {Do: sdui.DoEvent, Action: "comment", Offline: sdui.OfflineQueue, Title: "Comment", Cant: "add this comment"},
		sdui.OnTap:    {Do: sdui.DoEvent, Action: "note", Offline: sdui.OfflineQueue, Title: "Note", Cant: "add this note"},
	}
	return n
}

func AskAction(op string) string {
	switch op {
	case "comment":
		return "comment"
	case "note", "docNote":
		return "note"
	default:
		return "ask"
	}
}

func AskDocHeader(id string, back sdui.HeaderBack, state []byte, which ...string) (sdui.Node, error) {
	var h askHead
	if err := json.Unmarshal(state, &h); err != nil {
		return sdui.Node{}, err
	}
	back.Shortcut, back.AltShortcut = askDocBackKey, askDocOpenKey
	props := sdui.HeaderProps{Back: &back, Meta: strings.Join(slices.DeleteFunc(append(which, h.Meta), func(s string) bool { return s == "" }), " · ")}
	if h.Badge.Text != "" {
		props.Badges = []sdui.HeaderBadge{{Text: h.Badge.Text, Tone: h.Badge.Tone, Outline: true}}
	}
	button := func(op, label, icon, action string) sdui.Node {
		return sdui.WithClientAction(sdui.WithVariant(sdui.Button(id+"/"+op, label, icon), sdui.VariantGhost), action)
	}
	var buttons []sdui.Node
	if h.Asides.Count > 0 && h.Asides.Next != nil {
		buttons = append(buttons, button("asides", h.Asides.Label, "bubble.left.and.bubble.right", sdui.ClientDocAside))
	}
	if h.Reject != nil {
		buttons = append(buttons, sdui.WithHint(button(askRejectOp, h.Reject.Label, "xmark.circle", sdui.ClientDocReject), askRejectKey))
	}
	for _, m := range h.Menu {
		if m.Op == askSkipRestOp {
			buttons = append(buttons, sdui.WithOverflow(button(m.Op, m.Label, "", sdui.ClientDocSkipRest)))
		}
	}
	return sdui.Header(h.Title, props, buttons...), nil
}
