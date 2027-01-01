package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	connectShown = 3

	connectTitleOne    = "Connect a repo?"
	connectTitleMany   = "Connect %d repos?"
	connectCaptionOne  = "%s wants a folder this workspace doesn't have"
	connectCaptionMany = "%s found folders this workspace doesn't have · asks for all of them at once"
	connectLabel       = "Connect"
	cloneLabel         = "Clone and connect"
	connectHint        = "Space un-ticks the focused repo · ↑↓ moves · the card has the keys until you click the composer"
	connectEffectMany  = "Each becomes a folder of **%s** and stays. %s starts a child session in each, on a new branch, with that repo's own CLAUDE.md and memory; a repo's own rules win over the plan."
	connectSkippedLine = "Un-ticked repos are skipped, not left pending. "
	connectWithout     = "Don't connect: %s goes on without %s and says what is missing."
	connectWithOnly    = "Don't connect: %s goes on with %s only and says what is missing."
	connectCloneFormat = "Clone %s into %s?"
	stateChangedFormat = "%s changed"
	stateBehindFormat  = "%d behind origin/%s"
	stateCleanFormat   = "%s · clean"
	stateOnFormat      = "on %s · clean · last commit %s"
	repoBranchFormat   = "new branch `%s` · %s's own CLAUDE.md and memory"
	repoNoBranchFormat = "new branch · %s's own CLAUDE.md and memory"
	bringsNothing      = "no instructions, graphs or hooks"
	bringsNoGraphs     = "no graphs or hooks"
	trustBoth          = "steps and the hook stay off until you trust them"
	trustBothLong      = "graph steps and the hook stay off until you trust them"
	trustSteps         = "graph steps stay off until you trust them"
	trustHook          = "the hook stays off until you trust it"
	rulesWinNote       = "its rules win over the plan"

	landCaptionFormat = "%d of %d in order · ask before merging"
	landMergeFormat   = "Merge `%s` into `%s`"
	landPRFormat      = "Open a pull request from `%s` into `%s`"
	landRuleFormat    = "By its rule: %s."
	landBeforeFormat  = "%s already landed"
	landAfterOne      = "%s waits for this one"
	landAfterMany     = "%s wait for this one"
	landReviewHint    = "Review opens the diff for this repo; "
	landHintText      = landReviewHint + "Merge lands it now. The card has the keys until you click the composer. No time limit."
	landHoldsFormat   = " Leaving it unlanded holds %s too."
	landLeaveConfirm  = "Leave %s unlanded?"
	landBadgeFormat   = "%d to land"
	landReviewLabel   = "Review"
	landReviewWord    = "Review"
	landMergeLabel    = "Merge"
	landLeaveLabel    = "Leave it unlanded"
	landReviewShort   = "review"
	landMergeShort    = "merge"
	landLeaveShort    = "leave"
	repoFolderIcon    = "folder"
	landHeadNode      = "land"
	belowFrom         = "%s · below"
	belowFromOf       = "%s · below, %d of %d"
	connectHeadNode   = "connect"
)

type repoFacts struct {
	Remote        string    `json:"remote"`
	Branch        string    `json:"branch"`
	Clean         bool      `json:"clean"`
	Dirty         int       `json:"dirty"`
	Behind        int       `json:"behind"`
	DefaultBranch string    `json:"defaultBranch"`
	LastCommit    time.Time `json:"lastCommit"`
	Brings        struct {
		Graphs       []string `json:"graphs"`
		Hooks        []string `json:"hooks"`
		Instructions []string `json:"instructions"`
		Skills       []string `json:"skills"`
	} `json:"brings"`
	Trusted struct {
		Hooks  bool     `json:"hooks"`
		Graphs []string `json:"graphs"`
	} `json:"trusted"`
}

