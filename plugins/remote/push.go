package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clubmate/internal/notify"
	"clubmate/pkg/apns"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	notifyTopic        = "notify.posted"
	agentsChangedTopic = "agents.changed"
	changeResolved     = "resolved"
	requestPermission  = "permission"
	agentSessionPrefix = "agt_"
	sessionsCommand    = cmdid.AgentsSessions
	activityCommand    = cmdid.AgentsActivity
	notifyPostCommand  = "notify.post"
	pluginSource       = "plugin:"
	pushLookback       = 5000
	pushMaxAge         = time.Hour
	relayAlertEvery    = time.Hour
	pushBudget         = 10 * time.Second
	freePushKind       = "info"
	alertSound         = "default"
	passiveLevel       = "passive"
	stuckKind          = "stuck"
	relayAlertTitle    = "Push relay unreachable"

	summaryAccessOff    = "companion access off"
	summaryNoRelay      = "no relay set"
	summaryStale        = "held: older than 1h"
	summaryMuted        = "held: session muted"
	summaryNeedsInput   = "held: session needs-input only"
	summaryHere         = "held: you are here"
	summaryNoToken      = "no device with a token"
	outcomeStreamOpen   = "skipped, stream open"
	outcomeUnreachable  = "relay unreachable"
	outcomeTokenDropped = ", token dropped"
	summarySeparator    = " · "

	featureOpensPages = "opensPages"

	policyNeedsInput = "needs-input"
	policyMuted      = "muted"
)

var (
	pushKinds = map[string]string{
		"needs-input": "Needs input",
		"permission":  "Permission needed",
		"question":    "Question",
		"done":        "Done",
		"stuck":       "Stuck",
	}
	needsInputKinds = []string{"needs-input", "permission", "question"}

	errNoPushMessage   = errors.New("remote.push needs notification or message")
	errAgentNames      = errors.New("an agent sends a push to another person only for a notification that a plugin posted to them")
	errBadNotification = errors.New("notification must be JSON text of a notify.posted payload with an id")
)

type pushArgs struct {
	Notification string `json:"notification"`
	Title        string `json:"title"`
	Message      string `json:"message"`
	Session      string `json:"session"`

	agent bool
}

type pushResult struct {
	Summary string       `json:"summary"`
	Devices []devicePush `json:"devices,omitempty"`
}

type devicePush struct {
	Device  string `json:"device"`
	Name    string `json:"name"`
	Outcome string `json:"outcome"`
	err     error
}

type relayAlert struct {
	mu   sync.Mutex
	last time.Time
}

type notifyPost struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

type pushLog struct {
	mu   sync.Mutex
	sent map[pushedKey]time.Time
}

type pushedKey struct {
	device       string
	notification string
}

type pushTokenRequest struct {
	Token       string `json:"token"`
	Environment string `json:"environment"`
}

type pushTokenResult struct {
	Push bool `json:"push"`
}

