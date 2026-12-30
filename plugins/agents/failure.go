package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
)

const (
	failureAccess    = "access_denied"
	failureAuth      = "auth_required"
	failureRequest   = "bad_request"
	failureContext   = "context_exhausted"
	failureInternal  = "internal_error"
	failureNetwork   = "network_error"
	failureOverload  = "overloaded"
	failureProvider  = "provider_error"
	failureQuota     = "quota_exhausted"
	failureRateLimit = "rate_limited"
	failureTransport = "transport_lost"
	failureShutdown  = "worker_shutdown"

	internalErrorPrefix = "Internal error: "
	codexUsageLimit     = `"usageLimitExceeded"`
	codexLimitTitle     = "The Codex account has reached its usage limit."
	newSessionHint      = "Start a new session or hand this one off to continue."

	recoverSignIn     = "signin"
	recoverRetry      = "retry"
	recoverContinue   = "continue"
	recoverReopen     = "reopen"
	recoverCancelWait = "cancelWait"
)

type (
	retryMode int

	turnFailure struct {
		kind       string
		title      string
		detail     string
		retry      retryMode
		newSession bool
		// typed: the agent named the kind itself, so the words of the text decide nothing.
		typed bool
	}

	textKind struct {
		text string
		kind string
	}

	failureAction struct {
		ID      string            `json:"id"`
		Label   string            `json:"label"`
		Icon    string            `json:"icon"`
		Command string            `json:"command,omitempty"`
		Args    map[string]string `json:"args,omitempty"`
		action  string
	}
)

const (
	retryInTurn retryMode = iota + 1
	retryBackoff
)

var (
	exitStatusRe = regexp.MustCompile(`exit status (-?\d+)`)
	acpErrorRe   = regexp.MustCompile(`^acp error -?\d+: `)
	stuckToolsRe = regexp.MustCompile(`without returning results for tool calls: (.+)$`)

	textKinds = []textKind{
		{text: "No response from API", kind: failureNetwork},
		{text: "Connection refused", kind: failureNetwork},
		{text: "ECONNREFUSED", kind: failureNetwork},
		{text: "Can't reach the API server", kind: failureNetwork},
		{text: "No internet route", kind: failureNetwork},
		{text: "Unable to connect to API (", kind: failureNetwork},
		{text: "Repeated 529 Overloaded errors", kind: failureOverload},
	}

	usageLimitPrefixes = []string{
		"You've hit your",
		"You've reached your",
		"You're out of usage credits",
		"Your org is out of usage · add funds to continue",
		"Your org is out of usage · contact your admin",
		"Your seat type doesn't include usage credits",
		"Your seat type doesn't include usage",
		"Your usage allocation has been disabled by your admin",
		"Your group's usage limit is set to $0",
		"Fable 5 requires usage credits",
		"You're out of extra usage",
		"Your seat type doesn't include extra usage",
	}

	errorKinds = map[string]string{
		"authentication_failed":  failureAuth,
		"oauth_org_not_allowed":  failureAuth,
		"billing_error":          failureQuota,
		"account_on_hold":        failureQuota,
		"verification_required":  failureAccess,
		"cloud_credential_error": failureAccess,
		"rate_limit":             failureRateLimit,
		"overloaded":             failureOverload,
		"invalid_request":        failureRequest,
		"model_not_found":        failureRequest,
		"max_output_tokens":      failureContext,
		"server_error":           failureProvider,
		"unknown":                failureProvider,
		"incomplete_tool_call":   failureInternal,
		"no_result":              failureInternal,
		"transport_lost":         failureTransport,
		"worker_shutdown":        failureShutdown,
	}

	failurePolicies = map[string]turnFailure{
		failureAccess:    {title: "Claude could not access the account or provider credentials."},
		failureAuth:      {title: "Sign in to continue using Claude."},
		failureRequest:   {title: "Claude could not process this request."},
		failureContext:   {title: "This Claude turn reached its configured limit.", newSession: true},
		failureInternal:  {title: "Claude Agent encountered an internal error.", retry: retryInTurn},
		failureNetwork:   {title: "Network error.", retry: retryBackoff},
		failureOverload:  {title: "Claude is temporarily overloaded.", retry: retryBackoff},
		failureProvider:  {title: "The model provider reported an error."},
		failureQuota:     {title: "The Claude account has no available quota."},
		failureRateLimit: {title: "Claude is temporarily rate limited.", retry: retryBackoff},
		failureTransport: {title: "The connection to Claude was lost.", newSession: true},
		failureShutdown:  {title: "The Claude worker is shutting down.", newSession: true},
	}
)