func requestCard(sc screen) (sdui.Node, bool) {
	if card, ok := ownRequestCard(sc); ok {
		return card, true
	}
	for i, kid := range sc.Below {
		below := sc
		below.View, below.Below = transcriptView{Session: kid}, nil
		if card, ok := belowRequestCard(below); ok {
			return belowCard(card, kid, i, len(sc.Below)), true
		}
	}
	return sdui.Node{}, false
}

func belowCard(card sdui.Node, kid record, i, n int) sdui.Node {
	from := fmt.Sprintf(belowFrom, cmp.Or(kid.Title, "New session"))
	if n > 1 {
		from = fmt.Sprintf(belowFromOf, cmp.Or(kid.Title, "New session"), i+1, n)
	}
	props := maps.Clone(card.Props)
	if caption, _ := props["caption"].(string); caption != "" {
		from += " · " + caption
	}
	props["caption"] = from
	card.Props = props
	return card
}

func belowRequestCard(sc screen) (sdui.Node, bool) {
	rec := sc.View.Session
	if len(rec.secretCards) == 0 {
		return ownRequestCard(sc)
	}
	en := rec.secretCards[0]
	c := permissionContentOf(rec, en, sc.Workspace)
	return sdui.PermissionCard(rec.ID+"/permission/"+en.ID, en.ID, sdui.PermissionCardProps{Text: c.Text, Title: c.Title, Command: c.Command, Caption: c.Caption, Options: c.Options, Session: rec.ID}), true
}

func ownRequestCard(sc screen) (sdui.Node, bool) {
	rec := sc.View.Session
	if i := slices.IndexFunc(rec.ConnectRequests, connectRequest.waits); i >= 0 {
		return connectCard(sc, rec.ConnectRequests[i]), true
	}
	if rec.heldWaits() {
		return heldCard(rec, *rec.Held), true
	}
	if i := slices.IndexFunc(rec.LandReviews, func(st landReview) bool { return st.Request != "" }); i >= 0 {
		return gateCard(rec, rec.LandReviews[i]), true
	}
	if requests := rec.callRequests(); len(requests) > 0 {
		return callCard(rec, requests[0]), true
	}
	if rec.queueAskWaits() {
		return queueAskCard(rec, rec.QueueAsks[0]), true
	}
	if rec.Task == nil {
		return sdui.Node{}, false
	}
	if i := slices.IndexFunc(rec.Task.Repos, func(r taskRepo) bool { return r.Request != "" }); i >= 0 {
		return landCard(sc.Editors, rec, i), true
	}
	return sdui.Node{}, false
}

func connectCard(sc screen, req connectRequest) sdui.Node {
	rec := sc.View.Session
	repos := req.pending()
	return sdui.WithDock(sdui.ConnectRepoCard(rec.ID+"/"+connectHeadNode+"/"+req.ID, req.ID, connectProps(sc, req, repos)))
}

func connectProps(sc screen, req connectRequest, repos []connectRepo) sdui.ConnectRepoProps {
	rec := sc.View.Session
	agent := agentLabel(rec.Agent)
	single := len(repos) == 1
	p := sdui.ConnectRepoProps{Title: fmt.Sprintf(connectTitleMany, len(repos)), Caption: fmt.Sprintf(connectCaptionMany, agent), Connect: connectLabel, Seen: req.seen()}
	if single {
		p.Title, p.Caption = connectTitleOne, fmt.Sprintf(connectCaptionOne, agent)
	}
	if !slices.ContainsFunc(repos, func(r connectRepo) bool { return r.URL == "" }) {
		p.Connect = cloneLabel
	}
	for i, r := range repos {
		row := connectRow(r, single, sc.Now)
		row.Folded = i >= connectShown
		p.Repos = append(p.Repos, row)
	}
	if len(repos) > connectShown {
		p.More = counted(len(repos)-connectShown, "more repo")
	}
	p.Declined = declinedLine(rec, repos, agent)
	if single {
		p.Effects = connectEffects(sc, repos[0], p.Repos[0], agent)
	} else {
		p.Effect = fmt.Sprintf(connectEffectMany, sc.Workspace, agent)
		p.Hint = connectHint
		p.Declined = connectSkippedLine + p.Declined
	}
	return p
}

