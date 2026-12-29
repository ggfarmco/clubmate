package main

import (
	"clubmate/plugins/agents/internal/starts"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/gitrepo"
)

const (
	pickerList    = "newIn/list"
	pickerAgents  = "newIn/agents"
	pickerBack    = "newIn/back"
	pickerField   = "newIn/agent/"
	pickerStartID = "newIn/start/"
	pickerUseID   = "newIn/use/"
	pickerAgentV  = "agent"

	actPickSelect  = "newInSelect"
	actPickStart   = "newInStart"
	actPickCreate  = "newInCreate"
	actPickKey     = "newInKey"
	actPickAgent   = "newInAgent"
	actPickChoose  = "newInPick"
	actPickBack    = "newInBack"
	actPickUse     = "newInUse"
	modifierOption = "opt"

	rowWorktree   = "in:"
	rowBranch     = "br:"
	rowSection    = "section:"
	rowMore       = "more:"
	rowBranchSep  = "\n"
	footerRepo    = "repo:"
	footerMissing = "missing:"

	pickerLabel        = "New session in…"
	pickerPlaceholder  = "New session in… worktree or branch"
	pickerBranches     = "Branches without a worktree"
	pickerNewBranch    = "New branch…"
	pickerNewBranchFmt = "New branch \"{text}\""
	pickerNewBranchKey = "type a name · ⌘↩"
	pickerKeysLine     = "↩ start · ⌘↩ new branch · ⇥ agent · esc close"
	pickerAgentHints   = "↩ pick · ⌘↩ pick and start · esc back"
	pickerAgentLabel   = "Agent"
	pickerStartLabel   = "Start"
	pickerTab          = "⇥"
	pickerBackFormat   = "Agent for ⑂ %s · %s"
	pickerUseFormat    = "Use %s"
	pickerAgentsFilter = "Filter agents"
	pickerAgentRows    = 9
	newInGap           = 8
	pickerFilterRows   = 1
	pickerCheck        = "checkmark"
	pickerInfo         = "info.circle"
	pickerWarn         = "exclamationmark.triangle"
)

type pickerState struct {
	open   bool
	view   string
	cursor string
	at     string
	text   string
	agent  string
	err    string
	all    bool
	data   *pickerData
	key    string
}

type pickerValue struct {
	Open   *bool  `json:"open"`
	Key    string `json:"key"`
	Cursor string `json:"cursor"`
	Text   string `json:"text"`
}

type pickerData struct {
	places  placesResult
	agents  map[string][]catalogEntry
	current string
}

func (a *app) pickerState(workspaceID string) pickerState {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	return p.picker
}

func (a *app) setPicker(workspaceID string, change func(*pickerState)) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	change(&p.picker)
}

func (a *app) openPicker(workspaceID, at string) {
	a.setPicker(workspaceID, func(st *pickerState) { *st = pickerState{open: true, at: at} })
}

func (a *app) cachedPicker(ctx context.Context, workspaceID string, st pickerState) (pickerData, error) {
	key := fmt.Sprintf("%s|%t", st.agent, st.all)
	if st.data != nil && st.key == key {
		return *st.data, nil
	}
	d, err := a.pickerData(ctx, workspaceID, st.agent, st.all)
	if err != nil {
		return d, err
	}
	a.setPicker(workspaceID, func(s *pickerState) {
		if s.open {
			s.data, s.key = &d, key
		}
	})
	return d, nil
}

func (a *app) pickerData(ctx context.Context, workspaceID, agentID string, all bool) (pickerData, error) {
	pl, err := a.places(ctx, workspaceID, placesArgs{Agent: agentID, all: all})
	if err != nil {
		return pickerData{}, err
	}
	d := pickerData{places: pl, agents: map[string][]catalogEntry{}}
	for _, r := range pl.Repos {
		list, err := a.agentList(ctx, catalogArgs{Root: r.Repo})
		if err != nil {
			return pickerData{}, err
		}
		d.agents[r.Repo] = list.Agents
	}
	selected := gitrepo.Canonical(d.current)
	if !slices.ContainsFunc(pl.Worktrees, func(w placeWorktree) bool { return !w.Missing && gitrepo.Canonical(w.Path) == selected }) {
		if i := slices.IndexFunc(pl.Worktrees, func(w placeWorktree) bool { return w.Current }); i >= 0 {
			d.current = pl.Worktrees[i].Path
		}
	}
	return d, nil
}

