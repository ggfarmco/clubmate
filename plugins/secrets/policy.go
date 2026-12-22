package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/secretsapi"
)

const (
	grantPrefix = "grant/"
	passPrefix  = "pass/"
	askPrefix   = "ask/"

	askWait    = 100 * time.Second
	agentsWait = 5 * time.Second

	topicSuccessor = "agents.successor"

	decisionAllowed = "allowed"
	decisionDenied  = "denied"
	decisionRefused = "refused"

	whyAlways       = "always allowed"
	whyOnce         = "allowed once"
	whySession      = "grant of this session"
	whyAbove        = "granted to “%s”"
	whyUserTerminal = "terminal of the user"
	whyUserTest     = "test run of the user"
	whyNoGrant      = "needs a standing grant for this job"
)

var (
	errAsked      = errors.New("asked the user in Clubmate; run it again after the answer")
	errAskGone    = errors.New("the question to the user was closed with no answer; run it again to ask again")
	errAskFailed  = errors.New("Clubmate could not ask the user, try again")
	errDenied     = errors.New("the user denied it")
	errUnattended = errors.New("nobody is there to ask: this job needs a standing grant, which the user gives in Settings › Secrets")
)

type pair struct {
	Session string `json:"session"`
	Secret  string `json:"secret"`
}

type grant struct {
	pair
	Workspace string    `json:"workspace"`
	Device    string    `json:"device,omitempty"`
	At        time.Time `json:"at"`
}

type pass struct {
	grant
	Request string `json:"request"`
	Use     string `json:"use"`
}

type ask struct {
	pair
	Workspace string    `json:"workspace"`
	Request   string    `json:"request"`
	Use       string    `json:"use"`
	Names     []string  `json:"names,omitempty"`
	Title     string    `json:"title,omitempty"`
	Text      string    `json:"text"`
	Once      bool      `json:"once,omitempty"`
	Denied    bool      `json:"denied,omitempty"`
	At        time.Time `json:"at"`
}

type openAsk struct {
	ask
	answer  string
	waiting map[chan struct{}]bool
	left    bool
}

type policyState struct {
	grants map[pair]grant
	passes map[string]pass
	asks   map[pair]*openAsk

	standing map[jobSecret]jobUse
	refused  map[jobSecret]jobUse
}

type use struct {
	names   []string
	group   string
	label   string
	line    string
	details string
	key     string
	title   string
	reason  string
	hooks   verdicts
	unshown error
}

func (u use) signs() bool { return u.title != "" }

func (u use) questions(missing []Secret) [][]Secret {
	if u.group != "" {
		return [][]Secret{missing}
	}
	return slices.Collect(slices.Chunk(missing, 1))
}

func (u use) text(names []string) string {
	text := u.line + "\n" + u.details
	switch {
	case u.signs():
		return text
	case u.group != "":
		text = u.label + ", " + count(len(u.names), "value") + " → " + text + "\nValues: " + strings.Join(names, ", ")
	default:
		text = names[0] + " → " + text
	}
	if why, asks := u.hooks.question(names); asks {
		text += "\nWhy it asks: " + why
	}
	return text
}

func (a ask) names() []string {
	if len(a.Names) > 0 {
		return a.Names
	}
	return []string{a.Secret}
}

func (u use) each(name string) bool { return u.signs() || u.hooks[name].asks }

type permit struct {
	Why    string
	Device string
}

type settled struct {
	permits map[string]permit
	passes  []pass
	missing []Secret
	denied  []pair
}

type successorEvent struct {
	Workspace string `json:"workspace"`
	Old       string `json:"old"`
	New       string `json:"new"`
}

func newPolicyState() policyState {
	return policyState{grants: map[pair]grant{}, passes: map[string]pass{}, asks: map[pair]*openAsk{}, standing: map[jobSecret]jobUse{}, refused: map[jobSecret]jobUse{}}
}

func (k pair) key() string { return k.Session + "/" + k.Secret }

func (s pass) key() string { return passPrefix + s.pair.key() + "/" + s.Request }

