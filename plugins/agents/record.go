package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"clubmate/pkg/texts"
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
	pendingAskDoc   = "askDoc"

	notifyAll        = "all"
	notifyNeedsInput = "needs-input"
	notifyMuted      = "muted"

	sessionKey = "session/"
	modeKey    = "mode/"
	configKey  = "config/"
	advisorKey = "advisor/"
	finishKey  = "finish/default"
	afkKey     = "afk/default"

	titleRunes   = 80
	renameRunes  = 24
	titleAsksMax = 3
	summaryRunes = 200
)

var pendingKinds = []string{entryPermission, pendingQuestion, pendingConnect, pendingLand, pendingFailed, pendingAskDoc}

var notifyPolicies = []string{notifyAll, notifyNeedsInput, notifyMuted}

type record struct {
	ID             string `json:"id"`
	Workspace      string `json:"workspace"`
	Worktree       string `json:"worktree"`
	Agent          string `json:"agent"`
	AgentSessionID string `json:"agentSessionId"`
	ClosedBranch   string `json:"closedBranch,omitempty"`
	lineage
	Run             *agentsapi.Run  `json:"run,omitempty"`
	Card            *agentsapi.Card `json:"card,omitempty"`
	CronJob         string          `json:"cronJob,omitempty"`
	Trigger         string          `json:"trigger,omitempty"`
	Title           string          `json:"title"`
	TitleSet        bool            `json:"titleSet,omitempty"`
	TitleAsks       int             `json:"titleAsks,omitempty"`
	Status          string          `json:"status"`
	Mode            string          `json:"mode"`
	ModeLabel       string          `json:"modeLabel,omitempty"`
	Turns           int             `json:"turns,omitempty"`
	Unprompted      bool            `json:"unprompted,omitempty"`
	Finish          string          `json:"finish,omitempty"`
	Handoff         string          `json:"handoff,omitempty"`
	HandoffLanded   string          `json:"handoffLanded,omitempty"`
	CardLand        bool            `json:"cardLand,omitempty"`
	HandoffNotes    string          `json:"handoffNotes,omitempty"`
	AFK             bool            `json:"afk,omitempty"`
	AFKBy           string          `json:"afkBy,omitempty"`
	StartedBy       string          `json:"startedBy,omitempty"`
	Suspended       bool            `json:"suspended,omitempty"`
	Hooked          bool            `json:"hooked,omitempty"`
	AutoClosed      bool            `json:"autoClosed,omitempty"`
	CleanupOnSeen   bool            `json:"cleanupOnSeen,omitempty"`
	ClosedStatus    string          `json:"closedStatus,omitempty"`
	Review          bool            `json:"review,omitempty"`
	AsksParent      bool            `json:"asksParent,omitempty"`
	PermAskedAt     *time.Time      `json:"permAskedAt,omitempty"`
	Reminding       bool            `json:"reminding,omitempty"`
	MayAsk          bool            `json:"mayAsk,omitempty"`
	Offers          []offerRef      `json:"offerRefs,omitempty"`
	BrowserUntil    time.Time       `json:"browserUntil,omitzero"`
	OpenCount       int             `json:"openCount,omitempty"`
	OpenDecisions   int             `json:"openDecisions,omitempty"`
	OpenOffers      int             `json:"openOffers,omitempty"`
	OpenSince       time.Time       `json:"openSince,omitzero"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
	Asks            bool            `json:"asks"`
	Question        string          `json:"question,omitempty"`
	Notify          string          `json:"notify,omitempty"`
	Error           string          `json:"error,omitempty"`
	DisallowedTools []string        `json:"disallowedTools,omitempty"`
	SystemPrompt    string          `json:"systemPrompt,omitempty"`
	StartMode       string          `json:"startMode,omitempty"`
	FirstMode       string          `json:"firstMode,omitempty"`
	StartModel      string          `json:"startModel,omitempty"`
	StartEffort     string          `json:"startEffort,omitempty"`
	ModelID         string          `json:"modelId,omitempty"`
	ModelName       string          `json:"modelName,omitempty"`
	EffortName      string          `json:"effortName,omitempty"`
	Exp             *expTag         `json:"exp,omitempty"`
	Prompts         *promptVersion  `json:"prompts,omitempty"`
	PromptArms      promptArms      `json:"promptArms,omitempty"`
	Routed          bool            `json:"routed,omitempty"`
	StartNotice     string          `json:"startNotice,omitempty"`
	Night           string          `json:"night,omitempty"`
	NightSealed     bool            `json:"nightSealed,omitempty"`
	Refused         int             `json:"refused,omitempty"`
	Reads           []string        `json:"reads,omitempty"`
	Allow           []string        `json:"allow,omitempty"`
	RepoPath        string          `json:"repoPath,omitempty"`
	GateFor         *gateFor        `json:"gateFor,omitempty"`
	GateSince       string          `json:"gateSince,omitempty"`
	Bases           []string        `json:"bases,omitempty"`
	GateAt          time.Time       `json:"gateAt,omitzero"`
	Held            *heldTurn       `json:"held,omitempty"`
	HeldGate        string          `json:"heldGate,omitempty"`
	Calls           []*callHold     `json:"calls,omitempty"`
	Spare           []callSpare     `json:"spare,omitempty"`
	GatedDocs       []gatedDoc      `json:"gatedDocs,omitempty"`
	OpenOnSelect    []gatedDoc      `json:"openOnSelect,omitempty"`
	DocsLater       *docsLater      `json:"docsLater,omitempty"`
	LimitWait       *limitWait      `json:"limitWait,omitempty"`
	AuthWait        bool            `json:"authWait,omitempty"`
	SignIn          string          `json:"signIn,omitempty"`
	Aside           *asideInfo      `json:"asideInfo,omitempty"`
	Discuss         *discussInfo    `json:"discuss,omitempty"`
	ForkedFrom      string          `json:"forkedFrom,omitempty"`
	ComposerDraft   *composerDraft  `json:"composerDraft,omitempty"`
	DraftRev        int64           `json:"draftRev,omitempty"`
	DocIndex        *docIndex       `json:"docIndex,omitempty"`

	Task            *taskRecord      `json:"task,omitempty"`
	ConnectRequests []connectRequest `json:"connectRequests,omitempty"`
	AskDocs         []string         `json:"askDocs,omitempty"`
	HereCards       []string         `json:"hereCards,omitempty"`
	AskDocLine      string           `json:"askDocLine,omitempty"`
	AskHoldUntil    time.Time        `json:"askHoldUntil,omitzero"`
	LandReviews     []landReview     `json:"landReviews,omitempty"`
	QueueAsks       []queueAsk       `json:"queueAsks,omitempty"`
	AfkConnected    []string         `json:"afkConnected,omitempty"`
	Queue           []queuedPrompt   `json:"queue,omitempty"`
	TurnsOwed       []agentsapi.Turn `json:"turnsOwed,omitempty"`
	QueueSpilled    bool             `json:"queueSpilled,omitempty"`
	NeighboursTold  []string         `json:"neighboursTold,omitempty"`
	MemoryBlockTurn int              `json:"memoryBlockTurn,omitempty"`
	HubSeen         map[string]int64 `json:"hubSeen,omitempty"`
	HubPrior        []string         `json:"hubPrior,omitempty"`
	HubMissed       []int64          `json:"hubMissed,omitempty"`
	QueueTold       []string         `json:"queueTold,omitempty"`
	LandOverlap     []overlapEntry   `json:"landOverlap,omitempty"`

	secretCards []*entry
}

type sessionInfo struct {
	*record
	AgentLabel      string                `json:"agentLabel,omitempty"`
	AgentWords      string                `json:"agentWords,omitempty"`
	Can             agentsapi.Can         `json:"can,omitzero"`
	Kind            string                `json:"kind,omitempty"`
	Home            string                `json:"home,omitempty"`
	Label           string                `json:"label,omitempty"`
	Settings        string                `json:"settings,omitempty"`
	RowDetail       string                `json:"rowDetail,omitempty"`
	AskHoldWord     string                `json:"askHoldWord,omitempty"`
	AskHeaderWord   string                `json:"askHeaderWord,omitempty"`
	Pending         []string              `json:"pending,omitempty"`
	CardRequests    []string              `json:"cardRequests,omitempty"`
	PendingSummary  *pendingSummary       `json:"pendingSummary,omitempty"`
	TurnStartedAt   *time.Time            `json:"turnStartedAt,omitempty"`
	NotifyEffective string                `json:"notifyEffective"`
	NeedsYou        bool                  `json:"needsYou"`
	Service         bool                  `json:"service,omitempty"`
	Group           string                `json:"group,omitempty"`
	Paused          bool                  `json:"paused,omitempty"`
	PausedUntil     *int64                `json:"pausedUntil,omitempty"`
	Active          bool                  `json:"active,omitempty"`
	NeedsYouSince   *time.Time            `json:"needsYouSince,omitempty"`
	Numbered        bool                  `json:"numbered,omitempty"`
	NeedsRank       int                   `json:"needsRank,omitempty"`
	Activity        *toolActivity         `json:"activity,omitempty"`
	ChildStatus     string                `json:"childStatus,omitempty"`
	Failure         *sessionFailure       `json:"failure,omitempty"`
	Reopen          *failureAction        `json:"reopen,omitempty"`
	Continued       *handoffNext          `json:"continued,omitempty"`
	HandoffChain    []chainEntry          `json:"handoffChain,omitempty"`
	ReviewProgress  *reviewProgress       `json:"reviewProgress,omitempty"`
	Repo            string                `json:"repo,omitempty"`
	TaskSummary     string                `json:"taskSummary,omitempty"`
	TaskRows        []taskRow             `json:"taskRows,omitempty"`
	TaskBadge       string                `json:"taskBadge,omitempty"`
	Archivable      bool                  `json:"archivable,omitempty"`
	TaskFinished    bool                  `json:"taskFinished,omitempty"`
	Requests        []string              `json:"requests,omitempty"`
	Gate            string                `json:"gate,omitempty"`
	Ungated         *ungatedView          `json:"ungated,omitempty"`
	LimitShare      map[string]float64    `json:"limitShare,omitempty"`
	ShareLabel      string                `json:"shareLabel,omitempty"`
	NestUnder       string                `json:"nestUnder,omitempty"`
	GateRound       *gateRound            `json:"gateRound,omitempty"`
	Hidden          bool                  `json:"hidden,omitempty"`
	RowUnder        string                `json:"rowUnder,omitempty"`
	Landing         *landingView          `json:"landing,omitempty"`
	LandQueue       *queuePlace           `json:"landQueue,omitempty"`
	QueueOwner      *queueOwned           `json:"queueOwner,omitempty"`
	SlotWait        *slotWaitView         `json:"slotWait,omitempty"`
	SlotHold        *slotHoldView         `json:"slotHold,omitempty"`
	SlotWaits       bool                  `json:"slotWaits,omitempty"`
	TurnHeld        bool                  `json:"turnHeld,omitempty"`
	DocsWaiting     []docWaiting          `json:"docsWaiting,omitempty"`
	CallHeld        bool                  `json:"callHeld,omitempty"`
	Calls           []callView            `json:"calls,omitempty"`
	HeldRound       *heldRoundView        `json:"heldRound,omitempty"`
	ShareWords      map[string]string     `json:"shareWords,omitempty"`
	ShareDetail     string                `json:"shareDetail,omitempty"`
	Aside           *asideView            `json:"aside,omitempty"`
	CanAside        bool                  `json:"canAside,omitempty"`
	Discussion      *agentsapi.Discussion `json:"discussion,omitempty"`
	Suggestion      string                `json:"suggestion,omitempty"`
	ListKey         string                `json:"listKey,omitempty"`
	ListGroupKey    string                `json:"listGroupKey,omitempty"`
	ListGroupLabel  string                `json:"listGroupLabel,omitempty"`
	ListGroupBoard  bool                  `json:"listGroupBoard,omitempty"`
	RowWord         string                `json:"rowWord,omitempty"`
	RowLine         string                `json:"rowLine,omitempty"`
	RowTone         string                `json:"rowTone,omitempty"`
	RowGlyph        string                `json:"rowGlyph,omitempty"`
	RowFolded       *string               `json:"rowFolded,omitempty"`
	ListOpen        int                   `json:"listOpen,omitempty"`
	Older           bool                  `json:"older,omitempty"`
	InboxKey        string                `json:"inboxKey,omitempty"`
	InboxTarget     string                `json:"inboxTarget,omitempty"`
	InboxWords      string                `json:"inboxWords,omitempty"`
	Overlaps        []overlapEntry        `json:"overlaps,omitempty"`
	inbox           inboxEntry
	askedBy         string
	underCard       bool
	gatePoint       string
	olderRoot       string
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
}

type sessionStore interface {
	StorageList(ctx context.Context, prefix string) ([]string, error)
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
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
		var rec record
		if found, err := kv.StorageGet(ctx, k, &rec); err != nil || !found || !agentsapi.Valid(rec.ID) {
			continue
		}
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

func (r record) closed() bool {
	return r.Status == statusClosed
}

func (r record) restricted() bool {
	return len(r.DisallowedTools) > 0 && r.GateFor == nil && r.Aside == nil || r.SystemPrompt != "" || r.StartMode != "" || r.Night != ""
}

func (r record) lean() bool {
	return r.Aside == nil && !r.restricted() && (r.ParentSession != "" || r.Run != nil || r.GateFor != nil)
}

func (r record) ownAdvisor() bool {
	return r.ParentSession != "" || r.Card != nil || r.lean()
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
	if agentID == "" || agentID == agentClaude {
		return ""
	}
	return agentID + "/"
}

func advisorStorageKey(worktree string) string {
	return advisorKey + worktreeHash(worktree)
}

func worktreeHash(worktree string) string {
	sum := sha256.Sum256([]byte(worktree))
	return hex.EncodeToString(sum[:])
}
