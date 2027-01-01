package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/backlogapi"
)

const (
	routeList    = "backlog.list"
	routeTask    = "backlog.task"
	routeNew     = "backlog.new"
	routeEdit    = "backlog.edit"
	routeStart   = "backlog.start"
	routeDiscuss = "backlog.discuss"
	routeAsk     = "backlog.ask"
	routeOffline = "backlog.offline"

	paramID     = "id"
	paramWay    = "way"
	paramSearch = "search"
	paramTag    = "tag"

	screenTitle = "Backlog"
)

var (
	allRoutes = []string{routeList, routeTask, routeEdit, routeStart, routeDiscuss, routeAsk, routeOffline}

	errTaskGone = pluginsdk.WithReason(contract.ReasonGone, errors.New("the task is gone"))
	errWayGone  = pluginsdk.WithReason(contract.ReasonGone, errors.New("the task moved on: this is not possible any more"))
)

type board struct {
	tasks []Task
	byID  map[int]Task
	live  *roster
	at    places
}

func (b *backlog) addRoutes(h *pluginsdk.Host) {
	h.Route(routeList, b.listScreen)
	h.Route(routeTask, b.taskScreen)
	h.Route(routeNew, b.newScreen)
	h.Route(routeOffline, b.offlineScreen)
	for route, draw := range map[string]func(context.Context, string, board, *Task, sdui.Params) (sdui.Node, error){
		routeEdit: func(_ context.Context, _ string, _ board, t *Task, _ sdui.Params) (sdui.Node, error) {
			return editForm(t), nil
		},
		routeAsk:   b.askForm,
		routeStart: b.startForm, routeDiscuss: b.discussForm,
	} {
		h.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			d, t, err := b.taskOf(ctx, r)
			if err != nil {
				return sdui.Screen{}, err
			}
			form, err := draw(ctx, r.WorkspaceID, d, t, r.Params)
			if err != nil {
				return sdui.Screen{}, err
			}
			return sdui.Screen{Tree: sdui.Scroll(form), State: map[string]sdui.StateDef{statePrompting: {Type: "bool", Default: false}}, Meta: sdui.ScreenMeta{Title: titleOf(t)}}, nil
		})
	}
	b.addActions(h)
}

func titleOf(t *Task) string {
	return fmt.Sprintf("#%d %s", t.ID, t.Title)
}

func (b *backlog) board(ctx context.Context, ws string) (board, error) {
	b.know(ws)
	tasks, err := b.store.snapshot(ctx, ws)
	if err != nil {
		return board{}, err
	}
	see := b.sight(ctx, ws)
	tasks = see.tasks(tasks)
	d := board{tasks: tasks, byID: make(map[int]Task, len(tasks)), live: b.roster(ctx, ws), at: see.places}
	for _, t := range tasks {
		d.byID[t.ID] = t
	}
	return d, nil
}

func (b *backlog) taskOf(ctx context.Context, r pluginsdk.ScreenRequest) (board, *Task, error) {
	d, err := b.board(ctx, r.WorkspaceID)
	if err != nil {
		return board{}, nil, err
	}
	id, _ := strconv.Atoi(r.Params[paramID])
	t, ok := d.byID[id]
	if !ok {
		return board{}, nil, errTaskGone
	}
	return d, &t, nil
}

func (b *backlog) listScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	d, err := b.board(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	typed := r.Params[paramSearch]
	meta := sdui.ScreenMeta{Title: screenTitle}
	if id, ok := exactID(strings.TrimSpace(typed)); ok && d.byID[id].ID != 0 {
		meta.DefaultParam = strconv.Itoa(id)
	}
	return sdui.Screen{
		Tree: listView(d.tasks, rowInfo{owners: b.rowOwners(ctx, r.WorkspaceID, d.tasks, d.live), at: d.at}, typed),
		State: map[string]sdui.StateDef{
			stateTag:  {Type: "string", Default: r.Params[paramTag]},
			stateTags: {Type: "list", Default: lists.NonNil(slices.Sorted(maps.Keys(tagCounts(d.tasks))))},
		}, Meta: meta,
	}, nil
}

