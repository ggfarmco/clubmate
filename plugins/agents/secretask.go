package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/secretsapi"
)

const (
	secretsPlugin = "secrets"

	secretOnce    = "allow_once"
	secretSession = "allow_always"
	secretDeny    = "reject_once"

	secretOnceLabel    = "Allow once"
	secretSessionLabel = "Allow for this session"
	secretDenyLabel    = "Deny"
	secretSessionName  = "Allow %s during this session"
	secretConfirmTitle = "Allow %s for this session?"
	secretConfirmText  = "“%s” and the sessions below it use it without asking, until “%s” closes."

	secretAnsweredFormat = "[Clubmate secrets] The user answered the request for %s: %s. Run it again if you still need it."
	secretDeniedFormat   = "[Clubmate secrets] The user answered the request for %s: denied. Go on without it."

	deviceMac   = "mac"
	devicePhone = "phone"
)

var (
	errSecretsOnly = errors.New("only the secrets plugin may run this command")
	errSecretOwner = errAskOwner
	errSecretArgs  = errors.New("session, request, title and text are required")

	secretAnswers = map[string]string{secretOnce: secretsapi.AnswerOnce, secretSession: secretsapi.AnswerSession, secretDeny: secretsapi.AnswerDeny}
	secretGrants  = map[string]string{secretsapi.AnswerOnce: "allowed once", secretsapi.AnswerSession: "allowed for this session"}
	secretLabels  = map[string]string{secretOnce: secretOnceLabel, secretSession: secretSessionLabel, secretDeny: secretDenyLabel}
)

type secretAsksCore interface {
	session(id string) *session
	submit(s *session, args *promptArgs) error
}

type secretAsks struct {
	core   secretAsksCore
	graphs *graphs.Engine
	host   *pluginsdk.Host
}

type secretAsk struct {
	request string
	name    string
	waiting bool
	answer  string
	device  string
	across  bool
}

type secretCall struct {
	ToolCallID string            `json:"toolCallId"`
	Title      string            `json:"title"`
	Kind       string            `json:"kind"`
	RawInput   map[string]string `json:"rawInput"`
}

func secretsCaller(cmd pluginsdk.CommandRun) error {
	if cmd.Via != secretsPlugin || cmd.Agent || cmd.Caller != "" {
		return errSecretsOnly
	}
	return nil
}

func (sk *secretAsks) secretAskCommand(_ context.Context, cmd pluginsdk.CommandRun, args secretsapi.AskArgs) (any, error) {
	if err := secretsCaller(cmd); err != nil {
		return nil, err
	}
	if args.Session == "" || args.Request == "" || args.Title == "" || args.Text == "" {
		return nil, errSecretArgs
	}
	s := sk.core.session(args.Session)
	if s == nil {
		return nil, fmt.Errorf("%w: %s", errNoSession, args.Session)
	}
	if sk.lineageOf(s.snapshot()).Job != "" {
		return secretsapi.AskReply{Unattended: true}, nil
	}
	return sk.askSecret(s, args)
}

func (sk *secretAsks) secretWithdrawCommand(_ context.Context, cmd pluginsdk.CommandRun, args secretsapi.AskArgs) (any, error) {
	if err := secretsCaller(cmd); err != nil {
		return nil, err
	}
	if s := sk.core.session(args.Session); s != nil && s.snapshot().Workspace == cmd.WorkspaceID {
		s.cancelRequest(args.Request)
	}
	return nil, nil
}

func (sk *secretAsks) lineageCommand(_ context.Context, cmd pluginsdk.CommandRun, args sessionArgs) (any, error) {
	if err := secretsCaller(cmd); err != nil {
		return nil, err
	}
	s := sk.core.session(args.Session)
	if s == nil {
		return nil, fmt.Errorf("%w: %s", errNoSession, args.Session)
	}
	return sk.lineageOf(s.snapshot()), nil
}

