package main

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/plural"
)

const (
	sectionID        = "backlog"
	groupPrefix      = "group:"
	pinGroup         = groupPrefix + "pinned"
	tagsNode         = "tags"
	tagAll           = "all"
	tagPrefix        = "tag:"
	tagMenu          = "tagMenu"
	maxTagChips      = 100
	searchNode       = "search"
	formLines        = 8
	noteLines        = 4
	formReasonLines  = 3
	minLaneMoves     = 2
	sectionGap       = 12
	rowGap           = 2
	titleGap         = 4
	rowLines         = 2
	lifecycleGap     = 12
	maxRows          = 4500
	offlineClosed    = 100
	maxActors        = 8
	maxOpenName      = 32
	maxBranchSlug    = 32
	actReveal        = "reveal"
	modeField        = "mode"
	whereField       = "where"
	promptField      = "prompt"
	noteField        = "note"
	descriptionField = "description"
	tagsField        = "tagsText"
	linkField        = "linkText"
	attachField      = "attachText"
	reasonField      = "reasonText"
	boardField       = "board"
	reasonHint       = "Why it won't be done"
	releaseKey       = "x"
	whereNew         = "worktree"
	agentClaude      = "claude"
	runRef           = "run:"
	youActor         = "you"
	ownerMark        = "|"
	graphIcon        = "point.3.connected.trianglepath.dotted"
	dayLayout        = "Jan 2 15:04"
	timeLayout       = "15:04"
	failedIcon       = "xmark.circle"
	failedBack       = "failed → back"
	toneDanger       = "danger"
	closedSuffix     = " (closed)"
	stateTag         = "tag"
	stateTags        = "tags"
	pickedTag        = "contains(" + stateTags + ", " + stateTag + ") ? " + stateTag + " : ''"
	stateEditing     = "editing"
	stateLinking     = "linking"
	stateNoting      = "noting"
	stateRoot        = "root"
	statePrompting   = "prompting"
	emptyRest        = " Start agent hands a task to a session; it owns the task until it ends or you take it back."
	emptyText        = "Tasks are ideas and todos, for you or for an agent." + emptyRest
	homeEmptyText    = "Tasks are ideas and todos outside your projects, for you or for an agent." + emptyRest
)

var (
	groupOrder    = []string{statusInProgress, statusTodo, statusIdea, statusNotNow, statusDone, statusWontDo}
	statusLabels  = map[string]string{statusInProgress: "In progress", statusTodo: "Todo", statusIdea: "Idea", statusNotNow: "Not now", statusDone: "Done", statusWontDo: "Won't do"}
	statusIcons   = map[string]string{statusInProgress: "play.circle", statusTodo: "circle", statusIdea: "lightbulb", statusNotNow: "moon.zzz", statusDone: "checkmark.circle", statusWontDo: "nosign"}
	priorityText  = map[string]string{priorityHigh: "!! High", priorityNormal: "Normal", priorityLow: "↓ Low"}
	priorityNames = map[string]string{priorityHigh: "High", priorityNormal: "Normal", priorityLow: "Low"}
	moveTargets   = []string{statusTodo, statusIdea, statusNotNow}
	priorities    = []string{priorityHigh, priorityNormal, priorityLow}
	editStatuses  = []string{statusTodo, statusIdea, statusNotNow, statusDone}
	placeHelp     = map[string]string{placeDiscuss: "In a discussion", placeBoard: "On a board"}
	linkWords     = map[string]string{linkBlockedBy: "blocked by", linkBlocks: "blocks", linkRelates: "relates to"}
	attachIcons   = map[string]string{attachFile: "doc", attachImage: "photo", attachArtifact: "square.on.square", attachURL: "link"}
	attachWords   = map[string]string{attachFile: "worktree", attachImage: "image", attachArtifact: "artifact", attachURL: "link"}
	moveLabels    = map[string]string{whyCreated: "created", whyStarted: "Start agent", whyClaimed: "claimed", whyReleased: "released", whyDone: "done", whyTakenBack: "taken back", whyStopped: "stopped", whyWontDo: "won't do", whySent: "sent to a board", whyReturned: "returned"}
	attachCounts  = map[string][2]string{attachFile: {"1 file", "%d files"}, attachImage: {"1 image", "%d images"}, attachArtifact: {"1 artifact", "%d artifacts"}, attachURL: {"1 URL", "%d URLs"}}
)