func (b *backlog) taskScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if r.Params[paramID] == "" {
		d, err := b.board(ctx, r.WorkspaceID)
		if err != nil {
			return sdui.Screen{}, err
		}
		if len(d.tasks) > 0 {
			return sdui.Screen{Tree: sdui.Empty("Select a task"), Meta: sdui.ScreenMeta{Title: screenTitle}}, nil
		}
		ws, err := b.h.GetWorkspace(ctx, r.WorkspaceID)
		return sdui.Screen{Tree: emptyView(ws.Home, d.at.reads), Meta: sdui.ScreenMeta{Title: screenTitle}}, err
	}
	d, t, err := b.taskOf(ctx, r)
	if err != nil {
		return sdui.Screen{}, err
	}
	page := detail{
		owners: b.ownerLabels(ctx, r.WorkspaceID, t, d.live), linked: d.byID, at: d.at, root: b.root(ctx, r.WorkspaceID),
		cards: b.cards.Draw(ctx, r.WorkspaceID, func(ctx context.Context) { b.redraw(ctx, r.WorkspaceID) }), pages: b.wikiPages(r.WorkspaceID),
	}
	return sdui.Screen{
		Tree: pageView(t, page), Meta: sdui.ScreenMeta{Title: titleOf(t)},
		State: map[string]sdui.StateDef{
			stateEditing: {Type: "bool", Default: false}, stateLinking: {Type: "bool", Default: false}, stateNoting: {Type: "bool", Default: false},
			stateRoot: {Type: "string", Default: page.root},
		},
	}, nil
}

func (b *backlog) newScreen(context.Context, pluginsdk.ScreenRequest) (sdui.Screen, error) {
	return sdui.Screen{Tree: sdui.Scroll(newForm()), Meta: sdui.ScreenMeta{Title: "New Task"}}, nil
}

func (b *backlog) offlineScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	d, err := b.board(ctx, r.WorkspaceID)
	if err != nil {
		return sdui.Screen{}, err
	}
	refs := b.cards.Read(ctx, r.WorkspaceID)
	items := []sdui.Item{{ID: routeList, Label: screenTitle}}
	if !d.at.reads {
		items = append(items, sdui.Item{ID: routeNew, Label: "New Task", Detail: "1"})
	}
	edits := make([]sdui.Item, 0, len(d.tasks))
	all := make([]any, 0, len(d.tasks))
	recent := 0
	for _, t := range d.tasks {
		mark := markOf([]any{t.UpdatedAt, b.ownerWords(&t, d.live), refs.OnTask(t.ID), len(d.at.send)})
		all = append(all, t.ID, mark)
		if closed(t.Status) {
			if recent++; recent > offlineClosed {
				continue
			}
		}
		key := "?" + sdui.ParamsKey(sdui.Params{paramID: strconv.Itoa(t.ID)})
		items = append(items, sdui.Item{ID: routeTask + key, Label: titleOf(&t), Detail: mark})
		if !closed(t.Status) && !d.at.reads {
			edits = append(edits, sdui.Item{ID: routeEdit + key, Label: titleOf(&t), Detail: markOf(t.UpdatedAt)})
		}
	}
	items[0].Detail = markOf(all)
	return sdui.Screen{Tree: sdui.List("offline", append(items, edits...), "")}, nil
}

func (b *backlog) ownerWords(t *Task, live *roster) []string {
	if t.ClaimedBy == "" && t.Discussion == nil {
		return nil
	}
	var out []string
	for _, id := range t.sessions() {
		o := ownerOf(live, id)
		out = append(out, o.label, o.state)
	}
	return out
}

func (b *backlog) know(ws string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.spaces[ws] = true
}

func (b *backlog) known() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.spaces))
	for ws := range b.spaces {
		out = append(out, ws)
	}
	slices.Sort(out)
	return out
}

