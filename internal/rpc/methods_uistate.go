package rpc

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

const (
	clientOwner   = "@client"
	maxUIStateLen = 64 << 10
)

type uiStateGetParams struct {
	WorkspaceID string `json:"workspaceId"`
}

type uiStateSetParams struct {
	WorkspaceID string          `json:"workspaceId"`
	State       json.RawMessage `json:"state"`
}

type uiStatePatchParams struct {
	WorkspaceID string          `json:"workspaceId"`
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value"`
}

type uiStateResult struct {
	State json.RawMessage `json:"state"`
}

type uiScreenSetParams struct {
	WorkspaceID    string   `json:"workspaceId"`
	OnScreen       []string `json:"onScreen"`
	Behind         []string `json:"behind"`
	Keys           string   `json:"keys"`
	Split          string   `json:"split"`
	ScratchRoot    string   `json:"scratchRoot"`
	ScratchSession string   `json:"scratchSession"`
	Typing         bool     `json:"typing"`
	Views          []string `json:"views"`
	ViewsBehind    []string `json:"viewsBehind"`
	ViewsKeys      string   `json:"viewsKeys"`
	Launch         string   `json:"launch"`
}

type shownScreen struct {
	conn   *jsonrpc2.Conn
	screen contract.UIScreen
}

type uiNeedsSetParams struct {
	WorkspaceID string `json:"workspaceId"`
	Section     string `json:"section"`
	Count       int    `json:"count"`
}

type sectionNeeds struct {
	conn  *jsonrpc2.Conn
	count int
}

type uiSectionResult struct {
	Section string `json:"section"`
}

func (s *Server) uiStateMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.state.get": method(func(ctx context.Context, p uiStateGetParams) (uiStateResult, error) {
			if err := s.checkUIStateClient(ctx, p.WorkspaceID); err != nil {
				return uiStateResult{}, err
			}
			value, found, err := s.svc.UIState(ctx, p.WorkspaceID)
			if err != nil {
				return uiStateResult{}, err
			}
			if !found {
				value = json.RawMessage("null")
			}
			return uiStateResult{State: value}, nil
		}),
		"ui.state.set": method(func(ctx context.Context, p uiStateSetParams) (empty, error) {
			if err := s.checkUIStateClient(ctx, p.WorkspaceID); err != nil {
				return empty{}, err
			}
			if err := validateUIState(p.State); err != nil {
				return empty{}, err
			}
			return empty{}, s.setUIState(ctx, p.WorkspaceID, p.State)
		}),
		"ui.state.patch": method(func(ctx context.Context, p uiStatePatchParams) (empty, error) {
			if err := s.checkUIStateClient(ctx, p.WorkspaceID); err != nil {
				return empty{}, err
			}
			if p.Key == "" {
				return empty{}, &jsonrpc2.Error{Code: codeInvalidParams, Message: "key is required"}
			}
			return empty{}, s.patchUIState(ctx, p.WorkspaceID, p.Key, p.Value)
		}),
		"ui.state.section": method(func(ctx context.Context, p uiStateGetParams) (uiSectionResult, error) {
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return uiSectionResult{}, err
			}
			section, err := s.savedSection(ctx, p.WorkspaceID)
			return uiSectionResult{Section: section}, err
		}),
		"ui.screen.set": method(func(ctx context.Context, p uiScreenSetParams) (empty, error) {
			if err := s.checkUIStateClient(ctx, p.WorkspaceID); err != nil {
				return empty{}, err
			}
			section, err := s.savedSection(ctx, p.WorkspaceID)
			if err != nil {
				return empty{}, err
			}
			s.setScreen(connFrom(ctx), contract.UIScreen{
				Workspace: p.WorkspaceID, Section: section, OnScreen: lists.NonNil(p.OnScreen), Behind: p.Behind, Keys: p.Keys,
				Split: p.Split, ScratchRoot: p.ScratchRoot, ScratchSession: p.ScratchSession, Typing: p.Typing,
				Views: p.Views, ViewsBehind: p.ViewsBehind, ViewsKeys: p.ViewsKeys, Launch: p.Launch,
			})
			return empty{}, nil
		}),
		"ui.needs.set": method(func(ctx context.Context, p uiNeedsSetParams) (empty, error) {
			caller := CallerFrom(ctx)
			if !caller.IsPlugin() {
				return empty{}, invalidParams("ui.needs.set requires a plugin caller")
			}
			if p.Count < 0 {
				return empty{}, invalidParams("count must not be negative")
			}
			u, err := s.uiState()
			if err != nil {
				return empty{}, err
			}
			if owner, ok := u.sections.Owner(p.Section); !ok || owner != caller.PluginID {
				return empty{}, invalidParams(fmt.Sprintf("section %q is not owned by plugin %q", p.Section, caller.PluginID))
			}
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return empty{}, err
			}
			s.setNeeds(connFrom(ctx), p.WorkspaceID, p.Section, p.Count)
			return empty{}, nil
		}),
		"ui.state.needs": method(func(ctx context.Context, p uiStateGetParams) (map[string]int, error) {
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return nil, err
			}
			return s.sectionNeeds(p.WorkspaceID), nil
		}),
		"ui.state.screen": method(func(ctx context.Context, p uiStateGetParams) (contract.UIScreen, error) {
			if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
				return contract.UIScreen{}, err
			}
			section, err := s.savedSection(ctx, p.WorkspaceID)
			if err != nil {
				return contract.UIScreen{}, err
			}
			screen := s.screen(p.WorkspaceID)
			screen.Section = section
			return screen, nil
		}),
	}
}