func pickedAgent(entries []catalogEntry, id string) catalogEntry {
	if i := slices.IndexFunc(entries, func(e catalogEntry) bool { return e.Agent == id }); id != "" && i >= 0 {
		return entries[i]
	}
	if i := slices.IndexFunc(entries, func(e catalogEntry) bool { return e.First }); i >= 0 {
		return entries[i]
	}
	if len(entries) > 0 {
		return entries[0]
	}
	return catalogEntry{}
}

func newWithButton() sdui.Node {
	return sdui.WithShortcut(sdui.WithHiddenButton(sdui.WithAction(sdui.Button(newWithNode, pickerLabel, "chevron.down"), actNewWith)), newWithKey)
}

func (a *app) pickerButton(ctx context.Context, workspaceID string) sdui.Node {
	st := a.pickerState(workspaceID)
	button := sdui.WithOpen(newWithButton(), st.open)
	if !st.open {
		return sdui.WithPopover(button, sdui.Form(newWithForm))
	}
	d, err := a.cachedPicker(ctx, workspaceID, st)
	if err != nil {
		st.err = err.Error()
	}
	if st.view == pickerAgentV {
		return sdui.WithPopover(button, agentView(d, st))
	}
	return sdui.WithPopover(button, worktreesView(d, st))
}

func repoOf(d pickerData, repo string) placeRepo {
	if i := slices.IndexFunc(d.places.Repos, func(r placeRepo) bool { return r.Repo == repo }); i >= 0 {
		return d.places.Repos[i]
	}
	return placeRepo{}
}

func pickerFocus(d pickerData, st pickerState) string {
	if st.cursor != "" {
		return st.cursor
	}
	for _, at := range []string{st.at, d.current} {
		if at == "" {
			continue
		}
		real := gitrepo.Canonical(at)
		if i := slices.IndexFunc(d.places.Worktrees, func(w placeWorktree) bool { return gitrepo.Canonical(w.Path) == real }); i >= 0 {
			return rowWorktree + d.places.Worktrees[i].Path
		}
	}
	return ""
}

func worktreesView(d pickerData, st pickerState) sdui.Node {
	var items []sdui.Item
	var footers []sdui.Node
	blocked := map[string]bool{}
	for _, r := range d.places.Repos {
		e := pickedAgent(d.agents[r.Repo], st.agent)
		blocked[r.Repo] = e.Blocked != ""
		items = append(items, sdui.Item{ID: rowSection + r.Repo, Label: r.Label, Section: true})
		for _, w := range d.places.Worktrees {
			if w.Repo != r.Repo {
				continue
			}
			item := sdui.Item{ID: rowWorktree + w.Path, Label: w.Label, Icon: branchIcon, Detail: w.Word, Truncate: "middle", Footer: footerRepo + r.Repo, Disabled: blocked[r.Repo]}
			if w.Missing {
				item.Faint, item.Disabled, item.Footer = true, true, footerMissing+w.Path
				footers = append(footers, pickerFooter(item.Footer, e, w.Reason, "", "", st.err, false))
			}
			items = append(items, item)
		}
		reason, use, useLabel := "", "", ""
		if e.Blocked != "" {
			reason, use, useLabel = r.Reason, r.Use, r.UseLabel
		}
		footers = append(footers, pickerFooter(footerRepo+r.Repo, e, reason, use, useLabel, st.err, e.Blocked == ""))
	}
	if len(d.places.Branches) > 0 {
		items = append(items, sdui.Item{ID: rowSection + rowBranch, Label: pickerBranches, Section: true})
		for _, b := range d.places.Branches {
			items = append(items, sdui.Item{ID: rowBranch + b.Repo + rowBranchSep + b.Name, Label: b.Name, Icon: branchIcon, Detail: b.Word, Truncate: "middle", Footer: footerRepo + b.Repo, Disabled: blocked[b.Repo]})
		}
		for _, r := range d.places.Repos {
			if n := d.places.More[r.Repo]; n > 0 {
				items = append(items, sdui.Item{ID: rowMore + r.Repo, Label: fmt.Sprintf(pickerMore, n), Faint: true, Footer: footerRepo + r.Repo})
			}
		}
	}
	createFooter := ""
	if i := slices.IndexFunc(d.places.Worktrees, func(w placeWorktree) bool { return w.Current }); i >= 0 {
		createFooter = footerRepo + d.places.Worktrees[i].Repo
	}
	list := sdui.WithAction(sdui.List(pickerList, items, "").WithFocus(pickerFocus(d, st)).WithFilter(pickerPlaceholder, pickerFilterRows).WithQuery(st.text), actPickSelect)
	list = list.WithCreate(sdui.ListCreate{Action: actPickCreate, Label: pickerNewBranchFmt, Empty: pickerNewBranch, Hint: pickerNewBranchKey, Footer: createFooter})
	form := sdui.Form(newWithForm, append([]sdui.Node{list}, footers...)...)
	return sdui.WithKeys(sdui.WithAction(form, actPickKey), sdui.KeyTab, sdui.KeyCmdEnter)
}