func connectRow(r connectRepo, single bool, now time.Time) sdui.ConnectRepoRow {
	row := sdui.ConnectRepoRow{Key: r.key(), Name: r.Name, Path: tildePath(r.Path), Reason: r.Reason, LandsBy: r.landsByWords(), Source: fromSource(r.Source)}
	if r.URL != "" {
		row.Clone, row.Path, row.Remote = true, tildePath(r.Into), remoteHost(r.URL)
		row.State = fmt.Sprintf(connectCloneFormat, row.Remote, tildePath(filepath.Dir(r.Into)))
		return row
	}
	var facts repoFacts
	_ = json.Unmarshal(r.Facts, &facts)
	row.Remote = remoteHost(facts.Remote)
	row.State, row.Warn = facts.stateLine(single, now)
	if r.Note != "" {
		row.State, row.Warn = r.Note, true
	}
	row.Brings, row.Trust = facts.bringsLine(single)
	return row
}

func (r connectRepo) landsByWords() string {
	if r.LandsBy != landsByMerge {
		return landsByWords[r.LandsBy]
	}
	var facts repoFacts
	_ = json.Unmarshal(r.Facts, &facts)
	return mergeWords(facts.DefaultBranch)
}

func (f repoFacts) stateLine(single bool, now time.Time) (string, bool) {
	var warn []string
	if !f.Clean {
		warn = append(warn, fmt.Sprintf(stateChangedFormat, counted(f.Dirty, "file")))
	}
	if f.Behind > 0 {
		warn = append(warn, fmt.Sprintf(stateBehindFormat, f.Behind, f.DefaultBranch))
	}
	switch {
	case len(warn) > 0:
		return strings.Join(warn, " · "), true
	case single && !f.LastCommit.IsZero():
		return fmt.Sprintf(stateOnFormat, f.Branch, ago(f.LastCommit, now)), false
	}
	return fmt.Sprintf(stateCleanFormat, f.Branch), false
}

func (f repoFacts) bringsLine(single bool) (string, string) {
	b := f.Brings
	var own, runs []string
	if len(b.Instructions) > 0 {
		own = append(own, b.Instructions[0])
	}
	if n := len(b.Skills); n > 0 {
		own = append(own, counted(n, "skill"))
	}
	switch n := len(b.Graphs); {
	case n == 1 && !single:
		runs = append(runs, "1 graph **"+b.Graphs[0]+"**")
	case n > 0:
		runs = append(runs, counted(n, "graph"))
	}
	if n := len(b.Hooks); n > 0 {
		runs = append(runs, counted(n, "worktree hook"))
	}
	var text string
	switch {
	case single:
		text = "Brings " + texts.And(append(own, runs...))
		if len(own)+len(runs) == 0 {
			text = "Brings nothing"
		}
	case len(own)+len(runs) == 0:
		text = bringsNothing
	case len(runs) == 0:
		text = strings.Join(own, ", ") + " · " + bringsNoGraphs
	default:
		text = strings.Join(slices.DeleteFunc([]string{strings.Join(own, ", "), strings.Join(runs, " · ")}, func(s string) bool { return s == "" }), " · ")
	}
	return text, f.trustNote(single)
}

func (f repoFacts) trustNote(long bool) string {
	graphs := slices.ContainsFunc(f.Brings.Graphs, func(g string) bool { return !slices.Contains(f.Trusted.Graphs, g) })
	hooks := len(f.Brings.Hooks) > 0 && !f.Trusted.Hooks
	switch {
	case graphs && hooks && long:
		return trustBothLong
	case graphs && hooks:
		return trustBoth
	case graphs:
		return trustSteps
	case hooks:
		return trustHook
	}
	return ""
}

