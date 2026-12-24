package docrender

import (
	"strings"
	"testing"
)

func TestPick(t *testing.T) {
	for _, tt := range []struct {
		name  string
		word  Word
		bare  Bare
		facts string
		want  Kind
	}{
		{"card word, a card has it", CardWord, BareTask, "task card read", PickCard},
		{"card word, no card has it", CardWord, BareTask, "task read", PickTask},
		{"card word, cards not read", CardWord, BareTask, "task", PickText},
		{"card word, nobody has it", CardWord, BareText, "read", PickText},
		{"task word, both have it", TaskWord, BareCard, "task card read", PickTask},
		{"task word, only a card has it", TaskWord, BareCard, "card read", PickText},
		{"bare in a task", NoWord, BareTask, "task card read", PickTask},
		{"bare in a task, cards not read", NoWord, BareTask, "task", PickTask},
		{"bare in a document", NoWord, BareText, "task card read", PickText},
		{"bare on a card page", NoWord, BareCard, "task card read", PickCard},
		{"bare on a card page, no card has it", NoWord, BareCard, "task read", PickTask},
		{"bare in another session, both have it", NoWord, BareLoneTask, "task card read", PickText},
		{"bare in another session, only a task has it", NoWord, BareLoneTask, "task read", PickTask},
	} {
		has := func(s string) bool { return strings.Contains(tt.facts, s) }
		if got := Pick(tt.word, tt.bare, has("task"), has("card"), has("read")); got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.name, got, tt.want)
		}
	}
}