func classifyFailure(err error) (turnFailure, bool) {
	rpcErr, ok := errors.AsType[*harness.Error](err)
	if !ok || rpcErr.Code != harness.CodeInternal && rpcErr.Code != harness.CodeQuotaExceeded {
		return turnFailure{}, false
	}
	detail := texts.FirstLine(rpcErr.Message)
	text := strings.TrimPrefix(detail, internalErrorPrefix)
	var codex harness.CodexErrorData
	_ = json.Unmarshal(rpcErr.Data, &codex)
	info := string(codex.CodexErrorInfo)
	if info == codexUsageLimit {
		title := cmp.Or(texts.FirstLine(codex.Message), codexLimitTitle)
		return turnFailure{kind: failureQuota, title: title, detail: title, typed: true}, true
	}
	named := info != "" && info != "null"
	if rpcErr.Code == harness.CodeQuotaExceeded || !named && slices.ContainsFunc(usageLimitPrefixes, func(p string) bool { return strings.HasPrefix(text, p) }) {
		return turnFailure{kind: failureQuota, title: text, detail: detail}, true
	}
	if i := slices.IndexFunc(textKinds, func(k textKind) bool { return strings.Contains(rpcErr.Message, k.text) }); i >= 0 {
		return policyFailure(textKinds[i].kind, detail), true
	}
	var data harness.ErrorData
	if json.Unmarshal(rpcErr.Data, &data) == nil && data.ErrorKind != "" {
		return policyFailure(cmp.Or(errorKinds[data.ErrorKind], failureProvider), detail), true
	}
	return turnFailure{}, false
}

func (f turnFailure) label() string {
	return strings.TrimSuffix(f.title, ".")
}

func (f turnFailure) description() string {
	if f.newSession {
		return f.detail + " — " + newSessionHint
	}
	return f.detail
}

func failureStatus(err error) string {
	if f, ok := classifyFailure(err); ok {
		return f.title
	}
	return err.Error()
}

func policyFailure(kind, detail string) turnFailure {
	f := failurePolicies[kind]
	f.kind, f.detail = kind, detail
	return f
}

func failureWord(text string) string {
	if m := exitStatusRe.FindStringSubmatch(text); m != nil {
		return "exit " + m[1]
	}
	return ""
}

func failureOf(rec record) sessionFailure {
	if w := rec.LimitWait; w.pausing() {
		word := limitBadge(w)
		return sessionFailure{Word: word, Badge: statusLabels[statusError] + " · " + word, Line: fmt.Sprintf(limitLine, strings.Join(nonEmpty(agentLabel(rec.Agent), cmp.Or(w.Window, "usage")), " "), limitClock(w.At, time.Now()))}
	}
	word := failureWord(rec.Error)
	return sessionFailure{
		Word:  cmp.Or(word, statusLabels[statusError]),
		Badge: statusLabels[statusError] + " · " + cmp.Or(word, stoppedDetail),
		Line:  failureLine(agentLabel(rec.Agent), rec.Error),
	}
}

func failureLine(agent, text string) string {
	line := texts.FirstLine(text)
	if m := exitStatusRe.FindStringSubmatch(line); m != nil {
		return agent + " exited with status " + m[1] + "."
	}
	if acpErrorRe.MatchString(line) {
		return agent + " stopped: " + failureCause(line)
	}
	return cmp.Or(line, agent+" stopped with an error.")
}

func failureCause(text string) string {
	line := texts.FirstLine(text)
	if word := failureWord(line); word != "" {
		return word
	}
	if loc := acpErrorRe.FindStringIndex(line); loc != nil {
		return strings.TrimPrefix(line[loc[1]:], internalErrorPrefix)
	}
	return line
}

func failureActions(sid string, needsAuth, cannotResume, limited bool) []failureAction {
	switch {
	case limited && !needsAuth && !cannotResume:
		return []failureAction{
			{ID: recoverRetry, Label: "Continue now", Icon: "arrow.clockwise", Command: "agents.resume", Args: map[string]string{"session": sid}, action: actRetry},
			{ID: recoverCancelWait, Label: "Don't continue", Icon: "xmark", Command: limitCancelCmd, Args: map[string]string{"session": sid}, action: actLimitCancel},
		}
	case needsAuth:
		return []failureAction{{ID: recoverSignIn, Label: "Sign in", Icon: "person.badge.key", action: actSignIn}}
	case cannotResume:
		return []failureAction{continueAction(sid)}
	}
	return []failureAction{{ID: recoverRetry, Label: "Retry", Icon: "arrow.clockwise", Command: "agents.resume", Args: map[string]string{"session": sid}, action: actRetry}}
}

func labelSignIn(acts []failureAction, label string) []failureAction {
	for i := range acts {
		if acts[i].ID == recoverSignIn && label != "" {
			acts[i].Label = label
		}
	}
	return acts
}

func reopenAction(sid string, cannotResume, task bool) failureAction {
	switch {
	case cannotResume:
		return continueAction(sid)
	case task:
		return failureAction{ID: recoverReopen, Label: "Restore", Icon: "arrow.clockwise", Command: "agents.restore", Args: map[string]string{"session": sid}, action: actRestore}
	}
	return failureAction{ID: recoverReopen, Label: "Reopen", Icon: "arrow.clockwise", Command: "agents.resume", Args: map[string]string{"session": sid}, action: actRetry}
}

func continueAction(sid string) failureAction {
	return failureAction{ID: recoverContinue, Label: handoffTitle, Icon: handoffIcon, Command: "agents.handoff", Args: map[string]string{"session": sid}, action: actContinue}
}
