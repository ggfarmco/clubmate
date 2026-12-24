package editorapi

import (
	"cmp"
	"strings"
)

const (
	NeovimID   = "neovim"
	NeovimName = "Neovim"

	NoEditorChosen = "No editor is chosen."
	NeovimOff      = "Neovim is off."

	notFound = " was not found."
	notOnMac = " is not on this Mac."

	chooseEditor  = "Choose another editor in Settings › Code and terminal."
	chooseCommand = "Choose another command in Settings › Code and terminal."
)

type Target struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Terminal bool   `json:"terminal,omitempty"`
}

type ReviewTarget struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Counts         bool   `json:"counts"`
	ComparesItself bool   `json:"comparesItself,omitempty"`
}

type State struct {
	Open      *Target       `json:"open"`
	Places    *Target       `json:"places,omitempty"`
	Review    *ReviewTarget `json:"review"`
	Problem   string        `json:"problem,omitempty"`
	ToolCards []string      `json:"toolCards,omitempty"`
}

func NeovimState(on bool) State {
	if !on {
		return State{Problem: NeovimOff}
	}
	return State{
		Open:   &Target{ID: NeovimID, Name: NeovimName},
		Places: &Target{ID: NeovimID, Name: NeovimName},
		Review: &ReviewTarget{ID: NeovimID, Name: NeovimName, Counts: true},
	}
}

func (s State) FileLabel(verb string) (string, bool) {
	if s.Open == nil {
		return "", false
	}
	return verb + " " + s.Open.Name, true
}

func (s State) PlacesLabel(verb string) (string, bool) {
	if s.Places == nil {
		return "", false
	}
	return verb + " " + s.Places.Name, true
}

func (s State) ReviewLabel(word string) (label string, primary, ok bool) {
	switch {
	case s.Review == nil:
		return "", false, false
	case s.Review.ComparesItself:
		return "Open " + s.Review.Name, false, true
	case s.Open != nil && s.Open.Name == s.Review.Name:
		return word, true, true
	}
	return word + " in " + s.Review.Name, true, true
}

func (s State) NamedReviewLabel(word string) (string, bool) {
	switch {
	case s.Review == nil:
		return "", false
	case s.Review.ComparesItself:
		return "Open " + s.Review.Name, true
	}
	return word + " in " + s.Review.Name, true
}

func (s State) NoEditor() string {
	return cmp.Or(s.Problem, NoEditorChosen)
}

func NotFound(name string) string {
	return name + notFound
}

func Missing(name string) string {
	return name + notOnMac
}

func WhyGone(problem, name string) string {
	switch {
	case strings.Contains(problem, notFound), strings.Contains(problem, notOnMac):
		return NotFound(name)
	case strings.Contains(problem, NeovimOff):
		return NeovimOff
	}
	return ""
}

func EditorGone(name string) string {
	return Missing(name) + " " + chooseEditor
}

func CommandGone(name string) string {
	return NotFound(name) + " " + chooseCommand
}

func IsGone(problem string) bool {
	return strings.Contains(problem, chooseEditor) || strings.Contains(problem, chooseCommand)
}
