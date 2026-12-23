package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/backlogapi"
)

const commandTimeout = 10 * time.Second

type app struct {
	h       *pluginsdk.Host
	pub     publisher
	titles  sessionTitles
	exec    Executor
	local   *localExecutor
	store   *store
	tl      *timeline
	now     func() time.Time
	runOf   func(ws, session string) (string, bool)
	folders func(ctx context.Context, ws string) []string
	docDirs func(ctx context.Context, ws string) []string
	host    hostCalls
	pl      *puller
	notes   *noteCache
	spends  *spendReader
	awayMu  sync.Mutex
	answers sync.Map

	riskWait time.Duration

	reviewTree func(card string) (string, bool)
	ui         *screenUI
	uiHost     uiHost
}

type commandFunc func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error)

var commands = map[string]commandFunc{
	cmdid.FactoryBoards:      typed(boardsCommand),
	cmdid.FactoryBoardNew:    withArgs(boardNewCommand),
	cmdid.FactoryBoard:       withArgs(boardCommand),
	cmdid.FactoryCardAdd:     withArgs(cardAddCommand),
	cmdid.FactoryAutomation:  withArgs(automationCommand),
	cmdid.FactoryCard:        withArgs(cardCommand),
	cmdid.FactoryCards:       withArgs(cardsCommand),
	cmdid.FactoryNames:       namesCommand,
	cmdid.FactoryMove:        withArgs(moveCommand),
	cmdid.FactoryCardSet:     withArgs(cardSetCommand),
	cmdid.FactoryBoardWrite:  withArgs(boardWriteCommand),
	cmdid.FactoryBoardOn:     withArgs(boardOnCommand),
	cmdid.FactoryBoardOff:    withArgs(boardOffCommand),
	cmdid.FactoryTrial:       withArgs(trialCommand),
	cmdid.FactoryGateAnswer:  withArgs(gateAnswerCommand),
	cmdid.FactoryVerdict:     withArgs(verdictCommand),
	cmdid.FactoryGiveBack:    withArgs(giveBackCommand),
	cmdid.FactoryMarkRead:    withArgs(markReadCommand),
	cmdid.FactoryExport:      withArgs(exportCommand),
	cmdid.FactoryImport:      withArgs(importCommand),
	cmdid.FactoryAgents:      typed(agentsCommand),
	cmdid.FactoryAgentWrite:  withArgs(agentWriteCommand),
	cmdid.FactoryAgentDelete: withArgs(agentDeleteCommand),
	cmdid.FactoryFill:        withArgs(fillCommand),
	cmdid.FactoryStepDone:    withArgs(stepDoneCommand),
	cmdid.FactoryReviewOpen:  withArgs(reviewOpenCommand),
	cmdid.FactoryReviewSend:  withArgs(reviewSendCommand),
	cmdid.FactoryMemoryNote:  withArgs(memoryNoteCommand),
	cmdid.FactoryReveal:      withArgs(revealCommand),
	cmdid.FactoryRetro:       withArgs(retroCommand),
	cmdid.FactoryRetroApply:  withArgs(retroApplyCommand),
	cmdid.FactoryRetroUndo:   withArgs(retroUndoCommand),
	cmdid.FactoryRetroAccept: withArgs(retroAcceptCommand),

	cmdid.FactoryThreadPost:      withArgs(threadPostCommand),
	cmdid.FactoryThread:          withArgs(threadCommand),
	cmdid.FactoryIdea:            withArgs(ideaCommand),
	cmdid.FactoryPlaces:          withArgs(placesCommand),
	cmdid.FactoryCardWrite:       withArgs(cardWriteCommand),
	cmdid.FactoryBoardTalk:       withArgs(boardTalkCommand),
	cmdid.FactoryCardFromBacklog: withArgs(cardFromBacklogCommand),
	cmdid.FactoryCardEnd:         withArgs(cardEndCommand),
	cmdid.FactoryAnswer:          withArgs(answerCommand),
	cmdid.FactoryAway:            withArgs(awayCommand),
	cmdid.FactoryRevert:          withArgs(revertCommand),
	cmdid.FactoryMayLand:         withArgs(mayLandCommand),
	cmdid.FactoryMergeSet:        withArgs(mergeSetCommand),
	cmdid.FactoryBroken:          withArgs(brokenCommand),
	cmdid.FactoryMorning:         typed(morningCommand),
	cmdGateApply:                 withArgs(gateApplyCommand),
}

