package sdui_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
)

func TestBoardNodeValidates(t *testing.T) {
	card := func(id string) sdui.BoardCard {
		return sdui.BoardCard{ID: id, Number: 7, Title: "Fix the flake", State: "QA · working"}
	}
	cards := func(n int) []sdui.BoardCard {
		out := make([]sdui.BoardCard, n)
		for i := range out {
			out[i] = card("c" + strconv.Itoa(i))
		}
		return out
	}
	columns := func(n int) []sdui.BoardColumn {
		out := make([]sdui.BoardColumn, n)
		for i := range out {
			out[i] = sdui.BoardColumn{ID: "col" + strconv.Itoa(i), Title: "Column", Kind: "inProgress"}
		}
		return out
	}
	column := func(cs ...sdui.BoardCard) sdui.Node {
		return sdui.Board("b", []sdui.BoardColumn{{ID: "c", Title: "In progress", Kind: "inProgress", Count: len(cs), Cards: cs}})
	}

	tests := []struct {
		name string
		node sdui.Node
		ok   bool
	}{
		{"a full board", sdui.WithAction(sdui.WithBoardStart(sdui.Board("b", []sdui.BoardColumn{
			{ID: "needs", Title: "Needs you", Kind: "needsYou", Count: 1, Cards: []sdui.BoardCard{{
				ID: "k1", Number: 1407, Title: "Test reliability", State: "Architect · waits for your approval", Tone: "warning",
				Fallback: &sdui.BoardFallback{Who: "Fable (model)", Deadline: time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)},
				Marks:    []string{"draft"}, Dots: []string{"done", "here", "ahead", "skipped"}, Group: "g1", Activity: "factory:page/k1", Note: "runs on Studio",
			}}},
			{ID: "prog", Title: "In progress", Kind: "inProgress", Count: 3, More: 1, Groups: []sdui.BoardGroup{{ID: "g1", Title: "QA", Count: 3, Queued: 2}}},
			{ID: "done", Title: "Done", Kind: "done", Count: 12, Rail: true},
		}), "k1", "needs"), "open"), true},
		{"a card without an id", column(sdui.BoardCard{Title: "x", State: "y"}), false},
		{"a card without a title", column(sdui.BoardCard{ID: "a", State: "y"}), false},
		{"a card with an unknown tone", column(sdui.BoardCard{ID: "a", Title: "x", State: "y", Tone: "red"}), false},
		{"two cards with one id", column(card("a"), card("a")), false},
		{"a column outside a board", sdui.VStack(sdui.Node{Type: "boardColumn", ID: "c", Props: map[string]any{"title": "T", "kind": "done", "count": 0}}), false},
		{"a column without an id", sdui.Node{Type: "board", ID: "b", Children: []sdui.Node{{Type: "boardColumn", Props: map[string]any{"title": "T", "kind": "done", "count": 0}}}}, false},
		{"16 columns", sdui.Board("b", columns(16)), true},
		{"17 columns", sdui.Board("b", columns(17)), false},
		{"100 cards in a column", column(cards(100)...), true},
		{"101 cards in a column", column(cards(101)...), false},
		{"a board child that is no column", sdui.Node{Type: "board", ID: "b", Children: []sdui.Node{sdui.Text("a")}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := internalsdui.Validate(tt.node)
			if tt.ok {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, internalsdui.ErrInvalidTree)
		})
	}
}
