package access_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/access"
	"clubmate/pkg/contract"
)

func TestWhoMayDoWhatWhere(t *testing.T) {
	const ws, other = "ws_a", "ws_b"
	var grants []contract.Grant
	for _, p := range contract.Presets() {
		grants = append(grants, contract.Grant{Person: p.Name, Workspace: ws, Rights: p.Rights, Boards: contract.Boards{All: p.Board, Of: map[string][]string{"hidden": {}}}})
	}
	grants = append(grants, contract.Grant{Person: "one-board", Workspace: ws, Boards: contract.Boards{Of: map[string][]string{"shown": {contract.RightBoardWatch}}}},
		contract.Grant{Person: "admin", Workspace: ws, Rights: []string{contract.RightAdmin, contract.RightOwner}})

	card := &contract.On{Kind: contract.OnCard, Param: "card"}
	at := func(on *contract.On, boards ...string) access.Place {
		return access.Place{Workspace: ws, On: on, Boards: boards}
	}
	nowhere, elsewhere := access.Place{}, access.Place{Workspace: other, On: card, Boards: []string{"shown"}}
	filter, all := at(&contract.On{Kind: contract.OnFilter}), at(&contract.On{Kind: contract.OnAll})
	key, local := []string{contract.NeedsTeamKey}, []string{contract.NeedsLocal}

	for name, c := range map[string]struct {
		right string
		needs []string
		at    access.Place
		may   []string
		key   []string // refused only for the team key
		local []string // refused only on another device
	}{
		"watch a board":                {right: contract.RightBoardWatch, at: at(card, "shown"), may: []string{"owner", "observer", "participant", "developer", "one-board"}},
		"act on a board":               {right: contract.RightBoardAct, at: at(card, "shown"), may: []string{"owner", "participant", "developer"}},
		"build a board":                {right: contract.RightBoardBuild, at: at(card, "shown"), may: []string{"owner", "developer"}},
		"a board kept from them":       {right: contract.RightBoardWatch, at: at(card, "hidden"), may: []string{"owner"}},
		"one of the boards is kept":    {right: contract.RightBoardWatch, at: at(card, "shown", "hidden"), may: []string{"owner"}},
		"an unknown card":              {right: contract.RightBoardWatch, at: at(card), may: []string{"owner"}},
		"a board of another workspace": {right: contract.RightBoardWatch, at: elsewhere, may: []string{"owner"}},
		"a board right with no board":  {right: contract.RightBoardWatch, at: at(nil), may: []string{"owner"}},
		"a list of boards":             {right: contract.RightBoardWatch, at: filter, may: []string{"owner", "observer", "participant", "developer", "one-board"}},
		"a sum of all boards":          {right: contract.RightBoardWatch, at: all, may: []string{"owner"}},
		"the changes of a card":        {right: contract.RightWorkSee, at: at(card, "shown"), may: []string{"owner", "developer"}},
		"the changes of a hidden card": {right: contract.RightWorkSee, at: at(card, "hidden"), may: []string{"owner"}},
		"work":                         {right: contract.RightWorkSee, at: at(nil), may: []string{"owner", "developer"}},
		"work of the whole computer":   {right: contract.RightWorkSee, at: nowhere, may: []string{"owner"}},
		"the inbox":                    {right: contract.RightMember, at: nowhere, may: []string{"owner", "observer", "participant", "developer", "one-board", "admin"}},
		"admin":                        {right: contract.RightAdmin, at: at(nil), may: []string{"owner", "admin"}},
		"the owner's own":              {right: contract.RightOwner, at: at(nil), may: []string{"owner"}},
		"no right named":               {at: at(nil), may: []string{"owner"}},
		"start an agent":               {right: contract.RightAgentPrompt, needs: key, at: at(nil), may: []string{"owner"}, key: []string{"observer", "participant", "developer", "one-board", "admin"}},
		"discuss a card":               {right: contract.RightBoardAct, needs: key, at: at(card, "shown"), may: []string{"owner"}, key: []string{"observer", "participant", "developer", "one-board"}},
		"discuss a hidden card":        {right: contract.RightBoardAct, needs: key, at: at(card, "hidden"), may: []string{"owner"}},
		"only at the computer":         {right: contract.RightWorkSee, needs: local, at: at(nil), local: []string{"owner", "developer"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := map[error][]string{}
			for _, person := range []string{contract.PersonOwner, "observer", "participant", "developer", "one-board", "admin", "stranger"} {
				rights, boards := access.At(grants, person, c.at)
				by := contract.Subject{Person: person, Kind: contract.KindApp, Rights: rights, Boards: boards}
				err := access.Check(by, c.right, c.needs, c.at)
				label := person
				if person == contract.PersonOwner {
					label = "owner"
				}
				got[err] = append(got[err], label)
			}
			require.Equal(t, c.may, got[nil])
			require.Equal(t, c.key, got[access.ErrTeamKey])
			require.Equal(t, c.local, got[access.ErrLocal])
		})
	}
}
