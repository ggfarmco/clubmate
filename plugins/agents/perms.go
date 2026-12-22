package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/internal/agentsapi"
)

var (
	errUnknownRequest = errors.New("unknown permission request")
	errUnknownOption  = errors.New("unknown permission option")
)

type pendingPermission struct {
	request  string
	at       time.Time
	reply    chan acp.PermissionOutcome
	elicit   chan acp.ElicitationResponse
	userOnly bool
	told     bool
	secret   *secretAsk
}

func (s *session) requestPermission(ctx context.Context, proc *agentProc, request string, params json.RawMessage) acp.PermissionOutcome {
	perm := &pendingPermission{request: request, at: time.Now().UTC(), reply: make(chan acp.PermissionOutcome, 1)}
	s.mu.Lock()
	s.loadLocked()
	perm.userOnly = s.userOnly[request]
	delete(s.userOnly, request)
	id := s.openPermissionLocked(perm, params)
	waiting := s.turnLocked()
	s.mu.Unlock()
	s.permissionOpened(id, waiting)
	if proc != nil && proc.takeWithdrawn(request) {
		s.cancelRequest(request)
	}
	var out acp.PermissionOutcome
	select {
	case out = <-perm.reply:
	case <-ctx.Done():
		out = acp.PermissionOutcome{Outcome: acp.OutcomeCancelled}
	}
	s.closePermission(id, out)
	return out
}

func (s *session) openPermissionLocked(perm *pendingPermission, params json.RawMessage) string {
	id := entryPermission + "-" + strconv.Itoa(s.nextID+1)
	s.perms[id] = perm
	if s.rec.PermAskedAt == nil {
		at := perm.at
		s.rec.PermAskedAt = &at
	}
	payload := permissionPayload{ID: id, RequestID: perm.request, Params: params}
	if perm.secret != nil {
		payload.Secret = perm.secret.request
	}
	s.recordLocked(s.actor(), kindPermission, payload)
	s.rec.secretCards = s.secretCardsLocked()
	s.settleLocked()
	return id
}

func (s *session) permissionOpened(id string, waiting agentsapi.Turn) {
	s.turned(waiting)
	s.changed(changeStatus, true)
	if s.requested != nil {
		s.requested(entryPermission, id)
	}
}

func (s *session) closePermission(id string, out acp.PermissionOutcome) {
	s.mu.Lock()
	delete(s.perms, id)
	s.recordLocked(actorUser, kindAnswer, answerPayload{Request: id, Outcome: out})
	s.rec.secretCards = s.secretCardsLocked()
	finish := s.settleLocked()
	s.mu.Unlock()
	s.changed(changeStatus, true)
	if s.resolved != nil {
		s.resolved(entryPermission, id)
	}
	if finish && s.idled != nil {
		go s.idled()
	}
}

func (s *session) answer(id, option string, byParent bool, device string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	perm, ok := s.perms[id]
	if !ok || perm.elicit != nil {
		return errUnknownRequest
	}
	en := s.entries[s.index[key(entryPermission, id)]]
	i := slices.IndexFunc(en.Options, func(o acp.PermissionOption) bool { return o.OptionID == option })
	if i < 0 {
		return errUnknownOption
	}
	if strings.HasPrefix(en.Options[i].Kind, rejectPrefix) {
		s.noteRefusalLocked(en, byParent)
	}
	if perm.secret != nil {
		s.answerSecretLocked(perm, option, device)
	}
	delete(s.perms, id)
	s.permAskedLocked()
	perm.reply <- acp.PermissionOutcome{Outcome: acp.OutcomeSelected, OptionID: option}
	return nil
}

func (s *session) noteRefusalLocked(en *entry, byParent bool) {
	s.refused = ""
	if _, stops := agentOf(s.rec).(agent.StopsOnRefusal); !stops || !byParent {
		return
	}
	_, text := callSummary(en)
	s.refused = cmp.Or(clipRunes(firstLine(text), summaryRunes), en.ID)
}

func (s *session) followRefusalLocked(reason string) {
	switch {
	case s.refused == "" || len(s.queue) > 0:
	case !s.rec.discusses():
		s.enqueueLocked(promptArgs{Text: fmt.Sprintf(refusedFormat, s.refused)})
	case reason == acp.StopCancelled:
		s.enqueueLocked(promptArgs{Text: s.rec.discussNote()})
	}
}

