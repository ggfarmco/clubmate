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
	chatHint     = "⌘B chat"
	reviewHint   = ",b files · " + chatHint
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
	Tab        int
	Review     bool
	Open       int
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
		e.X.renderMu.Lock()
		defer e.X.renderMu.Unlock()
		e.X.mu.Lock()
		e.X.pending = false
		st := e.X.status
		e.X.mu.Unlock()
		st.Review, st.Open = a.reviewStatus(e.ID, e.Root, st.Tab)
		if err := a.host.Render(context.Background(), h, e, statusSlot, statusView(st, a.host.Folders(e.ID))); err != nil {
			logError("render status", err)
		}
	})
}

func statusView(st status, repos []string) sdui.Node {
	if st.Statusline {
		return sdui.HStack(appItems(st)...)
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
	if st.Review {
		items = append(items, sendButton(st))
	}
	return sdui.HStack(items...)
}

func sendButton(st status) sdui.Node {
	b := sdui.WithShortcut(sdui.WithAction(sdui.Button(sendNode, "Send review", "bubble.left"), sendAction), sendShortcut)
	if st.Open == 0 {
		b = sdui.WithDisabled(b)
	}
	return b
}

func appItems(st status) []sdui.Node {
	var items []sdui.Node
	if st.Light {
		items = append(items, sdui.Badge("light", ""))
	}
	if st.OpenError != "" {
		items = append(items, sdui.Badge("open failed: "+st.OpenError, "danger"))
	}
	if st.Review {
		return append(items, sendButton(st), sdui.MutedText(reviewHint))
	}
	return append(items, sdui.MutedText(chatHint))
}

func modeName(mode string) string {
	if name, ok := modeNames[mode[0]]; ok {
		return name
	}
	return mode
}
