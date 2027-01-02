package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/internal/repocache"
	"clubmate/plugins/internal/agentsapi"
)

const (
	remotePlugin  = "remote"
	voicePlugin   = "voice"
	backlogPlugin = "backlog"
	cronPlugin    = "cron"
	editorPlugin  = "editors"
	triggerPlugin = "triggers"
	hooksPlugin   = "hooks"
	unknownCaller = "unknown"
)

var (
	commandTable = map[string]commandFunc{
		"agents.new":                   withArgs((*app).newCommand),
		"agents.continue":              partArgs(startPart, startRoutes.continueCommand),
		cmdid.AgentsDecide:             withArgs((*app).decideCommand),
		"agents.aside":                 withArgs((*app).asideCommand),
		"agents.aside-summary":         withArgs((*app).asideSummaryCommand),
		"agents.aside-send":            withArgs((*app).asideSendCommand),
		"agents.aside-pick":            withArgs((*app).asidePickCommand),
		"agents.aside-keep":            withArgs((*app).asideKeepCommand),
		"agents.prompt":                withArgs((*app).promptCommand),
		"agents.hub-post":              withArgs((*app).hubPostCommand),
		"agents.hub-read":              withArgs((*app).hubReadCommand),
		"agents.hub-members":           withArgs((*app).hubMembersCommand),
		"agents.send-across":           withArgs((*app).sendAcrossCommand),
		"agents.across-grants":         (*app).acrossGrantsCommand,
		"agents.across-revoke":         withArgs((*app).acrossRevokeCommand),
		"agents.answer":                withArgs((*app).answerCommand),
		"agents.permission":            withArgs((*app).permissionCommand),
		"agents.elicitation":           withArgs((*app).elicitationCommand),
		"agents.mode":                  withArgs((*app).modeCommand),
		"agents.config":                withArgs((*app).configCommand),
		cmdid.AgentsNames:              typed((*app).namesCommand),
		"agents.sessions":              withArgs((*app).sessionsCommand),
		"agents.setup":                 partArgs(setupPart, (*setupChecks).setupCommand),
		"agents.setup-fix":             partArgs(setupPart, (*setupChecks).setupFixCommand),
		"agents.sessions-older":        withArgs((*app).sessionsOlderCommand),
		"agents.search":                withArgs((*app).searchCommand),
		"agents.notify":                withArgs((*app).notifyCommand),
		"agents.rename":                withArgs((*app).renameCommand),
		"agents.finish-default":        withArgs((*app).finishDefaultCommand),
		"agents.afk":                   withArgs((*app).afkCommand),
		"agents.afk-default":           withArgs((*app).afkDefaultCommand),
		"agents.model-arms":            withArgs((*app).armsCommand),
		"agents.prompt-arms":           withArgs((*app).promptArmsCommand),
		"agents.models":                withArgs((*app).modelsCommand),
		"agents.place":                 withArgs((*app).placeCommand),
		"agents.places":                withArgs((*app).placesCommand),
		"agents.usage":                 (*app).usageCommand,
		"agents.spend":                 withArgs((*app).spendCommand),
		"agents.activity":              (*app).activityCommand,
		"agents.stop-root":             withArgs((*app).stopRootCommand),
		"agents.wait":                  withArgs((*app).waitCommand),
		"agents.transcript":            withArgs((*app).transcriptCommand),
		"agents.blame":                 typed((*app).blameCommand),
		"agents.trace":                 typed((*app).traceCommand),
		"agents.docs":                  withArgs((*app).docsCommand),
		"agents.materials":             withArgs((*app).materialsCommand),
		"agents.material-open":         withArgs((*app).materialOpenCommand),
		"agents.doc-gate":              withArgs((*app).docGateCommand),
		"agents.doc-seen":              withArgs((*app).docSeenCommand),
		"agents.answer-status":         withArgs((*app).answerStatus),
		"agents.image":                 withArgs((*app).imageCommand),
		toolCallCmd:                    withArgs((*app).toolCallCommand),
		"agents.export":                withArgs((*app).exportCommand),
		"agents.import":                withArgs((*app).importCommand),
		"agents.handoff":               withArgs((*app).handoffCommand),
		cmdid.AgentsHandoffAnswer:      partArgs(handoffAsksPart, handoffAsks.answerCommand),
		cmdid.AgentsQuotasRefresh:      partArgs(quotasPart, quotaDesk.refreshCommand),
		cmdid.AgentsRoles:              partArgs(rolesPart, roleDesk.listCommand),
		cmdid.AgentsRoleSet:            partArgs(rolesPart, roleDesk.setCommand),
		cmdid.AgentsText:               partArgs(rolesPart, roleDesk.textCommand),
		cmdid.AgentsTextWarm:           partArgs(rolesPart, roleDesk.warmCommand),
		cmdid.AgentsCallCheck:          partArgs(policyPart, policyDesk.checkCommand),
		cmdid.AgentsCodexRoute:         withArgs(codexRouteCommand),
		"agents.cancel":                withArgs((*app).cancelCommand),
		"agents.stop-subagent":         withArgs((*app).stopSubagentCommand),
		"agents.close":                 withSession((*app).closeCommand),
		"agents.discussion-set":        withArgs((*app).discussSetCommand),
		"agents.discussion-end":        withArgs((*app).discussEndCommand),
		"agents.busy":                  withSession((*app).busyCommand),
		"agents.delete":                withSession((*app).deleteCommand),
		"agents.discard":               withSession((*app).discardCommand),
		"agents.resume":                withSession((*app).resumeCommand),
		cmdid.AgentsAskPerson:          partArgs(questionPart, questionWire.askPersonCommand),
		cmdid.AgentsQuestionAsk:        partArgs(questionPart, questionWire.askCommand),
		cmdid.AgentsQuestionWithdraw:   partArgs(questionPart, questionWire.withdrawCommand),
		cmdid.AgentsQuestionDoc:        partArgs(questionPart, questionWire.docCommand),
		"agents.limit-resume":          partArgs(limitPart, (*limitWaits).limitResumeCommand),
		"agents.limit-cancel":          partSession(limitPart, (*limitWaits).limitCancelCommand),
		"agents.reveal":                withArgs((*app).revealCommand),
		"agents.away-open":             (*app).awayOpenCommand,
		"agents.rewind":                withArgs((*app).rewindCommand),
		"agents.select":                withArgs((*app).selectCommand),
		"agents.last":                  (*app).lastCommand,
		"agents.builtin-hooks":         (*app).builtinHooksCommand,
		"agents.needs":                 withArgs((*app).needsCommand),
		"agents.open-toggle":           (*app).openToggleCommand,
		"agents.reviewed":              withSession((*app).reviewedCommand),
		"agents.send-review":           withArgs((*app).sendReviewCommand),
		"agents.reminders":             withArgs((*app).remindersCommand),
		"agents.night-spawn":           partArgs(nightPart, (*nightShift).nightSpawnCommand),
		"agents.night-run":             partCommand(nightPart, (*nightShift).nightRunCommand),
		"agents.self-declare":          partArgs(nightPart, (*nightShift).selfDeclareCommand),
		"agents.self-changes":          (*app).selfChangesCommand,
		"agents.self-undo":             withArgs((*app).selfUndoCommand),
		"agents.open-items":            withArgs((*app).openItemsCommand),
		"agents.needs-you":             withArgs((*app).needsYouCommand),
		"agents.no-reply":              withArgs((*app).noReplyCommand),
		"agents.result":                withArgs((*app).resultCommand),
		"agents.result-get":            withArgs((*app).resultGetCommand),
		contract.CommandAgentsOffer:    withArgs((*app).offerCommand),
		contract.CommandAgentsOfferEnd: withArgs((*app).offerEndCommand),
		"agents.offer-take":            withArgs((*app).offerTakeCommand),
		"agents.open-answer":           withArgs((*app).openAnswerCommand),
		"agents.open-later":            withArgs((*app).openLaterCommand),
		"agents.open-backlog":          withArgs((*app).openBacklogCommand),
		"agents.open-no":               withArgs((*app).openNoCommand),
		"agents.open-queue":            withArgs((*app).openQueueCommand),
		"agents.open-convert":          withArgs((*app).openConvertCommand),
		"agents.ask-doc":               withArgs((*app).askDocCommand),
		"agents.ask-doc-event":         withArgs((*app).askEventCommand),
		"agents.connect-repo":          withArgs((*app).connectRepoCommand),
		"agents.connect-answer":        withArgs((*app).connectAnswerCommand),
		"agents.folder-remove":         withArgs((*app).folderRemoveCommand),
		"agents.folder-impact":         withArgs((*app).folderImpactCommand),
		"agents.folder-sheet":          withArgs((*app).folderSheetCommand),
		"agents.archive-plan":          withSession((*app).archivePlanCommand),
		"agents.archive":               withArgs((*app).archiveCommand),
		"agents.archive-sheet":         withSession((*app).archiveSheetCommand),
		"agents.restore":               withSession((*app).restoreCommand),
		"agents.cleanup-plan":          withArgs((*app).cleanupPlanCommand),
		"agents.cleanup-sheet":         withArgs((*app).cleanupSheetCommand),
		"agents.repos-sheet":           withArgs((*app).reposSheetCommand),
		"agents.task":                  withArgs((*app).taskCommand),
		"agents.task-report":           withArgs((*app).taskReportCommand),
		"agents.land-answer":           withArgs((*app).landAnswerCommand),
		"agents.gate-answer":           withArgs((*app).gateAnswerCommand),
		"agents.land-commits":          withArgs((*app).landCommitsCommand),
		"agents.repo-leave":            withArgs((*app).repoLeaveCommand),
		"agents.repo-fix":              withArgs((*app).repoFixCommand),
		"agents.gates":                 withArgs((*app).gatesCommand),
		"agents.gates.new":             withArgs((*app).gatesNewCommand),
		"agents.graph-start":           withArgs(openPageCommand(dockGraphs)),
		"agents.gates-open":            withArgs(openPageCommand(dockGates)),
		"agents.gate-verdicts":         withArgs((*app).gateVerdictsCommand),
		"agents.gate-add":              withArgs((*app).gateAddCommand),
		"agents.gate-update":           withArgs((*app).gateUpdateCommand),
		"agents.gate-delete":           withArgs((*app).gateDeleteCommand),
		"agents.land-gate":             withArgs((*app).landGate),
		"agents.land-done":             withArgs((*app).landDone),
		"agents.land-check":            withArgs((*app).landCheckCommand),
		"agents.land-verdict":          withArgs((*app).landVerdictCommand),
		"agents.outcomes":              withArgs((*app).outcomesCommand),

		"agents.land-queue":           withArgs((*app).landQueueCommand),
		"agents.times":                withArgs((*app).timesCommand),
		"agents.times-open":           withArgs((*app).timesOpenCommand),
		"agents.call-ran":             withArgs((*app).callRanCommand),
		"agents.slot-acquire":         withArgs((*app).slotAcquireCommand),
		"agents.slots":                withArgs((*app).slotsCommand),
		"agents.slot-release":         withArgs((*app).slotReleaseCommand),
		"agents.slot-pause":           withArgs((*app).slotPauseCommand),
		"agents.test-slot":            withArgs((*app).testSlotCommand),
		"agents.slot-config":          withArgs((*app).slotConfigCommand),
		"agents.land-queue-move":      withArgs((*app).landQueueMoveCommand),
		"agents.land-queue-skip":      withArgs((*app).landQueueSkipCommand),
		"agents.land-queue-remove":    withArgs((*app).landQueueRemoveCommand),
		"agents.needs-set":            withArgs((*app).needsSetCommand),
		cmdid.AgentsPluginAsk:         withArgs((*app).pluginAskCommand),
		cmdid.AgentsPluginAskWithdraw: withArgs((*app).pluginAskWithdrawCommand),
		cmdid.AgentsAsked:             withArgs((*app).askedCommand),
		cmdid.AgentsStopsSet:          withArgs((*app).stopsSetCommand),
		"agents.news-set":             withArgs((*app).newsSetCommand),
		cmdid.AgentsSecretAsk:         partArgs(secretPart, (*secretAsks).secretAskCommand),
		cmdid.AgentsSecretAskWithdraw: partArgs(secretPart, (*secretAsks).secretWithdrawCommand),
		cmdid.AgentsLineage:           partArgs(secretPart, (*secretAsks).lineageCommand),
		cmdid.AgentsDocumentDone:      partArgs(func(a *app) threadDone { return threadDone{a.docThreads} }, threadDone.command),
		cmdid.AgentsSessionEnv:        withArgs((*app).sessionEnvCommand),
	}

	errUnknownCmd     = errors.New("unknown command")
	errRelativeRoot   = errors.New("stop-root: path must be absolute")
	errNotDescendant  = errors.New("the session was not started by this agent")
	errRenameTitle    = fmt.Errorf("invalid_params: title must be 1 to %d characters with no line breaks or other control characters", renameRunes)
	errHeldByGate     = errors.New("a Done gate holds this session's turn; only the user can stop it")
	errVoiceOnly      = errors.New("invalid_params: only the voice plugin may set disallowedTools, systemPrompt or mode")
	errPromptKey      = errors.New("invalid_params: only the factory plugin may set key")
	errCardLandOrigin = errors.New("invalid_params: only the factory plugin may set cardLand, on a card session")
	errOriginOnly     = errors.New("invalid_params: only the cron plugin may set cronJob, only the triggers plugin may set trigger and only the factory plugin may set card or handoff")
	errFinishUser     = errors.New("invalid_params: only the user may set finish")
	errBadReview      = errors.New("invalid_params: send-review needs a worktree and at least one comment")
	errReviewOnly     = errors.New("invalid_params: only the editors plugin may send a review")
	errFirstModeUser  = errors.New("invalid_params: only the user may set firstMode")
	errWorktreeUser   = errors.New("invalid_params: only the user may set worktree")
	errSkipClosed     = errors.New("invalid_params: skipClosed goes without since")
	errSessionUser    = errors.New("invalid_params: only the user may set session")
	errStartOrigin    = errors.New("invalid_params: only the backlog plugin may set task or settle, with a session id")
	errStartClosed    = errors.New("this start is closed: another start took its place")
	errCardArgs       = errors.New("invalid_params: card needs id and board")
	errSessionID      = errors.New("invalid_params: session must be a new session id")
	errKindSize       = errors.New("invalid_params: an agent session starts a session with kind (feature, fix, refactor, docs, test, ui-check, review or spike) and size (S up to 30 tool calls, M 30-90, L more)")
	errWorktreeRepo   = errors.New("invalid_params: worktree and repo don't go together: worktree picks a worktree of a workspace folder, repo a task repo")
	errSettingUser    = errors.New("only the user changes this setting")
	errCodexRoute     = errors.New("invalid_params: route is direct or acp")
)

