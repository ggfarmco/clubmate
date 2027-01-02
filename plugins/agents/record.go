package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/agents/internal/neighbours"
	"clubmate/plugins/internal/agentsapi"
)

const (
	statusRunning = "running"
	statusWaiting = "waiting"
	statusDone    = "done"
	statusIdle    = "idle"
	statusError   = "error"
	statusClosed  = agentsapi.StatusClosed

	pendingQuestion = "question"
	pendingConnect  = "connect"
	pendingHandoff  = "handoff"
	pendingAskDoc   = "askDoc"

	notifyAll        = "all"
	notifyNeedsInput = "needs-input"
	notifyMuted      = "muted"

	sessionKey = "session/"
	modeKey    = "mode/"
	configKey  = "config/"
	finishKey  = "finish/default"
	afkKey     = "afk/default"

	titleRunes   = 80
	renameRunes  = 24
	titleAsksMax = 3
	summaryRunes = 200
)

var notifyPolicies = []string{notifyAll, notifyNeedsInput, notifyMuted}

type record struct {
	coreSection
	lineage
	originSection
	startSection
	turnQueueSection
	landingSection
	gatingSection
	askingSection
	askDocsSection
	sideTalksSection
	taskLinksSection
	handoffSection
	hubSection
	neighboursSection
	slotsSection
	transcriptSection

	secretCards []*entry
}

