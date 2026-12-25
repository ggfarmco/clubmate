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

func (c Card) leadText() string {
	first, _, _ := strings.Cut(c.described(), "\n\n")
	lead := excerptLines(plain(first))
	if strings.EqualFold(lead, strings.TrimSpace(c.Title)) {
		return ""
	}
	return lead
}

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

func (a *app) aboutNode(ws, id string, parent, c Card, isPart bool) (sdui.Node, bool) {
	nodes := []sdui.Node{sdui.StrongText(headAbout)}
	if row, ok := descriptionRow(c); ok {
		nodes = append(nodes, pageRows(id+"/about", row))
	}
	if isPart {
		nodes = append(nodes, a.partFacts(ws, parent, c)...)
	}
	return section(nodes...), len(nodes) > 1
}

func pageRows(id string, items ...sdui.Item) sdui.Node {
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id, items, ""), actionOpen))
}

func (a *app) cardTextView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	var body []sdui.Node
	if text := c.described(); text != "" {
		body = append(body, a.prose(ws, c, text))
	}
	if c.AcceptWhen != "" {
		body = append(body, section(sdui.StrongText(headAccept), a.prose(ws, c, c.AcceptWhen)))
	}
	if len(body) == 0 {
		body = append(body, sdui.MutedText(textNoContent))
	}
	return cardSubpage{id: id, title: nameText, card: c, mac: mac, actions: subpageLeave("", mac), body: body}.node()
}

func (a *app) cardTextAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	return a.subpageAct(ctx, ev, id, mac)
}
