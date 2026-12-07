package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/internal/bus"
	"clubmate/pkg/contract"
)

const activitiesReadPage = 1000

type activityKey struct {
	workspace, plugin string
}

type activityList struct {
	seq  int64
	list []contract.Activity
}

type activityBoard struct {
	seedMu sync.Mutex
	seeded bool
	mu     sync.Mutex
	lists  map[activityKey]activityList

	suggestLogged sync.Map
}

type activitiesListParams struct {
	Workspace string `json:"workspace"`
}

func (s *Server) activitiesMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"activities.list": method(func(ctx context.Context, p activitiesListParams) ([]contract.Activities, error) {
			if err := s.requireWorkspace(ctx, p.Workspace); err != nil {
				return nil, err
			}
			if err := s.seedActivities(ctx); err != nil {
				return nil, err
			}
			return s.activities.of(p.Workspace), nil
		}),
		"activities.suggest": method(s.activitiesSuggest),
	}
}

func (s *Server) seedActivities(ctx context.Context) error {
	b := &s.activities
	b.seedMu.Lock()
	defer b.seedMu.Unlock()
	if b.seeded || s.bus == nil {
		return nil
	}
	var after int64
	for {
		page, err := s.bus.Read(ctx, contract.TopicActivities, after, activitiesReadPage)
		if err != nil {
			return err
		}
		for _, e := range page {
			b.record(e)
		}
		if len(page) < activitiesReadPage {
			break
		}
		after = page[len(page)-1].Seq
	}
	b.seeded = true
	return nil
}

func (b *activityBoard) record(e bus.Event) {
	if e.Topic != contract.TopicActivities {
		return
	}
	var a contract.Activities
	if json.Unmarshal(e.Payload, &a) != nil || a.Workspace == "" || a.Plugin == "" || e.Source != "plugin:"+a.Plugin {
		return
	}
	key := activityKey{a.Workspace, a.Plugin}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lists == nil {
		b.lists = map[activityKey]activityList{}
	}
	if b.lists[key].seq >= e.Seq {
		return
	}
	b.lists[key] = activityList{seq: e.Seq, list: a.List}
}

func (b *activityBoard) of(workspace string) []contract.Activities {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []contract.Activities{}
	for key, l := range b.lists {
		if key.workspace == workspace {
			out = append(out, contract.Activities{Workspace: workspace, Plugin: key.plugin, List: nonNil(l.list)})
		}
	}
	slices.SortFunc(out, func(a, b contract.Activities) int { return cmp.Compare(a.Plugin, b.Plugin) })
	return out
}

const (
	suggestTimeout = 300 * time.Millisecond
	suggestLimit   = 8
	suggestCommand = ".suggest"
)

type activitiesSuggestParams struct {
	Workspace  string   `json:"workspace"`
	Root       string   `json:"root"`
	Activities []string `json:"activities"`
	Recent     []string `json:"recent"`
}

type activitiesSuggestResult struct {
	Suggested []string `json:"suggested"`
	Recent    []string `json:"recent"`
}

type suggestArgs struct {
	Workspace  string   `json:"workspace"`
	Root       string   `json:"root"`
	Activities []string `json:"activities"`
	Limit      int      `json:"limit"`
}

type suggestReply struct {
	IDs     []string          `json:"ids"`
	Reasons map[string]string `json:"reasons,omitempty"`
}

type suggestAnswer struct {
	plugin string
	ids    []string
}

type suggestion struct {
	id     string
	plugin string
	pos    int
	known  contract.Activity
}

