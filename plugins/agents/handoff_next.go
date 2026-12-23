package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	continuedText    = "Continued in a new session"
	continuedTitled  = "Continued in “%s”"
	continuedChain   = "Continued after %d handoffs"
	continuedDeleted = "The new session was deleted."
	continuedOpen    = "Open new session"
	continuedTitleAt = 48
	continuedHops    = 64
	handoffEarlier   = "Earlier session"
	handoffIcon      = "clock.arrow.circlepath"
	chainLabel       = "Handoff chain"
	chainNode        = "handoffChain"
	chainPrefix      = "chain/"
	chainThis        = "This session"
	chainMin         = 3
)

type chainEntry struct {
	Session   string    `json:"session"`
	Title     string    `json:"title"`
	State     string    `json:"state,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (a *app) handoffInfo(info *sessionInfo, rec record) {
	info.Continued = a.continuedOf(rec)
	info.Chain = a.chainOf(rec)
	if info.HandoffFrom != "" && a.session(info.HandoffFrom) == nil {
		info.HandoffFrom = ""
	}
	info.HandoffChain = a.handoffChain(*info.record)
}

func (r *registry) chainOf(rec record) string {
	if rec.Chain != "" || rec.HandoffFrom == "" && rec.HandoffTo == "" {
		return rec.Chain
	}
	head, seen := rec.ID, map[string]bool{rec.ID: true}
	for prev := rec.HandoffFrom; prev != "" && !seen[prev] && len(seen) < continuedHops; {
		seen[prev], head = true, prev
		s := r.session(prev)
		if s == nil {
			break
		}
		up := s.snapshot()
		if up.Chain != "" {
			return up.Chain
		}
		prev = up.HandoffFrom
	}
	return head
}

func (a *app) handoffChain(rec record) []chainEntry {
	if rec.HandoffFrom == "" {
		return nil
	}
	seen := map[string]bool{rec.ID: true}
	step := func(id string, next func(record) string) []record {
		var out []record
		for id != "" && !seen[id] && len(seen) < continuedHops {
			s := a.session(id)
			if s == nil {
				break
			}
			r := s.snapshot()
			seen[id] = true
			out = append(out, r)
			id = next(r)
		}
		return out
	}
	back := step(rec.HandoffFrom, func(r record) string { return r.HandoffFrom })
	slices.Reverse(back)
	chain := append(append(back, rec), step(rec.HandoffTo, func(r record) string { return r.HandoffTo })...)
	if len(chain) < chainMin {
		return nil
	}
	out := make([]chainEntry, 0, len(chain))
	for _, r := range chain {
		out = append(out, chainEntry{Session: r.ID, Title: cmp.Or(strings.TrimSpace(r.Title), newSessionLabel), State: stateWord(r), CreatedAt: r.CreatedAt})
	}
	return out
}

func handoffFromButton(sid string, chain []chainEntry, now time.Time) sdui.Node {
	if len(chain) == 0 {
		return sdui.WithAction(sdui.Button(sid+"/"+handoffFromNode, handoffEarlier, handoffIcon), actOpenHandoff)
	}
	items := make([]sdui.Item, 0, len(chain))
	for i, e := range chain {
		detail := strings.Join(nonEmpty(e.State, startClock(e.CreatedAt, now)), " · ")
		if e.Session == sid {
			detail = chainThis
		}
		items = append(items, sdui.Item{ID: chainPrefix + e.Session, Label: fmt.Sprintf("%d. %s", i+1, e.Title), Detail: detail, Disabled: e.Session == sid})
	}
	list := sdui.WithAction(sdui.List(sid+"/"+chainNode, items, chainPrefix+sid).WithFocus(chainPrefix+sid), actOpenHandoff)
	button := sdui.WithAction(sdui.Button(sid+"/"+handoffFromNode, chainLabel, handoffIcon), actOpenHandoff)
	return sdui.WithPopover(button, sdui.Form(sid+"/"+chainNode+"/form", list))
}

func (a *app) handoffTarget(ev pluginsdk.UIEvent, rec record, node string) (string, error) {
	switch node {
	case handoffFromNode:
		return rec.HandoffFrom, nil
	case chainNode:
		id, err := itemID(ev)
		if err != nil {
			return "", err
		}
		id = strings.TrimPrefix(id, chainPrefix)
		if id == rec.ID || !slices.ContainsFunc(a.handoffChain(rec), func(e chainEntry) bool { return e.Session == id }) {
			return "", nil
		}
		return id, nil
	}
	if n := a.continuedOf(rec); n != nil {
		return n.Session, nil
	}
	return "", nil
}

type handoffNext struct {
	Session string `json:"session,omitempty"`
	Text    string `json:"text"`
	State   string `json:"state,omitempty"`
	Plain   bool   `json:"plain,omitempty"`
}

func (n handoffNext) caption() string {
	if n.Session == "" || n.State == "" {
		return n.Text
	}
	return n.Text + " · " + n.State
}

func (a *app) continuedOf(rec record) *handoffNext {
	if !rec.closed() || rec.HandoffTo == "" {
		return nil
	}
	var next record
	hops := 0
	for id := rec.HandoffTo; hops < continuedHops; {
		s := a.session(id)
		if s == nil {
			return &handoffNext{Text: continuedDeleted}
		}
		next = s.snapshot()
		hops++
		if !next.closed() || next.HandoffTo == "" {
			break
		}
		id = next.HandoffTo
	}
	text := continuedText
	switch {
	case hops > 1:
		text = fmt.Sprintf(continuedChain, hops)
	case next.Title != rec.Title && strings.TrimSpace(next.Title) != "":
		text = fmt.Sprintf(continuedTitled, cutTitle(next.Title, continuedTitleAt))
	}
	return &handoffNext{Session: next.ID, Text: text, State: stateWord(next), Plain: next.closed()}
}

func stateWord(rec record) string {
	word := statusLabels[displayStatus(rec, "")]
	if word == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(word)
	return strings.ToUpper(string(r)) + word[n:]
}

func cutTitle(title string, limit int) string {
	if utf8.RuneCountInString(title) <= limit {
		return title
	}
	return string([]rune(title)[:limit-1]) + "…"
}

func continuedFooter(sid string, n handoffNext, panel bool) sdui.Node {
	caption := sdui.MutedText(n.caption())
	if n.Session == "" {
		return sdui.HStack(caption)
	}
	open := sdui.WithAction(sdui.Button(sid+"/"+handoffToNode, continuedOpen, "arrow.turn.down.right"), actOpenHandoff)
	variant := sdui.VariantPrimary
	if n.Plain {
		variant = sdui.VariantSecondary
	}
	open = sdui.WithVariant(open, variant)
	if !panel {
		open = sdui.WithShortcut(open, "cmd+return")
	}
	return sdui.HStack(caption, sdui.Spacer(), open)
}
