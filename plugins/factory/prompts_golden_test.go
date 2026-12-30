package main

import (
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var writePrompts = flag.Bool("write-prompts", false, "write the prompts of testdata/prompts again")

type promptCard struct {
	name    string
	card    Card
	step    string
	agent   Agent
	had     bool
	notes   []Note
	pages   []Page
	thread  []Entry
	unread  comments
	place   Place
	swarm   string
	known   string
	council *council
	seat    seat
	request Request
	forUser bool
	stat    DiffStat
	patch   string
}

// The prompts of three fixed cards stay byte for byte the same until somebody changes the text on purpose.
func TestThePromptsOfFixedCardsStay(t *testing.T) {
	for _, pc := range promptCards() {
		b := promptBoard()
		step, ok := stepOf(b, pc.step)
		require.True(t, ok, pc.step)
		who := participant{Name: pc.agent.Name, Instructions: pc.agent.Instructions, Memory: pc.notes}
		for kind, got := range map[string]string{
			"step":    stepPrompt(pc.card, b, step, pc.agent, pc.had, pc.notes, pc.thread, pc.unread, pc.pages, pc.place, pc.swarm, pc.known),
			"expert":  expertPrompt(expertInput{Place: pc.place, Card: pc.card, Board: b, Step: step, Council: pc.council, Seat: pc.seat, Agent: pc.agent, Notes: pc.notes, Pages: pc.pages, Thread: pc.thread, Stat: pc.stat, Patch: pc.patch}),
			"decider": deciderPrompt(deciderInput{Request: pc.request, Card: pc.card, Board: b, Step: step, Who: who, Thread: pc.thread, Stat: pc.stat, Patch: pc.patch, ForUser: pc.forUser, Place: pc.place}),
		} {
			file := filepath.Join("testdata", "prompts", pc.name+"-"+kind+".txt")
			if *writePrompts {
				require.NoError(t, os.WriteFile(file, []byte(got), 0o644))
			}
			want, err := os.ReadFile(file)
			require.NoError(t, err)
			assert.Equal(t, string(want), got, file)
		}
	}
}

func promptBoard() Board {
	b := developmentBoard()
	b.Title = "Shop"
	b.Base = "main"
	b.Risk = []RiskRule{{Path: "db/**", Label: "migration"}}
	for i := range b.Steps {
		if b.Steps[i].Code {
			b.Steps[i].Instructions = "Keep the change small."
		}
	}
	return b
}

func promptCouncil(kind, rule string, roles ...string) *council {
	k := &council{Kind: kind, Rule: rule}
	k.ID = "fo_1"
	for _, role := range roles {
		k.Seats = append(k.Seats, seat{Role: role})
	}
	return k
}

func promptCards() []promptCard {
	at := time.Date(2026, 12, 22, 9, 30, 0, 0, time.UTC)
	dev, _ := lastCodeStep(developmentBoard())
	first := analystStep(developmentBoard()).ID
	thread := []Entry{
		{ID: "fe_1", Kind: entryPost, By: userLocal, Step: first, At: at, Text: "Use the old colours"},
		{ID: "fe_2", Kind: entryPost, By: "agent:fa_2", Step: first, At: at.Add(time.Minute), Text: "The page needs one field"},
		{ID: "fe_3", Kind: entryMove, By: "agent:fa_2", From: first, To: dev.ID, At: at.Add(2 * time.Minute), Why: "clear"},
		{ID: "fe_4", Kind: entryPost, By: "agent:fa_1", Step: dev.ID, At: at.Add(3 * time.Minute), Text: "The field is there"},
		{ID: "fe_5", Kind: entryMark, By: userLocal, Step: dev.ID, At: at.Add(4 * time.Minute), Text: "blocked"},
	}
	return []promptCard{
		{
			name:    "plain",
			card:    Card{ID: "fc_1", Number: 3, Title: "Add a login", Step: first},
			step:    first,
			agent:   Agent{ID: "fa_2", Name: "Ann", Roles: []string{"analyst"}},
			council: promptCouncil(councilOpinions, "", "designer"),
			seat:    seat{Role: "designer", Title: "Designer"},
			request: Request{ID: "fr_1", Kind: requestQuestion, Ask: "Which colour?"},
			patch:   noBranchYet,
		},
		{
			name: "code",
			card: Card{
				ID: "fc_2", Number: 4, Title: "Login page", Text: "A login page\nwith one field", AcceptWhen: "I can log in",
				Conditions: []string{"migration", "map-change"}, Step: dev.ID, Branch: "factory/4-login", Base: "main", Loops: map[string]int{"qa>" + dev.ID: 1},
				PR: &PullRequest{forgePR: forgePR{URL: "https://git.example/shop/4", State: prOpen, Base: "main"}, Kind: "github"},
			},
			step:    dev.ID,
			agent:   Agent{ID: "fa_1", Name: "Dev", Roles: []string{"developer"}, Instructions: "Write the code to the plan."},
			had:     true,
			notes:   []Note{{ID: "n1", Text: "Run the tests first"}},
			pages:   []Page{{Path: "shop/login", Text: "How the login works"}},
			thread:  thread,
			unread:  comments{In: thread[:1]},
			place:   Place{Branch: "main", Path: "/work/shop/.worktrees/4-login", Docs: "/work/shop", Change: Change{Branch: "factory/4-login", Path: "/work/shop/.worktrees/4-login"}},
			swarm:   "Two helpers may work beside you.\n",
			known:   "## Decisions and documents\nNo new colours\n",
			council: promptCouncil(councilVotes, ruleMajority, "designer", "qa", "security"),
			seat:    seat{Role: "designer", Title: "Designer", BoardTexts: true},
			request: Request{ID: "fr_2", Kind: requestGate, Step: dev.ID},
			forUser: true,
			stat:    DiffStat{Files: 1, Added: 3, Removed: 1},
			patch:   "+login",
		},
		{
			name: "part",
			card: Card{
				ID: "fc_2.1", Number: 4, Title: "The field", Text: "One field", Step: dev.ID, Branch: "factory/4.1-field", Base: "factory/4-login",
				Part: &Part{Parent: "fc_2", N: 1, Files: []string{"login"}, Lines: 200}, Kept: &Kept{Request: "fr_9", Note: "still needed", At: at},
			},
			step:    dev.ID,
			agent:   Agent{ID: "fa_1", Name: "Dev", Roles: []string{"developer"}},
			thread:  thread[2:],
			unread:  comments{Left: thread[:1]},
			place:   Place{Branch: "factory/4-login"},
			council: promptCouncil(councilVotes, ruleAll, "qa", "designer"),
			seat:    seat{Role: "qa", Title: "QA"},
			request: Request{ID: "fr_3", Kind: requestGate, Step: dev.ID},
			patch:   noDiffYet,
		},
	}
}
