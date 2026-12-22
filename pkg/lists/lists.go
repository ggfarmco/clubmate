package lists

import (
	"cmp"
	"slices"
)

func NonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func SameMembers[T cmp.Ordered](x, y []T) bool {
	return slices.Equal(slices.Sorted(slices.Values(x)), slices.Sorted(slices.Values(y)))
}
