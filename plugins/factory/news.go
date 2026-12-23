package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	newsRev = time.RFC3339Nano

	actGiveBack = "giveBack"
)

var (
	errAwayDoor    = errors.New("only the \"While you were away\" page of the agents plugin runs this")
	errNewsStamp   = errors.New("this card changed since the page was drawn: look at it again")
	errAwayActName = errors.New("invalid_params: act is not one of the card's actions")
)

type News struct {
	Entries []agentsapi.NewsEntry `json:"entries"`
	Notes   []string              `json:"notes,omitempty"`
	Stuck   int                   `json:"stuck,omitempty"`
	Page    string                `json:"stuckPage,omitempty"`
}

func (a *app) sendNews(ctx context.Context, ws string) {
	if !a.store.loaded(ws) {
		return
	}
	news := a.newsOf(ws)
	raw, err := json.Marshal(news)
	if err != nil {
		return
	}
	pl := a.pl
	pl.mu.Lock()
	sent := pl.news[ws]
	pl.mu.Unlock()
	if sent == string(raw) {
		return
	}
	setCtx, cancel := context.WithTimeout(noWait(ctx), needsTimeout)
	defer cancel()
	read, err := a.exec.SetNews(setCtx, ws, news)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: send news of %s: %v\n", ws, err)
		return
	}
	pl.mu.Lock()
	pl.news[ws] = string(raw)
	pl.mu.Unlock()
	for _, r := range read {
		if err := a.newsRead(setCtx, ws, r); err != nil {
			fmt.Fprintf(os.Stderr, "factory: mark the news of %s read: %v\n", ws, err)
			a.forgetNews(ws)
		}
	}
}

func (a *app) forgetNews(ws string) {
	a.pl.mu.Lock()
	defer a.pl.mu.Unlock()
	if ws == "" {
		clear(a.pl.news)
		return
	}
	delete(a.pl.news, ws)
}

func (a *app) newsRead(ctx context.Context, ws string, read agentsapi.NewsRead) error {
	last, ok := a.store.request(ws, read.Rev)
	if !ok || last.Card != read.ID || last.Read || last.Verdict == nil {
		return nil
	}
	_, _, err := a.store.mutateGate(ctx, ws, read.ID, func(_ *Card, put func(Request) Request) error {
		for _, r := range a.store.requestsOf(ws, read.ID) {
			if r.Kind == requestGate && r.Verdict != nil && r.Verdict.ByFallback && !r.Read && !r.Verdict.At.After(last.Verdict.At) {
				r.Read = true
				put(r)
			}
		}
		return nil
	})
	return err
}

func (a *app) newsOf(ws string) News {
	out := News{Entries: []agentsapi.NewsEntry{}}
	for _, l := range a.limitStood(ws) {
		out.Notes = append(out.Notes, limitLine(l))
	}
	boards := map[string]Board{}
	for _, b := range a.runningBoards(ws) {
		boards[b.ID] = b
	}
	settled := a.lastSettled(ws)
	for _, c := range a.store.cards(ws, "") {
		b, ok := boards[c.Board]
		if !ok {
			continue
		}
		if a.stuckCard(ws, b, c) {
			out.Stuck++
			if out.Page == "" {
				out.Page = blockedPage(b.ID)
			}
		}
		if e, ok := a.newsEntry(ws, b, c, settled[c.ID]); ok {
			out.Entries = append(out.Entries, e)
		}
	}
	slices.SortFunc(out.Entries, func(x, y agentsapi.NewsEntry) int {
		return cmp.Or(x.At.Compare(y.At), cmp.Compare(x.Number, y.Number))
	})
	return out
}

func (a *app) lastSettled(ws string) map[string]Request {
	last := map[string]Request{}
	for _, r := range a.store.allRequests(ws) {
		if r.Kind != requestGate || r.Verdict == nil || !r.Verdict.ByFallback || r.GivenBack || r.Read {
			continue
		}
		if old, ok := last[r.Card]; !ok || r.Verdict.At.After(old.Verdict.At) {
			last[r.Card] = r
		}
	}
	return last
}

