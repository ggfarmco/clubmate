package main

import (
	"context"
	"fmt"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const textNoContent = "Nothing to show here yet"

var cardKinds = []string{kindCard, kindTimeline, kindText, kindSteps}

func onCardKind(kind string) bool { return slices.Contains(cardKinds, kind) }

func subpageHome(id string) string {
	kind, ref := pageOf(id)
	base, _ := pageQuery(ref)
	switch {
	case kind == kindSpend:
		return kindJournal + ":" + base
	case kind != kindCard && onCardKind(kind):
		return cardPage(base)
	}
	return ""
}

type cardSubpage struct {
	id      string
	title   string
	card    Card
	mac     bool
	actions []pageAction
	buttons []sdui.Node
	beside  []sdui.Node
	body    []sdui.Node
	foot    []sdui.Node
}

func (p cardSubpage) node() sdui.Node {
	header := sdui.Header(p.title, sdui.HeaderProps{Number: "#" + cardNo(p.card), Meta: p.card.Title, Large: true}, p.buttons...)
	if !p.mac {
		nodes := []sdui.Node{header, sdui.Scroll(sdui.WithInset(sdui.WithGap(sdui.VStack(p.body...), sectionGap), sdui.InsetPage))}
		if len(p.foot) > 0 {
			nodes = append(nodes, sdui.VStack(append([]sdui.Node{sdui.Divider()}, p.foot...)...))
		}
		return pageKeys(p.id, p.actions, sdui.VStack(nodes...))
	}
	header = sdui.WithInline(sdui.Header(p.title, sdui.HeaderProps{Large: true}, append(p.buttons, p.beside...)...))
	title := sdui.WithLines(sdui.TitleText(cardTitle(p.card)), headingLines)
	reading := sdui.WithInset(sdui.WithGap(sdui.VStack(append([]sdui.Node{title}, p.body...)...), sectionGap), sdui.InsetReading)
	main := []sdui.Node{sdui.Scroll(sdui.WithInset(sdui.VStack(reading), sdui.InsetPage))}
	if len(p.foot) > 0 {
		main = append(main, sdui.WithInset(sdui.VStack(p.foot...), sdui.InsetReading))
	}
	return pageKeys(p.id, p.actions, sdui.VStack(header, sdui.VStack(main...)))
}

func (a *app) subpageAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	if ev.Action != actionKey {
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	combo, err := stringValue(ev.Value)
	if err == nil && combo == "cmd+n" {
		return a.show(ctx, ev.WorkspaceID, pageIdea, mac)
	}
	if err != nil || !mac || combo != sdui.KeyEsc && combo != keyBack {
		return nil, err
	}
	return a.goBack(ctx, ev.WorkspaceID, id)
}
