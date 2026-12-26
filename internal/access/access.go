package access

import (
	"errors"
	"slices"

	"clubmate/pkg/contract"
)

var (
	ErrRight = errors.New("the right is missing")
	ErrLocal = errors.New("only on the computer itself")

	rights = []string{
		contract.RightBoardWatch, contract.RightBoardAct, contract.RightBoardBuild, contract.RightWorkSee,
		contract.RightAgentPrompt, contract.RightLand, contract.RightAdmin, contract.RightOwner,
	}
	needed  = []string{contract.NeedsLocal}
	repeats = []string{contract.RepeatSafe, contract.RepeatKeyed}
)

func Rights(person string) []string {
	if person != contract.PersonOwner {
		return []string{}
	}
	return slices.Clone(rights)
}

func Check(by contract.Subject, right string, needs []string) error {
	if right == "" {
		right = contract.RightOwner
	}
	if right != contract.RightNone && !slices.Contains(by.Rights, right) {
		return ErrRight
	}
	if by.Kind == contract.KindApp && !by.Local && slices.Contains(needs, contract.NeedsLocal) {
		return ErrLocal
	}
	return nil
}

func KnownRight(right string) bool {
	return right == "" || right == contract.RightNone || slices.Contains(rights, right)
}

func KnownNeed(need string) bool {
	return slices.Contains(needed, need)
}

func KnownRepeat(repeat string) bool {
	return repeat == "" || slices.Contains(repeats, repeat)
}
