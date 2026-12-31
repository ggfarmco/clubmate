package main

import (
	_ "embed"
	"errors"
	"slices"
	"strings"
	"time"
)

const (
	modeAssistant = "assistant"
	modeDictation = "dictation"

	cleanTimeout = 3 * time.Second
	maxCleanGrow = 2
)

var (
	errCleanRejected = errors.New("cleaned text rejected")

	modes = []string{modeAssistant, modeDictation, modeConversation}

	//go:embed dictation.md
	dictationPrompt string
)

func (v *voice) dictate(u *utterance, heard string) {
	began := v.now()
	text, err := u.clean.tidy(v.ctx, heard)
	logf("dictation %s clean=%dms fallback=%v", u.state.Utterance, v.now().Sub(began).Milliseconds(), err)
	v.update(u, func(s *State) {
		s.Text = text
		s.Phase = phaseDone
	})
}

func plausible(heard, text string) bool {
	n := len([]rune(text))
	return strings.IndexFunc(text, isWordRune) >= 0 && n <= maxCleanGrow*len([]rune(heard))
}

func cleaning(d dictionary) writing {
	return writing{role: roleDictation, system: cleanPrompt(d), tag: "dictation"}
}

func cleanPrompt(d dictionary) string {
	var terms []string
	for _, e := range d.Entries {
		if !slices.Contains(terms, e.To) {
			terms = append(terms, e.To)
		}
	}
	if len(terms) == 0 {
		return dictationPrompt
	}
	return dictationPrompt + "\nProject terms: " + strings.Join(terms, ", ") + "\n"
}