func pickerFooter(key string, e catalogEntry, reason, use, useLabel, gitErr string, startable bool) sdui.Node {
	word := e.Word
	field := sdui.WithCursorOf(sdui.WithVariant(sdui.WithAction(sdui.Button(pickerField+key, e.Label, "chevron.down"), actPickAgent), sdui.VariantSecondary), pickerList)
	field = withDetail(field, word, e.Blocked == "" && e.State == string(runtime.StateSignInFailed))
	start := sdui.WithCursorOf(sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(pickerStartID+key, pickerStartLabel, ""), actPickStart), sdui.VariantPrimary), "return"), pickerList)
	if !startable {
		start = sdui.WithDisabled(start)
	}
	lines := []sdui.Node{sdui.WithGap(sdui.HStack(sdui.WithGap(sdui.HStack(sdui.MutedText(pickerAgentLabel), field), newInGap), sdui.MutedText(pickerTab), sdui.Spacer(), start), newInGap)}
	switch {
	case reason != "" && use != "":
		lines = append(lines, sdui.HStack(sdui.Icon(pickerInfo), sdui.MutedText(reason), sdui.Spacer(), sdui.WithVariant(sdui.WithAction(sdui.Button(pickerUseID+use+"/"+key, fmt.Sprintf(pickerUseFormat, useLabel), ""), actPickUse), sdui.VariantSecondary)))
	case reason != "":
		lines = append(lines, sdui.HStack(sdui.Icon(pickerInfo), sdui.MutedText(reason)))
	case gitErr != "":
		lines = append(lines, sdui.HStack(sdui.Icon(pickerWarn), sdui.WithLines(sdui.MutedText(oneLine(gitErr)), 1)))
	}
	lines = append(lines, sdui.MutedText(pickerKeysLine))
	return sdui.WithFooterKey(sdui.WithGap(sdui.VStack(lines...), newInGap), key)
}

func withDetail(button sdui.Node, word string, failed bool) sdui.Node {
	if word == "" {
		return button
	}
	button.Props["detail"] = word
	if failed {
		button.Props["detailTone"] = toneDanger
	}
	return button
}