func (sk *secretAsks) lineageOf(rec record) secretsapi.Lineage {
	out := secretsapi.Lineage{Workspace: rec.Workspace, Titles: map[string]string{}}
	chain := sk.above(rec, false)
	for _, r := range chain {
		out.Chain = append(out.Chain, r.ID)
		out.Titles[r.ID] = r.Title
	}
	for _, r := range append(chain, sk.above(rec, true)...) {
		out.Job = cmp.Or(out.Job, sk.jobOf(r))
	}
	return out
}

func (sk *secretAsks) above(rec record, starters bool) []record {
	var out []record
	seen := map[string]bool{rec.ID: true}
	for queue := []record{rec}; len(queue) > 0; {
		rec, queue = queue[0], queue[1:]
		out = append(out, rec)
		ids := []string{rec.HandoffFrom, rec.ParentSession}
		if rec.ParentSession == "" && rec.GateFor != nil {
			ids = append(ids, rec.GateFor.Lander)
		}
		if starters {
			ids = append(ids, rec.StartedBy)
		}
		for _, id := range ids {
			if up := sk.core.session(id); up != nil && !seen[id] {
				seen[id] = true
				queue = append(queue, up.snapshot())
			}
		}
	}
	return out
}

func (sk *secretAsks) jobOf(rec record) string {
	switch {
	case rec.CronJob != "":
		return secretsapi.JobCron + rec.CronJob
	case rec.Trigger != "":
		return secretsapi.JobTrigger + rec.Trigger
	case rec.Run != nil:
		return secretsapi.JobGraph + sk.graphOf(rec.Workspace, rec.Run.ID)
	case rec.Night != "":
		return secretsapi.JobNight
	}
	return ""
}

func (sk *secretAsks) graphOf(workspace, run string) string {
	if sk.graphs == nil {
		return ""
	}
	runs := sk.graphs.Runs(workspace)
	i := slices.IndexFunc(runs, func(r graphs.RunSnapshot) bool { return r.ID == run })
	if i < 0 {
		return ""
	}
	return runs[i].Graph
}

func (sk *secretAsks) askSecret(s *session, args secretsapi.AskArgs) (secretsapi.AskReply, error) {
	s.mu.Lock()
	s.loadLocked()
	if s.rec.closed() {
		s.mu.Unlock()
		return secretsapi.AskReply{}, errClosed
	}
	if ask := s.secretAskLocked(args.Request); ask != nil {
		ask.waiting = args.Waiting
		reply := secretsapi.AskReply{Opened: ask.answer == "", Answer: ask.answer}
		s.mu.Unlock()
		return reply, nil
	}
	if answer := s.secretAnswerLocked(args.Request); answer != "" {
		s.mu.Unlock()
		return secretsapi.AskReply{Answer: answer}, nil
	}
	ask := &secretAsk{request: args.Request, name: args.Title, waiting: args.Waiting}
	perm := userAskPermission(ask, time.Now().UTC())
	perm.request = args.Request
	id := s.openPermissionLocked(perm, secretParams(args))
	waiting := s.turnLocked()
	s.mu.Unlock()
	s.permissionOpened(id, waiting)
	go sk.finishSecret(s, id, perm)
	return secretsapi.AskReply{Opened: true}, nil
}

func (sk *secretAsks) finishSecret(s *session, id string, perm *pendingPermission) {
	out := <-perm.reply
	s.mu.Lock()
	ask := *perm.secret
	s.mu.Unlock()
	answer := secretsapi.Answer{Session: s.snapshot().ID, Request: ask.request, Answer: cmp.Or(ask.answer, secretsapi.AnswerGone), Device: ask.device}
	if ask.answer != "" && !ask.waiting {
		if err := sk.core.submit(s, nil); err != nil && !errors.Is(err, errClosed) {
			logError("prompt after a secret answer", err)
		}
	}
	s.closePermission(id, out)
	s.mu.Lock()
	delete(s.secrets, ask.request)
	s.mu.Unlock()
	if sk.host == nil {
		return
	}
	ctx, cancel := context.WithTimeout(sk.host.Own("publish the answer to a secret question"), callTimeout)
	defer cancel()
	_, err := sk.host.Publish(ctx, secretsapi.TopicAnswer, answer)
	logError("publish "+secretsapi.TopicAnswer, err)
}

