package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/agentsapi"
)

var (
	errUnknownRequest = errors.New("unknown permission request")
	errUnknownOption  = errors.New("unknown permission option")
	errLastingRight   = errors.New("an answer that counts from now on needs the right admin; allow or reject it once instead")
)

type pendingPermission struct {
	request  string
	at       time.Time
	reply    chan harness.PermissionOutcome
	elicit   chan harness.Answer
	userOnly bool
	told     bool
	secret   *secretAsk
}

func (s *session) requestPermission(ctx context.Context, proc *agentProc, request string, params json.RawMessage) harness.PermissionOutcome {
	perm := &pendingPermission{request: request, at: time.Now().UTC(), reply: make(chan harness.PermissionOutcome, 1)}
	s.mu.Lock()
	s.loadLocked()
	if proc != nil && s.stoppingLocked() {
		s.mu.Unlock()
		return harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
	}
	perm.userOnly = s.userOnly[request]
	delete(s.userOnly, request)
	id := s.openPermissionLocked(perm, params)
	waiting := s.turnLocked()
	s.mu.Unlock()
	s.permissionOpened(id, waiting)
	if proc != nil && proc.takeWithdrawn(request) {
		s.cancelRequest(request)
	}
	var out harness.PermissionOutcome
	select {
	case out = <-perm.reply:
	case <-ctx.Done():
		out = harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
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

// leftOpen is true for a request that ends only because the plugin stops. The stored session keeps its wait, so the start knows of it.
func leftOpen(halting func() bool, cancelled bool) bool {
	return cancelled && halting != nil && halting()
}

func (s *session) closePermission(id string, out harness.PermissionOutcome) {
	if leftOpen(s.halting, out.Outcome == harness.OutcomeCancelled) {
		return
	}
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

func (s *session) answer(ctx context.Context, id, option, device string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	perm, ok := s.perms[id]
	if !ok || perm.elicit != nil {
		return errUnknownRequest
	}
	en := s.entries[s.index[key(entryPermission, id)]]
	i := slices.IndexFunc(en.Options, func(o harness.PermissionOption) bool { return o.OptionID == option })
	if i < 0 {
		return errUnknownOption
	}
	if perm.secret == nil && lastingRight(en.Options[i].Kind) != "" && !pluginsdk.May(ctx, contract.RightAdmin) {
		return errLastingRight
	}
	if perm.secret != nil {
		if !ownerAnswers(pluginsdk.SubjectFrom(ctx)) {
			return errSecretOwner
		}
		s.answerSecretLocked(perm, option, device)
	}
	delete(s.perms, id)
	s.permAskedLocked()
	if answerEndsWait(s.busyLocked(), s.rec.Held != nil, s.ending != nil) {
		s.settleLocked()
	}
	perm.reply <- harness.PermissionOutcome{Outcome: harness.OutcomeSelected, OptionID: option}
	return nil
}

// lastingRight is the right that an answer needs which counts from now on: it changes what every later session may do.
func lastingRight(kind string) string {
	if kind == "allow_always" || kind == "reject_always" {
		return contract.RightAdmin
	}
	return ""
}

// optionsFor are the options that the caller may choose. Clubmate's own questions and secrets have their own rules, and
// an answered request keeps the option that was chosen.
func (en *entry) optionsFor(ctx context.Context) []harness.PermissionOption {
	options := slices.Clone(en.Options)
	if en.Outcome != nil || en.Secret != "" || en.Ask != "" || pluginsdk.May(ctx, contract.RightAdmin) {
		return options
	}
	return slices.DeleteFunc(options, func(o harness.PermissionOption) bool { return lastingRight(o.Kind) != "" })
}

func keepOptionsFor(ctx context.Context, entries []*entry) {
	for _, en := range entries {
		if en.Kind != entryPermission {
			continue
		}
		en.Options = en.optionsFor(ctx)
		if en.Card != nil && en.Outcome == nil {
			en.Card.Options = slices.DeleteFunc(en.Card.Options, func(o sdui.PermissionOption) bool { return o.Right != "" && !pluginsdk.May(ctx, o.Right) })
		}
	}
}

func (s *session) followRefusalLocked(reason string) {
	if s.refused != "" && !s.rec.follows(s.queue) && reason == harness.StopCancelled {
		s.enqueueLocked(promptArgs{Text: s.rec.discussNote(), Continues: true})
	}
}

func (s *session) stoppedLocked(reason string) bool {
	return s.cancelRequested || reason == harness.StopCancelled && s.refused == "" && !s.rec.quiet()
}

func callSummary(en *entry) (kind, text string) {
	var call toolFields
	_ = json.Unmarshal(en.ToolCall, &call)
	if command, ok := call.RawInput["command"].(string); ok && strings.TrimSpace(command) != "" {
		return call.Kind, command
	}
	// Inbox adds the verb to execute summaries. A raw command above is literal.
	if call.Kind == "execute" {
		return call.Kind, strings.TrimPrefix(call.Title, "Run ")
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
		if !ok || s.entries[i].Elicitation == nil || s.entries[i].Elicitation.Mode != harness.QuestionForm {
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
	if asks := s.rec.openAsks(); len(asks) > 0 {
		return asks[0].summary()
	}
	return nil
}

func (s *session) requestSummary(kind, id string) *pendingSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ask, ok := s.rec.openAsk(id); ok {
		return ask.summary()
	}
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
		first, more := en.Elicitation.firstQuestion()
		return &pendingSummary{Kind: pendingQuestion, Text: clipRunes(texts.FirstLine(en.Elicitation.Message), summaryRunes), At: perm.at, first: first, more: more}
	case en.Kind == entryPermission:
		kind, text := callSummary(en)
		return &pendingSummary{Kind: entryPermission, Text: clipRunes(shortPaths(texts.FirstLine(text), s.rec.Worktree), summaryRunes), Tool: kind, At: perm.at}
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
	for _, ask := range s.rec.openAsks() {
		out[ask.Entry] = true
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
			perm.reply <- harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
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
	perm.reply <- harness.PermissionOutcome{Outcome: harness.OutcomeCancelled}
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
