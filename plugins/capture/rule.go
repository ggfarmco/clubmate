package main

import (
	"regexp"
	"slices"
	"strings"
)

const (
	kindCard    = "card"
	kindTask    = "task"
	kindSession = "session"
)

type proposeArgs struct {
	Text  string   `json:"text"`
	Kinds []string `json:"kinds"`
}

type proposeReply struct {
	Kind string `json:"kind"`
}

var (
	kinds         = []string{kindCard, kindTask, kindSession}
	questionWords = []string{"как", "почему", "зачем", "what", "why", "how"}
	questionEnd   = regexp.MustCompile(`[?？]["'»”’)\]!]*$`)
	firstWord     = regexp.MustCompile(`^["'«“„‘(\s]*(\p{L}+)[^\p{L}\p{N}-]`)
)

func isQuestion(text string) bool {
	text = strings.ToLower(strings.TrimLeft(text, " \t\r\n\u00a0"))
	if questionEnd.MatchString(strings.TrimSpace(text)) {
		return true
	}
	m := firstWord.FindStringSubmatch(text)
	return m != nil && slices.Contains(questionWords, m[1])
}

func propose(text string, can []string) string {
	if slices.Contains(can, kindSession) && isQuestion(text) {
		return kindSession
	}
	for _, k := range kinds {
		if slices.Contains(can, k) {
			return k
		}
	}
	return ""
}
