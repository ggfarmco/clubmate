package main

import "time"

const (
	templateDevelopment = "development"
	templateBlank       = "blank"
)

const (
	defaultAutomationPerDay = 20
	defaultOutsideWakeCap   = 3
	architectFallbackAfter  = 60 * time.Minute
)

func newBoardFromTemplate(name string) (Board, bool) {
	switch name {
	case templateDevelopment:
		return developmentBoard(), true
	case templateBlank:
		return blankBoard(), true
	}
	return Board{}, false
}

func blankBoard() Board {
	return Board{
		Template: templateBlank,
		Columns: []Column{
			{ID: columnNeedsYou, Title: "Needs you", Kind: columnNeedsYou},
			{ID: columnBacklog, Title: "Backlog", Kind: columnBacklog},
			{ID: columnProgress, Title: "In progress", Kind: columnProgress},
			{ID: columnBlocked, Title: titleBlocked, Kind: columnBlocked},
			{ID: columnMerge, Title: "Waiting for merge", Kind: columnMerge},
			{ID: columnDone, Title: "Done", Kind: columnDone},
			{ID: columnArchive, Title: "Archive", Kind: columnArchive},
		},
		Automation:     Automation{On: true, PerDay: defaultAutomationPerDay},
		OutsideWakeCap: defaultOutsideWakeCap,
	}
}

func developmentBoard() Board {
	b := blankBoard()
	b.Template = templateDevelopment
	b.Roles = []Role{
		{ID: "requester", Title: "Requester", Filler: userLocal},
		{ID: "analyst", Title: "Analyst"},
		{ID: "architect", Title: "Architect"},
		{ID: "developer", Title: "Developer"},
		{ID: "qa", Title: "QA"},
		{ID: "security", Title: "Security"},
	}
	b.Steps = []Step{
		{ID: "analyst", Title: "Analyst", Role: "analyst", Column: columnProgress, Kind: "spike"},
		{
			ID: "architect", Title: "Architect", Role: "architect", Column: columnProgress, Kind: "spike",
			Gate: &Gate{
				Decider:  userLocal,
				When:     []string{"architecture"},
				Fallback: &Fallback{After: architectFallbackAfter, To: "model:fable"},
			},
		},
		{ID: "dev", Title: "Developer", Role: "developer", Column: columnProgress, Kind: "feature", Code: true},
		{ID: "qa", Title: "QA", Role: "qa", Column: columnProgress, Kind: "review", Code: true},
		{ID: "security", Title: "Security", Role: "security", Column: columnProgress, Kind: "review", Code: true},
		{ID: "merge", Title: "Merge", Role: "requester", Column: columnMerge, Gate: &Gate{Final: true}},
		{ID: "done", Title: "Done", Column: columnDone},
	}
	b.Moves = []Move{
		{From: "analyst", To: "architect"},
		{From: "architect", To: "dev"},
		{From: "dev", To: "qa"},
		{From: "qa", To: "security"},
		{From: "security", To: "merge"},
		{From: "merge", To: "done"},
		{From: "dev", To: "analyst", Back: true, Cap: 3},
		{From: "qa", To: "dev", Back: true, Cap: 3},
		{From: "qa", To: "analyst", Back: true, Cap: 2},
		{From: "security", To: "dev", Back: true, Cap: 3},
		{From: "architect", To: "analyst", Back: true, Cap: 3},
	}
	return b
}
