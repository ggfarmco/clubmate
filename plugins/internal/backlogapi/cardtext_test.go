package backlogapi

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestCardText(t *testing.T) {
	links := make([]Link, 0, 23)
	for i := range 23 {
		links = append(links, Link{Kind: "blocked_by", Task: i + 1, Title: strings.Repeat("ш", 200), Status: "in_progress"})
	}
	long := make([]Attachment, 0, 20)
	for i := range 20 {
		long = append(long, Attachment{Kind: "url", Ref: fmt.Sprintf("https://a.b/%d%s", i, strings.Repeat("x", 2030))})
	}
	tests := []struct {
		name string
		in   Source
		cuts []string
	}{
		{"fits", Source{Description: "Что сделать.", Note: "seen twice"}, nil},
		{"a long description", Source{Description: strings.Repeat("д", 26400)}, []string{CutDescription}},
		{"a long note takes free room", Source{Description: "short", Note: strings.Repeat("н", 12000)}, nil},
		{"both long", Source{Description: strings.Repeat("д", 26400), Note: strings.Repeat("н", 12000), Links: links}, []string{CutDescription, CutNote}},
		{"twenty longest attachments", Source{Description: strings.Repeat("д", 26400), Attachments: long}, []string{CutDescription, CutLines}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.in.ID = 2117

			text, cuts := CardText(tt.in)

			assert.LessOrEqual(t, utf8.RuneCountInString(text), MaxCardText)
			assert.True(t, strings.HasSuffix(text, "Full task: #2117 (`backlog_get 2117`)"))
			what := []string{}
			for _, c := range cuts {
				what = append(what, c.What)
				switch c.What {
				case CutDescription:
					assert.Equal(t, c.Kept, strings.Count(text, "д"))
					assert.Equal(t, 26400, c.Of)
				case CutNote:
					assert.Equal(t, c.Kept, strings.Count(text, "н"))
				case CutLines:
					assert.Contains(t, text, fmt.Sprintf("and %d more in the full task", c.Of-c.Kept))
				}
			}
			assert.ElementsMatch(t, tt.cuts, what)
			if len(tt.cuts) == 0 {
				assert.Contains(t, text, tt.in.Description)
				assert.Contains(t, text, tt.in.Note)
			}
			assert.Equal(t, len(tt.in.Links), strings.Count(text, "- blocked by #"))
		})
	}
}

func TestCardAttachments(t *testing.T) {
	fit, lines := CardAttachments(Source{Attachments: []Attachment{
		{Kind: "file", Ref: "docs/a.md", Path: "/repo/docs/a.md"},
		{Kind: "artifact", Ref: "build/p.html", Path: "/repo/build/p.html", Title: "Prototype"},
		{Kind: "image", Ref: "https://x.y/z.png"},
		{Kind: "url", Ref: "https://x.y", Title: "Site"},
		{Kind: "file", Ref: strings.Repeat("d/", 200) + "a.md", Path: "/repo/" + strings.Repeat("d/", 200) + "a.md"},
	}})

	assert.Equal(t, []CardAttachment{
		{Kind: "doc", Path: "/repo/docs/a.md", Title: "a.md"},
		{Kind: "prototype", Path: "/repo/build/p.html", Title: "Prototype"},
	}, fit)
	assert.Equal(t, []string{"- image https://x.y/z.png", "- url https://x.y (Site)", "- file " + strings.Repeat("d/", 200) + "a.md"}, lines)
}

func TestALongBoardNameGoesAboveItsFirstStep(t *testing.T) {
	under := func(title string) int {
		n := SendForm{ID: "f", Choices: SendChoices{Boards: []Board{{ID: "fb_1", Title: "Dev", FirstStep: "Analyst"}, {ID: "fb_2", Title: title, FirstStep: "Analyst"}}}, Action: func(string) string { return "" }}.Node()
		return len(n.Children[2].Children)
	}
	assert.Equal(t, 3, under("Shop"))
	assert.Equal(t, 1, under("The board of the payments team"))
}
