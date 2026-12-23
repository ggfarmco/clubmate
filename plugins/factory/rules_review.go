package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	viewAssembly = "assembly"

	nameWhole     = "Whole card"
	nameAfter     = "Changes after the parts"
	countingFiles = "Counting files…"

	iconReviewed = "checkmark.circle.fill"
	iconToReview = "circle"
	iconNoReview = "minus"

	quoteChars   = 160
	markdownMark = "-+*#>`~="
)

type viewCount struct {
	Known, Failed                     bool
	Total, Reviewed, Tests, Generated int
}

type reviewView struct {
	ID, Name, Commit string
	Count            viewCount
}

func landedParts(parts []Card, order []string) []Card {
	out := slices.DeleteFunc(slices.Clone(parts), func(p Card) bool {
		return p.State != stateDone || p.Part == nil || p.Part.Left != nil || p.Landing == nil || p.Landing.Commit == ""
	})
	place := func(p Card) int {
		if i := slices.Index(order, p.Landing.Commit); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(out, func(x, y Card) int {
		return cmp.Or(cmp.Compare(place(x), place(y)), x.Landing.At.Compare(y.Landing.At), cmp.Compare(x.Part.N, y.Part.N))
	})
	return out
}

func landedCommits(landed []Card) []string {
	out := make([]string, len(landed))
	for i, p := range landed {
		out[i] = p.Landing.Commit
	}
	return out
}

func assembled(split *Split, bases ReviewBases) bool {
	return split != nil && split.Done && bases.After
}

func reviewViews(landed []Card, after bool, counts map[string]viewCount) []reviewView {
	if len(landed) == 0 {
		return nil
	}
	views := []reviewView{{Name: nameWhole, Count: counts[""]}}
	for _, p := range landed {
		views = append(views, reviewView{ID: p.ID, Name: "#" + cardNo(p) + " " + p.Title, Commit: p.Landing.Commit, Count: counts[p.ID]})
	}
	if after {
		views = append(views, reviewView{ID: viewAssembly, Name: nameAfter, Count: counts[viewAssembly]})
	}
	return views
}

func (v reviewView) sides(b ReviewBases) (rev, head string) {
	switch v.ID {
	case "":
		return b.Whole, ""
	case viewAssembly:
		return b.Carried, ""
	}
	return b.Parents[v.Commit], v.Commit
}

func pickedView(views []reviewView) string {
	for i, v := range views {
		if i > 0 && (!v.Count.Known || v.Count.Total > 0 && v.Count.Reviewed < v.Count.Total) {
			return v.ID
		}
	}
	return ""
}

func (n viewCount) detail() string {
	switch {
	case n.Failed:
		return "can't count"
	case !n.Known:
		return ""
	case n.Total == 0 && n.Tests+n.Generated == 0:
		return "no changes"
	case n.Total == 0:
		return "only " + strings.Join(n.hidden(), " and ")
	case n.Reviewed > 0 && n.Reviewed < n.Total:
		return fmt.Sprintf("%d of %d reviewed", n.Reviewed, n.Total)
	}
	return countNoun(n.Total, "file")
}

func (n viewCount) hidden() []string {
	var out []string
	if n.Tests > 0 {
		out = append(out, countNoun(n.Tests, "test file"))
	}
	if n.Generated > 0 {
		out = append(out, countNoun(n.Generated, "generated file"))
	}
	return out
}

func (n viewCount) icon() string {
	switch {
	case n.Known && n.Total == 0:
		return iconNoReview
	case n.Known && n.Reviewed == n.Total:
		return iconReviewed
	}
	return iconToReview
}

func reviewFoot(views []reviewView) string {
	if slices.ContainsFunc(views, func(v reviewView) bool { return !v.Count.Known && !v.Count.Failed }) {
		return countingFiles
	}
	whole := views[0].Count
	hidden := whole.hidden()
	switch {
	case !whole.Known || len(hidden) == 0:
		return ""
	case len(hidden) == 2:
		return fmt.Sprintf("%d test and %s are not counted.", whole.Tests, hidden[1])
	case whole.Tests+whole.Generated == 1:
		return hidden[0] + " is not counted."
	}
	return hidden[0] + " are not counted."
}

func outsideLine(files int) string {
	switch files {
	case 0:
		return ""
	case 1:
		return "1 file changed outside the parts. Open Whole card to see it."
	}
	return countNoun(files, "file") + " changed outside the parts. Open Whole card to see them."
}

func reviewList(views []reviewView, outside int) *agentsapi.ReviewList {
	if len(views) == 0 {
		return nil
	}
	picked := pickedView(views)
	out := &agentsapi.ReviewList{Outside: outsideLine(outside), Foot: reviewFoot(views)}
	for _, v := range views {
		out.Rows = append(out.Rows, agentsapi.ReviewRow{View: v.ID, Name: v.Name, Detail: v.Count.detail(), Icon: v.Count.icon(), Picked: v.ID == picked})
	}
	return out
}

func landedKey(landed []Card, split *Split) string {
	keys := slices.Sorted(slices.Values(landedCommits(landed)))
	if split != nil && split.Done {
		keys = append(keys, viewAssembly)
	}
	return strings.Join(keys, " ")
}

func readPause(last, now time.Time) time.Duration {
	if last.IsZero() {
		return 0
	}
	return max(reviewReadGap-now.Sub(last), 0)
}

func scopeOf(c Card, landed []Card, at int, base string, fromBase bool) *editorapi.Scope {
	no := func(i int) string { return "#" + cardNo(landed[i]) }
	if at == len(landed) {
		about := []string{"Changes made after " + no(at-1) + " landed."}
		if fromBase {
			about = append(about, "What came from "+base+" is not shown.")
		}
		title := "#" + cardNo(c) + " after its parts"
		return &editorapi.Scope{ID: viewAssembly, Title: title, Tab: title, About: about, Left: no(at - 1)}
	}
	left := base
	if at > 0 {
		left = no(at - 1)
	}
	return &editorapi.Scope{ID: landed[at].ID, Title: no(at) + " against " + left, Tab: no(at), About: []string{landed[at].Title}, Left: left, Right: no(at)}
}

func reviewText(comments []factoryapi.ReviewComment, views []editorapi.ReviewView) (string, error) {
	for _, quote := range []bool{true, false} {
		if text := reviewPost(comments, views, quote); len([]rune(text)) <= maxText {
			return text, nil
		}
	}
	return "", errReviewLong
}

func reviewPost(comments []factoryapi.ReviewComment, views []editorapi.ReviewView, quote bool) string {
	var out strings.Builder
	out.WriteString(reviewLead + countNoun(len(comments), "comment") + "\n")
	for _, g := range editorapi.ByView(views, comments, func(c factoryapi.ReviewComment) string { return c.View }) {
		if g.View.Name != "" {
			out.WriteString("\n" + viewHeading(g.View) + "\n")
		}
		writeComments(&out, g.Comments, quote)
	}
	return strings.TrimSpace(out.String())
}

func viewHeading(v editorapi.ReviewView) string {
	text := "**" + strings.NewReplacer("*", `\*`, "`", "\\`").Replace(v.Name) + "**"
	if v.Commit != "" {
		text += " · " + short(v.Commit)
	}
	return text
}

func writeComments(out *strings.Builder, comments []factoryapi.ReviewComment, quote bool) {
	for _, c := range comments {
		out.WriteString("- " + c.File)
		if c.Line > 0 {
			fmt.Fprintf(out, ":%d", c.Line)
		}
		if c.Old {
			out.WriteString(" (old version)")
		}
		if code := quotedLine(c.LineText); quote && code != "" {
			out.WriteString(" " + code)
		}
		out.WriteString("\n")
		for line := range strings.Lines(c.Text) {
			if line = strings.TrimSpace(line); line != "" {
				out.WriteString("  " + plainLine(line) + "\n")
			}
		}
	}
}

func quotedLine(line string) string {
	line = strings.Join(strings.Fields(line), " ")
	if line == "" {
		return ""
	}
	if runes := []rune(line); len(runes) > quoteChars {
		line = string(runes[:quoteChars-1]) + "…"
	}
	fence, run := 1, 0
	for _, r := range line {
		if r != '`' {
			run = 0
			continue
		}
		run++
		fence = max(fence, run+1)
	}
	if fence > 1 {
		line = " " + line + " "
	}
	mark := strings.Repeat("`", fence)
	return mark + line + mark
}

func plainLine(line string) string {
	if strings.ContainsRune(markdownMark, rune(line[0])) {
		return `\` + line
	}
	digits := strings.TrimLeft(line, "0123456789")
	if n := len(line) - len(digits); n > 0 && (strings.HasPrefix(digits, ".") || strings.HasPrefix(digits, ")")) {
		return line[:n] + `\` + digits
	}
	return line
}
