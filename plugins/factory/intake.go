package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const (
	viaCron     = "cron"
	viaTriggers = "triggers"
	viaAgents   = "agents"

	maxTitle = 200
	maxText  = backlogapi.MaxCardText
)

var (
	errOriginOnly       = errors.New("invalid_params: only the cron plugin may set cronJob, only the triggers plugin may set trigger, and only they may set from")
	errNeedsOrigin      = errors.New("invalid_params: a card from the cron plugin needs cronJob, and a card from the triggers plugin needs trigger")
	errPluginCard       = errors.New("only the user, an agent session, the cron plugin and the triggers plugin add cards")
	errAutomationOff    = errors.New("this board does not accept cards from automation")
	errDraftBoard       = errors.New("this board is a draft: it takes only your own cards until you switch it on")
	errNoSteps          = errors.New("this board has no steps yet")
	errTitleNeeded      = errors.New("invalid_params: title is required")
	errTitleLong        = fmt.Errorf("invalid_params: title is longer than %d characters", maxTitle)
	errTextLong         = fmt.Errorf("invalid_params: text is longer than %d characters", maxText)
	errUserOnlyBoardNew = errors.New("only the user can create a board; an agent session of Clubmate asks them with factory_board_new")
	errUserOnlySetting  = errors.New("only the user can change a board's automation settings")
)