type owner struct {
	label    string
	session  bool
	stale    bool
	run      string
	runTitle string
	state    string
	agent    string
	status   string
	failure  string
	needsYou bool
}

func ownerLabel(owner, title string, stale bool) string {
	switch {
	case owner == userOwner:
		return "you"
	case strings.HasPrefix(owner, sessionPfx):
		label := cmp.Or(title, owner)
		if stale {
			label += closedSuffix
		}
		return label
	}
	return owner
}

func labelOf(owners map[string]owner, id string) string {
	if o, ok := owners[id]; ok {
		return o.label
	}
	return ownerLabel(id, "", false)
}

func tagCounts(tasks []Task) map[string]int {
	counts := map[string]int{}
	for _, t := range tasks {
		if closed(t.Status) {
			continue
		}
		for _, tag := range t.Tags {
			counts[tag]++
		}
	}
	return counts
}

func actionFor(verb, value string) string {
	return verb + "." + strings.ReplaceAll(value, "_", "-")
}

func leftMove(history []OwnerMove, who string) (OwnerMove, bool) {
	for i := len(history) - 1; i > 0; i-- {
		if history[i-1].Owner == who {
			return history[i], true
		}
	}
	return OwnerMove{}, false
}

func moveWords(m OwnerMove) string {
	if m.failed() {
		return moveLabels[m.Why] + " · " + m.Failure
	}
	return moveLabels[m.Why]
}

func when(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return " · " + at.Local().Format(dayLayout)
}

func laneActor(m OwnerMove, owners map[string]owner) sdui.LaneActor {
	switch {
	case m.Owner == userOwner:
		return sdui.LaneActor{ID: youActor, Label: "you", Icon: "person"}
	case m.Run != "":
		return sdui.LaneActor{ID: runRef + m.Run, Label: cmp.Or(m.RunTitle, "graph") + " · run", Icon: graphIcon}
	case strings.HasPrefix(m.Owner, sessionPfx):
		label := cmp.Or(m.Title, m.Owner)
		if o, ok := owners[m.Owner]; ok && o.label != "" && o.label != m.Owner {
			label = o.label
		}
		return sdui.LaneActor{ID: m.Owner, Label: label, Icon: "sparkles"}
	}
	return sdui.LaneActor{ID: m.Owner, Label: m.Owner, Icon: "terminal"}
}

func ownerLanes(t *Task, owners map[string]owner) sdui.Node {
	history := ownerHistory(*t)
	actorOf := func(m OwnerMove) sdui.LaneActor { return laneActor(m, owners) }
	failed := map[string]bool{}
	for i := 1; i < len(history); i++ {
		if history[i].failed() {
			failed[actorOf(history[i-1]).ID] = true
		}
	}
	keep := map[string]bool{}
	for i := len(history) - 1; i >= 0 && len(keep) < maxActors; i-- {
		keep[actorOf(history[i]).ID] = true
	}
	var actors []sdui.LaneActor
	since := map[string]time.Time{}
	for _, m := range history {
		if a := actorOf(m); keep[a.ID] && !slices.ContainsFunc(actors, func(b sdui.LaneActor) bool { return b.ID == a.ID }) {
			if failed[a.ID] {
				a.Icon, a.Tone = failedIcon, toneDanger
			}
			actors = append(actors, a)
			since[a.ID] = m.At
		}
	}
	titles := make([]string, len(actors))
	for i, a := range actors {
		titles[i] = strings.TrimSuffix(a.Label, closedSuffix)
	}
	shown := slices.Clone(titles)
	for _, layout := range []string{"15:04", "15:04:05"} {
		counts := map[string]int{}
		for _, t := range shown {
			counts[t]++
		}
		for i, a := range actors {
			if counts[shown[i]] > 1 && !since[a.ID].IsZero() {
				shown[i] = since[a.ID].Local().Format(layout) + " · " + titles[i]
			}
		}
	}
	for i := range actors {
		actors[i].Label = shown[i] + strings.TrimPrefix(actors[i].Label, titles[i])
	}
	moves := make([]sdui.LaneMove, 0, len(history))
	var day time.Time
	for _, m := range history {
		a := actorOf(m)
		if !keep[a.ID] {
			continue
		}
		mv := sdui.LaneMove{Actor: a.ID, Cause: len(moves) - 1, Label: moveLabels[m.Why], Tooltip: a.Label + " · " + moveWords(m) + when(m.At), User: m.Why == whyStarted || m.Why == whyTakenBack || m.Why == whySent || m.Why == whyReturned}
		if a.ID != youActor && a.Icon != "terminal" {
			mv.Ref = a.ID
		}
		if m.failed() && len(moves) > 0 {
			mv.Label = failedBack
			moves[len(moves)-1].Tone = toneDanger
		}
		if at := m.At.Local(); !m.At.IsZero() {
			mv.Time = at.Format(timeLayout)
			if y, mo, d := at.Date(); day.IsZero() || y != day.Year() || mo != day.Month() || d != day.Day() {
				mv.Time, day = at.Format(dayLayout), at
			}
		}
		moves = append(moves, mv)
	}
	if n := len(moves); n > 0 {
		moves[n-1].Current = true
		moves[n-1].Last = n > 1
	}
	return sdui.Lanes("owners", sdui.LanesProps{Actors: actors, Moves: moves, Title: "Owners"})
}

