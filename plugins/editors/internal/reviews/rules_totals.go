package reviews

import (
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/plural"
)

const (
	kindCode      = "code"
	kindTests     = "tests"
	kindGenerated = "generated"
	kindReviewed  = "reviewed"

	categoryTest      = "test"
	categoryGenerated = "generated"

	marksFloor = 150 * time.Millisecond
	filesFloor = 2 * time.Second
)

var shownByDefault = []string{kindCode, kindReviewed}

type fileRow struct {
	Path     string `json:"path"`
	Category string `json:"category"`
	Reviewed bool   `json:"reviewed"`
	Stale    bool   `json:"stale"`
}

func totals(rows []fileRow, shown []string) editorapi.Progress {
	if shown == nil {
		shown = shownByDefault
	}
	last := map[string]int{}
	for i, f := range rows {
		last[f.Path] = i
	}
	var p editorapi.Progress
	for i, f := range rows {
		if last[f.Path] != i {
			continue
		}
		switch kind := kindOf(f.Category); {
		case slices.Contains(shown, kind):
			p.Total++
			if f.Reviewed && !f.Stale {
				p.Reviewed++
			}
		case kind == kindTests:
			p.Tests++
		case kind == kindGenerated:
			p.Generated++
		}
	}
	return p
}

func offerDetail(p editorapi.Progress, comments int) string {
	var parts []string
	if p.Total > 0 || p.Tests+p.Generated == 0 {
		parts = append(parts, plural.N(p.Total, "file"))
	}
	if p.Tests > 0 {
		parts = append(parts, plural.N(p.Tests, "test file"))
	}
	if p.Generated > 0 {
		parts = append(parts, plural.N(p.Generated, "generated file"))
	}
	return strings.Join(append(parts, plural.N(comments, "comment")), " · ")
}

func kindOf(category string) string {
	switch category {
	case categoryTest:
		return kindTests
	case categoryGenerated:
		return kindGenerated
	}
	return kindCode
}

func filesAt(now, last time.Time) time.Time {
	if at := last.Add(filesFloor); at.After(now.Add(marksFloor)) {
		return at
	}
	return now.Add(marksFloor)
}

func counted(all []standing, sessions []string) []Record {
	var out []Record
	for _, s := range all {
		if s.state == shown || slices.ContainsFunc(sessions, func(id string) bool { return newestOf(all, id) == s.rec.ID }) {
			out = append(out, s.rec)
		}
	}
	return out
}

func newestOf(all []standing, session string) string {
	var best Record
	for _, s := range all {
		if (s.rec.Opener == session || s.rec.Recipient == session) && (best.ID == "" || s.rec.UsedAt.After(best.UsedAt)) {
			best = s.rec
		}
	}
	return best.ID
}
