package editorapi

import (
	"cmp"
	"strings"
)

const (
	NeovimID   = "neovim"
	NeovimName = "Neovim"

	NoEditorChosen = "No editor is chosen."
	NeovimMissing  = "Neovim was not found. Install it or choose another editor in Settings › Code and terminal."
	NeovimOld      = "Clubmate needs Neovim 0.10 or newer."
	NeovimSilent   = "Neovim did not answer. Check its terminal for a prompt."

	anEditor = " editor"
	openTool = "Open review tool"
	openIn   = "Open in"

	filesOnly = " opens only files."

	NoPlaces = "No editor can show a list of places."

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
	Gone           bool   `json:"gone,omitempty"`
}

type State struct {
	Open      *Target       `json:"open"`
	Places    *Target       `json:"places,omitempty"`
	Review    *ReviewTarget `json:"review"`
	Problem   string        `json:"problem,omitempty"`
	ToolCards []string      `json:"toolCards,omitempty"`
	Worktree  *Target       `json:"worktree,omitempty"`
}

func NeovimState() State {
	return State{
		Open:     &Target{ID: NeovimID, Name: NeovimName},
		Places:   &Target{ID: NeovimID, Name: NeovimName},
		Review:   &ReviewTarget{ID: NeovimID, Name: NeovimName, Counts: true},
		Worktree: &Target{ID: NeovimID, Name: NeovimName},
	}
}

func (s State) FileLabel(verb string) (string, bool) {
	if s.Open == nil {
		return "", false
	}
	return verb + anEditor, true
}

func (s State) FileHint(verb string) string {
	if s.Open == nil {
		return ""
	}
	return verb + " " + s.Open.Name
}

func (s State) WorktreeLabel() (string, bool) {
	if s.Worktree == nil {
		return "", false
	}
	return openIn + anEditor, true
}

func (s State) WorktreeHint() string {
	if s.Worktree == nil {
		return ""
	}
	return openIn + " " + s.Worktree.Name
}

func (s State) NoWorktree() string {
	if s.Open != nil {
		return s.Open.Name + filesOnly
	}
	return s.NoEditor()
}

func (s State) PlacesLabel(verb string) (string, bool) {
	if s.Places == nil {
		return "", false
	}
	return verb + anEditor, true
}

func (s State) PlacesHint() string {
	if s.Places == nil {
		return ""
	}
	return "Show in " + s.Places.Name
}

func (s State) ReviewLabel(word string) (label string, primary, ok bool) {
	switch {
	case s.Review == nil:
		return "", false, false
	case s.Review.ComparesItself:
		return openTool, false, true
	}
	return word, true, true
}

func (s State) ReviewHint() string {
	switch {
	case s.Review == nil:
		return ""
	case s.Review.ComparesItself:
		return "Open " + s.Review.Name + " on the worktree, where committed work may not show"
	}
	return openIn + " " + s.Review.Name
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
	if strings.Contains(problem, notFound) || strings.Contains(problem, notOnMac) {
		return NotFound(name)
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
