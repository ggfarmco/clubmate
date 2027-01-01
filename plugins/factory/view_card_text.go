package main

import (
	"context"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	kindText = "text"
	nameText = "Description"

	headAccept    = "Accept when"
	headAbout     = "About this card"
	repeatedTitle = 80
	leadLines     = 3
)

func textPage(card string) string { return kindText + ":" + card }

func (c Card) described() string {
	text := strings.TrimSpace(c.Text)
	if text == strings.TrimSpace(c.Title) && len([]rune(text)) <= repeatedTitle {
		return ""
	}
	return text
}

func (c Card) leadText() string { return leadOf(c.described(), strings.TrimSpace(c.Title)) }

func descriptionRow(c Card) (sdui.Item, bool) {
	var holds []string
	if c.described() != "" {
		holds = append(holds, "Text")
	}
	if c.AcceptWhen != "" {
		holds = append(holds, headAccept)
	}
	return sdui.Item{ID: textPage(c.ID), Label: nameText, Caption: joinRow(holds...), Icon: "text.alignleft"}, len(holds) > 0
}

// leadRow is the description at the top of the card on a touch client: the start of the text, and a tap opens all of it. A text with no start to show keeps the name of the page.
func leadRow(id string, c Card) []sdui.Node {
	row, ok := descriptionRow(c)
	if !ok {
		return nil
	}
	if row.Preview = c.leadText(); c.described() == "" {
		row.Label, row.Caption = headAccept, ""
	}
	return []sdui.Node{pageRows(id+"/lead", opensPage(row))}
}

// opensPage gives a row of a touch client the arrow of a row that opens a page.
func opensPage(row sdui.Item) sdui.Item {
	row.Activity = pageActivity(row.ID)
	return row
}

func pageRows(id string, items ...sdui.Item) sdui.Node {
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id, items, ""), actionOpen))
}

// textNodes are the text of the card and its Accept when, on their own page and in Details.
func (a *app) textNodes(ws string, c Card) []sdui.Node {
	var out []sdui.Node
	if text := c.described(); text != "" {
		out = append(out, a.prose(ws, c, text))
	}
	if c.AcceptWhen != "" {
		out = append(out, section(sdui.StrongText(headAccept), a.prose(ws, c, c.AcceptWhen)))
	}
	return out
}

func (a *app) cardTextView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	body := a.textNodes(ws, c)
	if len(body) == 0 {
		body = append(body, sdui.MutedText(textNoContent))
	}
	return cardSubpage{id: id, title: nameText, card: c, mac: mac, actions: subpageLeave("", mac), body: body}.node()
}

func (a *app) cardTextAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	return a.subpageAct(ctx, ev, id, mac)
}
