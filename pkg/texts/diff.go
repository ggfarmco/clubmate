package texts

import (
	"slices"
	"strings"
)

// Hunk is a changed stretch: the lines [A0, A1) of the old text became the lines [B0, B1) of the new one.
type Hunk struct{ A0, A1, B0, B1 int }

// diffSteps bounds the work: past so many added and removed lines nobody reads the parts of a change any more.
const diffSteps = 2000

// Lines keeps the end of each line, so the joined lines are the text again.
func Lines(s string) []string {
	out := strings.SplitAfter(s, "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Diff gives the shortest change from a to b, in order (Myers). Two texts that differ in more than diffSteps lines are one hunk between
// their common start and end.
func Diff(a, b []string) []Hunk {
	start := common(a, b)
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	x, y := a[start:len(a)-end], b[start:len(b)-end]
	if len(x) == 0 && len(y) == 0 {
		return nil
	}
	whole := []Hunk{{start, start + len(x), start, start + len(y)}}
	if len(x) == 0 || len(y) == 0 {
		return whole
	}
	trace := walk(x, y)
	if trace == nil {
		return whole
	}
	var out []Hunk
	i, j := 0, 0
	for _, s := range append(same(trace, len(x), len(y)), [2]int{len(x), len(y)}) {
		if s[0] > i || s[1] > j {
			out = append(out, Hunk{start + i, start + s[0], start + j, start + s[1]})
		}
		i, j = s[0]+1, s[1]+1
	}
	return out
}

// common counts the equal lines at the start.
func common(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// walk is the forward pass. Step d of the trace has the furthest line of x on each diagonal from -d to d after d changes, or the walk gives
// nothing when it needs too many of them.
func walk(x, y []string) [][]int {
	n, m := len(x), len(y)
	var trace [][]int
	for d := range min(n+m, diffSteps) + 1 {
		row := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			i := reach(trace, d, k)
			// The walk can leave the texts at a side: then nothing more is equal there.
			if j := i - k; i <= n && j <= m {
				i += common(x[i:], y[j:])
			}
			row[k+d] = i
			if i >= n && i-k >= m {
				return append(trace, row)
			}
		}
		trace = append(trace, row)
	}
	return nil
}

// reach is where step d stands on the diagonal k before it follows the equal lines.
func reach(trace [][]int, d, k int) int {
	if d == 0 {
		return 0
	}
	i, down := before(trace[d-1], d, k)
	if down {
		return i
	}
	return i + 1
}

// before is where step d reaches the diagonal k from: an added line comes down from k+1, a removed one goes right from k-1.
func before(last []int, d, k int) (i int, down bool) {
	at := func(k int) int { return last[k+d-1] }
	if k == -d || k != d && at(k-1) < at(k+1) {
		return at(k + 1), true
	}
	return at(k - 1), false
}

// same goes back over the trace and gives the pairs of equal lines, in order.
func same(trace [][]int, i, j int) [][2]int {
	var out [][2]int
	for d := len(trace) - 1; d >= 0; d-- {
		k, pi, pj := i-j, 0, 0
		if d > 0 {
			from, down := before(trace[d-1], d, k)
			if pi = from; down {
				pj = from - k - 1
			} else {
				pj = from - k + 1
			}
		}
		for i > pi && j > pj {
			i, j = i-1, j-1
			out = append(out, [2]int{i, j})
		}
		i, j = pi, pj
	}
	slices.Reverse(out)
	return out
}
