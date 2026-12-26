package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/plural"
)

const (
	askPrefix = "boardask/"

	askKindNew = "board-new"
	askKindOn  = "board-on"

	askYes = "yes"
	askNo  = "no"

	askPending  = "pending"
	askNotReady = "notReady"

	askNext       = "The user got a card with this question. End your turn; Clubmate prompts you with the answer."
	askFix        = "The board cannot be switched on yet and the user was not asked. Fix these problems, then ask again."
	settleTimeout = 25 * time.Second
	settleRetry   = 30 * time.Second
	maxUnknown    = 20
	closedText    = "the session is closed"
)

var (
	errAskSession = errors.New("only an agent session of Clubmate can ask the user for this: this call names no session")
	errAskDone    = errors.New("this answer was used already")
)

type boardAsk struct {
	ID        string                  `json:"id"`
	Kind      string                  `json:"kind"`
	Session   string                  `json:"session"`
	Board     Board                   `json:"board"`
	Edit      int                     `json:"edit,omitempty"`
	Unknown   []string                `json:"unknown,omitempty"`
	Fallbacks []fallbackChange        `json:"fallbacks,omitempty"`
	Result    string                  `json:"result,omitempty"`
	At        time.Time               `json:"at"`
	Card      agentsapi.PluginAskArgs `json:"card"`
}

type askReply struct {
	Status string      `json:"status"`
	Next   string      `json:"next"`
	Items  []TrialItem `json:"items,omitempty"`
}

func (a *app) askNew(ctx context.Context, cmd pluginsdk.CommandRun, b Board, unknown []string) (any, error) {
	b.ID, b.Title = id.New("fb"), oneLine(b.Title)
	unknown = shortNames(unknown)
	return a.openAsk(ctx, cmd, boardAsk{Kind: askKindNew, Board: b, Unknown: unknown}, agentsapi.PluginAskArgs{
		Title:   fmt.Sprintf("Create the board “%s”?", plainName(b.Title)),
		Text:    askNewText(b, unknown, a.namesOf(cmd.WorkspaceID)),
		Caption: "It starts as a draft: no card runs on it until you switch it on.",
		Options: askOptions("Create the board", "Don't create"),
	})
}

func (a *app) askOn(ctx context.Context, cmd pluginsdk.CommandRun, args boardEditArgs) (any, error) {
	ws := cmd.WorkspaceID
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if err := checkEdit(b, cmd, args.Edit); err != nil {
		return nil, a.editError(ctx, cmd, err)
	}
	if b.Live && b.Pending == nil {
		return nil, errNoPending
	}
	if err := a.store.mayWrite(ctx, ws, b.ID); err != nil {
		return nil, err
	}
	if items := a.trialItems(ctx, ws, switchTarget(b)); len(items) > 0 {
		return askReply{Status: askNotReady, Next: askFix, Items: items}, nil
	}
	name := plainName(b.Title)
	title := fmt.Sprintf("Switch on the board “%s”?", name)
	if b.Live {
		title = fmt.Sprintf("Switch on the change of “%s”?", name)
	}
	return a.openAsk(ctx, cmd, boardAsk{Kind: askKindOn, Board: Board{ID: b.ID, Title: name}, Edit: b.Edit}, agentsapi.PluginAskArgs{
		Title:   title,
		Text:    askOnText(b, a.store.cards(ws, b.ID), a.namesOf(ws)),
		Caption: "Yes switches on exactly this edit. If the board changes first, nothing is switched on.",
		Options: askOptions("Switch on", "Don't switch on"),
	})
}

func (a *app) openAsk(ctx context.Context, cmd pluginsdk.CommandRun, ask boardAsk, card agentsapi.PluginAskArgs) (any, error) {
	if cmd.Caller == "" {
		return nil, errAskSession
	}
	ws := cmd.WorkspaceID
	ask.ID, ask.Session, ask.At = id.New("ba"), cmd.Caller, a.now()
	card.Session, card.Request, card.Kind = ask.Session, ask.ID, ask.Kind
	ask.Card = card
	defer a.lockAsk(ask.ID)()
	if err := a.store.h.StorageSet(ctx, askKey(ws, ask.ID), ask); err != nil {
		return nil, err
	}
	reply, err := a.exec.AskUser(ctx, ws, ask.Card)
	if err != nil {
		if a.exec.ForgetAsk(context.WithoutCancel(ctx), ws, ask.Session, ask.ID) != nil {
			return askReply{Status: askPending, Next: askNext}, nil
		}
		a.dropAsk(ctx, ws, ask)
		return nil, fmt.Errorf("ask the user: %w", err)
	}
	if reply.State == agentsapi.AskRefused {
		a.dropAsk(ctx, ws, ask)
		return nil, errors.New(reply.Why)
	}
	return askReply{Status: askPending, Next: askNext}, nil
}

