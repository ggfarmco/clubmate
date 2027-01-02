package main

import (
	"cmp"
	"encoding/json"
	"hash/fnv"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	cursorSep  = ":"
	callKeySep = "."
)

var transcriptEpoch = strconv.FormatInt(time.Now().UnixNano(), 36)

const (
	entryUser       = "user"
	entryAgent      = "agent"
	entryThought    = "thought"
	entryTool       = "tool"
	entryPlan       = "plan"
	entryPermission = "permission"
	entryNotice     = "notice"
	entryCompaction = "compaction"
)

var (
	chunkKinds       = map[string]string{harness.UpdateUserMessageChunk: entryUser, harness.UpdateAgentMessageChunk: entryAgent, harness.UpdateAgentThoughtChunk: entryThought}
	editKinds        = []string{"edit", "delete", "move"}
	openToolStatuses = []string{"", "pending", "in_progress"}
	unkeptToolFields = []string{"sessionUpdate", "rawOutput", "_meta"}
)

type transcriptState struct {
	failedTurn string
	entries    []*entry
	index      map[string]int
	openTools  map[string]int
	commands   []harness.AvailableCommand
	modes      []harness.Mode
	configs    []harness.ConfigOption
	usage      *harness.UsageUpdate
	turns      []turnInfo
	turn       int
	nextID     int
	stamp      int64
	rewoundAt  int64
	applying   bool
	edited     bool
	prompted   bool
	senders    []string
	at         time.Time
	stepAt     time.Time
	lastEnd    time.Time
	cost       costMeter

	presented    map[int][]presentedDoc
	docStats     map[string]docStat
	ended        map[int]bool
	reviewStates map[string]map[int64]string

	subagents map[string]*subagent

	askDocs askdoc.List

	openState
	offerState

	work transcript.Log
}

type transcriptView struct {
	Session   record                     `json:"session"`
	Modes     []harness.Mode             `json:"modes"`
	Configs   []harness.ConfigOption     `json:"configOptions"`
	Usage     *harness.UsageUpdate       `json:"usage,omitempty"`
	Commands  []harness.AvailableCommand `json:"commands"`
	Turns     []turnInfo                 `json:"turns"`
	Entries   []*entry                   `json:"entries"`
	Cursor    string                     `json:"cursor,omitempty"`
	Delta     bool                       `json:"delta,omitempty"`
	HeaderRev string                     `json:"headerRev,omitempty"`
	Request   *sdui.Node                 `json:"request,omitempty"`
	Repos     *sdui.Node                 `json:"repos,omitempty"`
	Result    *transcriptResult          `json:"result,omitempty"`

	Prefills     []prefillView           `json:"prefills,omitempty"`
	OptionAsides []optionAsideView       `json:"optionAsides,omitempty"`
	Pinned       *sdui.Node              `json:"pinned,omitempty"`
	AsidePanel   *asidePanel             `json:"asidePanel,omitempty"`
	Chip         []sdui.ComposerChipPart `json:"chip,omitempty"`
	AskBar       *askBarView             `json:"askBar,omitempty"`
	AskDock      *askDockView            `json:"askDock,omitempty"`
	AskComposer  *askComposerView        `json:"askComposer,omitempty"`
	AskDraft     *askDraftView           `json:"askDraft,omitempty"`
	AskNotice    *askNoticeView          `json:"askNotice,omitempty"`
	Pickers      []sdui.Picker           `json:"pickers,omitempty"`

	ReviewStates map[string]map[int64]string `json:"-"`
	NoMaterials  bool                        `json:"-"`

	pos cursor
}

type keptHeaderView struct {
	transcriptView
	Modes    []harness.Mode             `json:"modes,omitempty"`
	Configs  []harness.ConfigOption     `json:"configOptions,omitempty"`
	Commands []harness.AvailableCommand `json:"commands,omitempty"`
	Turns    []turnInfo                 `json:"turns,omitempty"`
	Kept     []string                   `json:"kept"`
}

func (v transcriptView) headerRev() string {
	raw, err := json.Marshal(struct {
		Modes    []harness.Mode             `json:"modes"`
		Configs  []harness.ConfigOption     `json:"configOptions"`
		Commands []harness.AvailableCommand `json:"commands"`
		Turns    []turnInfo                 `json:"turns"`
	}{v.Modes, v.Configs, v.Commands, v.Turns})
	if err != nil {
		return ""
	}
	h := fnv.New64a()
	h.Write(raw)
	return strconv.FormatUint(h.Sum64(), 36)
}

func (v transcriptView) keepingHeader(rev string) any {
	if !v.Delta || rev == "" || rev != v.HeaderRev {
		return v
	}
	return keptHeaderView{transcriptView: v, Kept: []string{"modes", "configOptions", "commands", "turns"}}
}