func (p *plugin) allow(ctx context.Context, c caller, lin secretsapi.Lineage, r Record, u use) (map[string]permit, error) {
	if err := u.hooks.refusal(u.names); err != nil {
		return nil, err
	}
	if c.user() {
		return p.allowUser(ctx, c, r, u)
	}
	timer := time.NewTimer(p.askWait)
	defer timer.Stop()
	wake := make(chan struct{}, 1)
	for late := false; ; {
		st, err := p.settle(c, lin, u)
		if err != nil {
			return nil, err
		}
		switch {
		case len(st.denied) > 0:
			err := p.useDenials(ctx, st.denied)
			p.takeBack(ctx, c.Session, u.key, u.names)
			return nil, errors.Join(err, errDenied)
		case len(st.missing) == 0:
			return st.permits, p.usePasses(ctx, st.passes)
		case lin.Job != "":
			p.refuseJob(ctx, lin, st.missing)
			if u.signs() {
				return nil, outsideRules(u.reason)
			}
			return nil, errUnattended
		case late:
			return nil, errAsked
		case u.unshown != nil:
			return nil, u.unshown
		}
		asks, err := p.askUser(ctx, c, u, st.missing, wake)
		if err != nil {
			p.leave(ctx, asks, wake, true)
			return nil, err
		}
		select {
		case <-wake:
		case <-timer.C:
			late = true
		case <-ctx.Done():
			late = true
		}
		switch p.leave(ctx, asks, wake, late) {
		case secretsapi.AnswerDeny:
			p.takeBack(ctx, c.Session, u.key, u.names)
			return nil, errDenied
		case secretsapi.AnswerGone:
			p.takeBack(ctx, c.Session, u.key, u.names)
			return nil, errAskGone
		}
		if ctx.Err() != nil {
			return nil, errAsked
		}
	}
}

func (p *plugin) allowUser(ctx context.Context, c caller, r Record, u use) (map[string]permit, error) {
	if err := p.approveInTerminal(ctx, c, r, u); err != nil {
		return nil, err
	}
	why := whyUserTerminal
	if c.Kind == secretsapi.CallerTest {
		why = whyUserTest
	}
	if _, asked := u.hooks.question(u.names); asked {
		why = whyOnce
	}
	out := map[string]permit{}
	for _, name := range u.names {
		out[name] = permit{Why: why}
	}
	return out, nil
}

func (p *plugin) wouldDecide(c caller, lin secretsapi.Lineage, s Secret) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, held := p.heldLocked(s, lin)
	switch {
	case held || c.user():
		return hookAllow
	case lin.Job != "":
		return hookDeny
	}
	return hookAsk
}

func (p *plugin) lineage(ctx context.Context, session string) (secretsapi.Lineage, error) {
	ctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	var lin secretsapi.Lineage
	if err := p.h.RunCommand(ctx, cmdid.AgentsLineage, "", map[string]string{"session": session}, &lin); err != nil {
		logError("read the lineage of a session", err)
		return lin, errCallerUnknown
	}
	if len(lin.Chain) == 0 {
		return lin, errCallerUnknown
	}
	return lin, nil
}

func (p *plugin) settle(c caller, lin secretsapi.Lineage, u use) (settled, error) {
	st := settled{permits: map[string]permit{}}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, name := range u.names {
		s, ok := p.secrets[name]
		if !ok {
			return settled{}, errNoSecret(name)
		}
		k := pair{Session: c.Session, Secret: name}
		if held, ok := p.heldLocked(s, lin); ok && !u.each(name) {
			st.permits[name] = held
			continue
		}
		if u.hooks[name].widens && s.HookMayAllow {
			st.permits[name] = permit{Why: whyHook}
			continue
		}
		if a := p.policy.asks[k]; a != nil && a.Denied {
			st.denied = append(st.denied, k)
			continue
		}
		if ps, ok := p.passLocked(k, u.key); ok {
			st.passes = append(st.passes, ps)
			st.permits[name] = permit{Why: whyOnce, Device: ps.Device}
			continue
		}
		st.missing = append(st.missing, s)
	}
	if k := (pair{Session: c.Session, Secret: u.group}); len(st.missing) > 0 && p.policy.asks[k] != nil && p.policy.asks[k].Denied {
		st.denied = append(st.denied, k)
	}
	if len(st.denied)+len(st.missing) == 0 {
		for _, ps := range st.passes {
			delete(p.policy.passes, ps.key())
		}
	}
	return st, nil
}