func lifecycle() sdui.Node {
	chip := func(status string) sdui.Node {
		return sdui.WithDisabled(sdui.WithVariant(sdui.Button("step-"+status, statusLabels[status], statusIcons[status]), sdui.VariantSecondary))
	}
	var steps []sdui.Node
	for i, status := range []string{statusIdea, statusTodo, statusInProgress, statusDone} {
		if i > 0 {
			steps = append(steps, sdui.MutedText("→"))
		}
		steps = append(steps, chip(status))
	}
	parks := sdui.HStack(sdui.MutedText("or parks in"), chip(statusNotNow), sdui.MutedText("· In progress is owned by you or a session"))
	v := sdui.WithGap(sdui.WithAlign(sdui.VStack(sdui.MutedText("A task moves through"), sdui.HStack(steps...), parks), sdui.AlignCenter), lifecycleGap)
	v.ID = "lifecycle"
	return v
}

func descriptionRev(html string) int {
	h := fnv.New32a()
	h.Write([]byte(html))
	return int(h.Sum32()&0x7fffffff) | 1
}

type primaryView struct {
	Action  string        `json:"action"`
	Label   string        `json:"label"`
	Summary string        `json:"summary,omitempty"`
	Session string        `json:"session,omitempty"`
	Run     string        `json:"run,omitempty"`
	Start   *startChoices `json:"start,omitempty"`
}

type startAgent struct {
	Value   string        `json:"value"`
	Label   string        `json:"label"`
	Word    string        `json:"word,omitempty"`
	Blocked string        `json:"blocked,omitempty"`
	Models  []sdui.Option `json:"models"`
	Efforts []sdui.Option `json:"efforts"`
	Modes   []sdui.Option `json:"modes"`
}

type startChoices struct {
	Agents []startAgent  `json:"agents"`
	Modes  []sdui.Option `json:"modes"`
	Where  []sdui.Option `json:"where"`
	Prompt string        `json:"prompt"`
	Owns   string        `json:"owns"`
}

type ownerLine struct {
	Who     string    `json:"who"`
	What    string    `json:"what"`
	At      time.Time `json:"at,omitzero"`
	Tone    string    `json:"tone,omitempty"`
	Session string    `json:"session,omitempty"`
}

func startChoicesFor(t *Task, linked map[int]Task, cat agentpick.Catalog) *startChoices {
	first := cat.Agent("")
	agents := append([]agentpick.Agent{first}, slices.DeleteFunc(slices.Clone(cat.Agents), func(a agentpick.Agent) bool { return a.Agent == first.Agent })...)
	out := &startChoices{Agents: make([]startAgent, 0, len(agents)), Modes: modeOptions(cat, ""), Where: whereOptions(t), Prompt: startBody(*t, linked), Owns: sessionOwnsLine(t)}
	for _, a := range agents {
		out.Agents = append(out.Agents, startAgent{Value: a.Agent, Label: a.Label, Word: a.Word, Blocked: a.Blocked, Models: withDefault(a.Models), Efforts: withDefault(a.Efforts), Modes: modeOptions(cat, a.Agent)})
	}
	return out
}

func withDefault(opts []agentpick.Option) []sdui.Option {
	out := []sdui.Option{{Value: "", Label: "Default"}}
	for _, o := range opts {
		if strings.EqualFold(o.Value, "default") {
			continue
		}
		out = append(out, sdui.Option{Value: o.Value, Label: o.Label})
	}
	return out
}

