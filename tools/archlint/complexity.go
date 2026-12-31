package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/uudashr/gocognit"
)

const (
	complexityPath = ownDir + "/complexity.txt"

	goodScore   = 15
	reasonScore = 25
	yesScore    = 40

	kindReason     = "reason"
	kindDispatcher = "dispatcher"
	kindDebt       = "debt"
)

var scoreKinds = []string{kindReason, kindDispatcher, kindDebt}

type scored struct {
	file  string
	line  int
	score int
}

// scoreLine is one line of complexity.txt: how complex one function may be, and why.
type scoreLine struct {
	kind   string
	number int
	line   int
	text   string
	yes    bool
}

// complexity checks how hard one function is to read. Only a function that is new or grew can fail.
func (c *comparison) complexity() error {
	all, lines := c.scoreLines()
	now, err := scoresOf(c.tree)
	if err != nil {
		return err
	}
	was, err := scoresOf(c.base)
	if err != nil {
		return err
	}
	c.notes = append(c.notes, slack(all, now)...)
	var hard []string
	for _, key := range slices.Sorted(maps.Keys(now)) {
		line, listed := lines[key]
		for i, f := range now[key] {
			had := 0
			if i < len(was[key]) {
				had = was[key][i].score
			}
			switch {
			case f.score <= max(had, goodScore):
			case f.score <= reasonScore:
				hard = append(hard, fmt.Sprintf("%s:%d: %s has complexity %d, %d in the base; the goal is %d", f.file, f.line, key, f.score, had, goodScore))
			case !listed || !line.lets(f.score):
				c.fail(f.file, f.line, fmt.Sprintf("%s has complexity %d, %d in the base. Split it, or write \"%s %d %s # why%s\" in %s (%s)",
					key, f.score, had, key, f.score, kindReason, yesPart(f.score), complexityPath, rulesDoc))
			}
		}
	}
	c.notes = append(c.notes, shortened(hard)...)
	return nil
}

func yesPart(score int) string {
	if score > yesScore {
		return "; yes: who, where"
	}
	return ""
}

func (l scoreLine) lets(score int) bool {
	return score <= l.number && (score <= yesScore || l.yes || l.kind == kindDebt)
}

// scoresOf gives the functions under each name, the hardest first: files for two systems may hold the same name.
func scoresOf(f files) (map[string][]scored, error) {
	out := map[string][]scored{}
	for _, top := range codeDirs {
		src, err := parse(f, top)
		if err != nil {
			return nil, err
		}
		packages := map[string][]*ast.File{}
		for _, s := range src.files {
			if !s.test {
				packages[path.Dir(s.path)] = append(packages[path.Dir(s.path)], s.ast)
			}
		}
		for dir, trees := range packages {
			// parse drops the comments, so a gocognit:ignore line hides nothing here.
			for _, s := range gocognit.ComplexityStatsForFiles(trees, src.fset, nil, nil) {
				key := dir + " " + s.FuncName
				out[key] = append(out[key], scored{file: s.Pos.Filename, line: s.Pos.Line, score: s.Complexity})
			}
		}
	}
	for _, list := range out {
		slices.SortFunc(list, func(x, y scored) int {
			return cmp.Or(cmp.Compare(y.score, x.score), cmp.Compare(x.file, y.file), cmp.Compare(x.line, y.line))
		})
	}
	return out, nil
}

// scoreLines reads complexity.txt: all lines, and those that let this change through. A line that the base has word for word
// is a record, and so is each debt once the base has the file: growth then needs a reason.
func (c *comparison) scoreLines() (all, open map[string]scoreLine) {
	older, ruled := map[string]scoreLine{}, false
	if raw, ok := c.base[complexityPath]; ok {
		ruled = true
		older, _ = readScores(raw)
	}
	all, broken := readScores(c.tree[complexityPath])
	open = maps.Clone(all)
	for _, b := range broken {
		c.fail(complexityPath, b.line, b.text)
	}
	for _, key := range slices.Sorted(maps.Keys(all)) {
		l := all[key]
		before, had := older[key]
		switch {
		case had && before.text == l.text:
			delete(open, key)
		case l.kind != kindDebt:
			c.notes = append(c.notes, mapChanged+complexityPath+": "+l.text)
		case ruled && (!had || before.kind != kindDebt):
			c.fail(complexityPath, l.line, fmt.Sprintf("%s: debt is only for what stood before this check. Write a %s", key, kindReason))
		case ruled && l.number > before.number:
			c.fail(complexityPath, l.line, fmt.Sprintf("the debt of %s was %d and may only go down", key, before.number))
		case ruled:
			delete(open, key)
		}
	}
	return all, open
}

func readScores(raw []byte) (map[string]scoreLine, []item) {
	out := map[string]scoreLine{}
	var broken []item
	at := 0
	for text := range strings.Lines(string(raw)) {
		at++
		text = strings.TrimSpace(text)
		rule, why, _ := strings.Cut(text, "#")
		parts := strings.Fields(rule)
		if len(parts) == 0 {
			continue
		}
		number := 0
		if len(parts) == 4 {
			number, _ = strconv.Atoi(parts[2])
		}
		why, who, _ := strings.Cut(why, "yes:")
		if number < 1 || !slices.Contains(scoreKinds, parts[3]) || strings.Trim(why, " ;") == "" {
			broken = append(broken, item{line: at, text: fmt.Sprintf("write \"<folder> <function> <number> <%s> # why; yes: <who, where>\"", strings.Join(scoreKinds, "|"))})
			continue
		}
		key := parts[0] + " " + parts[1]
		if _, twice := out[key]; twice {
			broken = append(broken, item{line: at, text: key + " has two lines"})
			continue
		}
		out[key] = scoreLine{kind: parts[3], number: number, line: at, text: text, yes: strings.TrimSpace(who) != ""}
	}
	return out, broken
}

// slack names the lines whose function got simpler or went away.
func slack(lines map[string]scoreLine, now map[string][]scored) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(lines)) {
		score := 0
		if list := now[key]; len(list) > 0 {
			score = list[0].score
		}
		if l := lines[key]; score < l.number {
			out = append(out, fmt.Sprintf("%s:%d: %s has complexity %d now. Lower the number, or remove the line at %d or less", complexityPath, l.line, key, score, reasonScore))
		}
	}
	return shortened(out)
}

func shortened(list []string) []string {
	if len(list) <= maxListed {
		return list
	}
	return append(list[:maxListed:maxListed], fmt.Sprintf("and %d more", len(list)-maxListed))
}
