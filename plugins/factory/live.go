package main

import (
	"maps"
	"time"
)

type boardLines struct {
	last    time.Time
	waiting map[string]bool
}

func (a *app) lineRun(ws string, c Card) string {
	if c.State != stateWorking || a.watches() || c.Where != "" && c.Where != whereLocal || c.Landing != nil && c.Landing.Asked {
		return ""
	}
	cl, _ := a.store.claim(ws, c.ID)
	return cl.Run
}

func (a *app) liveLine(ws string, c Card) string {
	run := a.lineRun(ws, c)
	if run == "" {
		return ""
	}
	return a.exec.LiveLine(run)
}

func (a *app) lineMoved(ws, card, run string, gone bool) {
	c, ok := a.store.card(ws, card)
	if !ok || a.ui == nil || a.lineRun(ws, c) != run {
		return
	}
	a.ui.mu.Lock()
	p := a.ui.pages(ws)
	b := p.boardLines(c.Board)
	if gone {
		p.dirty.lines = withLine(p.dirty.lines, c.ID, c.Board)
	} else {
		b.waiting = addKey(b.waiting, c.ID)
	}
	a.ui.mu.Unlock()
	a.ui.poke()
}

func (p *pagesUI) boardLines(board string) *boardLines {
	b := p.lines[board]
	if b == nil {
		b = &boardLines{}
		p.lines[board] = b
	}
	return b
}

func (p *pagesUI) linesDue(now time.Time) time.Duration {
	var next time.Duration
	for board, b := range p.lines {
		if len(b.waiting) == 0 {
			continue
		}
		wait := lineWait(b.last, now)
		if wait == 0 {
			p.dirty.lines = b.take(p.dirty.lines, board)
		} else if next == 0 || wait < next {
			next = wait
		}
	}
	return next
}

func (p *pagesUI) linesDrawn(sc scope, now time.Time) map[string]string {
	lines := maps.Clone(sc.lines)
	drawn := maps.Clone(sc.boards)
	for _, board := range sc.lines {
		drawn = addKey(drawn, board)
	}
	if sc.all {
		for board := range p.lines {
			drawn = addKey(drawn, board)
		}
	}
	for board := range drawn {
		b := p.boardLines(board)
		b.last = now
		lines = b.take(lines, board)
	}
	return lines
}

func (b *boardLines) take(lines map[string]string, board string) map[string]string {
	for card := range b.waiting {
		lines = withLine(lines, card, board)
	}
	b.waiting = nil
	return lines
}

func withLine(lines map[string]string, card, board string) map[string]string {
	if lines == nil {
		lines = map[string]string{}
	}
	lines[card] = board
	return lines
}