func ownerLines(t Task, owners map[string]owner) ([]ownerLine, *ownerLine, string) {
	moves := ownerHistory(t)
	line := func(who, id string, m OwnerMove) ownerLine {
		l := ownerLine{Who: who, What: moveWords(m), At: m.At}
		if m.failed() {
			l.Tone = toneDanger
		}
		if strings.HasPrefix(id, sessionPfx) {
			l.Session = id
		}
		return l
	}
	history := make([]ownerLine, 0, len(moves))
	for _, m := range moves {
		history = append(history, line(laneActor(m, owners).Label, m.Owner, m))
	}
	var last *ownerLine
	if m, ok := leftMove(moves, t.LastClaimedBy); ok && t.LastClaimedBy != "" {
		l := line(labelOf(owners, t.LastClaimedBy), t.LastClaimedBy, m)
		if m.failed() {
			l.At = time.Time{}
		}
		last = &l
	}
	state := ""
	if t.Status == statusInProgress {
		state = owners[t.ClaimedBy].state
	}
	return history, last, state
}

func storePrimary(t *Task, cur owner) *primaryView {
	switch {
	case t.Board != nil && t.Board.closed():
		return nil
	case t.Board != nil:
		return &primaryView{Action: actTakeBack, Label: "Stop card and return to " + statusLabels[t.home()]}
	case t.Discussion != nil:
		return &primaryView{Action: actReveal, Label: "Open discussion", Session: t.Discussion.Session}
	}
	return primary(t, cur)
}

func primary(t *Task, cur owner) *primaryView {
	start := &primaryView{Action: actStart, Label: "Start agent", Summary: startSummary(t)}
	switch {
	case t.Status == statusTodo || t.Status == statusIdea:
		return start
	case t.Status != statusInProgress:
		return nil
	case t.ClaimedBy == userOwner:
		return start
	case cur.session && !cur.stale:
		return &primaryView{Action: actReveal, Label: "Open " + texts.Clip(cmp.Or(cur.runTitle, cur.label), maxOpenName), Session: t.ClaimedBy, Run: cur.run}
	case cur.session:
		return start
	}
	return &primaryView{Action: actTakeBack, Label: "Take back"}
}

func whereOptions(t *Task) []sdui.Option {
	return []sdui.Option{{Value: "", Label: "this worktree"}, {Value: whereNew, Label: "a new worktree · " + branchFor(t)}}
}

func sessionOwnsLine(t *Task) string {
	return fmt.Sprintf("The session owns #%d until it ends or you take it back.", t.ID)
}

func modeOptions(cat agentpick.Catalog, agentID string) []sdui.Option {
	opts := []sdui.Option{{Value: "", Label: "Last used"}}
	a := cat.Agent(agentID)
	for _, m := range a.Modes {
		opts = append(opts, sdui.Option{Value: m.Value, Label: m.Label})
	}
	if len(a.Modes) == 0 && a.Agent == agentClaude {
		for _, m := range agentsapi.ClaudeModes {
			opts = append(opts, sdui.Option{Value: m.ID, Label: m.Label})
		}
	}
	return opts
}

func branchFor(t *Task) string {
	var slug []rune
	dash := true
	for _, r := range strings.ToLower(t.Title) {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		switch {
		case ok:
			slug, dash = append(slug, r), false
		case !dash:
			slug, dash = append(slug, '-'), true
		}
		if len(slug) >= maxBranchSlug {
			break
		}
	}
	name := fmt.Sprintf("backlog/%d", t.ID)
	if s := strings.Trim(string(slug), "-"); s != "" {
		name += "-" + s
	}
	return name
}

func startSummary(t *Task) string {
	var parts []string
	if strings.TrimSpace(t.Description) != "" {
		parts = append(parts, "description")
	}
	if n := len(t.Links); n > 0 {
		parts = append(parts, plural.Count(n, "1 link", "%d links"))
	}
	if n := len(t.Attachments); n > 0 {
		kind := t.Attachments[0].Kind
		words := attachCounts[kind]
		if slices.ContainsFunc(t.Attachments, func(a Attachment) bool { return a.Kind != kind }) {
			words = [2]string{"1 attachment", "%d attachments"}
		}
		parts = append(parts, plural.Count(n, words[0], words[1]))
	}
	return strings.Join(parts, ", ")
}

func options(values []string, labels map[string]string) []sdui.Option {
	out := make([]sdui.Option, 0, len(values))
	for _, v := range values {
		out = append(out, sdui.Option{Value: v, Label: cmp.Or(labels[v], automation.Capitalize(v))})
	}
	return out
}
