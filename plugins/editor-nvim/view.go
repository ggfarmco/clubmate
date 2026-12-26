package main

import (
	"context"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/tuihost"
)

const (
	renderDelay  = 30 * time.Millisecond
	reviewHint   = ",b files"
	sendAction   = "send"
	sendNode     = "status/send"
	sendShortcut = "cmd+return"
)

type status struct {
	Mode       string
	File       string
	LSP        []string
	Branch     string
	Light      bool
	Statusline bool
	OpenError  string
}

var modeNames = map[byte]string{
	'n':  "NORMAL",
	'i':  "INSERT",
	'v':  "VISUAL",
	'V':  "VISUAL",
	0x16: "VISUAL",
	'c':  "COMMAND",
	't':  "TERMINAL",
	'R':  "REPLACE",
}

func (a *app) scheduleStatus(h *pluginsdk.Host, e *editor) {
	e.X.mu.Lock()
	defer e.X.mu.Unlock()
	if e.X.pending {
		return
	}
	e.X.pending = true
	time.AfterFunc(renderDelay, func() {
		e.X.mu.Lock()
		e.X.pending = false
		e.X.mu.Unlock()
		if err := h.Invalidate(context.Background(), e.ID, routePane, nil); err != nil {
			logError("draw "+routePane, err)
		}
	})
}

func statusView(st status, review string, open int, repos []string) sdui.Node {
	if st.Statusline {
		return sdui.HStack(appItems(st, review, open)...)
	}
	var items []sdui.Node
	if st.File != "" {
		items = append(items, sdui.Node{Type: "text", Props: map[string]any{"text": tuihost.Relative(st.File, repos), "style": "mono"}})
	}
	if st.Mode != "" {
		items = append(items, sdui.Badge(modeName(st.Mode), ""))
	}
	if st.Light {
		items = append(items, sdui.Badge("light", ""))
	}
	if st.OpenError != "" {
		items = append(items, sdui.Badge("open failed: "+st.OpenError, "danger"))
	}
	if len(st.LSP) > 0 {
		items = append(items, sdui.MutedText(strings.Join(st.LSP, ", ")))
	}
	if st.Branch != "" {
		items = append(items, sdui.MutedText(st.Branch))
	}
	if review != "" {
		items = append(items, sendButton(review, open))
	}
	return sdui.HStack(items...)
}

func sendButton(review string, open int) sdui.Node {
	b := sdui.WithShortcut(sdui.WithAction(sdui.Button(sendNode+"/"+review, "Send review", "bubble.left"), sendAction), sendShortcut)
	if open == 0 {
		b = sdui.WithDisabled(b)
	}
	return b
}

func appItems(st status, review string, open int) []sdui.Node {
	var items []sdui.Node
	if st.Light {
		items = append(items, sdui.Badge("light", ""))
	}
	if st.OpenError != "" {
		items = append(items, sdui.Badge("open failed: "+st.OpenError, "danger"))
	}
	if review != "" {
		return append(items, sendButton(review, open), sdui.MutedText(reviewHint))
	}
	return items
}

func modeName(mode string) string {
	if name, ok := modeNames[mode[0]]; ok {
		return name
	}
	return mode
}