func (a *app) runningBoards(ws string) []Board {
	return slices.DeleteFunc(a.store.boards(ws), func(b Board) bool { return a.stoppedHere(ws, b.ID) })
}

func stopped(state string) bool {
	return state == stateBlocked || state == stateCapReached
}

func (a *app) newsEntry(ws string, b Board, c Card, settled Request) (agentsapi.NewsEntry, bool) {
	e := agentsapi.NewsEntry{ID: c.ID, Number: c.Number, Title: c.Title}
	if c.Landing != nil {
		e.Commit = c.Landing.Commit
	}
	switch {
	case stopped(c.State):
		if c.Stopped.IsZero() {
			return e, false
		}
		e.Group, e.Rev, e.At = agentsapi.NewsBroken, c.Stopped.UTC().Format(newsRev), c.Stopped
		e.Text, e.Acts = brokenText(b, c), brokenActs(b, c)
	case c.State == stateParts:
		s := a.swarmOf(ws, b, c)
		if s.Bad == nil || s.Bad.Stopped.IsZero() {
			return e, false
		}
		e.Group, e.Rev, e.At = agentsapi.NewsBroken, s.Bad.ID+"/"+s.Bad.Stopped.UTC().Format(newsRev), s.Bad.Stopped
		e.Text = s.badText()
	case settled.ID != "":
		e.Group, e.Rev, e.At = agentsapi.NewsDecided, settled.ID, settled.Verdict.At
		e.Text = a.settledText(ws, b, settled)
		switch now := a.newsNow(ws, b, c); {
		case e.Commit != "":
		case approvedMerge(b, settled):
			e.Text += landingText(c)
		case now != "":
			e.Text += " · " + now
		}
		if a.canTakeBack(ws, b, c, settled) {
			e.Acts = []agentsapi.NewsAct{{ID: actGiveBack, Label: labelTakeBack, Icon: "arrow.uturn.backward", Caption: "The gate asks you again", Hint: "the gate asks you again", Key: "g"}}
		}
	case c.State == stateDone && e.Commit == "" && !c.Since.IsZero():
		e.Group, e.Rev, e.At = agentsapi.NewsFinished, "done/"+c.Since.UTC().Format(newsRev), c.Since
	default:
		return e, false
	}
	return e, true
}

func brokenText(b Board, c Card) string {
	s, _ := stepOf(b, c.Step)
	step := cmp.Or(s.Title, c.Step)
	if c.State == stateCapReached {
		return "Stuck at " + step + keySeparator + whyOutOfRounds + " · also waits for you"
	}
	return "Stuck at " + step + " · " + cmp.Or(c.Why, "no reason given")
}

func approvedMerge(b Board, r Request) bool {
	s, ok := stepOf(b, r.Step)
	return ok && isFinal(s) && r.Verdict.Kind == verdictApprove
}

func (a *app) canTakeBack(ws string, b Board, c Card, r Request) bool {
	if c.Landing != nil && c.Landing.Commit != "" {
		return false
	}
	if !approvedMerge(b, r) {
		return true
	}
	last, ok := a.finalYes(ws, c)
	return ok && last.ID == r.ID
}

func (a *app) settledText(ws string, b Board, r Request) string {
	who := a.whoName(ws, r.Verdict.By)
	if r.Verdict.Ran != "" {
		who = shortWho(r.Verdict.By, who) + " not available · " + titleCase(r.Verdict.Ran)
	}
	if approvedMerge(b, r) {
		return shortWho(r.Verdict.By, who) + " approved the merge"
	}
	s, _ := stepOf(b, r.Step)
	return who + " " + verdictVerb(r.Verdict.Kind) + " the " + cmp.Or(s.Title, r.Step) + " gate"
}