var readOnly = []string{cmdid.FactoryBoards, cmdid.FactoryBoard, cmdid.FactoryReveal, cmdid.FactoryCard, cmdid.FactoryCards, cmdid.FactoryTrial, cmdid.FactoryAgents, cmdid.FactoryThread, cmdid.FactoryMorning, cmdid.FactoryNames, cmdid.FactoryPlaces}

func main() {
	a := &app{now: time.Now}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.command, BusEvent: a.busEvent, UIEvent: a.uiEvent, Shutdown: a.shutdown})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.h = h
	a.pub = h
	a.local = newLocalExecutor(h, a.now)
	a.titles = a.local
	a.reviewTree = a.local.Worktree
	a.wire(a.local, h)
	a.store = newStore(h, a.now)
	a.folders = hostFolders(h)
	a.docDirs = hostDocDirs(h)
	a.tl = newTimeline(h, a.now, a.boardOf)
	if err := a.local.load(ctx); err != nil {
		return err
	}
	ready, err := h.Publish(ctx, h.PluginID()+".ready", nil)
	if err != nil {
		return err
	}
	if err := a.local.subscribe(ctx, h, ready.Seq); err != nil {
		return err
	}
	for _, topic := range []string{contract.TopicUIScreen, contract.TopicUIOpened, memoryReadyTopic, backlogapi.TopicReady} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	a.uiHost = sdkUI{h}
	h.Screen(routeHome, a.homeScreen)
	h.Screen(routePage, a.pageScreen)
	h.OnClose(routePage, a.pageClosed)
	a.startLoop()
	return nil
}

func (a *app) wire(exec Executor, host hostCalls) {
	a.exec = exec
	a.host = host
	a.runOf = func(_, session string) (string, bool) { return exec.RunOf(session) }
	if t, ok := exec.(sessionTitles); ok {
		a.titles = t
	}
	a.startWork()
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	if a.uiBusEvent(ctx, ev) {
		return
	}
	if ev.Topic == memoryReadyTopic {
		if ev.Source == memorySource {
			a.memoryReady()
		}
		return
	}
	a.spendEvent(ev)
	if ev.Topic == backlogapi.TopicReady {
		if ev.Source == backlogSource {
			a.forgetSync()
		}
		return
	}
	a.local.busEvent(ctx, ev)
}

func (a *app) shutdown(context.Context, *pluginsdk.Host) {
	a.stopWork()
	a.local.close()
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	fn, ok := commands[cmd.ID]
	if !ok {
		return nil, fmt.Errorf("unknown command %q", cmd.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	if err := a.store.ensure(ctx, cmd.WorkspaceID); err != nil {
		return nil, err
	}
	out, err := fn(a, ctx, cmd)
	if err == nil && !slices.Contains(readOnly, cmd.ID) {
		a.poke(cmd.WorkspaceID)
	}
	return out, err
}

func (a *app) boardOf(ws, card string) (string, bool) {
	c, ok := a.store.card(ws, card)
	return c.Board, ok
}

func withArgs[T any](fn func(*app, context.Context, pluginsdk.CommandRun, T) (any, error)) commandFunc {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		var args T
		if len(cmd.Args) > 0 && string(cmd.Args) != "null" {
			if err := json.Unmarshal(cmd.Args, &args); err != nil {
				return nil, fmt.Errorf("invalid_params: %w", err)
			}
		}
		return fn(a, ctx, cmd, args)
	}
}

func typed(fn func(*app, context.Context, pluginsdk.CommandRun) (any, error)) commandFunc {
	return commandFunc(fn)
}