type entry struct {
	Kind      string                     `json:"kind"`
	ID        string                     `json:"id"`
	Turn      int                        `json:"turn"`
	Text      string                     `json:"text,omitempty"`
	Content   []json.RawMessage          `json:"content,omitempty"`
	Tool      map[string]json.RawMessage `json:"tool,omitempty"`
	Plan      json.RawMessage            `json:"plan,omitempty"`
	ToolCall  json.RawMessage            `json:"toolCall,omitempty"`
	Options   []harness.PermissionOption `json:"options,omitempty"`
	Outcome   *harness.PermissionOutcome `json:"outcome,omitempty"`
	Notice    json.RawMessage            `json:"notice,omitempty"`
	From      string                     `json:"from,omitempty"`
	Subagent  string                     `json:"subagent,omitempty"`
	Stoppable bool                       `json:"stoppable,omitempty"`
	Card      *permissionContent         `json:"card,omitempty"`
	AFK       *afkCard                   `json:"afk,omitempty"`

	Elicitation *elicitation `json:"elicitation,omitempty"`
	Secret      string       `json:"-"`
	Ask         string       `json:"-"`
	Ran         bool         `json:"-"`
	answeredBy  string
	// cursorThread is the agent thread of cursor, empty for the thread that the session has now.
	cursorThread string
	// answers says that the prompt has the answers of the user, in the words of Clubmate.
	answers    bool
	replied    bool
	Response   *harness.Answer `json:"response,omitempty"`
	AskedDoc   *askedDocMark   `json:"askedDoc,omitempty"`
	Completed  bool            `json:"completed,omitempty"`
	At         time.Time       `json:"at,omitzero"`
	Since      time.Time       `json:"since,omitzero"`
	AnsweredAt time.Time       `json:"answeredAt,omitzero"`

	Compaction *compaction         `json:"compaction,omitempty"`
	Doc        string              `json:"doc,omitempty"`
	DocLinks   map[string]string   `json:"docLinks,omitempty"`
	DocCards   []sdui.DocCard      `json:"docCards,omitempty"`
	AskDocs    []sdui.DocCard      `json:"questionDocs,omitempty"`
	Images     []sdui.ImageRef     `json:"images,omitempty"`
	ImageLinks map[string]string   `json:"imageLinks,omitempty"`
	CodeLinks  map[string]codeLink `json:"codeLinks,omitempty"`
	TaskLinks  map[string]string   `json:"taskLinks,omitempty"`
	CardLinks  map[string]cardLink `json:"cardLinks,omitempty"`
	Hidden     bool                `json:"hidden,omitempty"`
	Open       bool                `json:"open,omitempty"`
	Handoff    *handoffMark        `json:"handoff,omitempty"`
	Voice      *voicePrompt        `json:"voice,omitempty"`
	Spoken     bool                `json:"spoken,omitempty"`
	Review     *reviewSent         `json:"review,omitempty"`
	Gate       *gateMessage        `json:"gateMessage,omitempty"`
	Call       *callBlock          `json:"gate,omitempty"`
	HeldCalls  []*entry            `json:"heldCalls,omitempty"`

	AskDoc *askDocEntry `json:"askDoc,omitempty"`

	Offer *offerCard `json:"offer,omitempty"`

	Items    []openItem `json:"items,omitempty"`
	Overflow []int      `json:"overflow,omitempty"`
	Later    bool       `json:"later,omitempty"`
	Line     string     `json:"line,omitempty"`

	Summary   *toolSummary `json:"toolSummary,omitempty"`
	ToolGroup string       `json:"toolGroup,omitempty"`

	Rewind bool `json:"rewind,omitempty"`

	asked    *cardAsk
	node     *nodeCache
	sub      *subagent
	toolName string
	seq      int64
	minor    int64
	closed   bool
	marked   string
	numbers  []int
	links    []docrender.Number
	group    string
	cursor   string

	copied        *entry
	copiedWorking bool
}

type voicePrompt struct {
	Heard     string `json:"heard"`
	Utterance string `json:"utterance"`
}

type permissionContent struct {
	Text    string                  `json:"text"`
	Title   string                  `json:"title"`
	Command string                  `json:"command,omitempty"`
	Caption string                  `json:"caption,omitempty"`
	Options []sdui.PermissionOption `json:"options"`
	Note    string                  `json:"note,omitempty"`
	Secret  bool                    `json:"secret,omitempty"`
}

type turnInfo struct {
	report        *entry
	Turn          int      `json:"turn"`
	CheckpointSha string   `json:"checkpointSha"`
	StopReason    string   `json:"stopReason,omitempty"`
	Commits       []string `json:"commits,omitempty"`
	Ended         bool     `json:"ended,omitempty"`
	relayed       bool
	userPrompted  bool
	failed        bool
	stoppedBy     *stopper
	endedAt       time.Time
	opener        *saidPrompt
	joined        []saidPrompt
}

const stoppedByAgent = "agent"

const (
	stopViaUI         = "ui"
	stopViaCommand    = "command"
	stopViaSendNow    = "sendNow"
	stopViaCallCard   = "callCard"
	stopViaHeldCard   = "heldCard"
	stopViaToolGate   = "toolGate"
	stopViaNightLimit = "nightLimit"
	stopViaNightEnded = "nightEnded"
)

type stopper struct {
	StoppedBy      string `json:"stoppedBy,omitempty"`
	StoppedByTitle string `json:"stoppedByTitle,omitempty"`
	StoppedVia     string `json:"stoppedVia,omitempty"`
	StoppedNode    string `json:"stoppedNode,omitempty"`
	StoppedDevice  string `json:"stoppedDevice,omitempty"`
}

func stoppedByClubmate(via string) stopper {
	return stopper{StoppedBy: actorClubmate, StoppedVia: via}
}

func userStop(via string) stopper {
	return stopper{StoppedVia: via}
}

func uiStop(ev pluginsdk.UIEvent) stopper {
	return stopper{StoppedVia: stopViaUI, StoppedNode: ev.NodeID, StoppedDevice: ev.Device}
}

type cancelPayload struct {
	harness.SessionRef
	stopper
}

type promptPayload struct {
	harness.SentPrompt
	From      string       `json:"from,omitempty"`
	FromTitle string       `json:"fromTitle,omitempty"`
	Steered   bool         `json:"steered,omitempty"`
	Voice     bool         `json:"voice,omitempty"`
	Review    *reviewSent  `json:"review,omitempty"`
	Sent      string       `json:"sent,omitempty"`
	Queued    []string     `json:"queued,omitempty"`
	Gate      *gateMessage `json:"gate,omitempty"`
	Relayed   bool         `json:"relayed,omitempty"`
	At        time.Time    `json:"at,omitzero"`
	Answers   bool         `json:"answers,omitempty"`
}

type permissionPayload struct {
	ID        string          `json:"id"`
	RequestID string          `json:"requestId"`
	Secret    string          `json:"secret,omitempty"`
	Ask       string          `json:"ask,omitempty"`
	Params    json.RawMessage `json:"params"`
}

