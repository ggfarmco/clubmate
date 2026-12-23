package main

import (
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	maxPartLines = 3000
	minParts     = 2
	maxParts     = 20
	maxPartKey   = 40
	maxPartFiles = 100

	markCut = "cut into "
)

var (
	errPartsOfPart = errors.New("invalid_params: a part of a card cannot be cut again: leave parts out")
	errPartsLate   = errors.New("invalid_params: parts are accepted only on a step before the board's first code step: leave parts out")
	errPartsMade   = errors.New("invalid_params: this card was cut once and its parts exist: leave parts out, one developer builds what is open")
)

type cutFigures struct{ Parts, Lines, Chain, Percent int }

func (f cutFigures) String() string {
	return fmt.Sprintf("%d parts · %s lines · longest chain %s (%d%%)", f.Parts, thousands(f.Lines), thousands(f.Chain), f.Percent)
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func figures(parts []PlanPart) cutFigures {
	f := cutFigures{Parts: len(parts)}
	above := partsAbove(parts)
	chain := make([]int, len(parts))
	order := make([]int, len(parts))
	for i := range parts {
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return len(above[x]) - len(above[y]) })
	for _, i := range order {
		for j := range above[i] {
			chain[i] = max(chain[i], chain[j])
		}
		chain[i] += parts[i].Lines
		f.Lines += parts[i].Lines
		f.Chain = max(f.Chain, chain[i])
	}
	if f.Lines > 0 {
		f.Percent = int(math.Round(100 * float64(f.Chain) / float64(f.Lines)))
	}
	return f
}

func partsAbove(parts []PlanPart) []map[int]bool {
	index := make(map[string]int, len(parts))
	for i, p := range parts {
		index[p.Key] = i
	}
	out := make([]map[int]bool, len(parts))
	for i := range parts {
		out[i] = map[int]bool{}
		stack := []int{i}
		for len(stack) > 0 {
			at := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, key := range parts[at].After {
				if j, ok := index[key]; ok && !out[i][j] {
					out[i][j] = true
					stack = append(stack, j)
				}
			}
		}
	}
	return out
}

func checkParts(in []PlanPart) ([]PlanPart, error) {
	if len(in) < minParts || len(in) > maxParts {
		return nil, fmt.Errorf("invalid_params: a cut has %d to %d parts, this one has %d; [] keeps the card whole", minParts, maxParts, len(in))
	}
	var faults []string
	fault := func(key, format string, args ...any) {
		faults = append(faults, fmt.Sprintf("part %q: ", key)+fmt.Sprintf(format, args...))
	}
	out := make([]PlanPart, 0, len(in))
	keys := map[string]int{}
	for i, p := range in {
		p.Key, p.Title, p.Text, p.Why = strings.TrimSpace(p.Key), strings.TrimSpace(p.Title), strings.TrimSpace(p.Text), strings.TrimSpace(p.Why)
		if p.Key == "" {
			p.Key = "number " + strconv.Itoa(i+1)
			fault(p.Key, "key is required")
		}
		keys[p.Key]++
		if keys[p.Key] == 2 {
			fault(p.Key, "two parts have this key")
		}
		if n := len([]rune(p.Key)); n > maxPartKey {
			fault(p.Key, "key is longer than %d characters", maxPartKey)
		}
		if n := len([]rune(p.Title)); n == 0 || n > maxTitle {
			fault(p.Key, "title must have 1 to %d characters", maxTitle)
		}
		if n := len([]rune(p.Text)); n == 0 || n > maxText {
			fault(p.Key, "text must have 1 to %d characters", maxText)
		}
		if len([]rune(p.Why)) > maxTitle*2 {
			fault(p.Key, "why is longer than %d characters", maxTitle*2)
		}
		switch {
		case p.Lines <= 0:
			fault(p.Key, "lines must be your estimate of its code lines, more than 0")
		case p.Lines > maxPartLines && p.Why == "":
			fault(p.Key, "%s lines are over the limit of %s: cut it smaller or say why it is larger with why", thousands(p.Lines), thousands(maxPartLines))
		}
		if len(p.Files) == 0 || len(p.Files) > maxPartFiles {
			fault(p.Key, "files must name 1 to %d files or folders it changes", maxPartFiles)
		}
		files := make([]string, 0, len(p.Files))
		for _, f := range p.Files {
			clean := path.Clean(strings.TrimSpace(f))
			switch {
			case clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsAny(clean, "*?"):
				fault(p.Key, "%q is not a file or a folder of the repo by its relative path", f)
			case !slices.Contains(files, clean):
				files = append(files, clean)
			}
		}
		p.Files, p.After = files, slices.Clone(p.After)
		for j := range p.After {
			p.After[j] = strings.TrimSpace(p.After[j])
		}
		out = append(out, p)
	}
	for _, p := range out {
		for _, key := range p.After {
			if keys[key] == 0 {
				fault(p.Key, "after names %q, which is no part", key)
			}
		}
	}
	above := partsAbove(out)
	for i, p := range out {
		if above[i][i] {
			fault(p.Key, "it waits for itself through after")
		}
	}
	for i, p := range out {
		for j := i + 1; j < len(out); j++ {
			if above[i][j] || above[j][i] {
				continue
			}
			if both := bothClaim(p.Files, out[j].Files); both != "" {
				fault(p.Key, "it can run together with part %q and both claim %s: put one after the other or move the file", out[j].Key, both)
				break
			}
		}
	}
	if len(faults) > 0 {
		return nil, errors.New("invalid_params: the cut is refused, nothing is stored: " + strings.Join(faults, "; "))
	}
	return out, nil
}

func bothClaim(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			switch {
			case claims(x, y):
				return y
			case claims(y, x):
				return x
			}
		}
	}
	return ""
}

func claims(claim, file string) bool {
	claim, file = strings.ToLower(claim), strings.ToLower(file)
	return claim == file || strings.HasPrefix(file, claim+"/")
}

func beforeCode(b Board, step string) bool {
	code, ok := developerStep(b)
	if !ok {
		return false
	}
	order := routeOrder(b)
	at := slices.Index(order, step)
	return at >= 0 && at < slices.Index(order, code.ID)
}

func checkCut(b Board, c Card, parts *[]PlanPart) ([]PlanPart, error) {
	if parts == nil {
		return nil, nil
	}
	switch {
	case c.Part != nil:
		return nil, errPartsOfPart
	case !beforeCode(b, c.Step):
		return nil, errPartsLate
	case c.Split != nil && c.Split.Made:
		return nil, errPartsMade
	case len(*parts) == 0:
		return nil, nil
	}
	return checkParts(*parts)
}

func setCut(c *Card, b Board, given bool, parts []PlanPart) string {
	switch {
	case c.Split != nil && c.Split.Made:
		if beforeCode(b, c.Step) {
			c.Split.Done = true
		}
	case given && len(parts) == 0:
		c.Split = nil
	case given:
		c.Split = &Split{Plan: parts}
		return markCut + figures(parts).String()
	}
	return ""
}