func (p *plugin) heldLocked(s Secret, lin secretsapi.Lineage) (permit, bool) {
	if s.Policy == policyAuto {
		return permit{Why: whyAlways}, true
	}
	if g, why, ok := p.grantLocked(s, lin); ok {
		return permit{Why: why, Device: g.Device}, true
	}
	if u, ok := p.policy.standing[jobSecret{Job: jobKey(lin.Job, lin.Workspace), Secret: s.Name}]; ok {
		return permit{Why: fmt.Sprintf(whyJob, u.name())}, true
	}
	return permit{}, false
}

func (p *plugin) grantLocked(s Secret, lin secretsapi.Lineage) (grant, string, bool) {
	if s.Policy != policySession {
		return grant{}, "", false
	}
	for i, id := range lin.Chain {
		g, ok := p.policy.grants[pair{Session: id, Secret: s.Name}]
		switch {
		case !ok:
			continue
		case i == 0:
			return g, whySession, true
		}
		return g, fmt.Sprintf(whyAbove, cmp.Or(lin.Titles[id], id)), true
	}
	return grant{}, "", false
}

func (p *plugin) passLocked(k pair, use string) (pass, bool) {
	for _, ps := range p.policy.passes {
		if ps.pair == k && ps.Use == use {
			return ps, true
		}
	}
	return pass{}, false
}

func (p *plugin) usePasses(ctx context.Context, passes []pass) error {
	for i, ps := range passes {
		if err := p.h.StorageDelete(ctx, ps.key()); err != nil {
			p.mu.Lock()
			for _, left := range passes[i:] {
				p.policy.passes[left.key()] = left
			}
			p.mu.Unlock()
			return fmt.Errorf("use the answer of the user: %w", err)
		}
	}
	return nil
}

func (p *plugin) useDenials(ctx context.Context, denied []pair) error {
	for _, k := range denied {
		if err := p.dropAsk(ctx, k, ""); err != nil {
			return err
		}
	}
	return nil
}

func (p *plugin) askUser(ctx context.Context, c caller, u use, secrets []Secret, wake chan struct{}) ([]*openAsk, error) {
	var asks []*openAsk
	for _, wanted := range u.questions(secrets) {
		a, err := p.joinAsk(ctx, c, u, wanted, wake)
		if err != nil {
			return asks, err
		}
		if a == nil {
			select {
			case wake <- struct{}{}:
			default:
			}
			return asks, nil
		}
		asks = append(asks, a)
		reply, err := p.sendAsk(ctx, a.ask, true)
		if err != nil {
			return asks, errAskFailed
		}
		if reply.Unattended {
			nobody := errUnattended
			if u.signs() {
				nobody = outsideRules(u.reason)
			}
			return asks, errors.Join(p.dropAsk(ctx, a.pair, a.Request), nobody)
		}
	}
	return asks, nil
}

func (p *plugin) joinAsk(ctx context.Context, c caller, u use, secrets []Secret, wake chan struct{}) (*openAsk, error) {
	names, once := make([]string, 0, len(secrets)), false
	for _, s := range secrets {
		names, once = append(names, s.Name), once || s.Policy == policyEach || u.each(s.Name)
	}
	q := ask{pair: pair{Session: c.Session, Secret: cmp.Or(u.group, names[0])}, Workspace: c.Workspace, Request: newID("ask_"), Use: u.key, Title: cmp.Or(u.title, u.label), Text: u.text(names), Once: once, At: p.now()}
	if u.group != "" {
		q.Names = names
	}
	k := q.pair
	defer p.lockName(askPrefix + k.key())()
	p.mu.Lock()
	a := p.policy.asks[k]
	decided := a != nil && a.Denied || a == nil && p.allowedLocked(c, u, secrets)
	if a != nil && !decided {
		a.waiting[wake] = true
	}
	p.mu.Unlock()
	switch {
	case decided:
		return nil, nil
	case a != nil:
		return a, nil
	}
	a = &openAsk{ask: q, waiting: map[chan struct{}]bool{wake: true}}
	if err := p.h.StorageSet(ctx, askPrefix+k.key(), a.ask); err != nil {
		return nil, fmt.Errorf("store the question to the user: %w", err)
	}
	p.mu.Lock()
	p.policy.asks[k] = a
	p.mu.Unlock()
	return a, nil
}