func verdictVerb(kind string) string {
	switch kind {
	case verdictApprove:
		return "approved"
	case verdictRevise:
		return "asked for a revision of"
	case verdictSendBack:
		return "sent back"
	}
	return kind
}

func landingText(c Card) string {
	switch l := c.Landing; {
	case l == nil:
		return ""
	case l.Commit != "":
		return " · landed"
	case l.Asked:
		return " · landing now"
	case l.Go:
		return " · waits to land"
	}
	return ""
}

func (a *app) newsNow(ws string, b Board, c Card) string {
	s, _ := stepOf(b, c.Step)
	step := cmp.Or(s.Title, c.Step)
	if line := a.councilLine(ws, c); line != "" {
		return step + " · " + line
	}
	switch c.State {
	case stateWorking:
		if cl, ok := a.store.claim(ws, c.ID); ok {
			return a.whoName(ws, cl.Agent) + " works on it now"
		}
		return step + " works on it now"
	case stateQueued:
		return step + " is next"
	case stateAsksYou, stateWaitsForApproval:
		return step + " waits for you"
	case stateWaitsForLimit:
		return step + " waits for the limit"
	case stateWaitsForCard:
		return step + " waits for another card"
	}
	return ""
}

func brokenActs(b Board, c Card) []agentsapi.NewsAct {
	number := "#" + strconv.Itoa(c.Number)
	again := "More rounds"
	if stuckOnPR(c) {
		again = tryAgainLabel(1)
	}
	acts := []agentsapi.NewsAct{
		{ID: actMoreRounds, Label: again, Icon: "arrow.clockwise", Caption: "The agents try this step again", Hint: "the agents try this step again", Key: "opt+1"},
		{ID: actByHand, Label: "Take it by hand", Icon: "hand.raised", Caption: "The agents stop, you do this step", Hint: "they stop, you do this step", Key: "opt+2"},
	}
	if _, ok := backToAnalyst(b); ok {
		acts = append(acts, agentsapi.NewsAct{ID: actToAnalyst, Label: "To the Analyst", Icon: "arrow.uturn.backward", Caption: "The card goes back to the Analyst step", Hint: "the card goes back to the Analyst step", Key: "opt+3"})
	}
	return append(acts, agentsapi.NewsAct{ID: actWontDo, Label: "Won't do", Icon: "xmark", Caption: "The card goes to the archive", Hint: "the card goes to the archive", Key: "w", Confirm: "Archive " + number + " as won't do?"})
}

func backToAnalyst(b Board) (string, bool) {
	i := slices.IndexFunc(b.Steps, byAnalyst)
	if i < 0 {
		return "", false
	}
	return b.Steps[i].ID, true
}

func fromAwayPage(cmd pluginsdk.CommandRun) bool {
	return cmd.Via == viaAgents && !cmd.Agent && cmd.Caller == ""
}

func awayActCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.AwayAct) (any, error) {
	if !fromAwayPage(cmd) {
		return nil, errAwayDoor
	}
	user := cmd
	user.Via = ""
	ws := cmd.WorkspaceID
	c, ok := a.store.card(ws, args.Card)
	if !ok {
		return nil, errCardNotFound
	}
	b, ok := a.store.board(ws, c.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if err := a.still(ctx, ws, b.ID); err != nil {
		return nil, err
	}
	e, ok := a.newsEntry(ws, b, c, a.lastSettled(ws)[c.ID])
	if !ok || strings.TrimSpace(args.Rev) == "" || e.Rev != args.Rev {
		return nil, errNewsStamp
	}
	if !slices.ContainsFunc(e.Acts, func(act agentsapi.NewsAct) bool { return act.ID == args.Act }) {
		return nil, errAwayActName
	}
	if args.Act == actGiveBack {
		return giveBackCommand(a, ctx, user, cardArgs{Card: c.ID})
	}
	return brokenCommand(a, ctx, user, brokenArgs{Card: c.ID, Act: args.Act})
}