type commandFunc func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error)

type sessionArgs struct {
	Session string `json:"session"`
}

type sessionsArgs struct {
	Session    string  `json:"session"`
	Card       string  `json:"card"`
	Since      *string `json:"since"`
	Lean       bool    `json:"lean"`
	Older      bool    `json:"older"`
	SkipClosed bool    `json:"skipClosed"`
}

type revealArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
	Call    string `json:"call"`
}

type stepArgs struct {
	By int `json:"by"`
}

type subagentArgs struct {
	Session  string `json:"session"`
	Subagent string `json:"subagent"`
	Turn     int    `json:"turn"`
}

type cancelArgs struct {
	Session string `json:"session"`
	Turn    int    `json:"turn"`
}

type newArgs struct {
	Agent           string               `json:"agent"`
	Branch          string               `json:"branch"`
	Prompt          string               `json:"prompt"`
	Title           string               `json:"title"`
	Notify          string               `json:"notify"`
	Run             string               `json:"run"`
	RunTitle        string               `json:"runTitle"`
	RunAfter        []agentsapi.RunAfter `json:"runAfter"`
	RunNext         []string             `json:"runNext"`
	RunCron         string               `json:"runCron"`
	DisallowedTools []string             `json:"disallowedTools"`
	SystemPrompt    string               `json:"systemPrompt"`
	Mode            string               `json:"mode"`
	FirstMode       string               `json:"firstMode"`
	Model           string               `json:"model"`
	Effort          string               `json:"effort"`
	Kind            string               `json:"kind"`
	Size            string               `json:"size"`
	AFK             *bool                `json:"afk"`
	Finish          string               `json:"finish"`
	CronJob         string               `json:"cronJob"`
	Trigger         string               `json:"trigger"`
	JobBy           string               `json:"jobBy"`
	JobName         string               `json:"jobName"`
	Repo            string               `json:"repo"`
	Slug            string               `json:"slug"`
	Base            string               `json:"base"`
	Background      bool                 `json:"background"`
	Worktree        string               `json:"worktree"`
	Session         string               `json:"session"`
	Card            *agentsapi.Card      `json:"card"`
	Handoff         string               `json:"handoff"`
	Discuss         *discussArgs         `json:"discuss"`
	UserStart       bool                 `json:"userStart"`
	Task            int                  `json:"task"`
	Settle          string               `json:"settle"`
	StepModel       string               `json:"stepModel"`
	review          *reviewSent
	via             string
	root            string
	byUser          bool
	gate            *gateFor
	startedBy       string
	clientStart     *clientStart
}

