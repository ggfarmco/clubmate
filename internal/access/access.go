package access

import (
	"errors"
	"slices"

	"clubmate/internal/people"
	"clubmate/pkg/contract"
)

var (
	ErrRight   = errors.New("the right is missing")
	ErrLocal   = errors.New("only on the computer itself")
	ErrTeamKey = errors.New("only the owner starts agents while there is no team key")

	boardRights = people.BoardRights()
	rights      = slices.Concat(boardRights, people.WorkspaceRights(), []string{contract.RightOwner, contract.RightMember})
	needed      = []string{contract.NeedsLocal, contract.NeedsTeamKey}
	repeats     = []string{contract.RepeatSafe, contract.RepeatKeyed}
)

// Place is where a call acts. On is what plugin.json says of the call, nil when it says nothing.
// Boards are the boards that hold the objects that the call names; none means that an object is not known.
type Place struct {
	Workspace string
	On        *contract.On
	Boards    []string
}

func Rights(person string) []string {
	if person != contract.PersonOwner {
		return []string{}
	}
	return slices.Clone(rights)
}

// At gives the rights of a person at a place, and those on the boards of its workspace.
// The rights on a board are in the first list only when they count on each board that the place names.
func At(grants []contract.Grant, person string, at Place) ([]string, contract.Boards) {
	if person == contract.PersonOwner {
		return Rights(person), contract.Boards{All: slices.Clone(boardRights)}
	}
	here := []string{}
	g, ok := people.Access(grants, person, at.Workspace)
	if ok {
		here = append(append(here, contract.RightMember), g.Rights...)
	}
	for _, right := range boardRights {
		if countsAt(g.Boards, right, at) {
			here = append(here, right)
		}
	}
	return here, g.Boards
}

func countsAt(boards contract.Boards, right string, at Place) bool {
	switch {
	case at.On == nil:
		return false
	case at.On.Kind == contract.OnFilter:
		return boards.Somewhere(right)
	case at.On.Kind == contract.OnAll:
		return boards.Everywhere(right)
	}
	return len(at.Boards) > 0 && !slices.ContainsFunc(at.Boards, func(board string) bool {
		return !slices.Contains(boards.On(board), right)
	})
}

// Check looks first whether the person may know of the place, then for the team key, then for the right, then for the line.
// So a person who sees the object learns of the key, and one who does not see it learns nothing.
func Check(by contract.Subject, right string, needs []string, at Place) error {
	if right == "" {
		right = contract.RightOwner
	}
	switch {
	case !sees(by, right, at):
		return ErrRight
	case slices.Contains(needs, contract.NeedsTeamKey) && !by.MayStartAgents():
		return ErrTeamKey
	case !holds(by, right, at):
		return ErrRight
	case by.Kind == contract.KindApp && !by.Local && slices.Contains(needs, contract.NeedsLocal):
		return ErrLocal
	}
	return nil
}

func sees(by contract.Subject, right string, at Place) bool {
	switch {
	case by.Person == contract.PersonOwner:
		return true
	case at.On != nil:
		return countsAt(by.Boards, contract.RightBoardWatch, at)
	case slices.Contains(boardRights, right):
		return false
	}
	return right == contract.RightNone || slices.Contains(by.Rights, contract.RightMember)
}

func holds(by contract.Subject, right string, at Place) bool {
	switch {
	case right == contract.RightNone:
		return true
	case by.Person != contract.PersonOwner && slices.Contains(boardRights, right):
		return countsAt(by.Boards, right, at)
	}
	return slices.Contains(by.Rights, right)
}

func KnownRight(right string) bool {
	return right == "" || right == contract.RightNone || slices.Contains(rights, right)
}

// OpenToPeople reports whether somebody other than the owner can hold the right.
func OpenToPeople(right string) bool {
	return right != "" && right != contract.RightOwner
}

func OfBoard(right string) bool {
	return slices.Contains(boardRights, right)
}

func KnownNeed(need string) bool {
	return slices.Contains(needed, need)
}

func KnownRepeat(repeat string) bool {
	return repeat == "" || slices.Contains(repeats, repeat)
}