type cardAddArgs struct {
	Board   string `json:"board"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	CronJob string `json:"cronJob"`
	Trigger string `json:"trigger"`
	From    string `json:"from"`
	Base    string `json:"base"`

	After []addAfter `json:"after"`
}

type automationArgs struct {
	Board  string `json:"board"`
	On     *bool  `json:"on"`
	PerDay *int   `json:"perDay"`
}

const maxPerDay = 1000

type cardAdded struct {
	Card
	Text string   `json:"text"`
	Done []string `json:"done,omitempty"`
}

func cardAddCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args cardAddArgs) (any, error) {
	by, automation, err := origin(ctx, cmd, args)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(args.Title)
	switch {
	case title == "":
		return nil, errTitleNeeded
	case len([]rune(title)) > maxTitle:
		return nil, errTitleLong
	case len([]rune(args.Text)) > maxText:
		return nil, errTextLong
	}
	ws, made := cmd.WorkspaceID, madeBy(cardIDPrefix, cmd)
	at, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if c, ok := a.store.card(ws, made); ok {
		return c, nil
	}
	base := strings.TrimSpace(args.Base)
	if err := a.checkBase(ctx, ws, at.Repo, base, at.Ends == endsPR); err != nil {
		return nil, err
	}
	from := strings.TrimSpace(args.From)
	if from == "" && cmd.Via == "" && cmd.Caller != "" {
		from = a.titles.sessionTitle(ctx, ws, cmd.Caller)
	}
	if err := a.store.mayWrite(ctx, ws); err != nil {
		return nil, err
	}
	who := waitCaller{By: by, User: isHuman(by)}
	asks, err := a.afterAsks(ctx, ws, args.After, who)
	if err != nil {
		return nil, err
	}
	unlock := sync.OnceFunc(a.store.lock(ws))
	defer unlock()
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	if len(b.Steps) == 0 {
		return nil, errNoSteps
	}
	if err := mayEnter(ctx, b, b.Steps[0].ID); err != nil {
		return nil, err
	}
	day := a.now().Format(time.DateOnly)
	taken := 0
	if automation {
		if taken, err = a.checkAutomation(ctx, ws, b, day); err != nil {
			return nil, err
		}
	}
	card := Card{
		ID:           made,
		Board:        b.ID,
		Title:        title,
		Text:         args.Text,
		Base:         base,
		Step:         b.Steps[0].ID,
		State:        stateQueued,
		Requester:    actorOf(ctx),
		BroughtBy:    by,
		From:         from,
		BoardVersion: b.Version,
		Since:        a.now(),
	}
	done, err := a.recordAfter(ws, &card, b, who, asks)
	if err != nil {
		return nil, err
	}
	c, err := a.store.addCardLocked(ctx, ws, card)
	if err != nil {
		return nil, err
	}
	if automation {
		if err := a.store.setAutoCount(ctx, ws, b.ID, day, taken+1); err != nil {
			fmt.Fprintf(os.Stderr, "factory: store the automation count of %s: %v\n", b.ID, err)
		}
	}
	unlock()
	if len(asks) == 0 {
		return c, nil
	}
	a.tellWaits(ctx, ws, c, b, by, c.After)
	reply := a.waitReply(ws, c, b, who, done)
	return cardAdded{Card: c, Text: reply.Text, Done: reply.Done}, nil
}

func (a *app) checkAutomation(ctx context.Context, ws string, b Board, day string) (int, error) {
	if !b.Live {
		return 0, errDraftBoard
	}
	if !b.Automation.On {
		return 0, errAutomationOff
	}
	taken, err := a.store.autoCount(ctx, ws, b.ID, day)
	if err != nil {
		return 0, err
	}
	if taken >= b.Automation.PerDay {
		return 0, fmt.Errorf("this board took its %d automation cards today", b.Automation.PerDay)
	}
	if taken == 0 {
		a.store.pruneAuto(ctx, ws, b.ID, day)
	}
	return taken, nil
}

func automationCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args automationArgs) (any, error) {
	if !isUser(cmd) {
		return nil, errUserOnlySetting
	}
	if args.PerDay != nil && (*args.PerDay < 1 || *args.PerDay > maxPerDay) {
		return nil, fmt.Errorf("invalid_params: perDay must be from 1 to %d", maxPerDay)
	}
	ws := cmd.WorkspaceID
	b, err := a.store.mutateBoard(ctx, ws, args.Board, a.editorOf(ctx, cmd), func(b *Board) error {
		args.set(b)
		if b.Pending != nil {
			args.set(b.Pending)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	today, err := a.store.autoCount(ctx, ws, b.ID, a.now().Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return map[string]any{"on": b.Automation.On, "perDay": b.Automation.PerDay, "today": today}, nil
}

func (args automationArgs) set(b *Board) {
	if args.On != nil {
		b.Automation.On = *args.On
	}
	if args.PerDay != nil {
		b.Automation.PerDay = *args.PerDay
	}
}

func origin(ctx context.Context, cmd pluginsdk.CommandRun, args cardAddArgs) (by Address, automation bool, err error) {
	switch cmd.Via {
	case viaCron:
		if args.CronJob == "" || args.Trigger != "" {
			return "", false, errNeedsOrigin
		}
		return Address(addrCron + ":" + args.CronJob), true, nil
	case viaTriggers:
		if args.Trigger == "" || args.CronJob != "" {
			return "", false, errNeedsOrigin
		}
		return Address(addrTrigger + ":" + args.Trigger), true, nil
	case "", pluginsdk.ViaRemote, pluginsdk.ViaCore:
	default:
		return "", false, errPluginCard
	}
	if args.CronJob != "" || args.Trigger != "" || args.From != "" {
		return "", false, errOriginOnly
	}
	switch {
	case cmd.Caller != "":
		return Address(addrSession + ":" + cmd.Caller), true, nil
	case cmd.Agent:
		return Address(addrSession + ":agent"), true, nil
	}
	return actorOf(ctx), false, nil
}

func isRelayedUser(cmd pluginsdk.CommandRun, request string) bool {
	return isUser(cmd) || cmd.Via == viaAgents && cmd.Caller == "" && !cmd.Agent && request != ""
}

// isUser says that a person pressed or typed this: the owner, or a signed-in person whose right the core and mayCommand checked.
func isUser(cmd pluginsdk.CommandRun) bool {
	return cmd.IsOwner() || isGuest(cmd)
}

// isGuest reads who stands behind the call from the core alone: a plugin that sends the call names itself in Through.
func isGuest(cmd pluginsdk.CommandRun) bool {
	return !cmd.Agent && cmd.Caller == "" && guestPressed(cmd.By) && slices.Contains([]string{"", pluginsdk.ViaCore, pluginsdk.ViaRemote}, cmp.Or(cmd.Through, cmd.Via))
}
