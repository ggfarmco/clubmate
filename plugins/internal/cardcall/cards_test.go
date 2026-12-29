package cardcall

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

type factory struct{ *pluginsdk.Host }

func (factory) RunCommand(ctx context.Context, _, _ string, _, out any) error {
	if _, asked := pluginsdk.SubjectFrom(ctx); asked {
		return pluginsdk.ErrBoardRight
	}
	seen, hidden := factoryapi.CardRef{ID: "fc_1", Number: 1, Board: "fb_seen"}, factoryapi.CardRef{ID: "fc_2", Number: 2, Board: "fb_hidden"}
	both := []factoryapi.CardRef{seen, hidden}
	*out.(*factoryapi.Refs) = factoryapi.Refs{Cards: both, Wiki: map[string][]factoryapi.CardRef{"p": both}, Tasks: map[string][]factoryapi.CardRef{"7": {hidden}}}
	return nil
}

func TestGuestGetsOnlyTheCardsOfTheirBoards(t *testing.T) {
	c := &Cards{Host: factory{}}
	guest := pluginsdk.WithSubject(t.Context(), contract.Subject{Person: "psn_guest", Kind: contract.KindApp, Boards: contract.Boards{Of: map[string][]string{"fb_seen": {contract.RightBoardWatch}}}})
	refs, err := c.Refresh(guest, "ws")
	require.NoError(t, err)
	assert.Len(t, refs.Cards, 1)
	assert.Len(t, refs.OnPage("p"), 1)
	assert.Empty(t, refs.OnTask(7))
	_, known := refs.Card(2)
	assert.False(t, known)
	owner := pluginsdk.WithSubject(t.Context(), contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp})
	assert.Len(t, c.Read(owner, "ws").OnPage("p"), 2, "the reply of a guest does not change the kept list")
}