type notifyPayload struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Session   string `json:"session"`
	Collapse  string `json:"collapse"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	Words     string `json:"macMessage,omitempty"`
	Kind      string `json:"kind"`
	Quiet     bool   `json:"quiet"`
	Always    bool   `json:"always"`
	ViaAgent  bool   `json:"agent,omitempty"`
	Request   string `json:"request"`
	TS        string `json:"ts"`
	To        string `json:"to,omitempty"`
	Question  string `json:"question,omitempty"`

	Open *contract.NotificationOpen `json:"open,omitempty"`
}

func (n notifyPayload) owners() bool { return notify.For(n.To, contract.PersonOwner) }

func (n notifyPayload) collapseID() string {
	if n.Collapse != "" && n.Collapse == n.Session {
		return n.Collapse
	}
	return n.ID
}

type sessionArgs struct {
	Session string  `json:"session"`
	Since   *string `json:"since,omitempty"`
}

type sessionsPage struct {
	Sessions []agentsapi.Session `json:"sessions"`
}

type alertBody struct {
	APS       alertAPS `json:"aps"`
	ID        string   `json:"id"`
	Computer  string   `json:"computer"`
	Workspace string   `json:"workspace"`
	Session   string   `json:"session,omitempty"`
	Kind      string   `json:"kind"`
	Request   string   `json:"request,omitempty"`

	Open *contract.NotificationOpen `json:"open,omitempty"`
	// Place is the route that a press opens; a store build reads session and open.
	Place *contract.Place `json:"place,omitempty"`
}

type alertAPS struct {
	Alert        alert  `json:"alert"`
	Sound        string `json:"sound,omitempty"`
	Interruption string `json:"interruption-level,omitempty"`
	ThreadID     string `json:"thread-id"`
}

type alert struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Body     string `json:"body"`
}

type backgroundBody struct {
	APS      backgroundAPS `json:"aps"`
	Resolved resolvedPush  `json:"resolved"`
}

type backgroundAPS struct {
	ContentAvailable int `json:"content-available"`
}

type resolvedPush struct {
	Computer    string `json:"computer"`
	Session     string `json:"session"`
	Request     string `json:"request,omitempty"`
	RequestKind string `json:"requestKind"`
}

func (s *server) pushToken(ctx context.Context, d device, p pushTokenRequest) (pushTokenResult, error) {
	if p.Token == "" {
		p.Environment = ""
	} else if !apns.ValidDeviceToken(p.Token) || p.Environment != apns.EnvDevelopment && p.Environment != apns.EnvProduction {
		return pushTokenResult{}, &apiError{Code: codeInvalidParams, Message: "token must be hex, at most 200 characters; environment development or production"}
	}
	if err := s.devices.setPush(ctx, d, p.Token, p.Environment); err != nil {
		return pushTokenResult{}, err
	}
	s.relayDevicesChanged(ctx)
	return pushTokenResult{Push: s.relay.configured()}, nil
}

func (s *server) relayDevicesChanged(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, relaySyncTimeout)
	defer cancel()
	if err := s.syncRelayDevices(ctx); err != nil {
		logf("register devices with the push relay: %v", err)
	}
}

func (s *server) syncRelayDevices(ctx context.Context) error {
	if !s.relay.configured() || !s.admitted() {
		return nil
	}
	return s.relay.register(ctx, s.devices.pushTokens())
}

func (s *server) sendPush(ctx context.Context, d device, p relayPush) (apns.Reply, error) {
	if !s.admitted() {
		return apns.Reply{}, errAdmission
	}
	reply, err := s.relay.send(ctx, d.PushEnvironment, d.PushToken, p)
	if !errors.Is(err, errRelayUnbound) {
		return reply, err
	}
	s.relay.forgetRegistration()
	if err := s.syncRelayDevices(ctx); err != nil {
		return apns.Reply{}, err
	}
	return s.relay.send(ctx, d.PushEnvironment, d.PushToken, p)
}

func (s *server) push(ctx context.Context, ev pluginsdk.Event) {
	if ev.Topic != agentsChangedTopic || !s.relay.configured() {
		return
	}
	s.pushResolved(ctx, ev)
}

func (s *server) pushCommand(ctx context.Context, workspace string, enabled bool, a pushArgs) (pushResult, error) {
	var n notifyPayload
	switch {
	case a.Notification != "":
		if err := json.Unmarshal([]byte(a.Notification), &n); err != nil || n.ID == "" {
			return pushResult{}, errBadNotification
		}
		if a.agent && (!n.owners() || n.Question != "") {
			posted, err := s.postedTo(ctx, n)
			if err != nil {
				return pushResult{}, err
			}
			n = posted
		}
	case a.Message != "":
		n = notifyPayload{Title: a.Title, Message: a.Message, Session: a.Session, Kind: freePushKind}
	default:
		return pushResult{}, errNoPushMessage
	}
	if held := s.held(ctx, workspace, enabled, n); held != "" {
		return pushResult{Summary: held}, nil
	}
	switch {
	case !n.owners():
	case keeps(n) && s.present():
		s.quiet.hold(ctx, n, false)
		return pushResult{Summary: summaryHere}, nil
	case n.ID != "" && !slices.Contains(needsInputKinds, n.Kind) && s.presentNow(false):
		s.quiet.hold(ctx, n, false)
		return pushResult{Summary: summaryHere}, nil
	}
	here := s.quietHere(ctx, n)
	if here && keeps(n) {
		s.quiet.hold(ctx, n, true)
	}
	devices, err := s.sendAlert(ctx, workspace, n, here, false)
	if err != nil {
		return pushResult{}, err
	}
	return pushResult{Summary: summary(devices), Devices: devices}, nil
}

// postedTo gives the stored notification for another person. A trigger runs as an agent with the payload it was given,
// so the person and the words come from what a plugin posted and never from the caller.
func (s *server) postedTo(ctx context.Context, n notifyPayload) (notifyPayload, error) {
	head, err := s.backend.Head(ctx)
	if err != nil {
		return n, err
	}
	for after := max(0, head-pushLookback); after < head; {
		page, err := s.backend.Events(ctx, after)
		if err != nil {
			return n, err
		}
		if len(page) == 0 {
			break
		}
		for _, ev := range page {
			var posted notifyPayload
			if ev.Topic != notifyTopic || !strings.HasPrefix(ev.Source, pluginSource) || json.Unmarshal(ev.Payload, &posted) != nil {
				continue
			}
			if posted.ID == n.ID && posted.To == n.To && posted.Workspace == n.Workspace {
				return posted, nil
			}
		}
		after = page[len(page)-1].Seq
	}
	return n, errAgentNames
}

func (s *server) sendAlert(ctx context.Context, workspace string, n notifyPayload, here, anyStream bool) ([]devicePush, error) {
	comp := s.identity.get()
	id := n.ID
	if id == "" {
		id = rand.Text()
	}
	aps := alertAPS{
		Alert:    alert{Title: s.alertTitle(ctx, comp.Name, workspace), Subtitle: cmp.Or(n.Title, kindLabel(n.Kind)), Body: n.Message},
		Sound:    alertSound,
		ThreadID: comp.ID,
	}
	if n.Quiet || here {
		aps.Sound, aps.Interruption = "", passiveLevel
	}
	alertOf := func(words string) (json.RawMessage, error) {
		aps.Alert.Body = words
		return json.Marshal(alertBody{
			APS:       aps,
			ID:        comp.ID + "|" + id,
			Computer:  comp.ID,
			Workspace: workspace,
			Session:   n.Session,
			Kind:      n.Kind,
			Request:   n.Request,
			Open:      n.Open,
			Place:     placeOf(workspace, n),
		})
	}
	body, err := alertOf(n.Message)
	if err != nil {
		return nil, err
	}
	var opens json.RawMessage
	if n.Open != nil && n.Words != "" {
		if opens, err = alertOf(n.Words); err != nil {
			return nil, err
		}
	}
	sendCtx, cancel := context.WithTimeout(ctx, cmp.Or(s.pushBudget, pushBudget))
	devices := s.pushAll(sendCtx, relayPush{to: n.To, pushType: apns.TypeAlert, collapseID: truncate(n.collapseID(), apns.MaxCollapseID), notification: n.ID, payload: body, opens: opens, anyStream: anyStream})
	cancel()
	if i := slices.IndexFunc(devices, func(d devicePush) bool { return d.err != nil }); i >= 0 {
		s.alertRelayDown(ctx, workspace, devices[i].err)
	}
	if here {
		for i := range devices {
			if devices[i].Outcome == strconv.Itoa(http.StatusOK) {
				devices[i].Outcome += outcomeAtMac
			}
		}
	}
	return devices, nil
}

func (s *server) held(ctx context.Context, workspace string, enabled bool, n notifyPayload) string {
	switch {
	case !enabled:
		return summaryAccessOff
	case !s.relay.configured():
		return summaryNoRelay
	case s.stale(n.TS):
		return summaryStale
	}
	// How loud a session is, is the choice of the owner.
	if policy := s.policy(ctx, workspace, n); !n.Always && !allows(policy, n.Kind) {
		if policy == policyMuted {
			return summaryMuted
		}
		return summaryNeedsInput
	}
	if !slices.ContainsFunc(s.devices.list(), func(d device) bool { return d.PushToken != "" && d.gets(n.To) }) {
		return summaryNoToken
	}
	return ""
}

func (s *server) alertRelayDown(ctx context.Context, workspace string, cause error) {
	if !s.relayAlert.due(s.now()) {
		return
	}
	args, err := json.Marshal(notifyPost{Kind: stuckKind, Title: relayAlertTitle, Message: cause.Error()})
	if err == nil {
		_, err = s.backend.Run(ctx, notifyPostCommand, workspace, args)
	}
	if err != nil {
		logf("post relay alert: %v", err)
	}
}

func (r *relayAlert) due(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.last.IsZero() && now.Sub(r.last) < relayAlertEvery {
		return false
	}
	r.last = now
	return true
}

func (s *server) pushResolved(ctx context.Context, ev pluginsdk.Event) {
	var c agentsapi.Changed
	if err := json.Unmarshal(ev.Payload, &c); err != nil || c.Kind != changeResolved {
		return
	}
	if c.RequestKind == "" {
		c.RequestKind = requestPermission
	}
	body, err := json.Marshal(backgroundBody{
		APS:      backgroundAPS{ContentAvailable: 1},
		Resolved: resolvedPush{Computer: s.identity.get().ID, Session: c.Session, Request: c.Request, RequestKind: c.RequestKind},
	})
	if err != nil {
		return
	}
	s.pushAll(ctx, relayPush{to: c.To, pushType: apns.TypeBackground, payload: body})
}

func (s *server) pushAll(ctx context.Context, p relayPush) []devicePush {
	var out []devicePush
	if err := s.syncRelayDevices(ctx); err != nil {
		logf("register devices with the push relay: %v", err)
	}
	for _, d := range s.devices.list() {
		if d.PushToken == "" || !d.gets(p.to) {
			continue
		}
		// A line carries no word about an answered request, so the phone gets that push also while it is in front.
		if !p.anyStream && p.pushType != apns.TypeBackground && s.hub.hears(d.ID) {
			s.pushUnlessHeard(context.WithoutCancel(ctx), d, p, s.hub.now())
			out = append(out, devicePush{Device: d.ID, Name: d.Name, Outcome: outcomeStreamOpen})
			continue
		}
		out = append(out, s.pushTo(ctx, d, p))
	}
	return out
}

// pushUnlessHeard sends the push later when the line in front turns out to be cut: the phone says something every 5 s.
func (s *server) pushUnlessHeard(ctx context.Context, d device, p relayPush, at time.Time) {
	time.AfterFunc(cmp.Or(s.lineWait, lineQuiet), func() {
		now, paired := s.devices.byID(d.ID)
		if s.hub.heardSince(d.ID, at) || !paired || now.PushToken == "" || !now.gets(p.to) {
			return
		}
		ctx, cancel := context.WithTimeout(ctx, pushTimeout)
		defer cancel()
		s.pushTo(ctx, now, p)
	})
}

func (s *server) pushTo(ctx context.Context, d device, p relayPush) devicePush {
	r := devicePush{Device: d.ID, Name: d.Name}
	s.pushed.add(d.ID, p.notification)
	sent := p
	if p.opens != nil && d.opensPages() {
		sent.payload = p.opens
	}
	reply, err := s.sendPush(ctx, d, sent)
	if err != nil || reply.Status != http.StatusOK {
		s.pushed.forget(d.ID, p.notification)
	}
	switch {
	case err != nil:
		logEvent("push", "device", logID(d.ID), "status", "error")
	case reply.Status != http.StatusOK:
		logEvent("push", "device", logID(d.ID), "status", strconv.Itoa(reply.Status), "reason", reply.Reason)
	default:
		logEvent("push", "device", logID(d.ID), "status", strconv.Itoa(reply.Status))
	}
	switch {
	case err != nil:
		r.Outcome, r.err = outcomeUnreachable, err
	case reply.GoneToken():
		r.Outcome = replyWords(reply) + outcomeTokenDropped
		if err := s.devices.dropPush(ctx, d.PushToken); err != nil {
			logf("drop push token of %s: %v", d.ID, err)
		}
	default:
		r.Outcome = replyWords(reply)
	}
	return r
}

func (s *server) replayed(ctx context.Context, device string, ev pluginsdk.Event) pluginsdk.Event {
	if ev.Topic != notifyTopic {
		return ev
	}
	var n notifyPayload
	if err := json.Unmarshal(ev.Payload, &n); err != nil || n.ID == "" {
		return ev
	}
	var marks []string
	if s.pushed.has(device, n.ID) {
		marks = append(marks, "pushed")
	}
	if !n.Quiet && s.quiet.quieted(ctx, n.ID) {
		marks = append(marks, "quiet")
	}
	return markPayload(ev, marks...)
}

func (l *pushLog) add(device, notification string) {
	if notification == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.sent == nil {
		l.sent = map[pushedKey]time.Time{}
	}
	maps.DeleteFunc(l.sent, func(_ pushedKey, at time.Time) bool { return now.Sub(at) > pushMaxAge })
	l.sent[pushedKey{device, notification}] = now
}

func (l *pushLog) forget(device, notification string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sent, pushedKey{device, notification})
}

func (l *pushLog) has(device, notification string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.sent[pushedKey{device, notification}]
	return ok
}

func (s *server) policy(ctx context.Context, workspace string, n notifyPayload) string {
	if !n.owners() || !strings.HasPrefix(n.Session, agentSessionPrefix) {
		return ""
	}
	row, _, err := s.sessionRow(ctx, workspace, n.Session)
	if err != nil {
		return ""
	}
	return row.NotifyEffective
}

func (s *server) sessionRow(ctx context.Context, workspace, session string) (agentsapi.Session, bool, error) {
	q := sessionArgs{Session: session}
	if !strings.HasPrefix(session, agentSessionPrefix) {
		q.Since = new(string)
	}
	args, err := json.Marshal(q)
	if err != nil {
		return agentsapi.Session{}, false, err
	}
	out, err := s.backend.Run(ctx, sessionsCommand, workspace, args)
	if err != nil {
		return agentsapi.Session{}, false, err
	}
	var sessions []agentsapi.Session
	if q.Since != nil {
		var page sessionsPage
		err = json.Unmarshal(out, &page)
		sessions = page.Sessions
	} else {
		err = json.Unmarshal(out, &sessions)
	}
	if err != nil {
		return agentsapi.Session{}, false, err
	}
	i := slices.IndexFunc(sessions, func(r agentsapi.Session) bool { return r.ID == session })
	if i < 0 {
		return agentsapi.Session{}, false, nil
	}
	return sessions[i], true, nil
}

func (s *server) alertTitle(ctx context.Context, mac, workspace string) string {
	parts := []string{mac}
	if list, err := s.backend.Workspaces(ctx); err == nil {
		if i := slices.IndexFunc(list, func(w pluginsdk.Workspace) bool { return w.ID == workspace }); i >= 0 {
			parts = append(parts, list[i].Name)
		}
	}
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
}

func allows(policy, kind string) bool {
	switch policy {
	case policyMuted:
		return false
	case policyNeedsInput:
		return slices.Contains(needsInputKinds, kind)
	}
	return true
}

func (s *server) stale(ts string) bool {
	t, err := time.Parse(time.RFC3339, ts)
	return err == nil && s.now().Sub(t) > pushMaxAge
}

func summary(devices []devicePush) string {
	parts := make([]string, 0, len(devices))
	for _, d := range devices {
		parts = append(parts, d.Name+" "+d.Outcome)
	}
	return strings.Join(parts, summarySeparator)
}

func replyWords(r apns.Reply) string {
	return strings.TrimSpace(strconv.Itoa(r.Status) + " " + r.Reason)
}

func kindLabel(kind string) string {
	if label, ok := pushKinds[kind]; ok {
		return label
	}
	if kind == "" {
		return ""
	}
	return strings.ToUpper(kind[:1]) + kind[1:]
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