func (a *app) resumeAsks() {
	if a.pl == nil {
		return
	}
	a.pl.wg.Go(func() {
		keys, err := a.store.h.StorageList(a.pl.bg, askPrefix)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: list the open board questions: %v\n", err)
			return
		}
		for _, key := range keys {
			if ws, ask, ok := strings.Cut(strings.TrimPrefix(key, askPrefix), "/"); ok {
				a.settleSoon(ws, ask)
			}
		}
	})
}

func (a *app) settleSoon(ws, askID string) {
	a.pl.wg.Go(func() {
		for !a.settleAsk(a.pl.bg, ws, askID) {
			select {
			case <-a.pl.bg.Done():
				return
			case <-time.After(settleRetry):
			}
		}
	})
}

func (a *app) settleAsk(ctx context.Context, ws, askID string) (done bool) {
	ctx, cancel := context.WithTimeout(withAction(ctx), settleTimeout)
	defer cancel()
	defer a.lockAsk(askID)()
	var ask boardAsk
	if ok, err := a.store.h.StorageGet(ctx, askKey(ws, askID), &ask); err != nil || !ok {
		a.logAsk(askID, "read", err)
		return err == nil
	}
	if err := a.store.ensure(ctx, ws); err != nil {
		a.logAsk(askID, "load the boards for", err)
		return false
	}
	reply, err := a.exec.AskUser(ctx, ws, ask.Card)
	if err != nil {
		a.logAsk(askID, "read the answer to", err)
		return false
	}
	switch reply.State {
	case agentsapi.AskWaiting:
		return true
	case agentsapi.AskAnswered:
		text := a.useAnswer(ctx, ws, ask, reply)
		if ctx.Err() != nil {
			return false
		}
		if err := a.exec.Prompt(ctx, ws, reply.Session, text); err != nil && !strings.Contains(err.Error(), closedText) {
			a.logAsk(askID, "tell the session the answer to", err)
			return false
		}
	}
	a.dropAsk(ctx, ws, ask)
	if reply.State != agentsapi.AskRefused {
		a.logAsk(askID, "withdraw", a.exec.ForgetAsk(context.WithoutCancel(ctx), ws, ask.Session, ask.ID))
	}
	a.poke(ws)
	return true
}

func (a *app) useAnswer(ctx context.Context, ws string, ask boardAsk, reply agentsapi.PluginAskReply) string {
	yes := reply.Answer == askYes
	switch {
	case ask.Kind == askKindFallbacks:
		return a.fallbacksAsked(ctx, ws, ask, yes)
	case !yes && ask.Kind == askKindNew:
		return fmt.Sprintf("The user said no: the board %q was not created. Do not ask again until the user writes about it.", ask.Board.Title)
	case !yes:
		return fmt.Sprintf("The user said no: edit %d of the board %q (%s) was not switched on. Do not ask again until the user writes about it.", ask.Edit, ask.Board.Title, ask.Board.ID)
	case ask.Kind == askKindNew:
		return a.createAsked(ctx, ws, ask, reply)
	}
	return a.switchAsked(ctx, ws, ask, reply)
}

func (a *app) createAsked(ctx context.Context, ws string, ask boardAsk, reply agentsapi.PluginAskReply) string {
	b, err := a.addBoard(ctx, ws, ask.Board, Editor{By: Address(sessionPrefix + reply.Session), At: a.now()})
	if err != nil {
		return fmt.Sprintf("The user said yes, but the board %q was not created: %v. Tell the user and ask again.", ask.Board.Title, err)
	}
	run, err := a.exec.Adopt(ctx, ws, reply.Session, reply.Agent)
	if err == nil {
		a.bindWriter(ctx, ws, run, b.ID)
	}
	a.logAsk(ask.ID, "make the session the Board writer for", err)
	unknown := ""
	if len(ask.Unknown) > 0 {
		unknown = fmt.Sprintf(" The team has no %q: those places are not filled.", ask.Unknown)
	}
	return fmt.Sprintf("The user said yes: the board %q (%s) is there as a draft, at edit %d.%s You are its Board writer: writes to the draft need no more questions. When it is ready, ask the user to switch it on with factory_board_on.\n\n%s", b.Title, b.ID, b.Edit, unknown, writerGuide())
}

