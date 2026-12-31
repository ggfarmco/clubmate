package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
	"clubmate/plugins/internal/factoryapi"
)

const (
	sourceTimeout = 2 * time.Second
	routeSession  = "agents.session"
	paramSession  = "session"

	labelCard    = "Send to board"
	labelTask    = "Add to backlog"
	labelSession = "Start agent"
	iconTask     = "checklist"
	iconSession  = "play.fill"
	wordsTask    = "Waits in Todo"
	wordsSession = "%s in %s · starts now"
)

type lookArgs struct {
	Board    string `json:"board"`
	Worktree string `json:"worktree"`
	Selected bool   `json:"selected"`
}

type lookReply struct {
	Rows   []row    `json:"rows"`
	Silent []string `json:"silent"`
}

type row struct {
	Kind     string             `json:"kind"`
	Label    string             `json:"label"`
	Icon     string             `json:"icon"`
	Words    string             `json:"words,omitempty"`
	Blocked  bool               `json:"blocked,omitempty"`
	Worktree string             `json:"worktree,omitempty"`
	Board    string             `json:"board,omitempty"`
	Boards   []factoryapi.Place `json:"boards,omitempty"`
}

type place struct {
	Worktree   string `json:"worktree"`
	Label      string `json:"label"`
	AgentLabel string `json:"agentLabel"`
	Blocked    string `json:"blocked"`
}

// openWorktree is the worktree of the session that the asking device shows; empty when it shows none or more than one.
func openWorktree(ctx context.Context, h *pluginsdk.Host, workspaceID, device string) (string, error) {
	if device == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	screens, err := h.ClientScreens(ctx, device)
	if err != nil {
		return "", err
	}
	open := ""
	for _, at := range screens {
		if at.Workspace != workspaceID || at.Route != routeSession || at.Params[paramSession] == open {
			continue
		}
		if open != "" {
			return "", nil
		}
		open = at.Params[paramSession]
	}
	if open == "" {
		return "", nil
	}
	var found []agentsapi.Session
	if err := h.RunCommand(ctx, cmdid.AgentsSessions, workspaceID, map[string]string{paramSession: open}, &found); err != nil || len(found) == 0 {
		return "", err
	}
	return found[0].Worktree, nil
}

func look(ctx context.Context, h *pluginsdk.Host, workspaceID, device string, args lookArgs) (lookReply, error) {
	var listed []struct {
		ID string `json:"id"`
	}
	if err := h.Call(ctx, "command.list", struct{}{}, &listed); err != nil {
		return lookReply{}, fmt.Errorf("list commands: %w", err)
	}
	runs := func(ids ...string) bool {
		return !slices.ContainsFunc(ids, func(id string) bool {
			return !slices.ContainsFunc(listed, func(c struct {
				ID string `json:"id"`
			}) bool {
				return c.ID == id
			})
		})
	}
	ask := func(id string, args, out any) bool {
		ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
		defer cancel()
		if err := h.RunCommand(ctx, id, workspaceID, args, out); err != nil {
			fmt.Fprintf(os.Stderr, "capture: %s: %v\n", id, err)
			return false
		}
		return true
	}
	var boards factoryapi.Places
	var at place
	cards, sessions := runs(cmdid.FactoryIdea, cmdid.FactoryPlaces), runs(cmdid.AgentsNew, cmdid.AgentsPlace)
	var boardsKnown, placeKnown bool
	var wg sync.WaitGroup
	if cards {
		wg.Go(func() { boardsKnown = ask(cmdid.FactoryPlaces, struct{}{}, &boards) })
	}
	if sessions {
		wg.Go(func() {
			worktree := args.Worktree
			if worktree == "" && args.Selected {
				var err error
				worktree, err = openWorktree(ctx, h, workspaceID, device)
				pluginsdk.LogError("capture", "find the open session", err)
			}
			placeKnown = ask(cmdid.AgentsPlace, map[string]any{"worktree": worktree}, &at)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return lookReply{}, err
	}
	out := lookReply{Rows: []row{}, Silent: []string{}}
	if cards && !boardsKnown {
		out.Silent = append(out.Silent, kindCard)
	}
	if boardsKnown && len(boards.Boards) > 0 {
		out.Rows = append(out.Rows, cardRow(boards.Boards, args.Board))
	}
	if runs(cmdid.BacklogAdd) {
		out.Rows = append(out.Rows, row{Kind: kindTask, Label: labelTask, Icon: iconTask, Words: wordsTask})
	}
	if sessions {
		if !placeKnown {
			out.Silent = append(out.Silent, kindSession)
		}
		out.Rows = append(out.Rows, sessionRow(at, placeKnown))
	}
	return out, nil
}

func cardRow(boards []factoryapi.Place, picked string) row {
	i := max(0, slices.IndexFunc(boards, func(b factoryapi.Place) bool { return b.ID == picked }))
	b := boards[i]
	return row{Kind: kindCard, Label: labelCard, Icon: backlogapi.BoardIcon, Words: strings.TrimSpace(b.Before + " " + b.Title + " " + b.After), Board: b.ID, Boards: boards}
}

func sessionRow(at place, known bool) row {
	r := row{Kind: kindSession, Label: labelSession, Icon: iconSession, Worktree: at.Worktree}
	switch {
	case at.Blocked != "":
		first, size := utf8.DecodeRuneInString(at.Blocked)
		r.Blocked, r.Words = true, string(unicode.ToUpper(first))+at.Blocked[size:]
	case known:
		r.Words = fmt.Sprintf(wordsSession, cmp.Or(at.AgentLabel, "Agent"), at.Label)
	}
	return r
}