func connectEffects(sc screen, repo connectRepo, row sdui.ConnectRepoRow, agent string) []sdui.ConnectEffect {
	out := []sdui.ConnectEffect{
		{Text: "Becomes a folder of **" + sc.Workspace + "**", Note: "stays after the task · remove it any time"},
		{Text: agent + " starts a child session there", Note: fmt.Sprintf(repoNoBranchFormat, repo.Name)},
	}
	if task := sc.View.Session.Task; task != nil && task.Slug != "" {
		out[1].Note = fmt.Sprintf(repoBranchFormat, taskBranchPrefix+task.Slug, repo.Name)
	}
	if row.LandsBy != "" {
		out = append(out, sdui.ConnectEffect{Text: "Lands by " + row.LandsBy, Note: strings.Join(nonEmpty(row.Source, rulesWinNote), " · ")})
	}
	if row.Brings != "" {
		out = append(out, sdui.ConnectEffect{Text: row.Brings, Note: row.Trust})
	}
	return out
}

func declinedLine(rec record, repos []connectRepo, agent string) string {
	var others []string
	if rec.Task != nil {
		for _, r := range rec.Task.Repos {
			if !slices.ContainsFunc(repos, func(c connectRepo) bool { return c.Name == r.Name }) {
				others = append(others, r.Name)
			}
		}
	}
	if len(others) > 0 {
		return fmt.Sprintf(connectWithOnly, agent, texts.And(others))
	}
	if len(repos) == 1 {
		return fmt.Sprintf(connectWithout, agent, repos[0].Name)
	}
	return fmt.Sprintf(connectWithout, agent, "them")
}

func landCard(st editorapi.State, rec record, i int) sdui.Node {
	r := rec.Task.Repos[i]
	return sdui.WithDock(sdui.LandRequestCard(rec.ID+"/"+landHeadNode+"/"+r.Request, r.Request, withReviewTool(landProps(rec, i), st)))
}

func landProps(rec record, i int) sdui.LandRequestProps {
	task := rec.Task
	r := task.Repos[i]
	var before, after []string
	for _, other := range task.Repos {
		switch {
		case other.Name == r.Name:
		case other.landed():
			before = append(before, other.Name)
		case other.Order > r.Order:
			after = append(after, other.Name)
		}
	}
	return sdui.LandRequestProps{
		Title:   fmt.Sprintf(landOneFormat, r.Name),
		Caption: fmt.Sprintf(landCaptionFormat, i+1, len(task.Repos)),
		Name:    r.Name,
		Detail:  r.landLine(),
		Rule:    r.ruleLine(before, after),
		Hint:    landHint(after),
		Confirm: leaveQuestion(r.Name, after),
		Options: []sdui.PermissionOption{
			{ID: landActionReview, Label: landReviewLabel, Kind: "allow_once", Shortcut: "opt+1", Short: landReviewShort},
			{ID: landActionMerge, Label: landMergeLabel, Shortcut: "opt+2", Short: landMergeShort},
			{ID: landActionLeave, Label: landLeaveLabel, Kind: "reject_once", Shortcut: "opt+3", Short: landLeaveShort},
		},
	}
}

func withReviewTool(p sdui.LandRequestProps, st editorapi.State) sdui.LandRequestProps {
	i := slices.IndexFunc(p.Options, func(o sdui.PermissionOption) bool { return o.ID == landActionReview })
	if i < 0 {
		return p
	}
	label, primary, ok := st.ReviewLabel(landReviewWord)
	if !ok || !primary {
		p.Hint = strings.TrimPrefix(p.Hint, landReviewHint)
	}
	p.Options = slices.Clone(p.Options)
	p.Options[i].Help = st.ReviewHint()
	switch {
	case !ok:
		p.Options = slices.Delete(p.Options, i, i+1)
	case label == landReviewWord:
	case primary:
		p.Options[i].Label = label
	default:
		p.Options[i].Label, p.Options[i].Short, p.Options[i].Kind = label, lowerFirst(label), ""
	}
	return p
}