func (b *backlog) render(ctx context.Context, ws string) {
	tasks, err := b.store.snapshot(ctx, ws)
	if err != nil {
		logError("snapshot "+ws, err)
		return
	}
	b.publishActivities(ctx, ws, tasks)
	for _, route := range allRoutes {
		logError("draw "+route, b.h.Invalidate(ctx, ws, route, nil))
	}
}

func (b *backlog) redraw(ctx context.Context, ws string) {
	b.renders.Go(ws, func() { b.render(ctx, ws) })
}

func (b *backlog) redrawAll(ctx context.Context) {
	for _, ws := range b.known() {
		b.redraw(ctx, ws)
	}
}

func (b *backlog) reveal(ctx context.Context, ws string, id int) error {
	if _, err := b.store.get(ctx, ws, id); err != nil {
		return err
	}
	return b.h.ShowPlace(ctx, ws, routeTask, sdui.Params{paramID: strconv.Itoa(id)})
}

func (b *backlog) askForm(ctx context.Context, ws string, d board, t *Task, p sdui.Params) (sdui.Node, error) {
	top := topOf(t, b.ownerLabels(ctx, ws, t, d.live), d.at, d.byID)
	for _, w := range slices.Concat(top.Actions, top.More) {
		if w.ID == p[paramWay] && hasForm(w) {
			return wayForm(t, w), nil
		}
	}
	return sdui.Node{}, errWayGone
}

func (b *backlog) startForm(ctx context.Context, ws string, d board, t *Task, _ sdui.Params) (sdui.Node, error) {
	cat := b.catalog(ctx, ws)
	body := startBody(*t, d.byID)
	rows := append([]sdui.Node{backlogapi.FormTitle("sparkles", fmt.Sprintf("Start agent on #%d", t.ID))}, agentpick.FormRows(cat, agentpick.Pick{})...)
	rows = append(rows, modeRows(cat)...)
	edit := onTap(sdui.WithVariant(sdui.Button("start-edit", "Edit", ""), sdui.VariantGhost), sdui.Action{Do: sdui.DoToggle, State: statePrompting})
	summary := showIf(sdui.HStack(sdui.MutedText("Prompt"), sdui.Text(cmp.Or(startSummary(t), "the title")), edit), "!"+statePrompting)
	prompt := showIf(sdui.HStack(sdui.MutedText("Prompt"), sdui.WithLines(sdui.TextField(promptField, body, ""), formLines)), statePrompting)
	rows = append(rows, whereRow(t), summary, prompt, sdui.MutedText(sessionOwnsLine(t)), footer(routeStart, "Start", sdui.VariantPrimary))
	return sdui.WithOn(sdui.Form("start", rows...), sdui.OnSubmit, taskEvent(actStart, "Start agent", t, startValue(cat, body), stateFields...)), nil
}

func (b *backlog) discussForm(ctx context.Context, ws string, _ board, t *Task, _ sdui.Params) (sdui.Node, error) {
	cat := b.catalog(ctx, ws).ForTalk()
	rows := append([]sdui.Node{backlogapi.FormTitle("bubble.left", fmt.Sprintf("Discuss #%d", t.ID))}, agentpick.FormRows(cat, agentpick.Pick{})...)
	rows = append(rows, whereRow(t),
		sdui.HStack(sdui.MutedText("Start with"), sdui.WithLines(sdui.TextField(promptField, "", agentpick.TalkHint), formReasonLines)),
		sdui.MutedText(fmt.Sprintf(discussText, "The agent")), footer(routeDiscuss, "Discuss", sdui.VariantPrimary))
	return sdui.WithOn(sdui.Form("discuss", rows...), sdui.OnSubmit, taskEvent(actDiscuss, "Discuss", t, agentpick.FormValue(cat), stateFields...)), nil
}

func startValue(cat agentpick.Catalog, body string) map[string]any {
	value := agentpick.FormValue(cat)
	value["body"] = markOf(body)
	return value
}