type coreSection struct {
	ID             string    `json:"id"`
	Workspace      string    `json:"workspace"`
	Worktree       string    `json:"worktree"`
	Agent          string    `json:"agent"`
	AgentSessionID string    `json:"agentSessionId"`
	RepoPath       string    `json:"repoPath,omitempty"`
	ClosedBranch   string    `json:"closedBranch,omitempty"`
	ClosedStatus   string    `json:"closedStatus,omitempty"`
	ForkedFrom     string    `json:"forkedFrom,omitempty"`
	Title          string    `json:"title"`
	TitleSet       bool      `json:"titleSet,omitempty"`
	TitleAsks      int       `json:"titleAsks,omitempty"`
	Status         string    `json:"status"`
	Mode           string    `json:"mode"`
	ModeLabel      string    `json:"modeLabel,omitempty"`
	Turns          int       `json:"turns,omitempty"`
	Unprompted     bool      `json:"unprompted,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
	Error          string    `json:"error,omitempty"`
	Suspended      bool      `json:"suspended,omitempty"`
	Notify         string    `json:"notify,omitempty"`
	// StartedByPerson is empty for the owner. StartedBy is the session that started this one.
	StartedByPerson string `json:"startedByPerson,omitempty"`
}

type originSection struct {
	Run         *agentsapi.Run  `json:"run,omitempty"`
	Card        *agentsapi.Card `json:"card,omitempty"`
	CronJob     string          `json:"cronJob,omitempty"`
	Trigger     string          `json:"trigger,omitempty"`
	BacklogTask int             `json:"backlogTask,omitempty"`
	Job         *jobMark        `json:"job,omitempty"`
	StartedBy   string          `json:"startedBy,omitempty"`
	Review      bool            `json:"review,omitempty"`
	Night       string          `json:"night,omitempty"`
	NightSealed bool            `json:"nightSealed,omitempty"`
	Exp         *expTag         `json:"exp,omitempty"`
}

type startSection struct {
	ClientStart *startIdentity   `json:"clientStart,omitempty"`
	Making      *worktreeNewArgs `json:"making,omitempty"`

	DisallowedTools []string       `json:"disallowedTools,omitempty"`
	SystemPrompt    string         `json:"systemPrompt,omitempty"`
	StartMode       string         `json:"startMode,omitempty"`
	FirstMode       string         `json:"firstMode,omitempty"`
	StartModel      string         `json:"startModel,omitempty"`
	StartEffort     string         `json:"startEffort,omitempty"`
	StepModel       string         `json:"stepModel,omitempty"`
	ModelID         string         `json:"modelId,omitempty"`
	ModelName       string         `json:"modelName,omitempty"`
	EffortName      string         `json:"effortName,omitempty"`
	Prompts         *promptVersion `json:"prompts,omitempty"`
	PromptArms      promptArms     `json:"promptArms,omitempty"`
	Routed          bool           `json:"routed,omitempty"`
	StartNotice     string         `json:"startNotice,omitempty"`
	Reads           []string       `json:"reads,omitempty"`
	Allow           []string       `json:"allow,omitempty"`
	AuthWait        bool           `json:"authWait,omitempty"`
	SignIn          string         `json:"signIn,omitempty"`
	Hooked          bool           `json:"hooked,omitempty"`
	// Route is how the session last reached Codex: routeDirect or routeACP. Empty is the old codex-acp.
	Route string `json:"route,omitempty"`
}

// turnStop is what a Stop of the running turn waits for.
type turnStop struct {
	// attach gives up the attach of the turn that waits for its agent.
	attach  func()
	watched int
	// unconfirmed is set when the agent did not end the turn in time and its process works for other sessions.
	unconfirmed bool
}

type turnQueueSection struct {
	// replaced is the point of the prompt that the last rewind dropped, until the next prompt takes it. The log restores it.
	replaced     rewindPoint
	Served       *agentsapi.Served `json:"-"`
	Queue        []queuedPrompt    `json:"queue,omitempty"`
	QueueSpilled bool              `json:"queueSpilled,omitempty"`
	TurnsOwed    []agentsapi.Turn  `json:"turnsOwed,omitempty"`
	LimitWait    *limitWait        `json:"limitWait,omitempty"`
	// Stopping is written when a record is saved while the user's Stop waits for the agent. A restart then does not continue the turn.
	Stopping   bool      `json:"stopping,omitempty"`
	Tail       *turnTail `json:"tail,omitempty"`
	stop       turnStop
	unsaved    bool
	unanswered *queuedPrompt // a sent prompt that the agent did not answer yet; it stays in the stored queue
	checks     bool          // the start asks the agent if it has unanswered
	after      tailWaits
	docs       docRun

	// DocSent are the last requests about a document that went to the agent.
	DocSent       []docSent           `json:"docSent,omitempty"`
	Unsure        []queuedPrompt      `json:"unsure,omitempty"`
	Applied       []pluginsdk.Applied `json:"applied,omitempty"`
	Returned      []sdui.Returned     `json:"returned,omitempty"`
	ComposerDraft *composerDraft      `json:"composerDraft,omitempty"`
	DraftRev      int64               `json:"draftRev,omitempty"`
}

type landingSection struct {
	LandReviews   []landReview       `json:"landReviews,omitempty"`
	QueueAsks     []queueAsk         `json:"queueAsks,omitempty"`
	QueueTold     []string           `json:"queueTold,omitempty"`
	LandOverlap   []neighbours.Entry `json:"landOverlap,omitempty"`
	CardLand      bool               `json:"cardLand,omitempty"`
	Finish        string             `json:"finish,omitempty"`
	AutoClosed    bool               `json:"autoClosed,omitempty"`
	CleanupOnSeen bool               `json:"cleanupOnSeen,omitempty"`
}

type gatingSection struct {
	GateFor   *gateFor    `json:"gateFor,omitempty"`
	GateSince string      `json:"gateSince,omitempty"`
	GateAt    time.Time   `json:"gateAt,omitzero"`
	Bases     []string    `json:"bases,omitempty"`
	Held      *heldTurn   `json:"held,omitempty"`
	HeldGate  string      `json:"heldGate,omitempty"`
	Calls     []*callHold `json:"calls,omitempty"`
	Spare     []callSpare `json:"spare,omitempty"`
}

type askingSection struct {
	Asks          bool            `json:"asks"`
	Question      string          `json:"question,omitempty"`
	QuestionID    string          `json:"questionId,omitempty"`
	QuestionAt    time.Time       `json:"questionAt,omitzero"`
	AsksParent    bool            `json:"asksParent,omitempty"`
	PermAskedAt   *time.Time      `json:"permAskedAt,omitempty"`
	MayAsk        bool            `json:"mayAsk,omitempty"`
	AskVerdict    *asking.Verdict `json:"askVerdict,omitempty"`
	EndWords      asking.EndWords `json:"endWords,omitzero"`
	Reminding     bool            `json:"reminding,omitempty"`
	OpenCount     int             `json:"openCount,omitempty"`
	OpenDecisions int             `json:"openDecisions,omitempty"`
	OpenOffers    int             `json:"openOffers,omitempty"`
	OpenSince     time.Time       `json:"openSince,omitzero"`
	Offers        []offerRef      `json:"offerRefs,omitempty"`
	BrowserUntil  time.Time       `json:"browserUntil,omitzero"`
	BrowserSince  time.Time       `json:"browserSince,omitzero"`
	Refused       int             `json:"refused,omitempty"`
	AFK           bool            `json:"afk,omitempty"`
	AFKBy         string          `json:"afkBy,omitempty"`
	AfkConnected  []string        `json:"afkConnected,omitempty"`
	PluginAsks    []pluginAsk     `json:"pluginAsks,omitempty"`
	AskDeclined   []string        `json:"askDeclined,omitempty"`
	LastEnd       *turnMark       `json:"lastEnd,omitempty"`
	PeopleTold    string          `json:"peopleTold,omitempty"`
	NotifiedTurn  int             `json:"notifiedTurn,omitempty"`
}

type askDocsSection struct {
	AskDocs      []string   `json:"askDocs,omitempty"`
	ParkedDocs   []string   `json:"parkedDocs,omitempty"`
	HereCards    []string   `json:"hereCards,omitempty"`
	AskDocLine   string     `json:"askDocLine,omitempty"`
	AskHoldUntil time.Time  `json:"askHoldUntil,omitzero"`
	AskPress     *askPress  `json:"askPress,omitempty"`
	GatedDocs    []gatedDoc `json:"gatedDocs,omitempty"`
	UnreadDocs   []gatedDoc `json:"unreadDocs,omitempty"`
	DocIndex     *docIndex  `json:"docIndex,omitempty"`
}

type sideTalksSection struct {
	Aside   *asideInfo   `json:"asideInfo,omitempty"`
	Discuss *discussInfo `json:"discuss,omitempty"`
	talk    *agentsapi.CardDiscussion
}

type taskLinksSection struct {
	Task            *taskRecord      `json:"task,omitempty"`
	ConnectRequests []connectRequest `json:"connectRequests,omitempty"`
}

type handoffSection struct {
	Handoff       string `json:"handoff,omitempty"`
	HandoffLanded string `json:"handoffLanded,omitempty"`
	HandoffNotes  string `json:"handoffNotes,omitempty"`
	Handing       string `json:"handing,omitempty"`

	HandoffFails    int       `json:"handoffFails,omitempty"`
	HandoffFailedAt time.Time `json:"handoffFailedAt,omitzero"`

	// HandoffRequest is the id of the request that made the last handoff, so a repeat of it finds the same new session.
	HandoffRequest string `json:"handoffRequest,omitempty"`
	// HandingAsks are the ask docs that waited when the handoff began.
	HandingAsks []string    `json:"handingAsks,omitempty"`
	HandoffAsk  *handoffAsk `json:"handoffAsk,omitempty"`
	// stuck says that a write failed in the middle of the handoff. After a restart Clubmate finishes it by itself.
	stuck bool
	// ownerAsked says that HandoffAsk counts for the reader of this copy.
	ownerAsked bool
}

type hubSection struct {
	HubSeen         map[string]int64 `json:"hubSeen,omitempty"`
	HubPrior        []string         `json:"hubPrior,omitempty"`
	HubMissed       []int64          `json:"hubMissed,omitempty"`
	MemoryBlockTurn int              `json:"memoryBlockTurn,omitempty"`
	HubAsks         []hub.Ask        `json:"hubAsks,omitempty"`
}

type neighboursSection struct {
	NeighboursTold []string `json:"neighboursTold,omitempty"`
}

type slotsSection struct {
	SlotSeconds float64 `json:"slotSeconds,omitempty"`
}

type transcriptSection struct {
	HasResult bool `json:"hasResult,omitempty"`
}

type sessionInfo struct {
	*record
	Unsure          *struct{}                 `json:"unsure,omitempty"`
	DocSent         *struct{}                 `json:"docSent,omitempty"`
	Applied         *struct{}                 `json:"applied,omitempty"`
	Returned        *struct{}                 `json:"returned,omitempty"`
	ComposerDraft   *composerDraft            `json:"composerDraft,omitempty"`
	LastEnd         *turnMark                 `json:"lastEnd,omitempty"`
	HandoffRequest  *struct{}                 `json:"handoffRequest,omitempty"`
	HandingAsks     *struct{}                 `json:"handingAsks,omitempty"`
	Tail            *struct{}                 `json:"tail,omitempty"`
	NotifiedTurn    *struct{}                 `json:"notifiedTurn,omitempty"`
	HandoffAsk      *handoffAsk               `json:"handoffAsk,omitempty"`
	AgentLabel      string                    `json:"agentLabel,omitempty"`
	AgentWords      string                    `json:"agentWords,omitempty"`
	Can             agentsapi.Can             `json:"can,omitzero"`
	Kind            string                    `json:"kind,omitempty"`
	Home            string                    `json:"home,omitempty"`
	Label           string                    `json:"label,omitempty"`
	Settings        string                    `json:"settings,omitempty"`
	Talk            *agentsapi.NeedTalk       `json:"talk,omitempty"`
	RowDetail       string                    `json:"rowDetail,omitempty"`
	AskHoldWord     string                    `json:"askHoldWord,omitempty"`
	AskHeaderWord   string                    `json:"askHeaderWord,omitempty"`
	Pending         []string                  `json:"pending,omitempty"`
	CardRequests    []string                  `json:"cardRequests,omitempty"`
	PendingSummary  *pendingSummary           `json:"pendingSummary,omitempty"`
	AskWait         *agentsapi.AskWait        `json:"askWait,omitempty"`
	AskedPeople     []agentsapi.PersonAsk     `json:"askedPeople,omitempty"`
	TurnStartedAt   *time.Time                `json:"turnStartedAt,omitempty"`
	NotifyEffective string                    `json:"notifyEffective"`
	NeedsYou        bool                      `json:"needsYou"`
	Service         bool                      `json:"service,omitempty"`
	Group           string                    `json:"group,omitempty"`
	Paused          bool                      `json:"paused,omitempty"`
	PausedUntil     *int64                    `json:"pausedUntil,omitempty"`
	Active          bool                      `json:"active,omitempty"`
	NeedsYouSince   *time.Time                `json:"needsYouSince,omitempty"`
	Numbered        bool                      `json:"numbered,omitempty"`
	NeedsRank       int                       `json:"needsRank,omitempty"`
	NoReply         string                    `json:"noReply,omitempty"`
	CardShown       bool                      `json:"cardShown,omitempty"`
	WorkCard        *agentsapi.Card           `json:"workCard,omitempty"`
	Activity        *toolActivity             `json:"activity,omitempty"`
	ChildStatus     string                    `json:"childStatus,omitempty"`
	Failure         *sessionFailure           `json:"failure,omitempty"`
	Reopen          *failureAction            `json:"reopen,omitempty"`
	Continued       *handoffNext              `json:"continued,omitempty"`
	HandoffChain    []chainEntry              `json:"handoffChain,omitempty"`
	ReviewProgress  *reviewProgress           `json:"reviewProgress,omitempty"`
	Repo            string                    `json:"repo,omitempty"`
	TaskSummary     string                    `json:"taskSummary,omitempty"`
	TaskRows        []taskRow                 `json:"taskRows,omitempty"`
	TaskBadge       string                    `json:"taskBadge,omitempty"`
	Archivable      bool                      `json:"archivable,omitempty"`
	TaskFinished    bool                      `json:"taskFinished,omitempty"`
	Requests        []string                  `json:"requests,omitempty"`
	Gate            string                    `json:"gate,omitempty"`
	Ungated         *ungatedView              `json:"ungated,omitempty"`
	LimitShare      map[string]float64        `json:"limitShare,omitempty"`
	ShareLabel      string                    `json:"shareLabel,omitempty"`
	NestUnder       string                    `json:"nestUnder,omitempty"`
	GateRound       *gateRound                `json:"gateRound,omitempty"`
	Hidden          bool                      `json:"hidden,omitempty"`
	RowUnder        string                    `json:"rowUnder,omitempty"`
	Landing         *landingView              `json:"landing,omitempty"`
	LandQueue       *queuePlace               `json:"landQueue,omitempty"`
	QueueOwner      *queueOwned               `json:"queueOwner,omitempty"`
	SlotWait        *slotWaitView             `json:"slotWait,omitempty"`
	SlotHold        *slotHoldView             `json:"slotHold,omitempty"`
	SlotWaits       bool                      `json:"slotWaits,omitempty"`
	TurnHeld        bool                      `json:"turnHeld,omitempty"`
	DocsWaiting     []docWaiting              `json:"docsWaiting,omitempty"`
	CallHeld        bool                      `json:"callHeld,omitempty"`
	Calls           []callView                `json:"calls,omitempty"`
	HeldRound       *heldRoundView            `json:"heldRound,omitempty"`
	ShareWords      map[string]string         `json:"shareWords,omitempty"`
	ShareDetail     string                    `json:"shareDetail,omitempty"`
	Aside           *asideView                `json:"aside,omitempty"`
	CanAside        bool                      `json:"canAside,omitempty"`
	Discussion      *agentsapi.Discussion     `json:"discussion,omitempty"`
	CardDiscussion  *agentsapi.CardDiscussion `json:"cardDiscussion,omitempty"`
	Suggestion      string                    `json:"suggestion,omitempty"`
	ListKey         string                    `json:"listKey,omitempty"`
	ListGroupKey    string                    `json:"listGroupKey,omitempty"`
	ListGroupLabel  string                    `json:"listGroupLabel,omitempty"`
	ListGroupBoard  bool                      `json:"listGroupBoard,omitempty"`
	RowWord         string                    `json:"rowWord,omitempty"`
	RowLine         string                    `json:"rowLine,omitempty"`
	RowTone         string                    `json:"rowTone,omitempty"`
	RowGlyph        string                    `json:"rowGlyph,omitempty"`
	RowFolded       *string                   `json:"rowFolded,omitempty"`
	RowFoldedTone   string                    `json:"rowFoldedTone,omitempty"`
	ListOpen        int                       `json:"listOpen,omitempty"`
	Older           bool                      `json:"older,omitempty"`
	ClosedRow       string                    `json:"closedRow,omitempty"`
	ClosedLabel     string                    `json:"closedLabel,omitempty"`
	ClosedTime      string                    `json:"closedTime,omitempty"`
	InboxKey        string                    `json:"inboxKey,omitempty"`
	InboxTarget     string                    `json:"inboxTarget,omitempty"`
	InboxWords      string                    `json:"inboxWords,omitempty"`
	Overlaps        []neighbours.Entry        `json:"overlaps,omitempty"`
	inbox           inboxEntry
	askedBy         string
	underCard       bool
	pausedInCron    bool
	entry           *needEntry
	need            *runNeed
	gatePoint       string
}

type docWaiting struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Kind  string `json:"kind,omitempty"`
	Rel   string `json:"rel,omitempty"`
}

type loadStamps struct {
	turns      int
	modeLabel  string
	unprompted bool
}

type sessionFailure struct {
	Word    string          `json:"word"`
	Badge   string          `json:"badge"`
	Line    string          `json:"line"`
	Actions []failureAction `json:"actions,omitempty"`
}

type toolActivity struct {
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

type pendingSummary struct {
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	Tool    string    `json:"tool,omitempty"`
	Role    string    `json:"role,omitempty"`
	OnMac   bool      `json:"onMac,omitempty"`
	Lead    string    `json:"lead,omitempty"`
	Subject string    `json:"subject,omitempty"`
	At      time.Time `json:"at"`

	first string
	more  int
	// ageless says that At is only the last activity of the session, since the start of the wait is not stored.
	ageless bool
}

type sessionStore interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
}

// Unread reports belong to the session. A previous client also kept the
// order in which it wanted to open them. Only import the unread reports.
type savedRecord struct {
	record
	Open  []gatedDoc `json:"openOnSelect"`
	Later struct {
		Docs []gatedDoc `json:"docs"`
	} `json:"docsLater"`
}

func (r savedRecord) current() record {
	for _, d := range append(r.Open, r.Later.Docs...) {
		if !slices.ContainsFunc(r.UnreadDocs, func(other gatedDoc) bool { return sameDoc(d, other) }) {
			r.UnreadDocs = append(r.UnreadDocs, d)
		}
	}
	return r.record
}

func loadRecords(ctx context.Context, kv sessionStore) ([]record, error) {
	keys, err := kv.StorageList(ctx, sessionKey)
	if err != nil {
		return nil, err
	}
	var ids []string
	latest := map[string]record{}
	legacy := map[string]string{}
	for _, k := range keys {
		var stored savedRecord
		found, err := kv.StorageGet(ctx, k, &stored)
		if err != nil {
			fmt.Fprintf(os.Stderr, "agents: skip the session record %s: %v\n", k, err)
		}
		if err != nil || !found || !agentsapi.Valid(stored.ID) {
			continue
		}
		rec := stored.current()
		if !strings.Contains(strings.TrimPrefix(k, sessionKey), "/") {
			legacy[rec.ID] = k
		}
		prev, seen := latest[rec.ID]
		if !seen {
			ids = append(ids, rec.ID)
		}
		if !seen || rec.UpdatedAt.After(prev.UpdatedAt) {
			latest[rec.ID] = rec
		}
	}
	out := make([]record, 0, len(ids))
	for _, id := range ids {
		rec := latest[id]
		out = append(out, rec)
		old, ok := legacy[id]
		if !ok {
			continue
		}
		err := kv.StorageSet(ctx, sessionStorageKey(rec), rec)
		if err == nil {
			err = kv.StorageDelete(ctx, old)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "agents: migrate session:", err)
		}
	}
	return out, nil
}

func (r record) loadStamps() loadStamps {
	return loadStamps{turns: r.Turns, modeLabel: r.ModeLabel, unprompted: r.Unprompted}
}

func (r *record) setLoadStamps(st loadStamps) {
	r.Turns, r.ModeLabel, r.Unprompted = st.turns, st.modeLabel, st.unprompted
}

func (r record) forWire() record {
	r.HubPrior, r.HubMissed, r.HubSeen, r.HubAsks = nil, nil, nil, nil
	r.DocIndex, r.NeighboursTold, r.QueueTold, r.LandOverlap = nil, nil, nil, nil
	r.Prompts, r.PromptArms, r.Routed = nil, nil, false
	r.PermAskedAt, r.Discuss, r.talk = nil, nil, r.cardTalk()
	return r.hideStart()
}

func (r record) hideStart() record {
	r.BacklogTask, r.Making, r.ClientStart = 0, nil, nil
	r.HandoffRequest, r.HandingAsks, r.HandoffAsk, r.Tail, r.NotifiedTurn = "", nil, nil, nil, 0
	return r
}

func (r record) startOf(workspace string, task int) bool {
	return task > 0 && r.Workspace == workspace && r.BacklogTask == task
}

func (r record) closed() bool {
	return r.Status == statusClosed
}

func (r record) beforeClose() record {
	r.Status = r.ClosedStatus
	return r
}

func (r record) restricted() bool {
	return len(r.DisallowedTools) > 0 && r.GateFor == nil && r.Aside == nil || r.SystemPrompt != "" || r.StartMode != "" || r.Night != ""
}

func (r record) lean() bool {
	return r.Aside == nil && !r.restricted() && (r.ParentSession != "" || r.Run != nil || r.GateFor != nil || r.Card != nil)
}

func (r record) pinnedModel() string {
	if !r.restricted() {
		return ""
	}
	return r.StartModel
}

func titleOf(text string) string {
	return clipRunes(texts.FirstLine(text), titleRunes)
}

func storedNotify(policy string) string {
	if policy == notifyAll {
		return ""
	}
	return policy
}

func sessionStorageKey(rec record) string {
	return sessionKey + rec.Workspace + "/" + rec.ID
}

func modeStorageKey(agentID, worktree string) string {
	return modeKey + agentKeyPart(agentID) + worktreeHash(worktree)
}

func configStorageKey(agentID, id, worktree string) string {
	return configKey + agentKeyPart(agentID) + id + "/" + worktreeHash(worktree)
}

func agentKeyPart(agentID string) string {
	if agentID == "" || agentID == agentsapi.LegacyAgent {
		return ""
	}
	return agentID + "/"
}

func worktreeHash(worktree string) string {
	sum := sha256.Sum256([]byte(worktree))
	return hex.EncodeToString(sum[:])
}