func cursorPlace(d pickerData, cursor string) (string, placeRepo) {
	switch {
	case strings.HasPrefix(cursor, rowWorktree):
		path := strings.TrimPrefix(cursor, rowWorktree)
		if i := slices.IndexFunc(d.places.Worktrees, func(w placeWorktree) bool { return w.Path == path }); i >= 0 {
			return d.places.Worktrees[i].Label, repoOf(d, d.places.Worktrees[i].Repo)
		}
	case strings.HasPrefix(cursor, rowBranch):
		repo, name, _ := strings.Cut(strings.TrimPrefix(cursor, rowBranch), rowBranchSep)
		return name, repoOf(d, repo)
	}
	if i := slices.IndexFunc(d.places.Worktrees, func(w placeWorktree) bool { return w.Current }); i >= 0 {
		return d.places.Worktrees[i].Label, repoOf(d, d.places.Worktrees[i].Repo)
	}
	return "", placeRepo{}
}

func agentView(d pickerData, st pickerState) sdui.Node {
	label, repo := cursorPlace(d, pickerFocus(d, st))
	entries := d.agents[repo.Repo]
	picked := pickedAgent(entries, st.agent)
	var items []sdui.Item
	focus := ""
	for _, e := range entries {
		item := sdui.Item{ID: e.Agent, Label: e.Label, Detail: e.Word}
		if e.Agent == picked.Agent {
			item.Icon = pickerCheck
		}
		if e.Blocked != "" {
			item.Disabled, item.Faint = true, true
		} else if focus == "" {
			focus = e.Agent
		}
		items = append(items, item)
	}
	if picked.Blocked == "" && picked.Agent != "" {
		focus = picked.Agent
	}
	back := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(pickerBack, fmt.Sprintf(pickerBackFormat, label, repo.Name), "chevron.left"), actPickBack), sdui.VariantGhost), "esc")
	list := sdui.WithAction(sdui.List(pickerAgents, items, "").WithFocus(focus), actPickChoose)
	if len(items) >= pickerAgentRows {
		list = list.WithFilter(pickerAgentsFilter, pickerAgentRows)
	}
	form := sdui.Form(newWithForm, back, list, sdui.MutedText(pickerAgentHints))
	return sdui.WithKeys(sdui.WithAction(form, actPickKey), sdui.KeyShiftTab, sdui.KeyEsc, sdui.KeyCmdEnter)
}

func pickerEvent(ev pluginsdk.UIEvent) pickerValue {
	var v pickerValue
	_ = json.Unmarshal(ev.Value, &v)
	return v
}

func (a *app) pickerAct(ctx context.Context, ev pluginsdk.UIEvent) error {
	ws := ev.WorkspaceID
	st := a.pickerState(ws)
	v := pickerEvent(ev)
	switch ev.Action {
	case actNewWith:
		switch {
		case v.Open == nil:
			return a.startIn(ctx, ws, newArgs{byUser: ev.IsPerson(), via: ev.Via})
		case *v.Open:
			a.openPicker(ws, "")
		default:
			a.setPicker(ws, func(st *pickerState) { *st = pickerState{} })
		}
		return nil
	case actPickSelect:
		id, err := itemID(ev)
		if err != nil {
			return err
		}
		if strings.HasPrefix(id, rowMore) {
			a.setPicker(ws, func(st *pickerState) { st.all, st.cursor = true, "" })
			return nil
		}
		return a.pickerStart(ctx, ws, st, id, "")
	case actPickStart:
		return a.pickerStart(ctx, ws, st, v.Cursor, v.Text)
	case actPickCreate:
		return a.pickerStart(ctx, ws, st, "", v.Text)
	case actPickAgent:
		a.setPicker(ws, func(st *pickerState) { st.view, st.cursor, st.text, st.err = pickerAgentV, v.Cursor, v.Text, "" })
	case actPickBack:
		a.setPicker(ws, func(st *pickerState) { st.view = "" })
	case actPickUse:
		use, _, _ := strings.Cut(strings.TrimPrefix(ev.NodeID, pickerUseID), "/")
		a.setPicker(ws, func(st *pickerState) { st.agent, st.err = use, "" })
	case actPickChoose:
		id, err := itemID(ev)
		if err != nil {
			return err
		}
		a.setPicker(ws, func(st *pickerState) { st.agent, st.view = id, "" })
	case actPickKey:
		return a.pickerKey(ctx, ws, st, v)
	}
	return nil
}

