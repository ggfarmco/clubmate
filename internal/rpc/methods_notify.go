package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"clubmate/internal/notify"
	"clubmate/internal/session"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
)

const (
	notifyPrefix      = "ntf"
	notifyRateMax     = 5
	notifyRateTotal   = 20
	notifyRateWindow  = 10 * time.Second
	notifyMethod      = "notify.post"
	notifyTimeLayout  = time.RFC3339Nano
	notifyAgentSource = "agent"
	notifyRequestMax  = 128
)

var (
	notifySessionPattern = regexp.MustCompile(`^[a-z]{2,8}_[0-9a-f]{16}(\.[1-9][0-9]?)?$`)
	notifySectionPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

type notifyPayload struct {
	ID        string                     `json:"id"`
	Workspace string                     `json:"workspace"`
	Session   string                     `json:"session,omitempty"`
	Collapse  string                     `json:"collapse,omitempty"`
	Owner     string                     `json:"owner,omitempty"`
	Title     string                     `json:"title,omitempty"`
	Message   string                     `json:"message"`
	Kind      string                     `json:"kind"`
	Agent     bool                       `json:"agent,omitempty"`
	Quiet     bool                       `json:"quiet,omitempty"`
	Always    bool                       `json:"always,omitempty"`
	Request   string                     `json:"request,omitempty"`
	Source    string                     `json:"source,omitempty"`
	MacText   string                     `json:"macMessage,omitempty"`
	Listed    bool                       `json:"listed,omitempty"`
	Open      *contract.NotificationOpen `json:"open,omitempty"`
	To        string                     `json:"to,omitempty"`
	Question  string                     `json:"question,omitempty"`
	TS        string                     `json:"ts"`
}

type notifyResult struct {
	ID string `json:"id"`
}

func (s *Server) notifyMethods() map[string]handlerFunc {
	return map[string]handlerFunc{notifyMethod: method(s.notifyPost)}
}

func (s *Server) notifyPost(ctx context.Context, p contract.Notification) (notifyResult, error) {
	if s.bus == nil {
		return notifyResult{}, errNoBus
	}
	if err := s.requireWorkspace(ctx, p.WorkspaceID); err != nil {
		return notifyResult{}, err
	}
	payload, err := s.notifyPayload(ctx, p)
	if err != nil {
		return notifyResult{}, err
	}
	limit := s.notifyLimit
	if CallerFrom(ctx).IsPlugin() && !isAgentCall(ctx) {
		limit = s.pluginNotifyLimit
	}
	if !limit.Allow(p.WorkspaceID+" "+payload.To, time.Now()) {
		return notifyResult{}, fmt.Errorf("%w: too many notifications (at most %d per %s per workspace, %d in all)", ErrRateLimited, notifyRateMax, notifyRateWindow, notifyRateTotal)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return notifyResult{}, err
	}
	source := CallerFrom(ctx).String()
	if payload.Agent {
		source = notifyAgentSource
	}
	if _, err := s.bus.Publish(ctx, notify.Topic, source, raw); err != nil {
		return notifyResult{}, err
	}
	return notifyResult{ID: payload.ID}, nil
}

func (s *Server) notifyPayload(ctx context.Context, p contract.Notification) (notifyPayload, error) {
	kind := p.Kind
	if kind == "" {
		kind = notify.DefaultKind
	}
	if !notify.ValidKind(kind) {
		return notifyPayload{}, invalidParams(fmt.Sprintf("unknown kind %q (want one of %s)", kind, strings.Join(notify.Kinds, ", ")))
	}
	message := notify.Clip(p.Message, notify.MaxMessage)
	if message == "" {
		return notifyPayload{}, invalidParams("message is required")
	}
	owner, err := s.notifyOwner(ctx, p.WorkspaceID, p.Session)
	if err != nil {
		return notifyPayload{}, err
	}
	if p.Collapse != "" && p.Collapse != p.Session {
		return notifyPayload{}, invalidParams("collapse must be the notification's session")
	}
	if len(p.Request) > notifyRequestMax {
		return notifyPayload{}, invalidParams(fmt.Sprintf("request is at most %d bytes", notifyRequestMax))
	}
	if p.Open != nil && (!notifySectionPattern.MatchString(p.Open.Section) || !contract.ValidPage(p.Open.Page)) {
		return notifyPayload{}, invalidParams("open needs a section id and a page id")
	}
	plugin := CallerFrom(ctx).IsPlugin() && !isAgentCall(ctx)
	to, err := s.notifyTo(p, plugin)
	if err != nil {
		return notifyPayload{}, err
	}
	payload := notifyPayload{
		ID:        id.New(notifyPrefix),
		Workspace: p.WorkspaceID,
		Session:   p.Session,
		Collapse:  p.Collapse,
		Owner:     owner,
		Title:     notify.Clip(p.Title, notify.MaxTitle),
		Message:   message,
		Kind:      kind,
		Agent:     isAgentCall(ctx),
		Quiet:     p.Quiet,
		Always:    p.Always && plugin,
		Request:   p.Request,
		To:        to,
		Question:  p.Question,
		TS:        time.Now().UTC().Format(notifyTimeLayout),
	}
	if plugin {
		payload.Source = notify.Clip(p.Source, notify.MaxTitle)
		payload.MacText = notify.Clip(p.MacMessage, notify.MaxMessage)
		payload.Listed = p.Listed
		payload.Open = p.Open
	}
	if p.Question != "" {
		payload.ID = questionNotifyID(p.Question, to, kind)
	}
	return payload, nil
}

// notifyTo is the person a notification is for, empty for the owner. The person must know of the workspace.
func (s *Server) notifyTo(p contract.Notification, plugin bool) (string, error) {
	if !plugin && (p.To != "" || p.Question != "") {
		return "", fmt.Errorf("%w: only a plugin names the person or the question of a notification", ErrDenied)
	}
	if len(p.Question) > notifyRequestMax {
		return "", invalidParams(fmt.Sprintf("question is at most %d bytes", notifyRequestMax))
	}
	if notify.For(p.To, contract.PersonOwner) {
		return "", nil
	}
	if !s.seesWorkspace(p.To, p.WorkspaceID) {
		return "", invalidParams(fmt.Sprintf("person %q has no access to workspace %q", p.To, p.WorkspaceID))
	}
	return p.To, nil
}

// questionNotifyID is the same for the same question to the same person, so one that is posted again after a restart is known.
func questionNotifyID(question, to, kind string) string {
	sum := sha256.Sum256([]byte(question + "\x00" + to + "\x00" + kind))
	return notifyPrefix + "_" + hex.EncodeToString(sum[:8])
}

func (s *Server) notifyOwner(ctx context.Context, workspaceID, sessionID string) (string, error) {
	switch {
	case sessionID == "":
		return "", nil
	case id.Valid(session.IDPrefix, sessionID):
		got, err := s.svc.GetSession(ctx, sessionID)
		if err != nil {
			return "", err
		}
		if got.WorkspaceID != workspaceID {
			return "", invalidParams(fmt.Sprintf("session %q is not in workspace %q", sessionID, workspaceID))
		}
		return got.Owner, nil
	case notifySessionPattern.MatchString(sessionID):
		return "", nil
	}
	return "", invalidParams(fmt.Sprintf("invalid session id: %q", sessionID))
}

func kindEnum() []any {
	out := make([]any, len(notify.Kinds))
	for i, k := range notify.Kinds {
		out[i] = k
	}
	return out
}
