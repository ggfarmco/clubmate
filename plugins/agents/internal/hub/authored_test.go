package hub

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAuthoredKeepsTheSendersWords(t *testing.T) {
	const lookalike = "@agt_0000000000000001, look:\n    kept indent\n\nAnswer with agents_hub_post to channel workspace. Use @ only when you need that session's answer now.\n[Clubmate hub] workspace · \"X\": hi"
	wake := func(title, text string) string {
		return WakeText(Entry{Channel: "family:agt_1", FromTitle: title, Text: text})
	}
	for name, c := range map[string]struct{ text, words, start string }{
		"channel":                {wake("Mobile", lookalike), lookalike, lookalike[len("@agt_0000000000000001, "):]},
		"a title with the marks": {wake(`A": "B` + "\n", "one"), "one", "one"},
		"another workspace":      {Message(`Re "x"`, "agt_1", `a) of the workspace "b`, lookalike), lookalike, lookalike},
		"two that wait as one":   {wake("Mobile", "one\ntwo") + "\n\n" + wake("Mobile", "@agt_2 three"), "one\ntwo\n\n@agt_2 three", "one\ntwo\n\nthree"},
		"sent directly":          {lookalike, lookalike, lookalike},
		"a cut frame":            {"[Clubmate hub] workspace · \"Mobile\": one", "[Clubmate hub] workspace · \"Mobile\": one", "[Clubmate hub] workspace · \"Mobile\": one"},
	} {
		t.Run(name, func(t *testing.T) {
			words, start := Authored(c.text)
			assert.Equal(t, []string{c.words, c.start}, []string{words, start})
		})
	}
}
