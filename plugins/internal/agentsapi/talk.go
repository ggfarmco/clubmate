package agentsapi

import (
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	// CheckTitle stands over what an agent leaves for the person to check. Factory finds the list by it.
	CheckTitle = "For you to check"

	AskKey = "shift+q"

	askWord  = "Ask"
	elseWord = "Ask someone else"

	talkLines = 8
	talkRunes = 600
	talkGap   = 12
	lineGap   = 4
)

type TalkLook struct {
	Narrow bool
	Whole  bool
	At     func(time.Time) string
	All    func(i int) sdui.Node
	Ask    func(post string) AskLook
}

type AskButton struct {
	ID     string
	Action string
}

type AskLook struct {
	Again AskButton
	Other AskButton
	Key   func(sdui.Node, string) sdui.Node
}

func (look AskLook) Buttons(again string) []sdui.Node {
	button := func(b AskButton, label, variant string) sdui.Node {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(b.ID, label, ""), b.Action), variant)
	}
	if again == "" {
		return []sdui.Node{look.Key(button(look.Other, askWord+"…", sdui.VariantSecondary), AskKey)}
	}
	return []sdui.Node{
		look.Key(button(look.Again, "Ask again", sdui.VariantSecondary), AskKey),
		button(look.Other, elseWord+"…", sdui.VariantGhost),
	}
}

func (q DecisionAsk) Rows(id, action string) []sdui.Node {
	rows := []sdui.Node{sdui.StrongText(askWord), sdui.MutedText(q.Line)}
	if len(q.Pick) > 0 {
		list := RunChoice(id, q.Pick)
		if action != "" {
			list = sdui.WithAction(list, action)
		}
		rows = append(rows, list)
	}
	return rows
}

func AskTitle(again string) sdui.Node {
	if again == "" {
		return sdui.StrongText(askWord)
	}
	return sdui.StrongText(elseWord)
}

func TalkBlock(talk []DecisionTalk, look TalkLook) sdui.Node {
	rows := make([]sdui.Node, 0, len(talk))
	for i, t := range talk {
		rows = append(rows, look.row(i, t))
	}
	return sdui.WithGap(sdui.VStack(sdui.Divider(), sdui.WithGap(sdui.VStack(rows...), talkGap)), talkGap)
}

func (look TalkLook) row(i int, t DecisionTalk) sdui.Node {
	text, cut := t.Text, false
	if !look.Whole {
		text, cut = talkPart(t.Text)
	}
	body := []sdui.Node{sdui.Markdown(text)}
	if !look.Narrow {
		body[0] = sdui.Markdown("**" + t.By + "** " + text)
	}
	if cut {
		body = append(body, sdui.HStack(look.All(i)))
	}
	if t.Line != "" {
		line := sdui.MutedText(t.Line)
		if t.Tone != "" {
			line = sdui.WithTone(sdui.Text(t.Line), t.Tone)
		}
		body = append(body, line)
	}
	if t.Ask {
		body = append(body, sdui.WithGap(sdui.HStack(look.Ask(t.Post).Buttons(t.Again)...), 8))
	}
	at := sdui.MutedText(look.At(t.At))
	if look.Narrow {
		head := sdui.HStack(sdui.StrongText(t.By), sdui.Spacer(), at)
		return sdui.WithGap(sdui.VStack(slices.Insert(body, 0, head)...), lineGap)
	}
	icon := "text.bubble"
	if t.Back {
		icon = "arrow.uturn.backward"
	}
	mark := sdui.WithGap(sdui.HStack(sdui.VStack(at), sdui.WithTone(sdui.Icon(icon), "neutral")), talkGap)
	return sdui.WithLabelled(sdui.WithGap(sdui.HStack(mark, sdui.WithGap(sdui.VStack(body...), lineGap)), talkGap))
}

func talkPart(text string) (string, bool) {
	lines := strings.SplitN(text, "\n", talkLines+1)
	part := strings.Join(lines[:min(len(lines), talkLines)], "\n")
	if clipped := []rune(part); len(clipped) > talkRunes {
		part = string(clipped[:talkRunes])
	}
	if part == text {
		return text, false
	}
	return strings.TrimRight(part, " \n") + "…", true
}

func WithReply(reply, words string) string {
	if reply == "" || words == "" {
		return reply + words
	}
	return reply + sdui.RowSeparator + words
}
