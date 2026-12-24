package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

const (
	actTalkWay    = "talkWay"
	actTalkSteps  = "talkSteps"
	actTalkStep   = "talkStep"
	actTalkSend   = "talkSend"
	actTalkReview = "talkReview"
	actTalkWhole  = "talkWhole"
	actTalkCard   = "talkCard"
	actTalkKey    = "talkKey"

	talkNoteLead = "Note for %s"
	talkEndHelp  = "The card keeps waiting for your decision."
	talkReview   = "Review new note"
	talkSendKey  = "cmd+return"
	talkKeysNode = "/keys"
	talkNarrow   = 140
	talkWide     = 300
	talkListLong = 6
	talkNoteTall = 0.3
	talkListTall = 0.25
)

type talkDock struct {
	Rev    int
	Open   bool
	Level  int
	Picked string
	Whole  bool
	Draft  string
	Again  bool
}

type talkScreen struct {
	Talk   agentsapi.CardDiscussion
	Dock   talkDock
	Need   needEntry
	Agent  string
	Held   bool
	Narrow bool
	Now    time.Time
}

func (d talkDock) opened(c agentsapi.CardDiscussion) talkDock {
	d.Open, d.Rev, d.Draft, d.Level, d.Again = true, c.Rev, c.Note, agentsapi.ReturnLevel(c.Places, c.Earlier, d.picked(c)), false
	return d
}

func (d talkDock) returns(sid string, c agentsapi.CardDiscussion) agentsapi.ReturnList {
	return agentsapi.ReturnList{ID: talkNode(sid) + "/steps", Places: c.Places, Earlier: c.Earlier, Level: d.Level, Picked: d.picked(c), Action: actTalkStep}
}

func (d talkDock) picked(c agentsapi.CardDiscussion) string {
	if d.Picked != "" || c.Next == agentsapi.TalkApprove {
		return d.Picked
	}
	return c.Next
}

func talkNode(sid string) string { return sid + "/" + discussNode }

func talkPlace(c agentsapi.CardDiscussion, step string) (agentsapi.DecisionStep, bool) {
	places := slices.Concat(c.Places, c.Earlier)
	i := slices.IndexFunc(places, func(s agentsapi.DecisionStep) bool { return s.ID == step })
	if i < 0 {
		return agentsapi.DecisionStep{}, false
	}
	return places[i], true
}

func (t talkScreen) node(sid string) sdui.Node {
	c, id := t.Talk, talkNode(sid)
	switch {
	case c.Over != "":
		return discussBox(sid, t.over(id))
	case t.Held:
		return discussBox(sid, sdui.WithGap(sdui.HStack(t.title(), sdui.MutedText(discussHeld)), discussGap))
	case c.Rev == 0:
		return discussBox(sid, t.waits(id))
	case t.Dock.Open:
		return t.steps(sid)
	}
	return discussBox(sid, t.note(id)...)
}

func (t talkScreen) title() sdui.Node {
	if t.Talk.Rev == 0 {
		return sdui.StrongText(cardName(t.Talk.Card) + " " + discussTitle)
	}
	return sdui.StrongText(fmt.Sprintf(talkNoteLead, cardName(t.Talk.Card)))
}

func (t talkScreen) over(id string) sdui.Node {
	line, sub := t.Talk.Over, ""
	if e := t.Need; line == cardTalkOver && e.FactoryRequest == t.Talk.Request && !e.Held {
		line += " · " + cardName(t.Talk.Card) + " still needs your decision"
		if e.Deadline != nil {
			sub = e.DeadlineBy + " decides at " + e.Deadline.In(t.Now.Location()).Format("15:04") + "."
		}
	}
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/card", "Open card", ""), actTalkCard), sdui.VariantGhost)
	return sdui.HStack(twoLines(line, sub), sdui.Spacer(), open)
}

func (t talkScreen) waits(id string) sdui.Node {
	return sdui.HStack(append([]sdui.Node{twoLines(t.Talk.Wait, t.Talk.After), sdui.Spacer()}, t.end(id)...)...)
}

func twoLines(line, sub string) sdui.Node {
	if sub == "" {
		return sdui.Text(line)
	}
	return sdui.WithGap(sdui.VStack(sdui.Text(line), sdui.MutedText(sub)), 4)
}

func (t talkScreen) end(id string) []sdui.Node {
	i := slices.IndexFunc(t.Talk.Ways, func(w backlogapi.Way) bool { return w.ID == agentsapi.WayEndTalk })
	if i < 0 {
		return nil
	}
	b := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/end", t.Talk.Ways[i].Label, ""), actTalkWay+"."+agentsapi.WayEndTalk), sdui.VariantGhost)
	return []sdui.Node{sdui.WithHelp(sdui.WithShortcut(b, "opt+3"), talkEndHelp)}
}