func (a *app) pickerKey(ctx context.Context, ws string, st pickerState, v pickerValue) error {
	switch {
	case st.view == "" && v.Key == sdui.KeyTab:
		a.setPicker(ws, func(st *pickerState) { st.view, st.cursor, st.text, st.err = pickerAgentV, v.Cursor, v.Text, "" })
	case st.view == "" && v.Key == sdui.KeyCmdEnter && strings.TrimSpace(v.Text) != "":
		return a.pickerStart(ctx, ws, st, "", v.Text)
	case st.view == pickerAgentV && (v.Key == sdui.KeyShiftTab || v.Key == sdui.KeyEsc):
		a.setPicker(ws, func(st *pickerState) { st.view = "" })
	case st.view == pickerAgentV && v.Key == sdui.KeyCmdEnter && v.Cursor != "":
		st.agent = v.Cursor
		a.setPicker(ws, func(s *pickerState) { s.agent = v.Cursor })
		return a.pickerStart(ctx, ws, st, st.cursor, st.text)
	}
	return nil
}

func (a *app) pickerStart(ctx context.Context, ws string, st pickerState, cursor, text string) error {
	args := newArgs{Agent: st.agent}
	switch {
	case strings.HasPrefix(cursor, rowWorktree):
		args.Worktree = strings.TrimPrefix(cursor, rowWorktree)
	case strings.HasPrefix(cursor, rowBranch):
		repo, name, _ := strings.Cut(strings.TrimPrefix(cursor, rowBranch), rowBranchSep)
		root, err := a.folderRoot(ctx, ws, repo)
		if err != nil {
			return err
		}
		args.Worktree, args.Branch = root, name
	case cursor == "" && strings.TrimSpace(text) != "":
		args.Branch = strings.TrimSpace(text)
	default:
		return nil
	}
	if args.Agent == "" {
		args.Agent = pickedAgent(a.sidebarAgents(ctx, args.Worktree), "").Agent
	}
	if err := a.startIn(ctx, ws, args); err != nil {
		a.setPicker(ws, func(s *pickerState) { s.err = err.Error() })
		return nil
	}
	a.setPicker(ws, func(s *pickerState) { *s = pickerState{} })
	return nil
}

func (a *app) folderRoot(ctx context.Context, ws, repo string) (string, error) {
	p, err := a.host.GetWorkspace(ctx, ws)
	if err != nil {
		return "", err
	}
	for _, f := range p.Folders {
		if f.Path == repo {
			return f.Path, nil
		}
	}
	return "", fmt.Errorf("%w: %s", errRepoFolder, repo)
}

func (a *app) startIn(ctx context.Context, ws string, args newArgs) error {

	res, err := a.newSession(ctx, a.host, ws, "", args)
	if err != nil {
		if err := a.refuseStart(ctx, ws, args, err); err != nil {
			return err
		}
		return errStartKept
	}
	if err := a.showNew(ctx, ws, res.Session); err != nil {
		return err
	}
	a.focusNext(ws, focusComposer, res.Session)
	return nil
}

func worktreeBadge(p pluginsdk.Workspace, worktree, branch string) *sdui.HeaderBadge {
	if worktree == "" {
		return nil
	}
	real := gitrepo.Canonical(worktree)
	if slices.ContainsFunc(p.Folders, func(f contract.Folder) bool { return gitrepo.Canonical(f.Path) == real }) {
		return nil
	}
	label := cmp.Or(branch, filepath.Base(worktree))
	for _, f := range p.Folders {
		home := gitrepo.Canonical(f.Path)
		rel, err := filepath.Rel(home, real)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		runs := fmt.Sprintf(badgeTree, rel)
		if rel == "." {
			runs = fmt.Sprintf(badgeHome, label, filepath.Base(f.Path))
		}
		return &sdui.HeaderBadge{Text: label, Icon: branchIcon, Help: runs}
	}
	return nil
}

const (
	badgeHome = "Runs in %s, %s's home folder"
	badgeTree = "Runs in %s"
)