func userAskPermission(ask *secretAsk, at time.Time) *pendingPermission {
	return &pendingPermission{at: at, reply: make(chan harness.PermissionOutcome, 1), userOnly: true, secret: ask}
}

func (s *session) secretAskLocked(request string) *secretAsk {
	for _, perm := range s.perms {
		if perm.secret != nil && perm.request == request {
			return perm.secret
		}
	}
	return s.secrets[request]
}

func (s *session) secretAnswerLocked(request string) string {
	for _, en := range slices.Backward(s.entries) {
		if en.Kind != entryPermission || en.Secret != request {
			continue
		}
		switch {
		case en.Outcome == nil:
			return ""
		case en.Outcome.Outcome == harness.OutcomeSelected:
			return secretAnswers[en.Outcome.OptionID]
		}
		return secretsapi.AnswerGone
	}
	return ""
}

func (s *session) answerSecretLocked(perm *pendingPermission, option, device string) {
	ask := perm.secret
	if ask.across {
		return
	}
	ask.answer, ask.device = secretAnswers[option], device
	if s.secrets == nil {
		s.secrets = map[string]*secretAsk{}
	}
	s.secrets[ask.request] = ask
	if ask.waiting {
		return
	}
	text := fmt.Sprintf(secretAnsweredFormat, ask.name, secretGrants[ask.answer])
	if ask.answer == secretsapi.AnswerDeny {
		text = fmt.Sprintf(secretDeniedFormat, ask.name)
	}
	s.enqueueLocked(promptArgs{Text: text})
}

func (s *session) secretCardsLocked() []*entry {
	var out []*entry
	for id, perm := range s.perms {
		if i, ok := s.index[key(entryPermission, id)]; ok && perm.secret != nil {
			en := s.entries[i]
			out = append(out, &entry{Kind: en.Kind, ID: en.ID, Secret: en.Secret, ToolCall: en.ToolCall, Options: en.Options})
		}
	}
	slices.SortFunc(out, func(x, y *entry) int { return cmp.Compare(x.ID, y.ID) })
	return out
}

func secretParams(args secretsapi.AskArgs) json.RawMessage {
	always := ""
	if !args.Once {
		always = fmt.Sprintf(secretSessionName, args.Title)
	}
	return userAskParams(secretCall{ToolCallID: "secret-" + args.Request, Title: args.Title, Kind: "other", RawInput: map[string]string{"command": args.Text}}, always)
}

func userAskParams(call secretCall, always string) json.RawMessage {
	options := []harness.PermissionOption{{OptionID: secretOnce, Name: secretOnceLabel, Kind: secretOnce}}
	if always != "" {
		options = append(options, harness.PermissionOption{OptionID: secretSession, Name: always, Kind: secretSession})
	}
	return optionParams(call, options)
}

func optionParams(call secretCall, options []harness.PermissionOption) json.RawMessage {
	raw, err := json.Marshal(call)
	if err != nil {
		return nil
	}
	options = append(options, harness.PermissionOption{OptionID: secretDeny, Name: secretDenyLabel, Kind: secretDeny})
	params, err := json.Marshal(harness.PermissionRequest{ToolCall: raw, Options: options})
	if err != nil {
		return nil
	}
	return params
}

func secretOptions(rec record, en *entry, name string) []sdui.PermissionOption {
	title := cmp.Or(rec.Title, "New session")
	return userAskOptions(en, secretLabels, fmt.Sprintf(secretConfirmTitle, name), fmt.Sprintf(secretConfirmText, title, title))
}

func userAskOptions(en *entry, labels map[string]string, confirmTitle, confirmText string) []sdui.PermissionOption {
	out := make([]sdui.PermissionOption, 0, len(en.Options))
	for i, o := range en.Options {
		option := sdui.PermissionOption{ID: o.OptionID, Label: labels[o.OptionID], Kind: o.Kind, Shortcut: "opt+" + strconv.Itoa(i+1)}
		if o.OptionID == secretSession {
			option.ConfirmTitle, option.ConfirmText = confirmTitle, confirmText
		}
		out = append(out, option)
	}
	return out
}

func deviceOf(phone bool) string {
	if phone {
		return devicePhone
	}
	return deviceMac
}