func (s *Server) screen(workspaceID string) contract.UIScreen {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	if shown, ok := s.screens[workspaceID]; ok {
		return shown.screen
	}
	return contract.UIScreen{Workspace: workspaceID, OnScreen: []string{}}
}

func (s *Server) setScreen(conn *jsonrpc2.Conn, screen contract.UIScreen) {
	s.screenMu.Lock()
	old, ok := s.screens[screen.Workspace]
	if ok && sameScreen(old.screen, screen) {
		old.conn = conn
		s.screens[screen.Workspace] = old
		s.screenMu.Unlock()
		return
	}
	if s.screens == nil {
		s.screens = map[string]shownScreen{}
	}
	s.screens[screen.Workspace] = shownScreen{conn: conn, screen: screen}
	s.screenMu.Unlock()
	s.publishScreen(screen)
}

func (s *Server) moveScreen(workspaceID, section string) {
	s.screenMu.Lock()
	shown, ok := s.screens[workspaceID]
	if !ok || shown.screen.Section == section {
		s.screenMu.Unlock()
		return
	}
	shown.screen.Section = section
	s.screens[workspaceID] = shown
	s.screenMu.Unlock()
	s.publishScreen(shown.screen)
}

func (s *Server) clearScreen(workspaceID string) {
	s.screenMu.Lock()
	_, ok := s.screens[workspaceID]
	delete(s.screens, workspaceID)
	s.screenMu.Unlock()
	if ok {
		s.publishScreen(contract.UIScreen{Workspace: workspaceID, OnScreen: []string{}})
	}
}

func (s *Server) setNeeds(conn *jsonrpc2.Conn, workspaceID, section string, count int) {
	s.needsMu.Lock()
	if s.needs == nil {
		s.needs = map[string]map[string]sectionNeeds{}
	}
	if s.needs[workspaceID] == nil {
		s.needs[workspaceID] = map[string]sectionNeeds{}
	}
	if s.needs[workspaceID][section].count == count {
		s.needsMu.Unlock()
		return
	}
	if count == 0 {
		delete(s.needs[workspaceID], section)
	} else {
		s.needs[workspaceID][section] = sectionNeeds{conn: conn, count: count}
	}
	s.needsMu.Unlock()
	s.publishNeeds(workspaceID, section, count)
}

func (s *Server) sectionNeeds(workspaceID string) map[string]int {
	s.needsMu.Lock()
	defer s.needsMu.Unlock()
	out := map[string]int{}
	for section, n := range s.needs[workspaceID] {
		out[section] = n.count
	}
	return out
}

