package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"clubmate/plugins/internal/gitrepo"
)

const (
	kindBoardBounce = "elicitation/board"

	boardBounceTop   = "[Clubmate] Your question card is about a page of design boards or mock-ups (%s), and a card cannot show it. Ask it again as an ask doc (agents_ask_doc): each direction as a <cm-board> figure of its board or of the round page, the designer's pitch per option, your pick first. Never a card with a path. Send the card again only when the ask doc is refused or the question is not about how something looks."
	boardBounceChild = "[Clubmate] Your question card is about a page of design boards or mock-ups (%s), and a child session cannot show it to the user. End your turn: put the question, the options, your pick and the paths of the page and its boards in your final message; your parent asks the user in an ask doc with the boards. Send the card again only when the question is not about how something looks."
)

var htmlRef = regexp.MustCompile(`[\w.~/-]*[\w-]\.html?\b`)

type boardBounce struct {
	File string `json:"file"`
}

func (s *session) bounceBoardCard(el elicitation, declined string) string {
	if declined == askDeclineNight || declined == askDeclineAway {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if s.boardTurn > 0 && s.boardTurn == s.turn {
		return ""
	}
	asked := make([]string, 0, len(s.askDocs))
	for _, d := range s.askDocs {
		asked = append(asked, gitrepo.Canonical(d.Path))
	}
	file := boardCardFile(el, s.presented[s.turn], asked)
	if file == "" {
		return ""
	}
	s.recordLocked(actorClubmate, kindBoardBounce, boardBounce{File: file})
	if declined == askDeclineChild {
		return fmt.Sprintf(boardBounceChild, file)
	}
	return fmt.Sprintf(boardBounceTop, file)
}

func (s *session) applyBoardBounce(e envelope) {
	var b boardBounce
	if json.Unmarshal(e.Payload, &b) == nil {
		s.boardTurn = e.Turn
	}
}

func boardCardFile(el elicitation, shown []presentedDoc, asked []string) string {
	if ref := htmlRef.FindString(cardText(el)); ref != "" {
		return ref
	}
	for _, d := range slices.Backward(shown) {
		if isHTML(d.Path) && !slices.Contains(asked, d.Path) {
			return d.Path
		}
	}
	return ""
}

func cardText(el elicitation) string {
	parts := []string{el.Message}
	for _, f := range el.Fields {
		parts = append(parts, f.Title, f.Description)
		for _, o := range f.Options {
			parts = append(parts, o.Label, o.Description)
		}
	}
	return strings.Join(parts, "\n")
}

func isHTML(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".html" || ext == ".htm"
}