func (t talkScreen) note(id string) []sdui.Node {
	c, long := t.Talk, longNote(t.Talk.Note, t.Narrow)
	head := []sdui.Node{t.title(), sdui.MutedText(agentsapi.NoteIncluded)}
	text := sdui.Text(c.Note)
	if long {
		word := "Show less"
		if !t.Dock.Whole {
			word, text = "Show all", sdui.WithTruncate(sdui.WithLines(text, agentsapi.NoteLines), "tail")
		} else {
			text = sdui.WithTallest(sdui.FitScroll(text), talkNoteTall)
		}
		head = []sdui.Node{head[0], sdui.Spacer(), sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/whole", word, ""), actTalkWhole), sdui.VariantGhost)}
	}
	rows := []sdui.Node{sdui.WithGap(sdui.HStack(head...), discussGap), text}
	if s, ok := talkPlace(c, t.Dock.picked(c)); ok {
		rows = append(rows, t.step(id, s))
	}
	for _, l := range c.Lines {
		rows = append(rows, talkLine(l))
	}
	return append(rows, t.buttons(id))
}

func (t talkScreen) step(id string, s agentsapi.DecisionStep) sdui.Node {
	line := "**" + s.Label() + "**"
	if s.Route != "" {
		line += " · " + s.Route
	}
	words := []sdui.Node{sdui.Markdown(line)}
	if s.Rounds != "" {
		words = append(words, sdui.WithTone(sdui.Text(s.Rounds), toneWarning))
	}
	row := []sdui.Node{sdui.WithGap(sdui.VStack(words...), 4)}
	if len(t.Talk.Places)+len(t.Talk.Earlier) > 1 {
		change := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/change", "Change step", ""), actTalkSteps), sdui.VariantGhost)
		row = append(row, sdui.Spacer(), sdui.WithShortcut(change, "opt+4"))
	}
	return sdui.HStack(row...)
}

func talkLine(l agentsapi.DecisionLine) sdui.Node {
	if l.Tone == "" {
		return sdui.MutedText(l.Text)
	}
	return sdui.WithTone(sdui.Text(l.Text), l.Tone)
}

func (t talkScreen) buttons(id string) sdui.Node {
	var out []sdui.Node
	for _, w := range t.Talk.Ways {
		action, icon := "", ""
		switch w.ID {
		case agentsapi.WayApprove:
			action, icon = t.action(w.ID, t.Talk.Shown), "checkmark"
		case backlogapi.WayReturn:
			icon, action = "arrow.uturn.backward", actTalkSteps
			if s, ok := talkPlace(t.Talk, t.Dock.picked(t.Talk)); ok {
				action = t.action(w.ID, s.ID)
			}
		default:
			continue
		}
		variant := sdui.VariantSecondary
		if len(out) == 0 {
			variant = sdui.VariantPrimary
		}
		b := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/"+w.ID, w.Label, icon), action), variant)
		out = append(out, sdui.WithShortcut(b, "opt+"+strconv.Itoa(len(out)+1)))
	}
	return sdui.WithWrap(sdui.WithGap(sdui.HStack(append(out, t.end(id)...)...), discussGap))
}

func (t talkScreen) action(way, arg string) string {
	return strings.Join([]string{actTalkWay, way, strconv.Itoa(t.Talk.Rev), arg}, ".")
}

func (t talkScreen) steps(sid string) sdui.Node {
	c, d, id := t.Talk, t.Dock, talkNode(sid)
	moved := d.Rev != c.Rev
	list, _ := d.returns(sid, c).Node()
	head := []sdui.Node{sdui.StrongText(agentsapi.SendBackTo)}
	if n := len(c.Places) + len(c.Earlier); n > talkListLong {
		head = append(head, sdui.Spacer(), sdui.MutedText(fmt.Sprintf("%d steps", n)))
	}
	rows := []sdui.Node{sdui.HStack(head...)}
	if d.Again {
		rows = append(rows, sdui.MutedText(fmt.Sprintf(talkNoteLead, cardName(c.Card))), sdui.WithTallest(sdui.FitScroll(sdui.Text(c.Note)), talkListTall))
	}
	rows = append(rows, sdui.WithTallest(sdui.FitScroll(list), talkListTall), sdui.WithLines(sdui.TextField(id+"/text", d.Draft, ""), agentsapi.NoteLines))
	send := sdui.WithForm(sdui.WithAction(sdui.Button(id+"/send", agentsapi.SendBack, ""), actTalkSend+"."+strconv.Itoa(d.Rev)))
	if moved {
		rows = append(rows, sdui.WithTone(sdui.Text(agentsapi.NoteMoved(t.Agent)), toneWarning))
		send = sdui.WithAction(sdui.Button(id+"/review", talkReview, ""), actTalkReview)
	}
	cancel := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/cancel", "Cancel", ""), actTalkSteps), sdui.VariantGhost), "esc")
	rows = append(rows, sdui.WithGap(sdui.HStack(sdui.WithShortcut(sdui.WithVariant(send, sdui.VariantPrimary), talkSendKey), cancel), discussGap))
	dock := discussDock(sid, sdui.WithAction(sdui.Keys(id+talkKeysNode, []string{"esc"}, discussRows(rows...)), actTalkKey))
	return sdui.WithNeedsAny(dock, []string{id + "/text"})
}

func longNote(note string, narrow bool) bool {
	size := talkWide
	if narrow {
		size = talkNarrow
	}
	return utf8.RuneCountInString(note) > size || strings.Count(note, "\n") >= agentsapi.NoteLines
}

type talkPress struct {
	Way   string
	Rev   int
	Step  string
	Shown string
}

func talkPressOf(action string) (talkPress, bool) {
	parts := strings.SplitN(action, ".", 4)
	switch {
	case len(parts) == 2 && parts[1] == agentsapi.WayEndTalk:
		return talkPress{Way: parts[1]}, true
	case len(parts) != 4:
		return talkPress{}, false
	}
	rev, err := strconv.Atoi(parts[2])
	if err != nil {
		return talkPress{}, false
	}
	p := talkPress{Way: parts[1], Rev: rev}
	switch p.Way {
	case agentsapi.WayApprove:
		p.Shown = parts[3]
	case backlogapi.WayReturn:
		p.Step = parts[3]
	default:
		return talkPress{}, false
	}
	return p, true
}
