package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	cutNote      = "\n[The page goes on: only its beginning is here.]"
	largeNote    = "[The page is too long to read here.]"
	devicePhone  = "phone"
	routeSession = "agents.session"
	routeTask    = "backlog.task"
	methodRead   = "ui.read"
)

var (
	blanks      = regexp.MustCompile(`\s+`)
	errNoReader = errors.New("no person asks for the page")
	// wordProps are the props that a person reads on the page, in the order of reading; every other text is a name for the program.
	wordProps   = []string{"title", "number", "label", "text", "detail", "caption", "excerpt", "message", "note", "state", "place", "value", "html"}
	partProps   = []string{"items", "columns", "rows", "cells", "cards", "marks", "options", "segments"}
	pageScreens = map[string]sdui.Env{
		devicePhone: {Idiom: "phone", Width: "compact", Input: "touch"},
		"":          {Idiom: "desktop", Width: "regular", Input: "pointer"},
	}
)

// Page is what the speaking device shows: the plugin reads that page and never guesses it from another device.
type Page struct {
	Route  string      `json:"route"`
	Params sdui.Params `json:"params,omitempty"`
}

// readPage reads the page with the rights of the person who speaks, so it says no more than their own screen does.
func readPage(ctx context.Context, h host, workspace, device string, page Page) (string, error) {
	by, ok := pluginsdk.SubjectFrom(ctx)
	if !ok {
		return "", errNoReader
	}
	env, ok := pageScreens[device]
	if !ok {
		env = pageScreens[""]
	}
	var got contract.ReadResult
	ask := contract.ReadParams{Workspace: workspace, Env: env, Screens: []contract.ReadScreen{{Route: page.Route, Params: page.Params}}, By: &by}
	if err := h.Call(ctx, methodRead, ask, &got); err != nil {
		// A page of the whole app, such as a settings page, belongs to no workspace.
		ask.Workspace = ""
		if h.Call(ctx, methodRead, ask, &got) != nil {
			return "", err
		}
	}
	if len(got.Screens) == 0 || got.Screens[0].Gone {
		return "", nil
	}
	if got.Screens[0].Large {
		return largeNote, nil
	}
	return pageText(got.Screens[0].Reset, time.Now())
}

type pageNode struct {
	Type     string                     `json:"type"`
	Props    map[string]any             `json:"props"`
	Bind     map[string]json.RawMessage `json:"bind"`
	ShowIf   json.RawMessage            `json:"showIf"`
	Children []pageNode                 `json:"children"`
}

type pageWords struct {
	scope sdui.Scope
	lines []string
}

// pageText is the page as a person reads it aloud: its words from top to bottom, one line for each piece.
func pageText(raw json.RawMessage, now time.Time) (string, error) {
	var page struct {
		Tree  pageNode                 `json:"tree"`
		Meta  sdui.ScreenMeta          `json:"meta"`
		State map[string]sdui.StateDef `json:"state"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return "", err
	}
	w := pageWords{scope: sdui.Scope{State: map[string]any{}, Env: pageScreens[""], Now: now, Zone: time.Local, Field: func(string) any { return nil }}}
	for name, def := range page.State {
		w.scope.State[name] = def.Default
	}
	w.add(page.Meta.Title)
	w.node(page.Tree)
	return cutText(strings.Join(w.lines, "\n")), nil
}

func (w *pageWords) add(text string) {
	if text = strings.TrimSpace(text); text != "" && (len(w.lines) == 0 || w.lines[len(w.lines)-1] != text) {
		w.lines = append(w.lines, text)
	}
}

func (w *pageWords) node(n pageNode) {
	if len(n.ShowIf) > 0 && w.eval(n.ShowIf) != true {
		return
	}
	props := maps.Clone(n.Props)
	for name, ast := range n.Bind {
		if props == nil {
			props = map[string]any{}
		}
		props[name] = w.eval(ast)
	}
	switch n.Type {
	case "select":
		w.add(chosen(props))
		return
	case "button":
		// Its children are a form that opens on a press: nobody sees them now.
		w.part(props)
		return
	}
	w.part(props)
	for _, child := range n.Children {
		w.node(child)
	}
}

func (w *pageWords) eval(ast json.RawMessage) any {
	compiled, err := sdui.DecodeExpr(ast)
	if err != nil {
		return nil
	}
	return compiled.Eval(w.scope)
}

func (w *pageWords) part(props map[string]any) {
	var words []string
	for _, name := range wordProps {
		text, _ := props[name].(string)
		if name == "html" {
			text = htmlText(text)
		}
		if text != "" && !slices.Contains(words, text) {
			words = append(words, text)
		}
	}
	w.add(strings.Join(words, " · "))
	for _, name := range partProps {
		parts, _ := props[name].([]any)
		for _, part := range parts {
			switch part := part.(type) {
			case string:
				w.add(part)
			case map[string]any:
				w.part(part)
			}
		}
	}
}

func chosen(props map[string]any) string {
	options, _ := props["options"].([]any)
	value, _ := props["value"].(string)
	for _, option := range options {
		o, _ := option.(map[string]any)
		own, _ := o["value"].(string)
		if label, _ := o["label"].(string); own == value {
			return label
		}
	}
	return ""
}

func htmlText(raw string) string {
	var b strings.Builder
	hidden := ""
	for z := html.NewTokenizer(strings.NewReader(raw)); ; {
		switch z.Next() {
		case html.ErrorToken:
			var lines []string
			for line := range strings.SplitSeq(b.String(), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					lines = append(lines, line)
				}
			}
			return strings.Join(lines, "\n")
		case html.TextToken:
			if hidden == "" {
				b.WriteString(blanks.ReplaceAllString(string(z.Text()), " "))
			}
		case html.StartTagToken:
			if name, _ := z.TagName(); hidden == "" && slices.Contains([]string{"script", "style", "svg"}, string(name)) {
				hidden = string(name)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == hidden {
				hidden = ""
			}
			if slices.Contains([]string{"p", "li", "tr", "pre", "h1", "h2", "h3", "h4", "h5", "h6", "div"}, string(name)) && !strings.HasSuffix(b.String(), "\n") {
				b.WriteString("\n")
			}
		}
	}
}

func cutText(text string) string {
	if len(text) <= maxViewBytes {
		return text
	}
	at := maxViewBytes - len(cutNote)
	for at > 0 && !utf8.RuneStart(text[at]) {
		at--
	}
	return text[:at] + cutNote
}
