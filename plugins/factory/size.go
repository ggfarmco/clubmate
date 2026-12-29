package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/texts"
)

const (
	measureTries = 3
	landMeasure  = 2 * time.Second
	markOver     = "is %s over the limit of %s lines: %s"
	markGrew     = "grew while landing: %s → %s"
	markOutside  = "changed %s, which %s claims"
	belowChanged = "#%s landed and changed what this part builds on: %s. Merge %s into your branch before you end the step."
)

var (
	codeExts     = []string{".go", ".swift", ".m", ".mm", ".h", ".c", ".cc", ".cpp", ".hpp", ".cs", ".rs", ".java", ".kt", ".kts", ".scala", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte", ".py", ".rb", ".php", ".lua", ".dart", ".ex", ".exs", ".sh", ".zsh", ".bash", ".sql", ".css", ".scss", ".html", ".proto"}
	proseDirs    = []string{"docs", "doc", "design"}
	notOursDirs  = []string{"vendor", "node_modules", "third_party", "pods"}
	testDirs     = []string{"test", "testdata", "testutil", "__tests__", "__mocks__", "fixtures", "spec"}
	generatedIn  = []string{".generated.", "_generated.", ".gen.", "_gen.", ".pb.", ".min."}
	errOverPart  = errors.New("invalid_params: over is only for the code step of a part of a card")
	errOverLong  = fmt.Errorf("invalid_params: over is longer than %d characters", maxTitle*2)
	errNoMeasure = errors.New("could not measure the part, call again")
	errOverPost  = errors.New("invalid_params: over is only for the developer who lands a part of a card that is over the limit")
)

type Measure struct {
	Tip   string
	Lines int
	Files []string
}

func codeFile(name string) bool {
	dirs := strings.Split(strings.ToLower(path.Dir(name)), "/")
	if slices.Contains(proseDirs, dirs[0]) || !slices.Contains(codeExts, strings.ToLower(path.Ext(name))) {
		return false
	}
	for _, d := range dirs {
		if slices.Contains(notOursDirs, d) || slices.Contains(testDirs, d) || strings.HasSuffix(d, "tests") {
			return false
		}
	}
	base := path.Base(name)
	if slices.ContainsFunc(generatedIn, func(part string) bool { return strings.Contains(base, part) }) {
		return false
	}
	return !testFile(strings.TrimSuffix(base, path.Ext(base)))
}

func testFile(stem string) bool {
	low := strings.ToLower(stem)
	return strings.HasPrefix(low, "test_") || strings.HasSuffix(stem, "Test") || strings.HasSuffix(stem, "Tests") ||
		slices.ContainsFunc([]string{"_test", ".test", "_spec", ".spec"}, func(end string) bool { return strings.HasSuffix(low, end) })
}

func (a *app) measured(ctx context.Context, ws string, c Card, b Board, over string) (*PartSize, error) {
	code, ok := developerStep(b)
	if c.Part == nil || !ok || c.Step != code.ID {
		if over != "" {
			return nil, errOverPart
		}
		return nil, nil
	}
	if len([]rune(over)) > maxTitle*2 {
		return nil, errOverLong
	}
	m, err := a.exec.Measure(ctx, c.ID, "")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNoMeasure, err)
	}
	size := &PartSize{Lines: m.Lines, Tip: m.Tip}
	if m.Lines <= maxPartLines {
		return size, nil
	}
	if over == "" && c.Part.Size != nil {
		over = c.Part.Size.Over
	}
	if over == "" {
		return nil, fmt.Errorf("%s has %s lines of code, %s over the limit of %s. Call again with over: why it is larger", cardNo(c), thousands(m.Lines), thousands(m.Lines-maxPartLines), thousands(maxPartLines))
	}
	size.Over = over
	return size, nil
}

func (a *app) sizeToLand(ctx context.Context, ws string, part Card) (PartSize, error) {
	ctx, cancel := context.WithTimeout(ctx, landMeasure)
	defer cancel()
	m, err := a.exec.Measure(ctx, part.ID, "")
	if err != nil {
		return PartSize{}, err
	}
	var size PartSize
	_, err = a.store.mutateCard(ctx, ws, part.ID, func(c *Card) error {
		size = PartSize{Lines: m.Lines, Tip: m.Tip}
		if old := c.Part.Size; old != nil {
			size.By = old.By
			if m.Lines > maxPartLines {
				size.Over = old.Over
			}
			if *old == size {
				return errNoChange
			}
		}
		next := size
		c.Part.Size = &next
		return nil
	})
	return size, ignoreNoChange(err)
}

