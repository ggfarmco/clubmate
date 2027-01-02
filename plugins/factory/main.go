package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
	"clubmate/plugins/internal/wikiapi"
)

const (
	commandTimeout = 10 * time.Second
	writeTimeout   = 25 * time.Second
	discussLimit   = 50 * time.Second
)

type appState struct {
	h           *pluginsdk.Host
	pub         publisher
	titles      sessionTitles
	exec        Executor
	local       *localExecutor
	store       *store
	tl          *timeline
	now         func() time.Time
	loaded      time.Time
	runOf       func(ctx context.Context, ws, session string) (string, bool)
	folders     func(ctx context.Context, ws string) []string
	docDirs     func(ctx context.Context, ws string) []string
	host        hostCalls
	pl          *puller
	folks       peopleReader
	peopleMoved func(pluginsdk.Event) error
	prs         *prs
	reviews     *reviewReads
	dossiers    *dossier.Module
	notes       *noteCache
	spends      *dueWorkspaces
	refs        *refsFeed
	names       *placeNames
	pins        pins
	days        *dayretro.Module
	seats       *councils.Runner
	dayTalk     *councils.Runner
	answers     sync.Map
	landing     sync.Map
	waking      sync.Map
	sending     sync.Map
	posting     sync.Map
	asking      sync.Map
	asksChecked sync.Map
	writers     sync.Mutex

	talks    sync.Map
	talkMu   sync.Mutex
	talkSent map[string]string

	workspaces func(ctx context.Context) ([]contract.Workspace, error)
	riskWait   time.Duration
	reviewTree func(card string) (string, bool)
	ui         *screenUI
	uiHost     uiHost
	editors    *editorcall.Watcher

	allLoaded atomic.Bool
}

type app struct {
	visit *cardVisit
	me    *reader
	turn  *turn
	*appState
}

type commandFunc func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error)