// newScreen has no selection to restore. The address supplies the initial
// folder. The client sends its current choices with the first message.
type startRoutes struct {
	pick       func() string
	places     func(ctx context.Context, workspaceID string, args placesArgs) (placesResult, error)
	agentList  func(ctx context.Context, args catalogArgs) (catalogResult, error)
	lookup     func(workspaceID, id string) (*session, error)
	refs       func(string) []*record
	session    func(id string) *session
	saveStart  func(ctx context.Context, s *session) (newResult, error)
	newSession func(ctx context.Context, h *pluginsdk.Host, workspaceID, from string, args newArgs) (newResult, error)
	host       *pluginsdk.Host
	starts     *starts.Book
	chatRoutes *chatRoutes
}

func (a startRoutes) newScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	w, err := a.host.GetWorkspace(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	return a.newForm(ctx, r, w)
}

func (a startRoutes) newForm(ctx context.Context, r pluginsdk.ScreenRequest, w pluginsdk.Workspace) (sdui.Screen, error) {
	root := r.Params["root"]
	var source record
	if from := r.Params["from"]; from != "" {
		s, err := a.lookup(r.WorkspaceID, from)
		if err != nil {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		if source, err = reportOf(s.snapshot()); err != nil {
			return sdui.Screen{}, err
		}
		root = cmp.Or(root, source.Worktree)
	}
	places, err := a.places(ctx, r.WorkspaceID, placesArgs{Agent: source.Agent, all: true})
	if err != nil {
		return sdui.Screen{}, err
	}
	home, _, _ := workRoot(w)
	root = cmp.Or(root, home)
	agents := map[string][]catalogEntry{}
	for _, folder := range w.Folders {
		list, err := a.agentList(ctx, catalogArgs{Root: folder.Path})
		if err != nil {
			return sdui.Screen{}, err
		}
		agents[folder.Path] = list.Agents
	}
	start := sdui.Composer("start", sdui.ComposerProps{Placeholder: "Describe the task", Agent: cmp.Or(source.Agent, a.pick()), Attach: []string{attachFileKind}, Disabled: len(w.Folders) == 0})
	start.Props["root"], start.Props["folders"], start.Props["places"], start.Props["agents"] = root, w.Paths(), places, agents
	action := sdui.Action{Do: sdui.DoEvent, Action: "start", Title: "New Session", Offline: sdui.OfflineQueue}
	if source.ID != "" {
		start.Props["from"], start.Props["report"] = source.ID, source.Title
		start.Props["note"] = "The new session includes this report."
		action.Action = "continue"
	}
	if len(w.Folders) == 0 {
		start.Props["blocked"] = errNoFolder.Error()
	}
	start.On = map[string]sdui.Action{sdui.OnSubmit: action}
	return sdui.Screen{Tree: sdui.Form("new", start), Meta: sdui.ScreenMeta{Title: "New Session"}}, nil
}

func (a startRoutes) offlineScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	w, err := a.host.GetWorkspace(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	form, err := a.newForm(ctx, r, w)
	if err != nil {
		return sdui.Screen{}, err
	}
	mark, err := pluginsdk.Seen(form.Tree)
	if err != nil {
		return sdui.Screen{}, err
	}
	items := []sdui.Item{{ID: routeNew, Label: form.Meta.Title, Detail: mark}}
	roots := w.Paths()
	// The Mac opens New at the exact checkout, including a linked worktree.
	places := form.Tree.Children[0].Props["places"].(placesResult)
	for _, tree := range places.Worktrees {
		if !tree.Missing && tree.Path != "" && !slices.Contains(roots, tree.Path) {
			roots = append(roots, tree.Path)
		}
	}
	for _, root := range roots {
		items = append(items, sdui.Item{ID: routeNew + "?" + sdui.ParamsKey(sdui.Params{"root": root}), Label: filepath.Base(root), Detail: mark})
	}
	return sdui.Screen{Tree: sdui.List("offline", items, "")}, nil
}
