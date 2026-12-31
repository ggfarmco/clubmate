package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/contract"
)

// A wrong right that the form gives in silence is seen by nobody.
func TestAccessFormGivesOnlyWhatItShows(t *testing.T) {
	watch, act := contract.RightBoardWatch, contract.RightBoardAct
	shop := []boardName{{ID: "a"}, {ID: "b"}}
	owner := peoplePage{by: contract.PersonOwner, boards: shop}
	saved := contract.Grant{
		Rev: 1, Preset: contract.PresetParticipant, Rights: []string{contract.RightWorkSee},
		Boards: contract.Boards{All: []string{watch}, Of: map[string][]string{"a": {watch, act}, "gone": {watch}}},
	}

	next, differs := owner.edit(saved).read(map[string]any{presetField: "p", boardsField: namedBoards, "p/see": true, "on/a/view": true, "on/a/post": true, "on/b/view": true})
	assert.False(t, differs, "a form that nobody changed gives the access that is saved")
	assert.Equal(t, saved.Boards, next.Boards)

	next, _ = owner.edit(saved).read(map[string]any{presetField: "p", boardsField: namedBoards, "p/see": true, "on/a/view": true, "on/a/post": false, "on/b/view": true})
	assert.Equal(t, contract.Boards{All: []string{watch}, Of: map[string][]string{"a": {watch}, "b": {watch}, "gone": {watch}}}, next.Boards, "a board that the form does not show keeps its rights")

	unread := peoplePage{by: contract.PersonOwner, noBoards: true}.edit(saved)
	assert.True(t, unread.lostBoards(map[string]any{boardsField: namedBoards}), "the boards that the form showed can not be read now")
	assert.False(t, unread.lostBoards(map[string]any{presetField: "p"}))
	next, _ = unread.read(map[string]any{presetField: "p", "p/see": false})
	assert.Equal(t, saved.Boards, next.Boards)

	admin := peoplePage{by: "prs_a", boards: shop, list: contract.InviteList{People: []contract.PersonAccess{{
		Person: contract.Person{ID: "prs_a"},
		Access: contract.Grant{Rights: []string{contract.RightAdmin}, Boards: contract.Boards{Of: map[string][]string{"a": {watch}}}},
	}}}}

	everywhere := contract.Grant{Rev: 1, Preset: contract.PresetObserver, Boards: contract.Boards{All: []string{watch}}}
	next, _ = owner.edit(everywhere).read(map[string]any{presetField: "o", boardsField: namedBoards, "on/a/view": false})
	assert.Empty(t, next.Boards.On("b"), "a board that was made after the form was drawn is not selected")

	admin.boards, admin.outside = shop[:1], outsideBoards{ids: []string{"b"}}
	selected := map[string]any{presetField: "o", boardsField: namedBoards, "on/a/view": true}
	edit := admin.edit(everywhere)
	next, _ = edit.read(selected)
	assert.Equal(t, contract.Boards{Of: map[string][]string{"a": {watch}, "b": {watch}}}, next.Boards, "a board that the admin does not see keeps its rights")
	assert.Equal(t, []string{"1 board keeps View cards."}, edit.keptBoards())
	assert.NoError(t, edit.movedOutside(selected, edit.outside.mark()))
	assert.ErrorIs(t, edit.movedOutside(selected, outsideBoards{ids: []string{"c"}}.mark()), errOutsideMoved)
	admin.outside = outsideBoards{unread: true}
	assert.ErrorIs(t, admin.edit(everywhere).movedOutside(selected, admin.outside.mark()), errOutsideUnread)
	admin.boards, admin.outside = shop, outsideBoards{}

	next, _ = admin.edit(contract.Grant{}).read(map[string]any{presetField: "o", boardsField: namedBoards, "on/a/view": true})
	assert.Equal(t, map[string][]string{"a": {watch}}, next.Boards.Of)
	next, _ = admin.edit(contract.Grant{}).read(map[string]any{presetField: "d"})
	assert.Empty(t, next.Rights, "an admin without a right does not send it")
	assert.Empty(t, next.Boards.All)
}