func (n newArgs) tuned() bool {
	return n.Model != "" || n.Effort != "" || n.Mode != "" || n.FirstMode != ""
}

type newResult struct {
	Session  string `json:"session"`
	Worktree string `json:"worktree"`
	Text     string `json:"text,omitempty"`
	parent   string
}

type promptResult struct {
	Turn int    `json:"turn,omitempty"`
	Text string `json:"text,omitempty"`
}

type promptArgs struct {
	Session     string       `json:"session"`
	Text        string       `json:"text"`
	Attachments []attachment `json:"attachments"`
	CardLand    bool         `json:"cardLand"`
	Key         string       `json:"key"`
	From        string       `json:"-"`
	Voice       bool         `json:"-"`
	Review      *reviewSent  `json:"-"`
	Queued      bool         `json:"-"`
	Notice      bool         `json:"-"`
	Answered    []string     `json:"-"`
	Land        bool         `json:"-"`
	QueueEntry  string       `json:"-"`
	Gate        bool         `json:"-"`
	Message     *gateMessage `json:"-"`
	User        bool         `json:"-"`
	AskHold     string       `json:"-"`
	Lead        string       `json:"-"`
	At          time.Time    `json:"-"`
	Answers     bool         `json:"-"`
	By          string       `json:"-"`
	Keyless     bool         `json:"-"`
	Auto        bool         `json:"-"`
	ID          string       `json:"-"`
	Doc         string       `json:"-"`
	Continues   bool         `json:"-"`
	ready       *docReady
	question    string
}