var commands = map[string]commandFunc{
	cmdid.FactoryAccessBoards:  withArgs(accessBoardsCommand),
	cmdid.FactoryBoards:        typed(boardsCommand),
	cmdid.FactoryBoardsOutside: typed(boardsOutsideCommand),
	cmdid.FactoryBoardNew:      withArgs(boardNewCommand),
	cmdid.FactoryBoard:         withArgs(boardCommand),
	cmdid.FactoryCardAdd:       withArgs(cardAddCommand),
	cmdid.FactoryCardWait:      withArgs(cardWaitCommand),
	cmdid.FactoryAutomation:    withArgs(automationCommand),
	cmdid.FactoryCard:          withArgs(cardCommand),
	cmdid.FactoryCards:         withArgs(cardsCommand),
	cmdid.FactoryNames:         namesCommand,
	cmdid.FactoryMove:          withArgs(moveCommand),
	cmdid.FactoryCardSet:       withArgs(cardSetCommand),
	cmdid.FactoryCloseAnswer:   withArgs(closeAnswerCommand),
	cmdid.FactoryBoardWrite:    withArgs(boardWriteCommand),
	cmdid.FactoryBoardOn:       withArgs(boardOnCommand),
	cmdid.FactoryBoardWithdraw: withArgs(boardWithdrawCommand),
	cmdid.FactoryBoardOff:      withArgs(boardOffCommand),
	cmdid.FactoryTrial:         withArgs(trialCommand),
	cmdid.FactoryGateAnswer:    withArgs(gateAnswerCommand),
	cmdid.FactoryVerdict:       withArgs(verdictCommand),
	cmdid.FactoryGiveBack:      withArgs(giveBackCommand),
	cmdid.FactoryExport:        withArgs(exportCommand),
	cmdid.FactoryImport:        withArgs(importCommand),
	cmdid.FactoryAgents:        typed(agentsCommand),
	cmdid.FactoryAgentWrite:    withArgs(agentWriteCommand),
	cmdid.FactoryFallbacksSet:  withArgs(fallbacksSetCommand),
	cmdid.FactoryAgentDelete:   withArgs(agentDeleteCommand),
	cmdid.FactoryFill:          withArgs(fillCommand),
	cmdid.FactoryStepDone:      withArgs(stepDoneCommand),
	cmdid.FactoryReviewCard:    withArgs(reviewCardCommand),
	cmdid.FactoryOpinion:       withArgs(opinionCommand),
	cmdid.FactoryCouncilSkip:   withArgs(councilSkipCommand),
	cmdid.FactoryReviewOpen:    withArgs(reviewOpenCommand),
	cmdid.FactoryReviewSend:    withArgs(reviewSendCommand),
	cmdid.FactoryMemoryNote:    withArgs(memoryNoteCommand),
	cmdid.FactoryReveal:        withArgs(revealCommand),
	cmdid.FactoryRules:         withArgs(rulesCommand),
	cmdid.FactoryRetro:         withArgs(retroCommand),
	cmdid.FactoryRetroApply:    withArgs(retroApplyCommand),
	cmdid.FactoryRetroUndo:     withArgs(retroUndoCommand),
	cmdid.FactoryRetroAccept:   withArgs(retroAcceptCommand),
	cmdid.FactoryCouncilAnswer: withArgs(councilAnswerCommand),
	cmdid.FactoryDay:           withArgs(dayCommand),
	cmdid.FactoryDayRun:        withArgs(dayRunCommand),
	cmdid.FactoryTidyRun:       withArgs(tidyRunCommand),
	cmdid.FactoryTidyUndo:      withArgs(tidyUndoCommand),

	cmdid.FactoryThreadPost:      withArgs(threadPostCommand),
	cmdid.FactoryThreadAsk:       withArgs(threadAskCommand),
	cmdid.FactoryThread:          withArgs(threadCommand),
	cmdid.FactoryIdea:            withArgs(ideaCommand),
	cmdid.FactoryPlaces:          withArgs(placesCommand),
	cmdid.FactoryCardWrite:       withArgs(cardWriteCommand),
	cmdid.FactoryBoardTalk:       withArgs(boardTalkCommand),
	cmdid.FactoryCardFromBacklog: withArgs(cardFromBacklogCommand),
	cmdid.FactoryCardEnd:         withArgs(cardEndCommand),
	cmdid.FactoryAnswer:          withArgs(answerCommand),
	cmdid.FactoryRevert:          withArgs(revertCommand),
	cmdid.FactoryMayLand:         withArgs(mayLandCommand),
	cmdid.FactoryMayHandoff:      withArgs(mayHandoffCommand),
	cmdid.FactoryMergeSet:        withArgs(mergeSetCommand),
	cmdid.FactoryInstructionsSet: withArgs(instructionsSetCommand),
	cmdid.FactoryCouncilSet:      withArgs(councilSetCommand),
	cmdid.FactoryBranchesSet:     withArgs(branchesSetCommand),
	cmdid.FactoryPROpen:          withArgs(prOpenCommand),
	cmdid.FactoryPRAct:           withArgs(prActCommand),
	cmdid.FactoryPRCheck:         withArgs(prCheckCommand),
	cmdid.FactoryBroken:          withArgs(brokenCommand),
	cmdid.FactoryDecision:        withArgs(decisionCommand),
	cmdid.FactoryAwayAct:         withArgs(awayActCommand),
	cmdid.FactoryPresence:        typed(presenceCommand),
	cmdid.FactoryRefs:            typed(refsCommand),
	cmdid.FactoryAttach:          withArgs(attachCommand),
	cmdid.FactoryDetach:          withArgs(detachCommand),
	cmdid.FactoryDiscuss:         withArgs(discussCommand),
	cmdid.FactoryDiscussResult:   withArgs(discussResultCommand),
	cmdid.FactoryDiscussAnswer:   withArgs(discussionAnswerCommand),
	cmdGateApply:                 withArgs(gateApplyCommand),
}

var readOnly = []string{cmdid.FactoryAccessBoards, cmdid.FactoryBoards, cmdid.FactoryBoardsOutside, cmdid.FactoryBoard, cmdid.FactoryReveal, cmdid.FactoryCard, cmdid.FactoryCards, cmdid.FactoryTrial, cmdid.FactoryAgents, cmdid.FactoryThread, cmdid.FactoryNames, cmdid.FactoryPlaces, cmdid.FactoryRules, cmdid.FactoryDecision, cmdid.FactoryPresence, cmdid.FactoryRefs}

// readsParts are the commands that are not read-only and still take a part: they open its review, name its card in its place, or answer with the refusal in their own form.
var readsParts = []string{cmdid.FactoryReviewCard, cmdid.FactoryReviewOpen, cmdid.FactoryAttach, cmdid.FactoryDetach, cmdid.FactoryMayLand, cmdid.FactoryMayHandoff}

var longer = map[string]time.Duration{cmdid.FactoryPROpen: prOpenLimit, cmdid.FactoryRevert: revertLimit, cmdid.FactoryDiscuss: discussLimit}

func main() {
	a := &app{appState: &appState{now: time.Now, loaded: time.Now()}}
	pluginsdk.Main(pluginsdk.Plugin{Init: a.init, Command: a.answer, BusEvent: a.busEvent, Shutdown: a.shutdown})
}