func landPropsOf(rec record, request string) (sdui.LandRequestProps, bool) {
	if rec.heldWaits() && rec.Held.Request == request {
		return heldProps(rec, *rec.Held), true
	}
	if i := slices.IndexFunc(rec.LandReviews, func(st landReview) bool { return st.Request == request }); i >= 0 {
		return gateProps(rec.LandReviews[i]), true
	}
	if slices.Contains(rec.callRequests(), request) {
		return callProps(rec, request), true
	}
	if i := slices.IndexFunc(rec.QueueAsks, func(qa queueAsk) bool { return qa.Request == request }); i >= 0 {
		return queueAskProps(rec.QueueAsks[i]), true
	}
	if rec.Task == nil {
		return sdui.LandRequestProps{}, false
	}
	if i := slices.IndexFunc(rec.Task.Repos, func(r taskRepo) bool { return r.Request == request }); i >= 0 {
		return landProps(rec, i), true
	}
	return sdui.LandRequestProps{}, false
}

func (r taskRepo) landLine() string {
	format := landMergeFormat
	if r.LandsBy == landsByPR || r.Capped {
		format = landPRFormat
	}
	line := fmt.Sprintf(format, r.Branch, r.Into)
	if r.Commits > 0 {
		line += " · " + counted(r.Commits, "commit")
	}
	return line
}

func (r taskRepo) ruleLine(before, after []string) string {
	rule := r.ruleWords()
	if r.Source != "" {
		rule += " (" + strings.TrimPrefix(r.Source, "from ") + ")"
	}
	line := []string{fmt.Sprintf(landRuleFormat, rule)}
	var then []string
	if len(before) > 0 {
		then = append(then, fmt.Sprintf(landBeforeFormat, texts.And(before)))
	}
	if len(after) > 0 {
		then = append(then, fmt.Sprintf(plural(len(after), landAfterOne, landAfterMany), texts.And(after)))
	}
	if len(then) > 0 {
		line = append(line, strings.Join(then, "; ")+".")
	}
	return strings.Join(line, " ")
}

func landHint(after []string) string {
	if len(after) == 0 {
		return landHintText
	}
	return landHintText + fmt.Sprintf(landHoldsFormat, texts.And(after))
}

func leaveQuestion(name string, after []string) string {
	text := fmt.Sprintf(landLeaveConfirm, name)
	if len(after) > 0 {
		text += fmt.Sprintf(landHoldsFormat, texts.And(after))
	}
	return text
}

func landBadge(rec record) string {
	if rec.Task == nil || len(rec.Task.requests()) == 0 {
		return ""
	}
	return fmt.Sprintf(landBadgeFormat, len(rec.Task.requests()))
}

func (a *app) landAct(ctx context.Context, workspaceID, from string, args landAnswerArgs) error {
	res, err := a.answerLand(ctx, workspaceID, args)
	if err != nil || args.Action != landActionReview {
		return err
	}
	kid := a.session(res.Session)
	if kid == nil {
		return errNoCheckpoint
	}
	if res.base == "" {
		return a.review(ctx, workspaceID, from, kid, 0)
	}
	diff := editorapi.DiffviewArgs{Cwd: res.Worktree, Rev: res.base, Session: res.Session, From: from}
	return editorcall.Plain(a.host.RunCommand(ctx, diffviewCmd, workspaceID, diff, nil))
}

func fromSource(source string) string {
	if source == "" || strings.HasPrefix(source, "from ") {
		return source
	}
	return "from " + source
}

func tildePath(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || path == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

func remoteHost(remote string) string {
	host := strings.TrimSuffix(remote, ".git")
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	if _, rest, ok := strings.Cut(host, "@"); ok {
		host = strings.Replace(rest, ":", "/", 1)
	}
	return host
}