func (a *app) switchAsked(ctx context.Context, ws string, ask boardAsk, reply agentsapi.PluginAskReply) string {
	refused := func(why string) string {
		return fmt.Sprintf("The user said yes, but the board %q (%s) was not switched on: %s. Tell the user why; when it is right, ask again with factory_board_on.", ask.Board.Title, ask.Board.ID, strings.TrimSuffix(why, "."))
	}
	b, ok := a.store.board(ws, ask.Board.ID)
	if !ok {
		return refused(errBoardNotFound.Error())
	}
	if b.OnAsk != ask.ID && b.Edit == ask.Edit {
		if items := a.trialItems(ctx, ws, switchTarget(b)); len(items) > 0 {
			return refused("it is not ready any more: " + trialText(items))
		}
	}
	on, _, err := a.switchOn(ctx, ws, ask.Board.ID, Editor{By: userLocal, At: a.now()}, &ask.Edit, ask.ID)
	if errors.Is(err, errAskDone) {
		on, err = b, nil
	}
	if err != nil {
		return refused(a.editError(ctx, pluginsdk.CommandRun{WorkspaceID: ws, Caller: reply.Session}, err).Error())
	}
	return fmt.Sprintf("The user said yes: the board %q (%s) is live, version %d.", on.Title, on.ID, on.Version)
}

func (a *app) dropAsk(ctx context.Context, ws string, ask boardAsk) {
	a.logAsk(ask.ID, "forget", a.store.h.StorageDelete(context.WithoutCancel(ctx), askKey(ws, ask.ID)))
}

func (a *app) lockAsk(askID string) func() {
	l, _ := a.asking.LoadOrStore(askID, &sync.Mutex{})
	mu, _ := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (a *app) logAsk(askID, what string, err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: %s the board question %s: %v\n", what, askID, err)
	}
}

func askKey(ws, askID string) string {
	return askPrefix + ws + "/" + askID
}

func askOptions(yes, no string) []agentsapi.AskOption {
	return []agentsapi.AskOption{{ID: askYes, Label: yes, Kind: agentsapi.AskAllow}, {ID: askNo, Label: no, Kind: agentsapi.AskReject}}
}

func shortNames(names []string) []string {
	out := make([]string, 0, maxUnknown+1)
	for i, n := range names {
		if i == maxUnknown {
			return append(out, plural.N(len(names)-i, "more name"))
		}
		out = append(out, clip(plainName(n), maxAgentName))
	}
	return out
}

func switchTarget(b Board) Board {
	if b.Pending != nil {
		return *b.Pending
	}
	return b
}

func switchChanges(b Board, name namer) []boardChange {
	switch {
	case b.Pending != nil && (b.Live || b.Version > 0):
		return boardChanges(b, *b.Pending, name)
	case b.Version > 0:
		return nil
	}
	return boardChanges(blankBoard(), b, name)
}

func askNewText(b Board, unknown []string, name namer) string {
	lines := []string{
		"Name: " + b.Title,
		"Repository: " + cmp.Or(b.Repo, "the first folder of the workspace"),
		"Base branch: " + cmp.Or(b.Base, "not set: a card starts from the local default branch and lands into "+defaultBase),
	}
	blank := blankBoard()
	blank.Base = b.Base
	changes := askLines(boardChanges(blank, b, name))
	if len(changes) == 0 {
		changes = []string{"No steps yet"}
	}
	lines = append(lines, changes...)
	if len(unknown) > 0 {
		lines = append(lines, "Not on your team, so not filled: "+strings.Join(unknown, ", "))
	}
	return cardText(lines)
}

func askOnText(b Board, cards []Card, name namer) string {
	changes := switchChanges(b, name)
	var touched []string
	if b.Pending != nil {
		titles := map[string]string{}
		for _, c := range cards {
			titles[c.ID] = c.Title
		}
		for _, i := range impact(b, *b.Pending, cards) {
			if i.Kind != impactKeeps {
				touched = append(touched, "Card #"+strconv.Itoa(i.Number)+" "+plainName(titles[i.Card])+": "+impactText(b, i))
			}
		}
	}
	lines := []string{
		fmt.Sprintf("%s · edit %d", plainName(b.Title), b.Edit),
		plural.N(len(changes), "change") + " · " + plural.N(len(touched), "card") + " affected",
	}
	if len(changes) == 0 {
		lines[1] = "No change waits: it goes on with the setup it has now"
	}
	return cardText(append(append(lines, askLines(changes)...), touched...))
}

func cardText(lines []string) string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, oneLine(l))
	}
	return strings.Join(out, "\n")
}

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func trialText(items []TrialItem) string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, oneLine(strings.TrimPrefix(i.Step+": "+i.Problem, ": ")))
	}
	return strings.Join(out, "; ")
}
