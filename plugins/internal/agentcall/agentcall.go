package agentcall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"clubmate/internal/schema"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const corePlugin = "core"

var (
	ErrUnknownCommand = errors.New("unknown command")
	ErrNoAskSession   = errors.New("agents.new returned no session")
)

type Opened struct {
	Open OpenSession `json:"open"`
}

type OpenSession struct {
	Session string `json:"session"`
	Turn    int    `json:"turn,omitempty"`
}

type target struct {
	ID      string         `json:"id"`
	Aliases []string       `json:"aliases"`
	Title   string         `json:"title"`
	Plugin  string         `json:"plugin"`
	Agent   bool           `json:"agent"`
	Args    *schema.Object `json:"args"`
}

func Sessions(ctx context.Context, h *pluginsdk.Host, workspace string) ([]agentsapi.Session, error) {
	return listSessions(ctx, h, workspace, struct{}{})
}

func Session(ctx context.Context, h *pluginsdk.Host, workspace, id string) (agentsapi.Session, bool, error) {
	sessions, err := listSessions(ctx, h, workspace, map[string]string{"session": id})
	if err != nil {
		return agentsapi.Session{}, false, err
	}
	s, ok := Find(sessions, id)
	return s, ok, nil
}

func listSessions(ctx context.Context, h *pluginsdk.Host, workspace string, args any) ([]agentsapi.Session, error) {
	var sessions []agentsapi.Session
	if err := h.RunCommand(ctx, cmdid.AgentsSessions, workspace, args, &sessions); err != nil {
		return nil, fmt.Errorf("agent sessions of %s: %w", workspace, err)
	}
	return sessions, nil
}

func Reveal(ctx context.Context, h *pluginsdk.Host, workspace, session string) error {
	if err := h.RunCommand(ctx, cmdid.AgentsReveal, workspace, map[string]string{"session": session}, nil); err != nil {
		return fmt.Errorf("reveal agent session %s: %w", session, err)
	}
	return nil
}

func Open(session string, turn int) Opened {
	return Opened{Open: OpenSession{Session: session, Turn: turn}}
}

func RevealTurn(ctx context.Context, h *pluginsdk.Host, workspace, session string, turn int) error {
	if err := h.RunCommand(ctx, cmdid.AgentsReveal, workspace, map[string]any{"session": session, "turn": turn}, nil); err != nil {
		return fmt.Errorf("reveal turn %d of agent session %s: %w", turn, session, err)
	}
	return nil
}

func Find(sessions []agentsapi.Session, id string) (agentsapi.Session, bool) {
	i := slices.IndexFunc(sessions, func(s agentsapi.Session) bool { return s.ID == id })
	if i < 0 {
		return agentsapi.Session{}, false
	}
	return sessions[i], true
}

func Parents(sessions []agentsapi.Session) map[string]string {
	parents := make(map[string]string, len(sessions))
	for _, s := range sessions {
		if s.ParentSession != "" {
			parents[s.ID] = s.ParentSession
		}
	}
	return parents
}

func Descends(session, ancestor string, parents map[string]string) bool {
	for range len(parents) + 1 {
		if session == "" {
			return false
		}
		if session == ancestor {
			return true
		}
		session = parents[session]
	}
	return false
}

func CommandTitles(ctx context.Context, h *pluginsdk.Host) (map[string]string, error) {
	var cmds []target
	if err := h.Call(ctx, "command.list", struct{}{}, &cmds); err != nil {
		return nil, fmt.Errorf("list commands: %w", err)
	}
	titles := make(map[string]string, len(cmds))
	for _, c := range cmds {
		titles[c.ID] = c.Title
	}
	return titles, nil
}

func ValidateTarget(ctx context.Context, h *pluginsdk.Host, command, args string) (string, json.RawMessage, error) {
	var cmds []target
	if err := h.Call(ctx, "command.list", struct{}{}, &cmds); err != nil {
		return "", nil, fmt.Errorf("list commands: %w", err)
	}
	i := slices.IndexFunc(cmds, func(c target) bool { return c.ID == command })
	if i < 0 {
		i = slices.IndexFunc(cmds, func(c target) bool { return slices.Contains(c.Aliases, command) })
	}
	if i < 0 {
		return "", nil, fmt.Errorf("%w %q", ErrUnknownCommand, command)
	}
	if !cmds[i].Agent {
		return "", nil, fmt.Errorf("command %q is not agent-visible", command)
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(args), &fields); err != nil {
		return "", nil, fmt.Errorf("args: invalid JSON object: %w", err)
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return "", nil, err
	}
	if err := schema.Validate(cmds[i].Args, raw); err != nil {
		return "", nil, err
	}
	if cmds[i].Plugin == corePlugin || cmds[i].Args != nil {
		if path := schema.Undeclared(cmds[i].Args, fields); path != "" {
			return "", nil, fmt.Errorf("%s: not allowed in agent calls", path)
		}
	}
	return cmds[i].ID, raw, nil
}

func Ask(ctx context.Context, h *pluginsdk.Host, workspace, title, prompt string, byUser bool) error {
	var res struct {
		Session string `json:"session"`
	}
	if err := h.RunCommand(ctx, cmdid.AgentsNew, workspace, map[string]any{"prompt": prompt, "title": title, "userStart": byUser}, &res); err != nil {
		return err
	}
	if res.Session == "" {
		return ErrNoAskSession
	}
	return Reveal(ctx, h, workspace, res.Session)
}