func (p *plugin) allowedLocked(c caller, u use, secrets []Secret) bool {
	return slices.ContainsFunc(secrets, func(s Secret) bool {
		k := pair{Session: c.Session, Secret: s.Name}
		_, passed := p.passLocked(k, u.key)
		_, granted := p.policy.grants[k]
		return passed || granted && s.Policy == policySession && !u.each(s.Name)
	})
}

func (p *plugin) leave(ctx context.Context, asks []*openAsk, wake chan struct{}, giveUp bool) string {
	answer := ""
	var alone []ask
	p.mu.Lock()
	for _, a := range asks {
		delete(a.waiting, wake)
		if a.answer == secretsapi.AnswerDeny || a.answer == secretsapi.AnswerGone && answer != secretsapi.AnswerDeny {
			answer = a.answer
		}
		if giveUp && a.answer == "" {
			a.left = true
			if len(a.waiting) == 0 {
				alone = append(alone, a.ask)
			}
		}
	}
	p.mu.Unlock()
	for _, a := range alone {
		_, err := p.sendAsk(context.WithoutCancel(ctx), a, false)
		logError("tell the agents plugin that no call waits", err)
	}
	return answer
}

func (p *plugin) takeBack(ctx context.Context, session, use string, joined []string) {
	ctx = context.WithoutCancel(ctx)
	var asks []ask
	var keys []string
	p.mu.Lock()
	for key, ps := range p.policy.passes {
		if ps.Session == session && ps.Use == use {
			delete(p.policy.passes, key)
			keys = append(keys, key)
		}
	}
	for k, a := range p.policy.asks {
		if k.Session != session || a.Denied || len(a.waiting) > 0 {
			continue
		}
		if a.Use == use || !a.left && slices.Contains(joined, k.Secret) {
			asks = append(asks, a.ask)
		}
	}
	p.mu.Unlock()
	for _, key := range keys {
		logError("drop "+key, p.h.StorageDelete(ctx, key))
	}
	p.closeCards(ctx, asks)
}

func (p *plugin) sendAsk(ctx context.Context, a ask, waiting bool) (secretsapi.AskReply, error) {
	ctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	var reply secretsapi.AskReply
	args := secretsapi.AskArgs{Session: a.Session, Request: a.Request, Title: cmp.Or(a.Title, a.Secret), Text: a.Text, Waiting: waiting, Once: a.Once}
	if err := p.h.RunCommand(ctx, cmdid.AgentsSecretAsk, a.Workspace, args, &reply); err != nil {
		logError("ask the user", err)
		return reply, err
	}
	if reply.Answer != "" {
		p.answered(ctx, secretsapi.Answer{Session: a.Session, Request: a.Request, Answer: reply.Answer})
	}
	return reply, nil
}

func (p *plugin) answered(ctx context.Context, ans secretsapi.Answer) {
	q, ok := p.keepAnswer(ctx, ans)
	if ok && ans.Answer == secretsapi.AnswerDeny {
		p.takeBack(ctx, q.Session, q.Use, nil)
	}
}