func (a *app) init(ctx context.Context, h *pluginsdk.Host) error {
	a.h = h
	a.pub = h
	a.local = newLocalExecutor(h, a.now)
	a.local.onLine = a.lineMoved
	a.titles = a.local
	a.reviewTree = a.local.Worktree
	a.wire(a.local, h)
	a.store = newStore(h, a.now)
	a.folders = hostFolders(h)
	a.docDirs = hostDocDirs(h)
	a.tl = newTimeline(h, a.now, a.boardOf)
	a.useStorage(h)
	folks := h.NewPeople(a.membersChanged)
	a.folks, a.peopleMoved = folks, folks.Changed
	a.workspaces = h.ListWorkspaces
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
	for _, topic := range []string{contract.TopicUIOpened, contract.TopicWorkspaceDeleted, contract.TopicPeopleChanged, memoryReadyTopic, backlogapi.TopicReady, backlogapi.TopicChanged, wikiapi.TopicChanged, topicWikiReady, editorapi.TopicReview} {
		if _, err := h.Subscribe(ctx, topic, ready.Seq); err != nil {
			return err
		}
	}
	a.uiHost = sdkUI{h}
	a.editors = editorcall.New(h, a.touchAll)
	if err := a.editors.Start(ctx, h, ready.Seq); err != nil {
		return err
	}
	a.addLiveRoutes(h)
	a.startLoop()
	a.resumeAsks()
	return nil
}

func (a *app) useStorage(h storage) {
	a.names = newPlaceNames()
	a.days = dayretro.New(h, a.now, a.dayChanged)
	a.seats = councils.New(cardSeats{a}, h, a.now, a.launchSeats)
	a.dayTalk = councils.New(dayCouncil{a}, h, a.now, a.launchSeats)
	a.dossiers = dossier.New(h, pluginsdk.StateDir())
	a.store.loadMore = a.dossiers.Load
}

func (a *app) wire(exec Executor, host hostCalls) {
	a.exec = exec
	a.host = host
	a.runOf = func(ctx context.Context, ws, session string) (string, bool) {
		run, ok, err := exec.RunFor(ctx, ws, session)
		if err != nil {
			fmt.Fprintf(os.Stderr, "factory: find the run of session %s: %v\n", session, err)
		}
		return run, ok
	}
	if t, ok := exec.(sessionTitles); ok {
		a.titles = t
	}
	a.startWork()
}

func (a *app) busEvent(ctx context.Context, _ *pluginsdk.Host, _ string, ev pluginsdk.Event) {
	a.editors.Handle(ev.Topic, ev.Payload)
	if a.uiBusEvent(ctx, ev) {
		return
	}
	if ev.Topic == contract.TopicWorkspaceDeleted {
		var gone contract.WorkspaceDeleted
		if json.Unmarshal(ev.Payload, &gone) == nil && gone.Workspace != "" {
			a.refs.forget(gone.Workspace)
			a.refs.mark(gone.Workspace)
		}
		return
	}
	if ev.Topic == contract.TopicPeopleChanged {
		if err := a.peopleMoved(ev); err != nil {
			fmt.Fprintf(os.Stderr, "factory: %v\n", err)
		}
		return
	}
	if ev.Topic == memoryReadyTopic {
		if ev.Source == memorySource {
			a.memoryReady()
		}
		return
	}
	if ev.Topic == editorapi.TopicReview {
		a.noteReview(ev)
		return
	}
	if kind := placeTopics[ev.Topic]; kind != "" {
		a.placeEvent(ev.Payload, kind)
		return
	}
	a.spendEvent(ev)
	if ev.Topic == backlogapi.TopicReady {
		if ev.Source == backlogSource {
			a.names.old("", placeTask)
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

// answer is the way in for the core. A page runs its commands through command and reads the whole reply.
func (a *app) answer(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	out, err := a.command(ctx, h, cmd)
	if err != nil || slices.Contains(rightsOf().commands[cmd.ID].From, cmd.Via) {
		return out, err
	}
	return forAsker(ctx, out)
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	if a.me != nil {
		return a.me.base.command(ctx, nil, cmd)
	}
	fn, ok := commands[cmd.ID]
	if !ok {
		return nil, fmt.Errorf("unknown command %q", cmd.ID)
	}
	reads := slices.Contains(readOnly, cmd.ID)
	limit := cmp.Or(longer[cmd.ID], writeTimeout)
	if reads {
		limit = commandTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var at struct {
		Board string `json:"board"`
	}
	if json.Unmarshal(cmd.Args, &at) == nil && derivedBoard(at.Board) {
		return nil, errBoardNotFound
	}
	if cmd.WorkspaceID != "" {
		if err := a.store.ensure(ctx, cmd.WorkspaceID); err != nil {
			return nil, err
		}
	}
	if err := mayCommand(ctx, cmd); err != nil {
		return nil, err
	}
	if !reads && !slices.Contains(readsParts, cmd.ID) && a.store.isPart(cmd) {
		return nil, errPartHistory
	}
	on := a
	if reads {
		on = a.seenBy(ctx, cmd.WorkspaceID, "")
	}
	out, err := fn(on, ctx, cmd)
	if err == nil && !reads {
		a.poke(cmd.WorkspaceID)
	}
	return out, refusalFor(ctx, err)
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