func (a *app) sayWhyOver(ctx context.Context, ws string, part Card, p poster, why string) error {
	if len([]rune(why)) > maxTitle*2 {
		return errOverLong
	}
	fact := ""
	c, err := a.store.mutateCard(ctx, ws, part.ID, func(c *Card) error {
		if c.Part == nil || c.Landing == nil || !c.Landing.Go || !slices.Contains(c.LandRuns, p.run) || c.Part.Size == nil || c.Part.Size.Lines <= maxPartLines {
			return errOverPost
		}
		next := *c.Part.Size
		next.Over, next.By = why, p.by
		if fact = next.fact(c.Part.Size); fact == "" {
			return errNoChange
		}
		c.Part.Size = &next
		return nil
	})
	if errors.Is(err, errNoChange) {
		return nil
	}
	if err == nil {
		a.tellParent(ctx, ws, c, p.by, fact)
	}
	return err
}

func (s *PartSize) fact(before *PartSize) string {
	if s.Over == "" || before != nil && before.Over == s.Over {
		return ""
	}
	return fmt.Sprintf(markOver, thousands(s.Lines-maxPartLines), thousands(maxPartLines), s.Over)
}

func (a *app) readLanded(ctx context.Context, ws string, parent Card) {
	parts := a.store.partsOf(ws, parent.ID)
	for _, p := range parts {
		if p.State != stateDone || p.Landing == nil || p.Landing.Commit == "" || p.Part.Size != nil && p.Part.Size.Landed != nil {
			continue
		}
		key := ws + "/" + p.ID
		failed, _ := a.unsized.Load(key)
		tries, _ := failed.(int)
		if tries >= measureTries {
			continue
		}
		if err := a.readLandedPart(ctx, ws, parent, parts, p); err != nil {
			a.unsized.Store(key, tries+1)
			fmt.Fprintf(os.Stderr, "factory: measure the landed part %s: %v\n", cardNo(p), err)
		}
	}
}

func (a *app) readLandedPart(ctx context.Context, ws string, parent Card, parts []Card, landed Card) error {
	m, err := a.exec.Measure(ctx, parent.ID, landed.Landing.Commit)
	if err != nil {
		return err
	}
	for _, p := range parts {
		under := partsUnder(parts, p)
		if partClosed(p) || p.ID == landed.ID || under[landed.ID] {
			continue
		}
		if files := changedOf(p, m.Files); len(files) > 0 {
			a.tellParent(ctx, ws, landed, "", fmt.Sprintf(markOutside, texts.And(files), cardNo(p)))
		}
		var files []string
		for _, q := range parts {
			if under[q.ID] {
				files = append(files, changedOf(q, m.Files)...)
			}
		}
		if len(files) == 0 || p.Part.Started.IsZero() {
			continue
		}
		slices.Sort(files)
		text := fmt.Sprintf(belowChanged, cardNo(landed), texts.And(slices.Compact(files)), parent.Branch)
		if err := a.tellPart(ctx, ws, p, text); err != nil {
			return err
		}
	}
	size := PartSize{Lines: m.Lines}
	if landed.Part.Size != nil {
		size = *landed.Part.Size
	}
	if size.Lines <= maxPartLines && m.Lines > maxPartLines {
		a.tellParent(ctx, ws, landed, "", fmt.Sprintf(markGrew, thousands(size.Lines), thousands(m.Lines)))
	}
	_, err = a.store.mutateCard(ctx, ws, landed.ID, func(c *Card) error {
		size.Landed = &m.Lines
		c.Part.Size = &size
		return nil
	})
	return err
}

func (a *app) tellPart(ctx context.Context, ws string, p Card, text string) error {
	if err := a.tl.load(ctx, ws, p.ID); err != nil {
		return err
	}
	if _, err := a.record(ctx, ws, p, []Entry{{Kind: entryPost, By: userLocal, Step: p.Step, Text: text}}); err != nil {
		return err
	}
	cl, held := a.store.claim(ws, p.ID)
	b, ok := a.store.board(ws, p.Board)
	if code, found := developerStep(b); !held || !ok || !found || cl.Step != code.ID {
		return nil
	}
	return a.store.putWake(ctx, ws, heldWake{ID: id.New(heldPrefix), Card: p.ID, Run: cl.Run, Agent: cl.Agent, Text: text, At: a.now()})
}

func partsUnder(parts []Card, part Card) map[string]bool {
	out := map[string]bool{}
	stack := slices.Clone(part.Part.After)
	for len(stack) > 0 {
		at := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if out[at] {
			continue
		}
		out[at] = true
		for _, p := range parts {
			if p.ID == at {
				stack = append(stack, p.Part.After...)
			}
		}
	}
	return out
}

func changedOf(p Card, files []string) []string {
	var out []string
	for _, f := range files {
		if slices.ContainsFunc(p.Part.Files, func(claim string) bool { return claims(claim, f) }) {
			out = append(out, f)
		}
	}
	return out[:min(len(out), 5)]
}
