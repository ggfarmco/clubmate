package main

import (
	"maps"
	"slices"
)

func withoutAnswered[E any, K comparable](entries []E, list string, answered map[string]map[K]bool, key func(E) K) ([]E, map[string]map[K]bool) {
	known := answered[list]
	if len(known) == 0 {
		return entries, answered
	}
	still := map[K]bool{}
	kept := slices.DeleteFunc(slices.Clone(entries), func(e E) bool {
		k := key(e)
		if !known[k] {
			return false
		}
		still[k] = true
		return true
	})
	answered = maps.Clone(answered)
	delete(answered, list)
	if len(still) > 0 {
		answered[list] = still
	}
	return kept, answered
}

func takeAnswered[E any](entries []E, match func(E) bool) (left, taken []E) {
	for _, e := range entries {
		if match(e) {
			taken = append(taken, e)
			continue
		}
		left = append(left, e)
	}
	return left, taken
}

func rememberAnswered[E any, K comparable](answered map[string]map[K]bool, list string, key K, taken []E) map[string]map[K]bool {
	if len(taken) == 0 {
		return answered
	}
	if answered == nil {
		answered = map[string]map[K]bool{}
	}
	if answered[list] == nil {
		answered[list] = map[K]bool{}
	}
	answered[list][key] = true
	return answered
}