func (p *plugin) keepAnswer(ctx context.Context, ans secretsapi.Answer) (ask, bool) {
	p.mu.Lock()
	var k pair
	for key, a := range p.policy.asks {
		if a.Session == ans.Session && a.Request == ans.Request {
			k = key
		}
	}
	p.mu.Unlock()
	if k == (pair{}) {
		return ask{}, false
	}
	defer p.lockName(askPrefix + k.key())()
	p.mu.Lock()
	a := p.policy.asks[k]
	if a == nil || a.Request != ans.Request || a.Denied {
		p.mu.Unlock()
		return ask{}, false
	}
	q := a.ask
	p.mu.Unlock()
	if q.Once && ans.Answer == secretsapi.AnswerSession {
		ans.Answer = secretsapi.AnswerOnce
	}
	var passes []pass
	for _, name := range q.names() {
		g := grant{pair: pair{Session: k.Session, Secret: name}, Workspace: q.Workspace, Device: ans.Device, At: p.now()}
		passes = append(passes, pass{grant: g, Request: q.Request, Use: q.Use})
	}
	logError("store the answer of the user", p.storeAnswer(ctx, ans.Answer, q, passes))
	p.mu.Lock()
	for _, ps := range passes {
		switch ans.Answer {
		case secretsapi.AnswerSession:
			p.policy.grants[ps.pair] = ps.grant
		case secretsapi.AnswerOnce:
			p.policy.passes[ps.key()] = ps
		}
	}
	kept := ans.Answer == secretsapi.AnswerDeny && len(a.waiting) == 0
	if kept {
		a.Denied = true
	} else {
		a.answer = ans.Answer
		delete(p.policy.asks, k)
	}
	for wake := range a.waiting {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	p.mu.Unlock()
	if !kept {
		logError("drop an answered question", p.h.StorageDelete(ctx, askPrefix+k.key()))
	}
	return q, true
}

func (p *plugin) storeAnswer(ctx context.Context, answer string, q ask, passes []pass) error {
	if answer == secretsapi.AnswerDeny {
		q.Denied = true
		return p.h.StorageSet(ctx, askPrefix+q.key(), q)
	}
	var errs []error
	for _, ps := range passes {
		switch answer {
		case secretsapi.AnswerSession:
			errs = append(errs, p.h.StorageSet(ctx, grantPrefix+ps.pair.key(), ps.grant))
		case secretsapi.AnswerOnce:
			errs = append(errs, p.h.StorageSet(ctx, ps.key(), ps))
		}
	}
	return errors.Join(errs...)
}

func (p *plugin) dropAsk(ctx context.Context, k pair, request string) error {
	defer p.lockName(askPrefix + k.key())()
	p.mu.Lock()
	a := p.policy.asks[k]
	p.mu.Unlock()
	if a == nil || request != "" && a.Request != request {
		return nil
	}
	if err := p.h.StorageDelete(ctx, askPrefix+k.key()); err != nil {
		return fmt.Errorf("drop the question to the user: %w", err)
	}
	p.mu.Lock()
	delete(p.policy.asks, k)
	p.mu.Unlock()
	return nil
}

func (p *plugin) loadPolicy(ctx context.Context) error {
	if err := loadEach(ctx, p.h, grantPrefix, func(_ string, g grant) { p.policy.grants[g.pair] = g }); err != nil {
		return err
	}
	if err := loadEach(ctx, p.h, passPrefix, func(key string, ps pass) { p.policy.passes[key] = ps }); err != nil {
		return err
	}
	for _, prefix := range []string{standingPrefix, refusedPrefix} {
		if err := loadEach(ctx, p.h, prefix, func(_ string, u jobUse) { p.usesLocked(prefix)[u.jobSecret] = u }); err != nil {
			return err
		}
	}
	return loadEach(ctx, p.h, askPrefix, func(_ string, a ask) {
		p.policy.asks[a.pair] = &openAsk{ask: a, waiting: map[chan struct{}]bool{}, left: true}
	})
}

func loadEach[T any](ctx context.Context, h host, prefix string, add func(key string, v T)) error {
	keys, err := h.StorageList(ctx, prefix)
	if err != nil {
		return fmt.Errorf("list %s: %w", prefix, err)
	}
	for _, key := range keys {
		var v T
		found, err := h.StorageGet(ctx, key, &v)
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		if found {
			add(key, v)
		}
	}
	return nil
}

func (p *plugin) checkPolicy(ctx context.Context, open []ask) {
	p.mu.Lock()
	spaces := map[string]map[string]bool{}
	note := func(workspace, session string) {
		if spaces[workspace] == nil {
			spaces[workspace] = map[string]bool{}
		}
		spaces[workspace][session] = true
	}
	for k, g := range p.policy.grants {
		note(g.Workspace, k.Session)
	}
	for _, ps := range p.policy.passes {
		note(ps.Workspace, ps.Session)
	}
	for k, a := range p.policy.asks {
		note(a.Workspace, k.Session)
	}
	p.mu.Unlock()
	for workspace, sessions := range spaces {
		p.endSessions(ctx, workspace, slices.Sorted(maps.Keys(sessions)))
	}
	for _, a := range open {
		p.mu.Lock()
		now := p.policy.asks[a.pair]
		gone := now == nil || now.Request != a.Request || now.Denied || now.answer != ""
		waiting := !gone && len(now.waiting) > 0
		p.mu.Unlock()
		if gone {
			continue
		}
		reply, err := p.sendAsk(ctx, a, waiting)
		if err == nil && reply.Unattended {
			logError("drop a question", p.dropAsk(ctx, a.pair, a.Request))
		}
	}
}

func (p *plugin) openAsks() []ask {
	p.mu.Lock()
	defer p.mu.Unlock()
	var open []ask
	for _, a := range p.policy.asks {
		if !a.Denied {
			open = append(open, a.ask)
		}
	}
	return open
}

func (p *plugin) endSessions(ctx context.Context, workspace string, ids []string) {
	if !p.holdsPolicy(ids) {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, agentsWait)
	defer cancel()
	var list []agentsapi.Session
	if err := p.h.RunCommand(rctx, cmdid.AgentsSessions, workspace, struct{}{}, &list); err != nil {
		logError("check the grants of "+workspace, err)
		return
	}
	for _, id := range ids {
		i := slices.IndexFunc(list, func(s agentsapi.Session) bool { return s.ID == id })
		switch {
		case i >= 0 && list[i].HandoffTo != "":
			p.moveGrants(ctx, id, list[i].HandoffTo)
		case i < 0 || list[i].Closed():
			p.dropPolicy(ctx, func(k pair) bool { return k.Session == id })
		}
	}
}

func (p *plugin) holdsPolicy(ids []string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range p.policy.grants {
		if slices.Contains(ids, k.Session) {
			return true
		}
	}
	for _, ps := range p.policy.passes {
		if slices.Contains(ids, ps.Session) {
			return true
		}
	}
	for k := range p.policy.asks {
		if slices.Contains(ids, k.Session) {
			return true
		}
	}
	return false
}

func (p *plugin) moveGrants(ctx context.Context, from, to string) {
	p.mu.Lock()
	var moved []grant
	for k, g := range p.policy.grants {
		if k.Session == from {
			moved = append(moved, g)
		}
	}
	p.mu.Unlock()
	for _, g := range moved {
		g.Session = to
		if err := p.h.StorageSet(ctx, grantPrefix+g.key(), g); err != nil {
			logError("move a grant to the next session", err)
			return
		}
		p.mu.Lock()
		p.policy.grants[g.pair] = g
		p.mu.Unlock()
	}
	p.dropPolicy(ctx, func(k pair) bool { return k.Session == from })
}

func (p *plugin) dropPolicy(ctx context.Context, match func(pair) bool) {
	p.mu.Lock()
	var keys []string
	var asks []ask
	for k := range p.policy.grants {
		if match(k) {
			delete(p.policy.grants, k)
			keys = append(keys, grantPrefix+k.key())
		}
	}
	for key, ps := range p.policy.passes {
		if match(ps.pair) {
			delete(p.policy.passes, key)
			keys = append(keys, key)
		}
	}
	for k, a := range p.policy.asks {
		if match(k) || slices.ContainsFunc(a.Names, func(name string) bool { return match(pair{Session: k.Session, Secret: name}) }) {
			asks = append(asks, a.ask)
		}
	}
	p.mu.Unlock()
	for _, key := range keys {
		logError("drop "+key, p.h.StorageDelete(ctx, key))
	}
	p.closeCards(ctx, asks)
}

func (p *plugin) closeCards(ctx context.Context, asks []ask) {
	for _, a := range asks {
		_, open := p.keepAnswer(ctx, secretsapi.Answer{Session: a.Session, Request: a.Request, Answer: secretsapi.AnswerGone})
		logError("drop a question", p.dropAsk(ctx, a.pair, a.Request))
		if !open {
			continue
		}
		wctx, cancel := context.WithTimeout(ctx, agentsWait)
		logError("close the card of a question", p.h.RunCommand(wctx, cmdid.AgentsSecretAskWithdraw, a.Workspace, map[string]string{"session": a.Session, "request": a.Request}, nil))
		cancel()
	}
}

func errNoSecret(name string) error {
	return fmt.Errorf("there is no secret %s: see secrets_list", strings.ToValidUTF8(clipLine(name, maxNameShown), ""))
}

func newID(prefix string) string {
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	return prefix + hex.EncodeToString(raw)
}