type attachment struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Name      string `json:"name,omitempty"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Text      string `json:"text"`
	MimeType  string `json:"mimeType,omitempty"`
	Data      string `json:"data,omitempty"`
	Source    string `json:"source,omitempty"`
}

type answerArgs struct {
	Session string `json:"session"`
	Text    string `json:"text"`
}

type renameArgs struct {
	Session string `json:"session"`
	Title   string `json:"title"`
}

type renameResult struct {
	Title string `json:"title"`
}

type notifyArgs struct {
	Session string `json:"session"`
	Policy  string `json:"policy"`
}

type modeArgs struct {
	Session string `json:"session"`
	Mode    string `json:"mode"`
}

type configArgs struct {
	Session string `json:"session"`
	ID      string `json:"id"`
	Value   string `json:"value"`
}

type afkArgs struct {
	Session string `json:"session"`
	On      bool   `json:"on"`
}

type afkDefaultArgs struct {
	On *bool `json:"on"`
}

type afkResult struct {
	On bool `json:"on"`
}

type finishArgs struct {
	Value string `json:"value"`
}

type finishResult struct {
	Value string `json:"value"`
}

type pathArgs struct {
	Path string `json:"path"`
}

type stopRootArgs struct {
	Path   string `json:"path"`
	Except string `json:"except"`
}

type transcriptArgs struct {
	Session   string `json:"session"`
	FromTurn  int    `json:"fromTurn"`
	Compact   bool   `json:"compact"`
	Last      bool   `json:"last"`
	Since     string `json:"since"`
	Slim      bool   `json:"slim"`
	HeaderRev string `json:"headerRev"`
}

func (a *app) command(ctx context.Context, _ *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	select {
	case <-a.loaded:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := a.refuseForeign(cmd.WorkspaceID, namedByCommand(cmd)); err != nil {
		return nil, withReason(err)
	}
	if graphCommand(cmd.ID) {
		return a.graphs.Command(ctx, cmd)
	}
	run, ok := commandTable[cmd.ID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errUnknownCmd, cmd.ID)
	}
	out, err := run(a, ctx, cmd)
	return out, withReason(err)
}

func withReason(err error) error {
	for reason, kinds := range refusals {
		if slices.ContainsFunc(kinds, func(kind error) bool { return errors.Is(err, kind) }) {
			return pluginsdk.WithReason(reason, err)
		}
	}
	return err
}

func withArgs[T any](fn func(*app, context.Context, pluginsdk.CommandRun, T) (any, error)) commandFunc {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		var args T
		if err := decode(cmd.Args, &args); err != nil {
			return nil, err
		}
		return fn(a, ctx, cmd, args)
	}
}

func typed[T any](fn func(*app, context.Context, pluginsdk.CommandRun) (T, error)) commandFunc {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		return fn(a, ctx, cmd)
	}
}

func withSession(fn func(*app, context.Context, pluginsdk.CommandRun, *session) (any, error)) commandFunc {
	return withArgs(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args sessionArgs) (any, error) {
		s, err := a.lookup(cmd.WorkspaceID, args.Session)
		if err != nil {
			return nil, err
		}
		return fn(a, ctx, cmd, s)
	})
}

func (a *app) newCommand(ctx context.Context, cmd pluginsdk.CommandRun, args newArgs) (any, error) {
	fromBacklog := cmd.Via == backlogPlugin && args.Task > 0 && agentsapi.FullID(args.Session)
	if (args.Task != 0 || args.Settle != "") && !fromBacklog {
		return nil, errStartOrigin
	}
	if args.Settle != "" {
		return a.settleStart(ctx, cmd.WorkspaceID, args)
	}
	if fromBacklog {
		defer a.starts.Come(args.Session)()
	}
	restricted := args.restricted()
	if restricted && (cmd.Agent || cmd.Via != voicePlugin) {
		return nil, errVoiceOnly
	}
	fromFactory := byFactory(cmd)
	if args.CronJob != "" && cmd.Via != cronPlugin || args.Trigger != "" && cmd.Via != triggerPlugin || args.JobName != "" && args.CronJob == "" && args.Trigger == "" || (args.Card != nil || args.Handoff != "") && !fromFactory {
		return nil, errOriginOnly
	}
	if args.Card != nil && (args.Card.ID == "" || args.Card.Board == "") {
		return nil, errCardArgs
	}
	if err := a.discussAllowed(cmd, args); err != nil {
		return nil, err
	}
	if args.Finish != "" && !a.userWord(cmd) {
		return nil, errFinishUser
	}
	if args.FirstMode != "" && !a.userWord(cmd) && (cmd.Via != backlogPlugin || a.session(cmd.Caller) != nil) {
		return nil, errFirstModeUser
	}
	if args.Worktree != "" && !a.userWord(cmd) && !fromFactory && (cmd.Via != memoryPlugin || cmd.Agent) {
		return nil, errWorktreeUser
	}
	if args.Session != "" && !a.userWord(cmd) && !fromFactory && !fromBacklog {
		return nil, errSessionUser
	}
	if again, ok := a.cardRetry(cmd.WorkspaceID, args); ok {
		return again, nil
	}
	if (args.Kind == "" || args.Size == "") && a.agentSessionCall(cmd) {
		return nil, errKindSize
	}
	args.via = cmd.Via
	args.byUser = cmd.IsPerson() || args.UserStart && !cmd.Agent && cmd.Caller == ""
	res, err := a.newSession(ctx, a.host, cmd.WorkspaceID, origin(cmd), args)
	if err != nil {
		if args.Session == "" || fromBacklog {
			return nil, err
		}
		if err := a.refuseStart(ctx, cmd.WorkspaceID, args, err); err != nil {
			return nil, err
		}
		return keptReply{Kept: true, Page: startPage}, nil
	}
	selected := res.parent == "" && args.Run == "" && args.Card == nil && (args.Discuss == nil || args.Discuss.Card == nil) && !restricted && !fromAway(cmd) && !args.Background
	if selected {
		if err := a.showNew(ctx, cmd.WorkspaceID, res.Session); err != nil {
			return nil, err
		}
	}
	if !selected || cmd.Agent || cmd.Via != "" {
		a.kick(cmd.WorkspaceID)
		return res, nil
	}
	a.kick(cmd.WorkspaceID)
	return res, a.focusChat(ctx, cmd.WorkspaceID, res.Session, composerNode)
}

func (a *app) agentSessionCall(cmd pluginsdk.CommandRun) bool {
	if cmd.Via != "" {
		return false
	}
	s := a.session(cmd.Caller)
	return s != nil && !s.snapshot().restricted()
}

func fromAway(cmd pluginsdk.CommandRun) bool {
	switch cmd.Via {
	case remotePlugin, cronPlugin, triggerPlugin:
		return true
	}
	return false
}

func (a *app) macOn(ctx context.Context, workspaceID, sid string) (bool, error) {
	screens, err := a.host.ClientScreens(ctx, "")
	for _, s := range screens {
		if s.Workspace == workspaceID && s.Params[paramSession] == sid {
			return true, nil
		}
	}
	return false, err
}

func (a *app) promptCommand(ctx context.Context, cmd pluginsdk.CommandRun, args promptArgs) (any, error) {
	if from := a.session(cmd.Caller); from != nil && from.snapshot().cardTalk() != nil {
		return nil, from.snapshot().discussRefusal()
	}
	args.From = origin(cmd)
	args.Voice = !cmd.Agent && cmd.Via == voicePlugin
	args.User = a.userWord(cmd)
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if args.Key != "" && !byFactory(cmd) {
		return nil, errPromptKey
	}
	args.ID = args.Key
	if args.CardLand && !a.factoryCard(cmd, s) {
		return nil, errCardLandOrigin
	}
	if err := args.sign(ctx); err != nil {
		return nil, err
	}
	if args.CardLand {
		if s.edit((*record).setCardLand) {
			a.saveNow(ctx, s)
		}
	}
	if a.userWrote(cmd) {
		s.userSpoke()
	}
	before := s.currentTurn()
	var res promptResult
	if s.maskPrompt(&args, promptSurface(args)) {
		res.Text = args.Text
	}
	if err := a.prompt(ctx, cmd.WorkspaceID, args); err != nil {
		return nil, err
	}
	if turn := s.currentTurn(); turn > before {
		res.Turn = turn
	}
	if res == (promptResult{}) {
		return nil, nil
	}
	return res, nil
}

func (a *app) answerCommand(ctx context.Context, cmd pluginsdk.CommandRun, args answerArgs) (any, error) {
	if a.bySession(cmd) && !a.descendantOf(args.Session, cmd.Caller) {
		return nil, errNotDescendant
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	answer := promptArgs{Session: args.Session, Text: args.Text, User: a.userWord(cmd), Answers: askCaller(cmd) == nil, Keyless: s.snapshot().askedID() != ""}
	if err := answer.sign(ctx); err != nil {
		return nil, err
	}
	if a.userWrote(cmd) {
		s.userSpoke()
	}
	return nil, a.prompt(ctx, cmd.WorkspaceID, answer)
}

func (a *app) permissionCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.PermissionArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if _, ok := s.snapshot().openAsk(args.Request); ok && !mayAnswerAsk(cmd.Via, cmd.Agent, cmd.Caller) {
		return nil, errAskOnCard
	}
	if found, err := a.answerPluginAsk(ctx, s, args.Request, args.Option); found {
		return nil, err
	}
	if !asUser(cmd) && (cmd.Caller == "" || !a.descendantOf(args.Session, cmd.Caller)) {
		return nil, errNotDescendant
	}
	if !asUser(cmd) && s.userOnlyPermission(args.Request) {
		return nil, errUserOnly
	}
	return nil, s.answer(ctx, args.Request, args.Option, deviceOf(cmd.Via == remotePlugin))
}

func (a *app) modeCommand(ctx context.Context, cmd pluginsdk.CommandRun, args modeArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errSettingUser
	}
	return nil, a.setMode(ctx, cmd.WorkspaceID, args)
}

func (a *app) configCommand(ctx context.Context, cmd pluginsdk.CommandRun, args configArgs) (any, error) {
	if !a.userWord(cmd) {
		return nil, errSettingUser
	}
	return nil, a.setConfig(ctx, cmd.WorkspaceID, args)
}

const maxAncestors = 16

// cardOf is the card that the session works for, itself or as a child of the one that does.
func (a *app) cardOf(rec record) *agentsapi.Card {
	for range maxAncestors {
		if rec.Card != nil {
			return rec.Card
		}
		parent := a.session(rec.ParentSession)
		if parent == nil {
			return nil
		}
		rec = parent.snapshot()
	}
	return nil
}

func (a *app) sessionsCommand(ctx context.Context, cmd pluginsdk.CommandRun, args sessionsArgs) (any, error) {
	if args.SkipClosed && args.Since != nil {
		return nil, errSkipClosed
	}
	w, home, err := a.workspaceHome(ctx, cmd.WorkspaceID)
	if err != nil && !errors.Is(err, errNoFolder) && args.Since != nil {
		return nil, fmt.Errorf("sessions: workspace home: %w", err)
	}
	var runs []graphs.RunSnapshot
	if args.Since != nil {
		runs = a.graphs.Runs(cmd.WorkspaceID)
	}
	reader := rowSkip{guest: pluginsdk.AskedBy(ctx) != "", owner: composerOwner(cmd.By, cmd.IsOwner())}
	l, index, _ := a.listInfos(ctx, cmd.WorkspaceID, w, home, runs, func(recs []*record, index closedIndex) rowSkip {
		skip := args.leftOut(recs, index)
		skip.guest, skip.owner = reader.guest, reader.owner
		return skip
	})
	infos := l.infos
	setWorkCard(infos, args.Session, a.cardOf)
	// Strip the old client draft after computing the common delta.
	visible := func(rows []sessionInfo) []sessionInfo {
		rows = onlyCard(onlySession(visibleInfos(cmd, rows), args.Session), args.Card)
		for i := range rows {
			if !reader.owner {
				rows[i].ComposerDraft = nil
			}
			rows[i].Discussion = discussionFor(ctx, rows[i].Discussion)
		}
		return hideAccounts(cmd, rows)
	}
	if args.Since == nil {
		if args.SkipClosed {
			infos = slices.DeleteFunc(infos, func(info sessionInfo) bool { return info.Kind == "" && info.closed() })
		}
		if args.Session != "" && !cmd.Agent {
			setClosedRows(infos, index)
		}
		return visible(infos), nil
	}
	st := a.graphState(ctx, cmd.WorkspaceID, l, runs)
	count := len(index.OldAll.seen(cmd))
	setClosedRows(infos, index)

	page := a.sessionsPage(ctx, sessionsTracker(cmd.WorkspaceID, reader), infos, a.olderMarks(cmd.WorkspaceID, l.recs, index), st, *args.Since, args.Lean, args.Older || args.Session != "")
	if cmd.Agent {
		page.withoutClosed()
	}
	page.Sessions = visible(page.Sessions)
	page.OlderCount = count

	if args.Session != "" {
		page.Removed = slices.DeleteFunc(page.Removed, func(id string) bool { return id != args.Session })
	}
	return page, nil
}

func (args sessionsArgs) leftOut(recs []*record, index closedIndex) rowSkip {
	var skip rowSkip
	switch {
	case args.Since != nil && args.Older:
		return rowSkip{}
	case args.Since != nil:
		skip = index.skipOlder()
	case args.SkipClosed || args.Session != "" || args.Card != "":
		skip = index.skipQuiet()
	}
	skip.keep(args.Session)
	if args.Card != "" {
		for _, rec := range recs {
			if rec.onCard(args.Card) {
				skip.keep(rec.ID)
			}
		}
	}
	return skip
}

func (a *app) listInfos(ctx context.Context, workspaceID string, w pluginsdk.Workspace, home string, runs []graphs.RunSnapshot, leftOut func([]*record, closedIndex) rowSkip) (listRows, closedIndex, listTree) {
	recs := a.refs(workspaceID)
	index := a.closedIndex(workspaceID, recs, runs)
	l := a.infosOf(workspaceID, recs, leftOut(recs, index))
	infos := l.infos
	setOrder(infos, recs, home)
	tree := setListRows(l)
	folders := a.spaceFolders(ctx, w)
	setGroupLabels(infos, recs, func(worktree string) string {
		return folders.label(worktree, repocache.Label(a.branches.Name(ctx, workspaceID, worktree)))
	})
	setOlder(infos, index.Older)
	a.setOverlaps(workspaceID, infos)
	setNeedsRanks(infos)
	setCardShown(infos)
	return l, index, tree
}

func onlyCard(infos []sessionInfo, card string) []sessionInfo {
	if card == "" {
		return infos
	}
	return slices.DeleteFunc(infos, func(info sessionInfo) bool { return info.Kind != "" || !info.onCard(card) })
}

func onlySession(infos []sessionInfo, id string) []sessionInfo {
	if id == "" {
		return infos
	}
	return slices.DeleteFunc(infos, func(info sessionInfo) bool { return info.ID != id })
}

func (a *app) notifyCommand(_ context.Context, cmd pluginsdk.CommandRun, args notifyArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if a.bySession(cmd) && args.Session != cmd.Caller && !a.descendantOf(args.Session, cmd.Caller) {
		return nil, errNotDescendant
	}
	a.setNotify(s, args.Policy)
	return nil, nil
}

func (a *app) renameCommand(_ context.Context, cmd pluginsdk.CommandRun, args renameArgs) (any, error) {
	title := strings.TrimSpace(args.Title)
	if title == "" || strings.IndexFunc(title, unicode.IsControl) >= 0 || utf8.RuneCountInString(title) > renameRunes {
		return nil, errRenameTitle
	}
	args.Session = cmp.Or(args.Session, cmd.Caller)
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	self := a.bySession(cmd) && args.Session == cmd.Caller
	if a.bySession(cmd) && !self && !a.descendantOf(args.Session, cmd.Caller) {
		return nil, errNotDescendant
	}
	return renameResult{Title: a.rename(s, title, !self)}, nil
}

func (a *app) finishDefaultCommand(ctx context.Context, cmd pluginsdk.CommandRun, args finishArgs) (any, error) {
	if args.Value == "" {
		return finishResult{Value: a.finishDefault(ctx)}, nil
	}
	if !a.userWord(cmd) {
		return finishResult{}, errSettingUser
	}
	if err := a.setFinishDefault(ctx, args.Value); err != nil {
		return finishResult{}, err
	}
	return finishResult(args), nil
}

func (a *app) afkCommand(ctx context.Context, cmd pluginsdk.CommandRun, args afkArgs) (any, error) {
	args.Session = cmp.Or(args.Session, cmd.Caller)
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if a.bySession(cmd) && args.Session != cmd.Caller && !a.descendantOf(args.Session, cmd.Caller) {
		return nil, errNotDescendant
	}
	var by string
	if a.bySession(cmd) {
		by = origin(cmd)
	}
	a.setAFK(ctx, s, args.On, by)
	return nil, nil
}

func (a *app) afkDefaultCommand(ctx context.Context, cmd pluginsdk.CommandRun, args afkDefaultArgs) (any, error) {
	if args.On == nil {
		return afkResult{On: a.afkDefault(ctx)}, nil
	}
	if !a.userWord(cmd) {
		return afkResult{}, errSettingUser
	}
	return afkResult{On: *args.On}, a.host.StorageSet(ctx, afkKey, *args.On)
}

func (a *app) stopRootCommand(ctx context.Context, _ pluginsdk.CommandRun, args stopRootArgs) (any, error) {
	if !filepath.IsAbs(args.Path) {
		return nil, errRelativeRoot
	}
	return nil, a.stopRoot(ctx, filepath.Clean(args.Path), args.Except)
}

func (a *app) waitCommand(ctx context.Context, cmd pluginsdk.CommandRun, args waitArgs) (any, error) {
	for _, id := range args.Sessions {
		if _, err := a.lookupFor(cmd, id); err != nil {
			return nil, err
		}
	}
	return a.wait(ctx, cmd.WorkspaceID, cmd.Caller, args)
}

func (a *app) transcriptCommand(ctx context.Context, cmd pluginsdk.CommandRun, args transcriptArgs) (any, error) {
	s, err := a.lookupFor(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	var w pluginsdk.Workspace
	var lives map[string]map[string]callLive
	var slot *slotWaitView
	key := ""
	if !cmd.Agent {
		if w, err = a.host.GetWorkspace(ctx, cmd.WorkspaceID); err != nil {
			w = pluginsdk.Workspace{}
		}
		rec := s.snapshot()
		lives, slot = a.callLives(rec), slotOnly(a.resources.View(rec.ID))
		now := time.Now()
		key = decorationKey(rec, w, append(callStamp(lives, now), slotStamp(slot, now)...)...) + slotCallsKey(slot)
	}
	var since *cursor
	var always func(*entry) bool
	if pos, seen, ok := parseCursor(args.Since); ok && !args.Last {
		since, always = &pos, redecorated(seen, key)
	}
	v := s.viewSince(args.FromTurn, since, always)
	v.Cursor = v.pos.format(key)
	if !composerOwner(cmd.By, cmd.IsOwner()) {
		v.Session.Returned = nil
		v.Session.ComposerDraft = nil
	}
	if !readsAccounts(cmd) {
		v.Session.dropLimitAccount()
	}
	if !cmd.Agent {
		withPermissionContent(v.Session, v.Entries, w.Name, a.firstSteps.firstRun.get().NeedsYou)
		withCallContent(&v, s, lives, slot, cmd.WorkspaceID)
		a.withTaskContent(&v, w)
		a.withAsideContent(&v, s)
		a.withAskDocContent(&v, s)
	} else {
		hidePicks(v.Entries)
	}
	keepOptionsFor(ctx, v.Entries)
	if args.Last {
		v = v.lastTurn()
	} else {
		if !cmd.Agent {
			sc := screen{View: v, Defaults: a.defaultsOf(ctx, v), HandoffRule: a.contextRule().of(agentOf(v.Session))}
			v.Chip, v.Pickers = composerChip(sc), pickers(sc)
			a.withResultContent(&v, s)
		}
	}
	if args.Slim {
		slimTools(v.Entries)
	}
	if cmd.Agent || args.Compact {
		dropImageData(v.Entries)
	}
	if cmd.Agent {
		for _, en := range v.Entries {
			en.ToolGroup = ""
		}
	}
	if args.Compact {
		compactTools(v.Entries)
		v.Commands = nil
	}
	v.HeaderRev = v.headerRev()
	return v.keepingHeader(args.HeaderRev), nil
}

func (a *app) exportCommand(ctx context.Context, cmd pluginsdk.CommandRun, args exportArgs) (any, error) {
	s, err := a.lookupFor(cmd, args.Session)
	if err != nil {
		return nil, err
	}
	return exportResult{Dir: args.Dir}, a.export(ctx, s, args.Dir, cmd.Agent)
}

func (a *app) importCommand(ctx context.Context, cmd pluginsdk.CommandRun, args importArgs) (any, error) {
	res, err := a.importSession(ctx, a.host, cmd.WorkspaceID, origin(cmd), args)
	if err != nil {
		return nil, err
	}
	if !cmd.Agent && !fromAway(cmd) {
		if err := a.selectSession(ctx, cmd.WorkspaceID, res.Session); err != nil {
			return nil, err
		}
	}
	a.kick(cmd.WorkspaceID)
	return res, nil
}

func (a *app) handoffCommand(ctx context.Context, cmd pluginsdk.CommandRun, args handoffArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if a.bySession(cmd) && !a.descendantOf(args.Session, cmd.Caller) {
		return nil, errNotDescendant
	}
	if needsOwner(s.snapshot(), args, a.userWord(cmd) && composerOwner(cmd.By, cmd.IsOwner())) {
		return openAsk{app: a, of: s}.put(ctx, args, origin(cmd))
	}
	follow := !fromAway(cmd)
	if !follow {
		if follow, err = a.macOn(ctx, cmd.WorkspaceID, args.Session); err != nil {
			return nil, err
		}
	}
	h := &handover{app: a, old: s}
	next, err := h.begin(ctx, args, origin(cmd))
	if err != nil {
		return nil, err
	}
	if !cmd.Agent && follow {
		if err := a.selectSession(ctx, cmd.WorkspaceID, next.snapshot().ID); err != nil {
			return nil, err
		}
	}
	return handoffResult{Session: next.snapshot().ID, Warning: h.warning}, nil
}

func (a *app) cancelCommand(_ context.Context, cmd pluginsdk.CommandRun, args cancelArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if a.bySession(cmd) && !a.descendantOf(s.snapshot().ID, cmd.Caller) {
		return nil, errNotDescendant
	}
	if a.bySession(cmd) && s.snapshot().Held != nil {
		return nil, errHeldByGate
	}
	if args.Turn != 0 && !s.turnActive(args.Turn) {
		return nil, fmt.Errorf("%w: turn %d is over", errTurnChanged, args.Turn)
	}
	a.cancel(s, a.userWord(cmd), a.stopperOf(cmd))
	return nil, nil
}

func (a *app) stopperOf(cmd pluginsdk.CommandRun) stopper {
	via := stopViaCommand
	if cmd.Via != "" {
		via += "/" + cmd.Via
	}
	switch {
	case a.userWord(cmd):
		return userStop(via)
	case cmd.Via == "" && a.bySession(cmd):
		return stopper{StoppedBy: stoppedByAgent, StoppedByTitle: a.senderTitle(cmd.Caller), StoppedVia: via}
	}
	return stoppedByClubmate(via)
}

func (a *app) stopSubagentCommand(ctx context.Context, cmd pluginsdk.CommandRun, args subagentArgs) (any, error) {
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	return nil, s.stopSubagent(ctx, args.Subagent, args.Turn)
}

func (a *app) closeCommand(ctx context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
	var args agentsapi.CloseArgs
	if err := cmd.Decode(&args); err != nil {
		return nil, err
	}
	if args.IfDone {
		return agentsapi.CloseReply{Closed: a.closeIfDone(ctx, s)}, nil
	}
	a.closeTree(ctx, s)
	return nil, nil
}

func (a *app) busyCommand(_ context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
	recs := a.refs(cmd.WorkspaceID)
	rec := s.snapshot()
	if i := slices.IndexFunc(recs, func(r *record) bool { return r.ID == rec.ID }); i >= 0 {
		rec = *recs[i]
	}
	return a.closeAsk(rec, kidsOf(recs)), nil
}

func (a *app) deleteCommand(ctx context.Context, _ pluginsdk.CommandRun, s *session) (any, error) {
	return nil, a.deleteTree(ctx, s)
}

type discardReply struct {
	Deleted bool `json:"deleted"`
}

func (a *app) discardCommand(ctx context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	if !a.unused(s) {
		return discardReply{}, nil
	}
	return discardReply{Deleted: true}, a.deleteTree(ctx, s)
}

func (a *app) resumeCommand(ctx context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
	if err := a.reopenRefused(ctx, cmd.WorkspaceID, s); err != nil {
		return nil, err
	}
	a.resume(s)
	return nil, nil
}

func (a *app) revealCommand(ctx context.Context, cmd pluginsdk.CommandRun, args revealArgs) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	s, err := a.lookup(cmd.WorkspaceID, args.Session)
	if err != nil {
		return nil, err
	}
	if cmd.By.RemoteApp() {
		return nil, nil
	}
	if args.Call != "" {
		if err := a.anchorCall(cmd.WorkspaceID, s, args.Call); err != nil {
			return nil, err
		}
	} else if args.Turn > 0 {
		if err := a.anchorTurn(cmd.WorkspaceID, s, args.Turn); err != nil {
			return nil, err
		}
	}
	return nil, a.reveal(ctx, cmd.WorkspaceID, s.snapshot().ID, a.openSession)
}

func (n newArgs) restricted() bool {
	return len(n.DisallowedTools) > 0 || n.SystemPrompt != "" || n.Mode != ""
}

func asUser(cmd pluginsdk.CommandRun) bool {
	return !cmd.Agent && (cmd.Via == remotePlugin || cmd.Via == voicePlugin)
}

func (a *app) bySession(cmd pluginsdk.CommandRun) bool {
	return cmd.Agent || a.session(cmd.Caller) != nil
}

func origin(cmd pluginsdk.CommandRun) string {
	if cmd.Caller == "" && cmd.Agent {
		return unknownCaller
	}
	return cmd.Caller
}

func (a *app) searchCommand(_ context.Context, cmd pluginsdk.CommandRun, args searchArgs) (any, error) {
	all := a.refs(cmd.WorkspaceID)
	recs := slices.DeleteFunc(slices.Clone(all), func(rec *record) bool { return hiddenFrom(cmd, *rec) })
	out := slices.Clone(a.searchIn(recs, args.Query))
	index := a.closedIndex(cmd.WorkspaceID, all, nil)
	for i, r := range out {
		_, old := index.Older[r.Session]
		out[i].Older = old && index.unitOf(r.Session) != nil
	}
	return out, nil
}

var (
	errTurnChanged = errors.New("the session's turn changed since you saw it")

	refusals = map[string][]error{
		contract.ReasonAnswered: {errConnectStale, errLandStale},
		contract.ReasonStale:    {errConnectSeen, errArchiveSeen, errArchiveHeld, errNoTask, errNoSession, errTurnChanged},
	}
)