func (s *session) stoppedLocked(reason string) bool {
	return s.cancelRequested || reason == acp.StopCancelled && s.refused == ""
}

func callSummary(en *entry) (kind, text string) {
	var call toolFields
	_ = json.Unmarshal(en.ToolCall, &call)
	if command, ok := call.RawInput["command"].(string); ok && strings.TrimSpace(command) != "" {
		return call.Kind, command
	}
	return call.Kind, call.Title
}

func (s *session) userOnlyPermission(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	perm, ok := s.perms[id]
	return ok && perm.userOnly
}

func (s *session) pending() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := slices.Collect(maps.Keys(s.perms))
	slices.Sort(ids)
	return ids
}

func (s *session) permAskedLocked() {
	var oldest time.Time
	for _, perm := range s.perms {
		if perm.elicit == nil && (oldest.IsZero() || perm.at.Before(oldest)) {
			oldest = perm.at
		}
	}
	s.rec.PermAskedAt = nil
	if !oldest.IsZero() {
		s.rec.PermAskedAt = &oldest
	}
}

func (s *session) untoldPermission() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, perm := range s.perms {
		if perm.elicit == nil && !perm.told {
			return true
		}
	}
	return false
}

func (s *session) tellPermissions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for id, perm := range s.perms {
		if perm.elicit == nil && !perm.told {
			perm.told = true
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *session) onlyQuestions() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.parentCanAnswerLocked(false)
}

func (s *session) parentCanAnswer(hold time.Duration) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.parentCanAnswerLocked(s.rec.PermAskedAt != nil && time.Since(*s.rec.PermAskedAt) < hold)
}

func (s *session) parentCanAnswerLocked(permissions bool) bool {
	if len(s.perms) == 0 {
		return false
	}
	for id, perm := range s.perms {
		if perm.elicit == nil {
			if !permissions || perm.userOnly {
				return false
			}
			continue
		}
		i, ok := s.index[key(entryElicitation, id)]
		if !ok || s.entries[i].Elicitation == nil || s.entries[i].Elicitation.Mode != acp.ElicitationForm {
			return false
		}
	}
	return true
}

func (s *session) permissionSummary() *pendingSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, en := range s.entries {
		if summary := s.summaryLocked(en); summary != nil {
			return summary
		}
	}
	return nil
}

func (s *session) requestSummary(kind, id string) *pendingSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.index[key(kind, id)]
	if !ok {
		return nil
	}
	return s.summaryLocked(s.entries[i])
}

func (s *session) summaryLocked(en *entry) *pendingSummary {
	perm := s.perms[en.ID]
	if perm == nil {
		return nil
	}
	switch {
	case en.Kind == entryElicitation && en.Elicitation != nil:
		return &pendingSummary{Kind: pendingQuestion, Text: clipRunes(firstLine(en.Elicitation.Message), summaryRunes), At: perm.at}
	case en.Kind == entryPermission:
		kind, text := callSummary(en)
		return &pendingSummary{Kind: entryPermission, Text: clipRunes(firstLine(text), summaryRunes), Tool: kind, At: perm.at}
	}
	return nil
}

func (s *session) pendingIDs() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]bool, len(s.perms))
	for id := range s.perms {
		out[id] = true
	}
	return out
}

func (s *session) cancelRequest(request string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, perm := range s.perms {
		if perm.request == request {
			delete(s.perms, id)
			s.permAskedLocked()
			perm.reply <- acp.PermissionOutcome{Outcome: acp.OutcomeCancelled}
			return true
		}
	}
	return false
}

func (s *session) cancelPermissionsLocked() {
	for id := range s.perms {
		s.cancelPermissionLocked(id)
	}
}

func (s *session) cancelPermissionLocked(id string) {
	perm := s.perms[id]
	delete(s.perms, id)
	perm.reply <- acp.PermissionOutcome{Outcome: acp.OutcomeCancelled}
}

func (s *session) processPermsLocked() []string {
	var ids []string
	for id, perm := range s.perms {
		if perm.request != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