func (s *Server) dropNeeds(conn *jsonrpc2.Conn) {
	type gone struct{ workspace, section string }
	s.needsMu.Lock()
	var dropped []gone
	for workspaceID, sections := range s.needs {
		for section, n := range sections {
			if n.conn == conn {
				dropped = append(dropped, gone{workspaceID, section})
				delete(sections, section)
			}
		}
	}
	s.needsMu.Unlock()
	slices.SortFunc(dropped, func(a, b gone) int {
		return cmp.Or(cmp.Compare(a.workspace, b.workspace), cmp.Compare(a.section, b.section))
	})
	for _, g := range dropped {
		s.publishNeeds(g.workspace, g.section, 0)
	}
}

func (s *Server) publishNeeds(workspaceID, section string, count int) {
	if s.bus == nil {
		return
	}
	raw, err := json.Marshal(map[string]any{"workspace": workspaceID, "section": section, "count": count})
	if err != nil {
		s.logger.Error("marshal needs event", "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), contract.TopicUINeeds, coreSource, raw); err != nil {
		s.logger.Error("publish needs event", "err", err)
	}
}

func (s *Server) dropScreens(conn *jsonrpc2.Conn) {
	s.dropNeeds(conn)
	s.screenMu.Lock()
	var gone []string
	for workspaceID, shown := range s.screens {
		if shown.conn == conn {
			gone = append(gone, workspaceID)
			delete(s.screens, workspaceID)
		}
	}
	s.screenMu.Unlock()
	slices.Sort(gone)
	for _, workspaceID := range gone {
		s.publishScreen(contract.UIScreen{Workspace: workspaceID, OnScreen: []string{}})
	}
}

func sameScreen(a, b contract.UIScreen) bool {
	return a.Section == b.Section && a.Keys == b.Keys && a.Split == b.Split && a.ScratchRoot == b.ScratchRoot &&
		a.ScratchSession == b.ScratchSession && a.Typing == b.Typing && slices.Equal(a.OnScreen, b.OnScreen) && slices.Equal(a.Behind, b.Behind) &&
		a.ViewsKeys == b.ViewsKeys && slices.Equal(a.Views, b.Views) && slices.Equal(a.ViewsBehind, b.ViewsBehind) &&
		a.Launch == b.Launch
}

func (s *Server) publishScreen(screen contract.UIScreen) {
	if s.bus == nil {
		return
	}
	raw, err := json.Marshal(screen)
	if err != nil {
		s.logger.Error("marshal screen event", "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), contract.TopicUIScreen, coreSource, raw); err != nil {
		s.logger.Error("publish screen event", "err", err)
	}
}

func (s *Server) MigrateUIState(ctx context.Context) error {
	if s.kv == nil {
		return nil
	}
	keys, err := s.kv.List(ctx, clientOwner, "")
	if err != nil {
		return err
	}
	for _, workspaceID := range keys {
		if err := s.migrateUIStateKey(ctx, workspaceID); err != nil {
			return fmt.Errorf("migrate ui state %s: %w", workspaceID, err)
		}
	}
	return nil
}

func (s *Server) setUIState(ctx context.Context, workspaceID string, state json.RawMessage) error {
	s.uiStateMu.Lock()
	defer s.uiStateMu.Unlock()
	previous, err := s.savedSection(ctx, workspaceID)
	if err != nil {
		return err
	}
	return s.writeUIState(ctx, workspaceID, previous, state)
}

func (s *Server) patchUIState(ctx context.Context, workspaceID, key string, value json.RawMessage) error {
	s.uiStateMu.Lock()
	defer s.uiStateMu.Unlock()
	saved, found, err := s.svc.UIState(ctx, workspaceID)
	if err != nil {
		return err
	}
	state := map[string]json.RawMessage{}
	if found {
		if err := json.Unmarshal(saved, &state); err != nil || state == nil {
			state = map[string]json.RawMessage{}
		}
	}
	previous := sectionOf(saved)
	if trimmed := bytes.TrimSpace(value); len(trimmed) == 0 || string(trimmed) == "null" {
		delete(state, key)
	} else {
		state[key] = value
	}
	merged, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := validateUIState(merged); err != nil {
		return err
	}
	return s.writeUIState(ctx, workspaceID, previous, merged)
}

func (s *Server) writeUIState(ctx context.Context, workspaceID, previous string, state json.RawMessage) error {
	if err := s.svc.SetUIState(ctx, workspaceID, state); err != nil {
		return err
	}
	if section := sectionOf(state); section != previous {
		s.publishSection(workspaceID, section)
		s.moveScreen(workspaceID, section)
	}
	return nil
}

func (s *Server) savedSection(ctx context.Context, workspaceID string) (string, error) {
	value, found, err := s.svc.UIState(ctx, workspaceID)
	if err != nil || !found {
		return "", err
	}
	return sectionOf(value), nil
}

func sectionOf(state json.RawMessage) string {
	var v struct {
		Section string `json:"section"`
	}
	_ = json.Unmarshal(state, &v)
	return v.Section
}

const openedForTTL = 10 * time.Second

type openedFor struct {
	section string
	reason  string
	at      time.Time
	token   uint64
}

func (s *Server) expectSection(ctx context.Context, workspaceID, section, reason string) (uint64, error) {
	s.uiStateMu.Lock()
	defer s.uiStateMu.Unlock()
	saved, err := s.savedSection(ctx, workspaceID)
	if err != nil || saved == section {
		return 0, err
	}
	if s.openedFor == nil {
		s.openedFor = map[string]openedFor{}
	}
	s.openedSeq++
	s.openedFor[workspaceID] = openedFor{section: section, reason: cmp.Or(reason, contract.OpenedForEdit), at: time.Now(), token: s.openedSeq}
	return s.openedSeq, nil
}

func (s *Server) forgetSection(workspaceID string, token uint64) {
	s.uiStateMu.Lock()
	defer s.uiStateMu.Unlock()
	if o, ok := s.openedFor[workspaceID]; ok && o.token == token {
		delete(s.openedFor, workspaceID)
	}
}

func (s *Server) takeOpenedFor(workspaceID, section string) string {
	o, ok := s.openedFor[workspaceID]
	delete(s.openedFor, workspaceID)
	if ok && o.section == section && time.Since(o.at) < openedForTTL {
		return o.reason
	}
	return contract.OpenedForEdit
}

func (s *Server) publishSection(workspaceID, section string) {
	reason := s.takeOpenedFor(workspaceID, section)
	if s.bus == nil {
		return
	}
	raw, err := json.Marshal(contract.UISection{Workspace: workspaceID, Section: section, OpenedFor: reason})
	if err != nil {
		s.logger.Error("marshal section event", "err", err)
		return
	}
	if _, err := s.bus.Publish(context.Background(), contract.TopicUISection, coreSource, raw); err != nil {
		s.logger.Error("publish section event", "err", err)
	}
}

func (s *Server) checkUIStateClient(ctx context.Context, workspaceID string) error {
	if CallerFrom(ctx).IsPlugin() {
		return &jsonrpc2.Error{Code: codeInvalidParams, Message: "ui state requires a client caller"}
	}
	return s.requireWorkspace(ctx, workspaceID)
}

func (s *Server) migrateUIStateKey(ctx context.Context, workspaceID string) error {
	value, found, err := s.kv.Get(ctx, clientOwner, workspaceID)
	if err != nil {
		return err
	}
	_, err = s.svc.GetWorkspace(ctx, workspaceID)
	switch {
	case errors.Is(err, workspace.ErrNotFound):
	case err != nil:
		return err
	case found:
		if err := s.svc.ImportUIState(ctx, workspaceID, value); err != nil {
			return err
		}
	}
	return s.kv.Delete(ctx, clientOwner, workspaceID)
}

func validateUIState(state json.RawMessage) error {
	if len(state) > maxUIStateLen {
		return &jsonrpc2.Error{Code: codeInvalidParams, Message: fmt.Sprintf("state exceeds %d bytes", maxUIStateLen)}
	}
	trimmed := bytes.TrimSpace(state)
	if !json.Valid(trimmed) || len(trimmed) == 0 || trimmed[0] != '{' {
		return &jsonrpc2.Error{Code: codeInvalidParams, Message: "state must be a JSON object"}
	}
	return nil
}
