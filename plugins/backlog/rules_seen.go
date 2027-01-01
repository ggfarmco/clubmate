package main

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const closedBoard = "a board"

var (
	boardOwner = regexp.MustCompile(`^(.+) · card #\d+$`)
	boardLine  = regexp.MustCompile(`^(` + regexp.QuoteMeta(wontDoPrefix) + `)?(Done|Won't do) on board (.+) as #\d+.*$`)
	cardLine   = regexp.MustCompile(`^Card #\d+ on (.+) landed as .+$`)
)

// places are what one task page needs to know of its reader: whether Factory runs, where they may send a task, and whether they
// only read. A reader gets the page as text, since a field or a button would only refuse.
type places struct {
	on    bool
	reads bool
	send  []backlogapi.Board
}

// sight is what the one who asks may know about the boards. The owner and the plugin itself see everything.
type sight struct {
	places
	all    bool
	watch  func(board string) bool
	titles map[string]bool
}

func sightOf(ctx context.Context, boards []backlogapi.Board) sight {
	s := sight{all: pluginsdk.MayOn(ctx, "", contract.RightBoardWatch), titles: map[string]bool{}}
	s.watch = func(board string) bool { return board != "" && pluginsdk.MayOn(ctx, board, contract.RightBoardWatch) }
	s.on, s.reads = len(boards) > 0, !pluginsdk.May(ctx, contract.RightAgentPrompt)
	for _, board := range boards {
		if pluginsdk.MayOn(ctx, board.ID, contract.RightBoardAct) {
			s.send = append(s.send, board)
		}
		other, named := s.titles[board.Title]
		s.titles[board.Title] = s.watch(board.ID) && (!named || other)
	}
	return s
}

func (b *backlog) sight(ctx context.Context, ws string) sight {
	return sightOf(ctx, b.boardsOf(ws))
}

// task is the task as the one who asks may see it. On a board that is closed to them it is still held, by "a board".
func (s sight) task(t Task) Task {
	if s.all {
		return t
	}
	real := t
	t = t.clone()
	t.real = &real
	t.Note, _ = s.note(t.Note)
	t.ClaimedBy, t.LastClaimedBy = s.owner(t.ClaimedBy), s.owner(t.LastClaimedBy)
	for i := range t.Owners {
		t.Owners[i].Owner = s.owner(t.Owners[i].Owner)
	}
	switch {
	case t.Board == nil:
	case s.watch(t.Board.Board):
		t.ClaimedBy = real.ClaimedBy
	default:
		t.Board = &BoardCard{Title: closedBoard, At: t.Board.At}
		t.ClaimedBy = closedBoard
	}
	return t
}

func (s sight) tasks(list []Task) []Task {
	if s.all {
		return list
	}
	out := make([]Task, 0, len(list))
	for _, t := range list {
		out = append(out, s.task(t))
	}
	return out
}

// owner keeps the words of a past card only when they name a board that the one who asks may watch: they hold no board id.
func (s sight) owner(words string) string {
	if m := boardOwner.FindStringSubmatch(words); m != nil && !s.titles[m[1]] {
		return closedBoard
	}
	return words
}

type hiddenLine struct{ shown, stored string }

func (s sight) note(note string) (string, []hiddenLine) {
	var hidden []hiddenLine
	lines := strings.Split(note, "\n")
	for i, line := range lines {
		shown := line
		if m := boardLine.FindStringSubmatch(line); m != nil && !s.titles[m[3]] {
			shown = m[1] + m[2] + " on " + closedBoard
		} else if m := cardLine.FindStringSubmatch(line); m != nil && !s.titles[m[1]] {
			shown = "A card on " + closedBoard + " landed"
		}
		if shown != line {
			hidden, lines[i] = append(hidden, hiddenLine{shown: shown, stored: line}), shown
		}
	}
	return strings.Join(lines, "\n"), hidden
}

// typed puts back the lines that the writer saw without the board, so that their save does not lose them.
func (s sight) typed(stored, note string) string {
	if s.all {
		return note
	}
	_, hidden := s.note(stored)
	lines, from := strings.Split(note, "\n"), 0
	for _, h := range hidden {
		if i := slices.Index(lines[from:], h.shown); i >= 0 {
			lines[from+i] = h.stored
			from += i + 1
		}
	}
	return strings.Join(lines, "\n")
}

func (c BoardCard) closed() bool { return c.Board == "" }