func (s *Server) activitiesSuggest(ctx context.Context, p activitiesSuggestParams) (activitiesSuggestResult, error) {
	if err := s.requireWorkspace(ctx, p.Workspace); err != nil {
		return activitiesSuggestResult{}, err
	}
	if err := s.seedActivities(ctx); err != nil {
		return activitiesSuggestResult{}, err
	}
	answers := s.askSuggesters(ctx, p)
	lists := s.activities.of(p.Workspace)
	known := map[string]contract.Activity{}
	published := map[string]bool{}
	for _, l := range lists {
		published[l.Plugin] = true
		for _, a := range l.List {
			known[a.ID] = a
		}
	}
	skip := map[string]bool{}
	for _, id := range p.Activities {
		skip[id] = true
	}
	var all []suggestion
	for _, a := range answers {
		for i, id := range a.ids {
			if skip[id] || !strings.HasPrefix(id, a.plugin+":") {
				continue
			}
			skip[id] = true
			all = append(all, suggestion{id: id, plugin: a.plugin, pos: i, known: known[id]})
		}
	}
	slices.SortStableFunc(all, func(a, b suggestion) int {
		return cmp.Or(
			rankFirst(a.known.State == contract.StateNeedsYou, b.known.State == contract.StateNeedsYou),
			rankFirst(p.Root != "" && a.known.Root == p.Root, p.Root != "" && b.known.Root == p.Root),
			rankFirst(a.known.State == contract.StateRunning, b.known.State == contract.StateRunning),
			rankFirst(a.known.State == contract.StateNotStarted, b.known.State == contract.StateNotStarted),
			cmp.Compare(a.pos, b.pos),
			cmp.Compare(a.plugin, b.plugin),
		)
	})
	out := activitiesSuggestResult{Suggested: []string{}, Recent: []string{}}
	for _, sg := range all[:min(len(all), suggestLimit)] {
		out.Suggested = append(out.Suggested, sg.id)
	}
	for _, id := range p.Recent {
		if len(out.Recent) == suggestLimit {
			break
		}
		plugin, _, _ := strings.Cut(id, ":")
		_, isKnown := known[id]
		if skip[id] || (published[plugin] && !isKnown) {
			continue
		}
		skip[id] = true
		out.Recent = append(out.Recent, id)
	}
	return out, nil
}

func rankFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

func (s *Server) askSuggesters(ctx context.Context, p activitiesSuggestParams) []suggestAnswer {
	u, err := s.uiState()
	if err != nil {
		return nil
	}
	args, err := json.Marshal(suggestArgs{Workspace: p.Workspace, Root: p.Root, Activities: nonNil(p.Activities), Limit: suggestLimit})
	if err != nil {
		return nil
	}
	var commands []Command
	for _, sec := range u.sections.Suggesting() {
		if c, ok := u.router.Resolve(sec.Plugin + suggestCommand); ok && c.Plugin == sec.Plugin && s.pluginEnabled(sec.Plugin) &&
			!slices.ContainsFunc(commands, func(have Command) bool { return have.ID == c.ID }) {
			commands = append(commands, c)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, suggestTimeout)
	defer cancel()
	replies := make(chan suggestAnswer, len(commands))
	for _, c := range commands {
		go func() {
			raw, err := json.Marshal(commandRunParams{ID: c.ID, WorkspaceID: p.Workspace, Args: args})
			if err == nil {
				raw, err = u.router.Command(ctx, c, raw)
			}
			var reply suggestReply
			if err == nil {
				err = json.Unmarshal(raw, &reply)
			}
			if err != nil {
				s.logSuggestFailure(c.Plugin, err)
				replies <- suggestAnswer{plugin: c.Plugin}
				return
			}
			replies <- suggestAnswer{plugin: c.Plugin, ids: reply.IDs}
		}()
	}
	var out []suggestAnswer
	for range commands {
		select {
		case a := <-replies:
			out = append(out, a)
		case <-ctx.Done():
			return out
		}
	}
	return out
}

func (s *Server) logSuggestFailure(plugin string, err error) {
	if _, logged := s.activities.suggestLogged.LoadOrStore(plugin, true); !logged {
		s.logger.Warn("suggest left out", "plugin", plugin, "err", err)
	}
}