type answerPayload struct {
	Request string                    `json:"request"`
	Outcome harness.PermissionOutcome `json:"outcome"`
}

type configPayload struct {
	ConfigID      string                 `json:"configId"`
	Value         string                 `json:"value"`
	ConfigOptions []harness.ConfigOption `json:"configOptions,omitempty"`
}

type checkpointPayload struct {
	Turn int    `json:"turn"`
	Sha  string `json:"sha"`
}

type turnEndPayload struct {
	StopReason string `json:"stopReason,omitempty"`
	Error      string `json:"error,omitempty"`
}

type noticeUpdate struct {
	SessionUpdate string `json:"sessionUpdate,omitempty"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Repo          string `json:"repo,omitempty"`
	Path          string `json:"path,omitempty"`
}

func (s *session) view(fromTurn int) transcriptView {
	return s.viewOf(fromTurn, nil, nil, true)
}

func (s *session) viewSince(fromTurn int, since *cursor, always func(*entry) bool) transcriptView {
	return s.viewOf(fromTurn, since, always, false)
}

// restoreImagesLocked writes the images that only the log holds to the disk, away from the lock, and draws their messages again.
func (s *session) restoreImagesLocked() {
	lost := s.sent.TakeLost()
	if lost == nil || s.deleted {
		return
	}
	go func() {
		restored := lost.Restore()
		s.mu.Lock()
		for id, refs := range restored {
			if i, ok := s.index[key(entryUser, id)]; ok {
				s.entries[i].Images = refs
				s.touch(s.entries[i])
			}
		}
		s.mu.Unlock()
		s.changed(changeUpdate, false)
	}()
}

// viewOf copies the transcript. A view with shared entries takes the copy of the view before for each entry that did not
// change, so its reader changes none of them.
func (s *session) viewOf(fromTurn int, since *cursor, always func(*entry) bool, shared bool) transcriptView {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.restoreImagesLocked()
	v := transcriptView{Session: s.rec.hideStart(), Modes: slices.Clone(s.modes), Configs: slices.Clone(s.configs), Usage: s.usage, Commands: slices.Clone(s.commands), Turns: slices.Clone(s.turns), ReviewStates: maps.Clone(s.reviewStates)}
	v.Session.DocIndex, v.Session.Prompts, v.Session.PromptArms, v.Session.Routed, v.Session.HubAsks = nil, nil, nil, false, nil
	v.Session.PermAskedAt, v.Session.LastEnd = nil, nil
	v.NoMaterials = !hasMaterials(s.loaded, s.rec, s.presented, s.entries, s.opens, s.askDocs)
	high := s.log.High()
	if since != nil && (since.seq > high || since.seq < s.rewoundAt) {
		since = nil
	}
	marked := markedTexts(s.entries, s.opens)
	numbers := openNumbers(s.opens)
	opened := openThoughts(s.entries, s.runningTurnLocked())
	handoffs := s.handoffsLocked()
	groups := s.toolGroupsLocked()
	if shared && fromTurn == 0 {
		v.Entries = make([]*entry, 0, len(s.entries))
	}
	for i, en := range s.entries {
		if since == nil && en.Turn < fromTurn {
			continue
		}
		s.refreshLocked(en)
		changed, derived := en.node == nil, false
		if opened[en] != en.Open {
			en.Open, en.node, derived = opened[en], nil, true
		}
		if h := handoffs[en]; !sameHandoff(h, en.Handoff) {
			en.Handoff, en.node, derived = h, nil, true
		}
		if marked[en] != en.marked {
			en.marked, en.node, derived = marked[en], nil, true
		}
		if !slices.Equal(numbers[en], en.numbers) {
			en.numbers, en.node, derived = numbers[en], nil, true
		}
		var askDocs []sdui.DocCard
		if asksWithDocs(en) && s.perms[en.ID] != nil {
			askDocs = s.questionDocsLocked(en.Turn)
		}
		if !slices.Equal(askDocs, en.AskDocs) {
			en.AskDocs, en.node, derived = askDocs, nil, true
		}
		if m := s.askedMarkLocked(en); !sameAsked(m, en.AskedDoc) {
			en.AskedDoc, en.node, derived = m, nil, true
		}
		if g := groups[i]; g != en.group {
			en.group, derived = g, true
		}
		if en.node == nil {
			en.node = new(nodeCache)
		}
		if shared && !changed && !derived && en.copied != nil && en.copiedWorking == s.workingLocked() && en.sub == nil && en.Kind != entryAskDoc {
			v.Entries = append(v.Entries, en.copied)
			continue
		}
		c := *en
		c.sub, c.copied, c.copiedWorking, en.copied = nil, nil, false, nil
		c.Text = cmp.Or(en.marked, en.Text)
		c.Items = withNumbers(en.Items, en.numbers)
		c.ToolGroup = en.group
		c.Rewind = en.cursor != ""
		if en.sub != nil {
			c.HeldCalls = heldInside(en.sub)
		}
		closed := false
		if en.Tool != nil && (en.sub == nil && !s.workingLocked() || en.sub != nil && s.proc == nil) {
			if tool, ok := closeTool(en.Tool); ok {
				c.Tool, c.node, c.Stoppable, closed = tool, nil, false, true
			}
		}
		if !s.workingLocked() && c.Compaction != nil && c.Compaction.Status == compactionRunning {
			c.Compaction, c.node, closed = &compaction{Status: compactionCancelled}, nil, true
		}
		if closed != en.closed {
			en.closed, derived = closed, true
		}
		if derived {
			en.seq = high
		}
		if changed || derived {
			s.minor++
			en.minor = s.minor
		}
		c.seq, c.minor = en.seq, en.minor
		if shared {
			en.copied, en.copiedWorking = &c, s.workingLocked()
		}
		if since == nil || c.pos().after(*since) || always != nil && always(&c) {
			v.Entries = append(v.Entries, &c)
		}
	}
	v.pos, v.Delta = cursor{seq: high, minor: s.minor}, since != nil
	v.Cursor = v.pos.format("")
	return v
}

func (s *session) stampDerivableLocked() {
	opened := map[int]bool{}
	for _, en := range s.opens {
		opened[en.Turn] = true
	}
	high := s.log.High()
	for _, en := range s.entries {
		s.refreshLocked(en)
		if derivable(en, opened) {
			en.seq = high
		}
	}
	s.stampGroupsLocked()
}

func derivable(en *entry, opened map[int]bool) bool {
	switch {
	case en.Kind == entryOpenItems, en.Kind == entryAgent && opened[en.Turn]:
		return true
	case len(en.links) > 0, len(en.DocLinks) > 0, len(en.DocCards) > 0, len(en.Images) > 0, len(en.ImageLinks) > 0, len(en.CodeLinks) > 0:
		return true
	case en.Compaction != nil:
		return en.Compaction.Status == compactionRunning
	case en.Tool != nil:
		_, open := closeTool(en.Tool)
		return open
	}
	return false
}

func (s *session) touch(en *entry) {
	en.node, en.seq = nil, s.stampLocked()
}

func (s *session) stampLocked() int64 {
	if s.applying {
		return s.stamp
	}
	return s.log.High()
}

type cursor struct {
	seq   int64
	minor int64
}

func (en *entry) pos() cursor {
	return cursor{seq: en.seq, minor: en.minor}
}

func (c cursor) after(o cursor) bool {
	return c.seq > o.seq || c.seq == o.seq && c.minor > o.minor
}

func (c cursor) format(ctx string) string {
	return strings.Join([]string{strconv.FormatInt(c.seq, 10), strconv.FormatInt(c.minor, 10), transcriptEpoch, ctx}, cursorSep)
}

func parseCursor(text string) (cursor, string, bool) {
	parts := strings.Split(text, cursorSep)
	if len(parts) != 4 {
		return cursor{}, "", false
	}
	seq, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || seq < 0 {
		return cursor{}, "", false
	}
	minor, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || minor < 0 {
		return cursor{}, "", false
	}
	if parts[2] != transcriptEpoch {
		minor = 0
	}
	return cursor{seq: seq, minor: minor}, parts[3], true
}

func (v transcriptView) lastTurn() transcriptView {
	last := 0
	for _, en := range v.Entries {
		last = max(last, en.Turn)
	}
	for _, t := range v.Turns {
		last = max(last, t.Turn)
	}
	v.Modes, v.Configs, v.Commands = nil, nil, nil
	v.Turns = slices.DeleteFunc(v.Turns, func(t turnInfo) bool { return t.Turn != last })
	v.Entries = slices.DeleteFunc(v.Entries, func(en *entry) bool { return en.Turn != last })
	return v
}

func dropImageData(entries []*entry) {
	for _, en := range entries {
		content := make([]json.RawMessage, 0, len(en.Content))
		for _, raw := range en.Content {
			var b harness.ContentBlock
			if json.Unmarshal(raw, &b) == nil && b.Type == "image" {
				b.Data = ""
				if stripped, err := json.Marshal(b); err == nil {
					raw = stripped
				}
			}
			content = append(content, raw)
		}
		en.Content, en.node = content, nil
	}
}

func compactTools(entries []*entry) {
	for _, en := range entries {
		if en.Tool == nil {
			continue
		}
		var items []json.RawMessage
		if json.Unmarshal(en.Tool["content"], &items) != nil {
			continue
		}
		kept := make([]json.RawMessage, 0, len(items))
		for _, raw := range items {
			var item struct {
				Content harness.ContentBlock `json:"content"`
			}
			if json.Unmarshal(raw, &item) == nil && item.Content.Type == "image" {
				continue
			}
			kept = append(kept, raw)
		}
		if len(kept) < len(items) {
			en.Tool, en.node = maps.Clone(en.Tool), nil
			en.Tool["content"], _ = json.Marshal(kept)
		}
	}
}

func (s *session) update(params json.RawMessage) {
	var n harness.UpdateRecord
	if json.Unmarshal(params, &n) != nil || len(n.Update) == 0 {
		return
	}
	var head harness.UpdateHeader
	if json.Unmarshal(n.Update, &head) != nil {
		return
	}
	var chunk harness.ContentChunk
	var summary harness.CompactionSummaryChunk
	id, text, streamed := "", "", false
	if _, chunked := chunkKinds[head.SessionUpdate]; chunked && json.Unmarshal(n.Update, &chunk) == nil && chunk.Content.Type == "text" {
		id, text, streamed = chunk.MessageID, chunk.Content.Text, true
	} else if head.SessionUpdate == harness.UpdateCompactionChunk && json.Unmarshal(n.Update, &summary) == nil && summary.Content.Type == "text" {
		id, text, streamed = summary.CompactionID, summary.Content.Text, true
	}
	var leaked []string
	if !streamed {
		n.Update, leaked = s.masks.Payload(kindUpdate, n.Update)
	}
	s.mu.Lock()
	s.loadLocked()
	s.leakLocked(secretsapi.SurfaceTranscript, leaked)
	e := s.envelope(s.actor(), kindUpdate, n.Update)
	if n.SessionID != "" && s.rec.AgentSessionID != "" && n.SessionID != s.rec.AgentSessionID {
		e.AgentSession = n.SessionID
	}
	if !streamed {
		s.breakTextLocked(e.AgentSession, kindUpdate, head.SessionUpdate)
	}
	switch {
	case streamed:
		if (head.SessionUpdate == harness.UpdateAgentMessageChunk || head.SessionUpdate == harness.UpdateAgentThoughtChunk) && text != "" {
			s.refused = ""
		}
	case head.SessionUpdate == harness.UpdateUsage && !hasCost(n.Update):
		s.log.Latest(e)
		e.Seq = s.log.High()
	default:
		e.Seq = s.log.Write(e)
	}
	title, mode := s.rec.Title, s.rec.Mode
	was := s.callStatusLocked(e.AgentSession, head.SessionUpdate, n.Update)
	if streamed {
		s.chunkLocked(e, head.SessionUpdate, id, text)
	} else {
		s.apply(e)
	}
	lateCost := head.SessionUpdate == harness.UpdateUsage && s.rec.closed()
	idleCost := head.SessionUpdate == harness.UpdateUsage && (lateCost || !s.running) && hasCost(n.Update)
	if head.SessionUpdate == harness.UpdateToolCallUpdate {
		s.gateFailedLocked(e.AgentSession, n.Update)
	}
	ran := s.endedCallLocked(e.AgentSession, head.SessionUpdate, was, n.Update)
	slot := slotCallOf(head.SessionUpdate, n.Update)
	edit := s.editedCallLocked(e.AgentSession, head.SessionUpdate, n.Update)
	var started, ended, free bool
	var cut *steerCut
	if e.AgentSession == "" {
		started, ended = s.trackLocked(head.SessionUpdate, n.Update)
		if isToolUpdate(head.SessionUpdate) {
			free, cut = s.steerToolLocked(was, n.Update)
		}
	}
	meta := title != s.rec.Title || mode != s.rec.Mode
	var prog *agentsapi.Progress
	if e.AgentSession == "" && head.SessionUpdate == harness.UpdateToolCall {
		prog = s.progressLocked()
	}
	s.mu.Unlock()
	if prog != nil && s.onProgress != nil {
		go s.onProgress(*prog)
	}
	if ended {
		s.payRefusals()
	}
	if meta {
		s.changed(changeUpdate, true)
	} else {
		s.changed(changeStream, false)
	}
	if idleCost {
		s.keepCost(lateCost)
	}
	if lateCost && s.costed != nil {
		go s.costed()
	}
	s.cycleMoved(started, ended)
	if ran != nil && s.ran != nil {
		go s.ran(*ran)
	}
	if slot != nil && s.slotted != nil {
		go s.slotted(*slot)
	}
	if edit != nil && s.queueEdit != nil {
		s.startEdit(*edit)
	}
	switch {
	case cut != nil && s.steerCut != nil:
		go func() {
			s.steerCut(*cut)
			if free && s.toolsFree != nil {
				s.toolsFree()
			}
		}()
	case free && s.toolsFree != nil:
		go s.toolsFree()
	}
	if s.moved != nil && isToolUpdate(head.SessionUpdate) {
		s.moved()
	}
}

func (s *session) progressLocked() *agentsapi.Progress {
	n := len(s.entries)
	if n == 0 || s.entries[n-1].Kind != entryTool || s.rec.closed() {
		return nil
	}
	p := &agentsapi.Progress{Workspace: s.rec.Workspace, Session: s.rec.ID, Turn: s.turn}
	_ = json.Unmarshal(s.entries[n-1].Tool["kind"], &p.Tool)
	if n >= 2 {
		if prev := s.entries[n-2]; prev.Kind == entryAgent && prev.Turn == s.turn && prev.ID != s.progressAt {
			s.progressAt = prev.ID
			p.Text = strings.TrimSpace(prev.Text)
		}
	}
	return p
}

func (s *session) notice(title, description string) {
	s.noticeUpdate(noticeUpdate{SessionUpdate: harness.UpdateNotice, Title: title, Description: description})
}

func (s *session) noticeOnce(title, description string) {
	s.mu.Lock()
	s.loadLocked()
	if n := len(s.entries); n > 0 && s.entries[n-1].Kind == entryNotice {
		var last noticeUpdate
		if json.Unmarshal(s.entries[n-1].Notice, &last) == nil && last.Title == title {
			s.mu.Unlock()
			return
		}
	}
	s.recordLocked(actorClubmate, kindUpdate, noticeUpdate{SessionUpdate: harness.UpdateNotice, Title: title, Description: description})
	s.mu.Unlock()
	s.changed(changeUpdate, false)
}

func (s *session) setStartNotice(text string) {
	s.mu.Lock()
	s.rec.StartNotice = text
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func (s *session) noticeUpdate(n noticeUpdate) {
	s.mu.Lock()
	s.recordLocked(actorClubmate, kindUpdate, n)
	s.mu.Unlock()
	s.changed(changeUpdate, false)
}

func (s *session) apply(e envelope) {
	s.stamp, s.applying = e.Seq, true
	s.work.Stale()
	defer func() {
		s.stamp, s.applying = 0, false
		s.stampRecLocked()
	}()
	s.at = e.TS
	if e.Turn > s.turn {
		s.turn = e.Turn
	}
	switch e.Kind {
	case kindUpdate:
		if e.AgentSession != "" {
			s.applySubagent(e.Turn, e.AgentSession, e.Payload)
			return
		}
		s.applyUpdate(e.Turn, e.Payload)
	case kindNew, kindResume:
		s.loseSubagents()
		var res harness.Opened
		if json.Unmarshal(e.Payload, &res) != nil {
			return
		}
		if res.Modes != nil {
			s.modes = res.Modes.AvailableModes
			s.rec.Mode = res.Modes.CurrentModeID
		}
		if res.ConfigOptions != nil {
			s.configs = res.ConfigOptions
			s.noteModelLocked()
		}
	case kindSetMode:
		var req harness.ModeSet
		if json.Unmarshal(e.Payload, &req) == nil {
			s.rec.Mode = req.ModeID
		}
	case kindSetConfig:
		var p configPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			s.applyConfig(p)
		}
	case kindCheckpoint:
		var p checkpointPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			s.turnInfo(p.Turn).CheckpointSha = p.Sha
		}
	case kindCommits:
		var p commitsPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			s.turnInfo(p.Turn).Commits = p.Commits
		}
	case kindPrompt:
		s.failedTurn = ""
		s.applyPrompt(e)
		s.stepAt = e.TS
		if e.Actor == actorUser {
			s.seeOffers()
		}
	case kindTurnEnd:
		if s.ended == nil {
			s.ended = map[int]bool{}
		}
		s.ended[e.Turn] = true
		s.lastEnd = e.TS
		s.stepAt = time.Time{}
		s.turnInfo(e.Turn).Ended = true
		s.turnInfo(e.Turn).endedAt = e.TS
		s.endHandoffs(e.Turn, e.TS)
		s.linkDocs(e.Turn)
		var p turnEndPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			s.turnInfo(e.Turn).StopReason = cmp.Or(p.StopReason, s.turnInfo(e.Turn).StopReason)
			s.turnInfo(e.Turn).failed = p.Error != "" || p.StopReason == harness.StopCancelled
			s.failedTurn = strings.TrimPrefix(acpErrorRe.ReplaceAllString(texts.FirstLine(p.Error), ""), internalErrorPrefix)
		}
	case kindPresented:
		var p presentedDoc
		if json.Unmarshal(e.Payload, &p) == nil && p.Path != "" {
			p.At = e.TS
			s.present(e.Turn, p)
		}
	case kindUnsent:
		s.applyUnsent(e.Turn, e.Payload)
	case kindError:
		if t := s.turnInfo(e.Turn); !t.Ended {
			t.failed = true
		}
		s.failedTurn = ""
	case kindCancel:
		var p cancelPayload
		if t := s.findTurn(e.Turn); t != nil && t.stoppedBy == nil && json.Unmarshal(e.Payload, &p) == nil {
			t.stoppedBy = &p.stopper
		}
		s.cancelTools(e.Turn)
	case kindPermission:
		s.nextID++
		var p permissionPayload
		var req harness.PermissionRequest
		if json.Unmarshal(e.Payload, &p) == nil && json.Unmarshal(p.Params, &req) == nil {
			en := s.upsert(entryPermission, p.ID, e.Turn)
			en.ToolCall, en.Options, en.Secret, en.Ask = req.ToolCall, req.Options, p.Secret, p.Ask
			if sub := s.subagents[req.SessionID]; sub != nil {
				en.Subagent = sub.name()
			}
		}
	case kindAnswer:
		var p answerPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			if i, ok := s.index[key(entryPermission, p.Request)]; ok {
				s.entries[i].Outcome, s.entries[i].AnsweredAt = &p.Outcome, e.TS
				s.touch(s.entries[i])
			}
		}
	case kindElicitation:
		s.nextID++
		s.applyElicitation(e)
	case kindElicitationAnswer:
		s.applyElicitationAnswer(e)
	case kindElicitationComplete:
		s.applyElicitationComplete(e)
	case kindElicitationPress:
		s.applyElicitationPress(e)
	case kindElicitationBounce:
		s.applyElicitationBounce(e)
	case kindBoardBounce:
		s.applyBoardBounce(e)
	case kindElicitationReopen:
		s.applyElicitationReopen(e)
	case kindClose:
		s.applyClose()
	case kindRemovedStep:
		var p struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(e.Payload, &p) == nil && p.ID != "" {
			s.nextID++
		}
	case kindAskDoc:
		s.applyAskDoc(e)
	case kindAskPicked:
		s.applyAskPicked(e)
	case kindAskClosed:
		s.applyAskClosed(e)
	case kindOpenItems:
		s.applyOpenItems(e)
	case kindOpenChanged:
		s.applyOpenChanged(e)
	case kindOffer:
		s.applyOffer(e)
	case kindOfferState:
		s.applyOfferState(e)
	case kindReviewClosed:
		s.applyReviewClosed(e)
	case kindLanded, kindWorkTree, kindResult, kindResultFacts:
		if applyWork(&s.work, e) {
			s.rec.HasResult = s.rec.HasResult || e.Kind == kindResult
			s.turnInfo(e.Turn)
		}
	}
}

func (s *session) applyConfig(p configPayload) {
	defer s.noteModelLocked()
	if p.ConfigOptions != nil {
		s.configs = p.ConfigOptions
		return
	}
	for i, o := range s.configs {
		if o.ID == p.ConfigID {
			s.configs[i].CurrentValue = o.Encode(p.Value)
		}
	}
}

func (s *session) noteModelLocked() {
	s.rec.ModelID, s.rec.ModelName = "", ""
	s.rec.EffortName = ""
	for _, o := range s.configs {
		name := o.Current()
		if c, ok := o.Choice(name); ok {
			name = cmp.Or(c.Name, c.Value)
		}
		switch o.Category {
		case harness.CategoryModel:
			s.rec.ModelID, s.rec.ModelName = o.Current(), name
		case harness.CategoryThoughtLevel:
			s.rec.EffortName = name
		}
	}
}

func (s *session) applyPrompt(e envelope) {
	var req promptPayload
	if json.Unmarshal(e.Payload, &req) != nil {
		return
	}
	s.turnInfo(e.Turn)
	s.prompted = true
	if e.Actor == actorUser && !req.Relayed && userWrote(req.From, req.text()) {
		s.hearOpen()
		if _, p := s.lastPress(); p != nil && e.Turn > p.last() {
			p.Over = true
		}
		s.rec.awaitDoc(s.waitingPress())
	}
	endEarlierTurns(s.turns, e)
	s.turnInfo(e.Turn).hear(req, e)
	id := promptEntryID(e.Turn)
	switch {
	case req.Gate != nil && req.Gate.Call != "":
		id = gateEntryID(req.Gate.Call)
		s.edited = false
		s.hideGateEntry(req.Gate.Call)
		if i, ok := s.index[key(entryTool, req.Gate.Call)]; ok {
			s.touch(s.entries[i])
		}
	case req.Steered:
		s.nextID++
		id += "-" + strconv.Itoa(s.nextID)
	default:
		s.edited = false
		t := s.turnInfo(e.Turn)
		t.relayed = req.Relayed
		t.userPrompted = t.userPrompted || e.Actor == actorUser && !req.Relayed
	}
	en := s.upsert(entryUser, id, e.Turn)
	takeCursor(en, req.text(), &s.rec.replaced)
	if req.FromTitle != "" && !slices.Contains(s.senders, req.FromTitle) {
		s.senders = append(s.senders, req.FromTitle)
	}
	fillPrompt(en, req)
	en.Images = s.sent.Show(id, req.Prompt)
	if req.Gate != nil {
		en.Gate = req.Gate
	}
	if s.rec.Title == "" {
		s.rec.Title = titleOf(en.Text)
	}
}

func endEarlierTurns(turns []turnInfo, e envelope) {
	for i := len(turns) - 1; i >= 0; i-- {
		t := &turns[i]
		if t.Turn >= e.Turn {
			continue
		}
		if !t.endedAt.IsZero() {
			return
		}
		t.endedAt = e.TS
	}
}

func (t *turnInfo) hear(p promptPayload, e envelope) {
	said := saidPrompt{At: p.At, Text: p.text(), Answers: p.Answers}
	if said.At.IsZero() {
		said.At = e.TS
	}
	said.Own = e.Actor == actorUser && !p.Relayed && userWrote(p.From, said.Text) && !strings.HasPrefix(said.Text, clubmatePromptPrefix)
	switch {
	case p.Steered:
		t.joined = append(t.joined, said)
	case t.opener == nil:
		t.opener = &said
	}
}

func (p promptPayload) text() string {
	i := slices.IndexFunc(p.Prompt, func(b harness.ContentBlock) bool { return b.Type == "text" })
	if i < 0 {
		return ""
	}
	return p.Prompt[i].Text
}

func promptEntryID(turn int) string {
	return "prompt-" + strconv.Itoa(turn)
}

func fillPrompt(en *entry, req promptPayload) {
	en.Content = nil
	en.From, en.answers = req.From, req.Answers
	for _, b := range req.Prompt {
		raw, err := json.Marshal(b)
		if err == nil {
			en.Content = append(en.Content, raw)
		}
		if b.Type == "text" && en.Text == "" {
			en.Text = b.Text
		}
	}
	en.Voice, en.Spoken = nil, req.Voice
	en.Review = req.Review
	if v, ok := voiceHeard(req.Voice, en.Text); ok {
		en.Voice, en.Spoken = &v, false
	}
}

func voiceHeard(voice bool, text string) (voicePrompt, bool) {
	var v voicePrompt
	ok := voice && json.Unmarshal([]byte(text), &v) == nil && v.Heard != ""
	return v, ok
}

func (s *session) applyUpdate(turn int, payload json.RawMessage) {
	var head harness.UpdateHeader
	if json.Unmarshal(payload, &head) != nil {
		return
	}
	switch head.SessionUpdate {
	case harness.UpdateUserMessageChunk, harness.UpdateAgentMessageChunk, harness.UpdateAgentThoughtChunk:
		var c harness.ContentChunk
		if json.Unmarshal(payload, &c) != nil {
			return
		}
		s.messageEntry(chunkKinds[head.SessionUpdate], c.MessageID, turn).Text += c.Content.Text
		s.stepAt = s.at
	case harness.UpdateToolCall, harness.UpdateToolCallUpdate:
		s.applyTool(head.SessionUpdate == harness.UpdateToolCall, turn, payload)
		s.stepAt = s.at
	case harness.UpdatePlan:
		s.upsert(entryPlan, "plan-"+strconv.Itoa(turn), turn).Plan = payload
	case harness.UpdateAvailableCommands:
		var u harness.AvailableCommandsUpdate
		if json.Unmarshal(payload, &u) == nil {
			s.commands = u.AvailableCommands
		}
	case harness.UpdateCurrentMode:
		var u harness.CurrentModeUpdate
		if json.Unmarshal(payload, &u) == nil {
			s.rec.Mode = u.CurrentModeID
		}
	case harness.UpdateConfigOption:
		var u harness.ConfigOptionUpdate
		if json.Unmarshal(payload, &u) == nil && u.ConfigOptions != nil {
			s.configs = u.ConfigOptions
			s.noteModelLocked()
		}
	case harness.UpdateSessionInfo:
		var u harness.SessionInfoUpdate
		if json.Unmarshal(payload, &u) == nil && !s.rec.TitleSet && u.Title != nil && *u.Title != "" && !slices.Contains(s.senders, titleOf(*u.Title)) {
			// Claude names the copy that a rewind makes after its source.
			s.rec.Title = titleOf(strings.TrimSuffix(*u.Title, " (fork)"))
		}
	case harness.UpdateSubagent:
		s.announceSubagent(nil, turn, payload)
		s.stepAt = s.at
	case harness.UpdateSessionMessage:
		s.sessionMessage(payload)
		s.stepAt = s.at
	case updateGateMsg:
		s.applyGateMessage(turn, payload)
	case harness.UpdateNotice:
		s.nextID++
		s.upsert(entryNotice, "notice-"+strconv.Itoa(s.nextID), turn).Notice = payload
	case harness.UpdateUsage:
		s.applyUsage(payload)
		if hasCost(payload) {
			s.stepAt = time.Time{}
		}
	case harness.UpdateCompaction, harness.UpdateCompactionChunk:
		s.applyCompaction(head.SessionUpdate, turn, payload)
		s.stepAt = s.at
	case harness.UpdateCursor:
		applyCursor(s.entries, turn, payload, s.touch)
	case harness.UpdateSessionRewound:
		s.applyRewound(payload)
	}
}

func (s *session) applyTool(create bool, turn int, payload json.RawMessage) {
	var fields map[string]json.RawMessage
	var head harness.ToolCallHeader
	if json.Unmarshal(payload, &fields) != nil || json.Unmarshal(payload, &head) != nil || head.ToolCallID == "" {
		return
	}
	name := metaToolName(fields)
	dropUnkeptToolFields(fields)
	en := s.upsert(entryTool, head.ToolCallID, turn)
	en.toolName = cmp.Or(name, en.toolName)
	tool := make(map[string]json.RawMessage, len(en.Tool)+len(fields))
	if !create {
		keepHolds(en.Tool, fields)
		maps.Copy(tool, en.Tool)
	}
	maps.Copy(tool, fields)
	en.Tool = tool
	s.noteToolLocked(en)
	var kind string
	if json.Unmarshal(en.Tool["kind"], &kind) == nil && slices.Contains(editKinds, kind) {
		s.edited = true
		s.work.Edited(turn, editedPaths(en.Tool))
	}
	deriveWork(&s.work, s.rec.Worktree, en)
	en.Doc = s.docOf(en.Tool)
	en.Hidden = hiddenTool(en.Tool)
}

func hiddenTool(tool map[string]json.RawMessage) bool {
	var name, kind, status string
	_ = json.Unmarshal(tool["name"], &name)
	_ = json.Unmarshal(tool["kind"], &kind)
	_ = json.Unmarshal(tool["status"], &status)
	return (name == openItemsTool || name == resultTool) && kind == "other" && status == "completed"
}

func (s *session) docOf(tool map[string]json.RawMessage) string {
	var status string
	if json.Unmarshal(tool["status"], &status) != nil || status != "completed" {
		return ""
	}
	f, _, _ := parseTool(tool)
	var paths []string
	if f.Kind == "edit" {
		for _, l := range f.Locations {
			paths = append(paths, l.Path)
		}
		for _, c := range f.Content {
			if c.Type == "diff" {
				paths = append(paths, c.Path)
			}
		}
	}
	for _, c := range f.Content {
		if c.Type != "content" || c.Content.Type != "resource_link" {
			continue
		}
		if u, err := url.Parse(c.Content.URI); err == nil && u.Scheme == "file" {
			paths = append(paths, u.Path)
		}
	}
	for _, p := range paths {
		if p != "" && (docext.Is(p) || docext.IsArtifact(p)) {
			if !filepath.IsAbs(p) {
				p = filepath.Join(s.rec.Worktree, p)
			}
			return p
		}
	}
	return ""
}

func dropUnkeptToolFields(fields map[string]json.RawMessage) {
	for _, k := range unkeptToolFields {
		delete(fields, k)
	}
}

func (s *session) cancelTools(turn int) {
	for _, en := range s.entries {
		if en.Kind != entryTool || en.Turn != turn || en.sub != nil {
			continue
		}
		if closed, ok := closeTool(en.Tool); ok {
			en.Tool = closed
			s.noteToolLocked(en)
			s.touch(en)
		}
	}
}

func (s *session) openCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.openCallsLocked()
}

func (s *session) openCallsLocked() []string {
	var out []string
	for id, turn := range s.openTools {
		switch {
		case turn == s.turn:
			out = append(out, id)
		case turn < s.turn:
			delete(s.openTools, id)
		}
	}
	return out
}

func (s *session) noteToolLocked(en *entry) {
	var status string
	_ = json.Unmarshal(en.Tool["status"], &status)
	if en.sub == nil && slices.Contains(openToolStatuses, status) {
		if s.openTools == nil {
			s.openTools = map[string]int{}
		}
		if _, known := s.openTools[en.ID]; !known {
			s.rec.callBegan()
		}
		s.openTools[en.ID] = en.Turn
		return
	}
	delete(s.openTools, en.ID)
}

func closeTool(tool map[string]json.RawMessage) (map[string]json.RawMessage, bool) {
	var status string
	_ = json.Unmarshal(tool["status"], &status)
	if !slices.Contains(openToolStatuses, status) {
		return tool, false
	}
	closed := maps.Clone(tool)
	closed["status"] = json.RawMessage(`"cancelled"`)
	return closed, true
}

func (s *session) messageEntry(kind, messageID string, turn int) *entry {
	if messageID != "" {
		return s.upsert(kind, messageID, turn)
	}
	if n := len(s.entries); n > 0 {
		if last := s.entries[n-1]; last.Kind == kind && last.Turn == turn {
			s.touch(last)
			return last
		}
	}
	s.nextID++
	return s.upsert(kind, kind+"-"+strconv.Itoa(s.nextID), turn)
}

func (s *session) upsert(kind, id string, turn int) *entry {
	k := key(kind, id)
	if i, ok := s.index[k]; ok {
		s.touch(s.entries[i])
		return s.entries[i]
	}
	en := &entry{Kind: kind, ID: id, Turn: turn, At: s.at, seq: s.stampLocked()}
	if kind == entryThought {
		en.Since = s.stepAt
	}
	s.index[k] = len(s.entries)
	s.entries = append(s.entries, en)
	return en
}

func (s *session) findTurn(n int) *turnInfo {
	for i := range s.turns {
		if s.turns[i].Turn == n {
			return &s.turns[i]
		}
	}
	return nil
}

func (s *session) turnInfo(n int) *turnInfo {
	if t := s.findTurn(n); t != nil {
		return t
	}
	s.turns = append(s.turns, turnInfo{Turn: n})
	return &s.turns[len(s.turns)-1]
}

func key(kind, id string) string {
	return kind + "/" + id
}

func (s *session) tool(id string) (map[string]json.RawMessage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	i, ok := s.index[key(entryTool, id)]
	if !ok {
		return nil, false
	}
	s.refreshLocked(s.entries[i])
	return maps.Clone(s.entries[i].Tool), true
}
