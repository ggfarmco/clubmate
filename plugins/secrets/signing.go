package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/internal/secretmask"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
	"clubmate/plugins/secrets/sign"
)

const (
	maxPayload     = 256 << 10
	maxSignDetails = 16 << 10
	maxSummary     = 100

	signTitle = "%s to sign"
	blindText = "Nobody can see what this hash signs. Allow it only if you made it yourself."
)

var (
	errOnlyRules   = errors.New("nobody can be asked here, so this key signs only inside its rules, which the user sets in Settings › Secrets")
	errRawHash     = errors.New("nobody can see what a raw hash signs, so it is refused. Send what it was made from in its own format")
	errTooLong     = errors.New("the content is too long for the card, and a user cannot allow what they do not see")
	errPayloadSize = fmt.Errorf("payload: at most %d KiB", maxPayload>>10)
)

type signArgs struct {
	Token   string          `json:"token"`
	Key     string          `json:"key"`
	Format  string          `json:"format"`
	Payload json.RawMessage `json:"payload"`
}

type signReply struct {
	Signature string `json:"signature"`
	PublicKey string `json:"publicKey"`
	Address   string `json:"address,omitempty"`
	TxHash    string `json:"txHash,omitempty"`
	Signed    string `json:"signed,omitempty"`
	AuditID   string `json:"auditId"`
}

func (p *plugin) signCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in signArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	if cmd.Via != "" && cmd.Via != pluginsdk.ViaCore {
		return nil, errPluginOnly
	}
	c := caller{Kind: secretsapi.CallerSession, ID: cmd.Caller, Session: cmd.Caller, Workspace: cmd.WorkspaceID}
	if in.Token != "" || cmd.Caller == "" {
		var err error
		if c, err = p.callerOf(ctx, cmd, in.Token); err != nil {
			return nil, err
		}
	}
	return p.signPayload(ctx, c, in.Key, in.Format, in.payload())
}

func (in signArgs) payload() json.RawMessage {
	raw := in.Payload
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	return raw
}

func (p *plugin) signPayload(ctx context.Context, c caller, name, format string, payload json.RawMessage) (signReply, error) {
	if len(payload) > maxPayload {
		return signReply{}, errPayloadSize
	}
	req, s, err := p.decodePayload(ctx, name, format, payload)
	if err != nil {
		return signReply{}, err
	}
	record := p.signRecord(ctx, c, s, req)
	switch {
	case !s.inWorkspace(c.Workspace):
		return signReply{}, p.refuseSign(ctx, record, fmt.Errorf("%s does not work in this workspace", s.Name))
	case format == sign.Digest && !s.Rules.allowsDigest():
		return signReply{}, p.refuseSign(ctx, record, errRawHash)
	}
	_, reason, err := p.insideRules(ctx, s, req, countLook)
	if err != nil {
		return signReply{}, p.refuseSign(ctx, record, err)
	}
	record, lin, err := p.who(ctx, c, record)
	if err != nil {
		return signReply{}, err
	}
	policy := hookAsk
	switch {
	case reason == "":
		policy = hookAllow
	case c.user() || lin.Job != "":
		policy = hookDeny
	}
	if record.hooks, err = p.askHooks(ctx, c, lin, record, []string{s.Name}, func(Secret) string { return policy }); err != nil {
		return signReply{}, err
	}
	if s, err = p.stillSigns(ctx, c, s, record); err != nil {
		return signReply{}, err
	}
	why, asks := record.hooks.question([]string{s.Name})
	if record.hooks.refusal([]string{s.Name}) == nil {
		var giveBack func()
		if giveBack, reason, err = p.insideRules(ctx, s, req, countRules); err != nil {
			return signReply{}, p.refuseSign(ctx, record, err)
		}
		if reason == "" && !asks {
			record.Why = whyRules
			return p.release(ctx, s, req, record, giveBack)
		}
		giveBack()
		if c.user() && reason != "" {
			return signReply{}, errors.Join(p.auditAll(ctx, record, []string{s.Name}, decisionRefused, reason), outsideRules(reason))
		}
		reason = cmp.Or(reason, why)
	}
	details, unshown := signDetails(req, reason)
	permits, err := p.answer(ctx, c, lin, record, use{
		names:   []string{s.Name},
		title:   fmt.Sprintf(signTitle, s.Name),
		line:    req.Title,
		details: details,
		reason:  reason,
		unshown: unshown,
		key:     p.useKey(modeSign, []string{s.Public, format, record.Sign.PayloadHash}),
	})
	if err != nil {
		return signReply{}, err
	}
	now, err := p.stillSigns(ctx, c, s, record)
	if err != nil {
		return signReply{}, err
	}
	record.Why, record.Device = permits[s.Name].Why, permits[s.Name].Device
	giveBack, _, err := p.reserve(ctx, now, req, countAsked)
	if err != nil {
		return signReply{}, p.refuseSign(ctx, record, err)
	}
	return p.release(ctx, now, req, record, giveBack)
}

func (p *plugin) stillSigns(ctx context.Context, c caller, s Secret, record Record) (Secret, error) {
	now, ok, err := p.secret(ctx, s.Name)
	switch {
	case err != nil:
		return now, err
	case !ok:
		return now, errNoSecret(s.Name)
	case now.Public != s.Public:
		return now, p.refuseSign(ctx, record, fmt.Errorf("%s changed, send it again", s.Name))
	case !now.inWorkspace(c.Workspace):
		return now, p.refuseSign(ctx, record, fmt.Errorf("%s does not work in this workspace", s.Name))
	}
	return now, nil
}

func (p *plugin) insideRules(ctx context.Context, s Secret, req sign.Request, mode countMode) (giveBack func(), reason string, err error) {
	inside, reason := s.Rules.Check(req)
	if inside {
		giveBack, reason, err = p.reserve(ctx, s, req, mode)
	}
	if giveBack == nil {
		giveBack = func() {}
	}
	return giveBack, reason, err
}

func outsideRules(reason string) error { return fmt.Errorf("%w. Here: %s", errOnlyRules, reason) }

func (p *plugin) decodePayload(ctx context.Context, name, format string, payload json.RawMessage) (sign.Request, Secret, error) {
	s, ok, err := p.secret(ctx, name)
	switch {
	case err != nil:
		return sign.Request{}, s, err
	case !ok:
		return sign.Request{}, s, errNoSecret(name)
	}
	key, err := p.signingKey(ctx, s)
	if err != nil {
		return sign.Request{}, s, err
	}
	req, err := sign.DecodeNamed(format, payload, key, s.Rules.names())
	return req, s, err
}

func (p *plugin) refuseSign(ctx context.Context, r Record, err error) error {
	return errors.Join(p.auditAll(ctx, r, []string{r.Secret}, decisionRefused, err.Error()), err)
}

func (p *plugin) release(ctx context.Context, s Secret, req sign.Request, r Record, giveBack func()) (reply signReply, err error) {
	defer func() {
		if err != nil {
			giveBack()
		}
	}()
	started := time.Now()
	key, err := p.signingKey(ctx, s)
	if err != nil {
		return signReply{}, err
	}
	signed, err := sign.Sign(req, key)
	if err != nil {
		return signReply{}, err
	}
	r.Decision, r.DurationMS = decisionAllowed, time.Since(started).Milliseconds()
	r.Sign.Signature, r.Sign.TxHash = signed.Signature, signed.TxHash
	if signed.Token {
		sum := sha256.Sum256([]byte(signed.Signature))
		r.Sign.Signature = "sha256 " + hex.EncodeToString(sum[:])
	}
	if r, err = p.audit(ctx, r); err != nil {
		return signReply{}, err
	}
	p.redraw()
	return signReply{Signature: signed.Signature, PublicKey: s.Public, Address: s.Address, TxHash: signed.TxHash, Signed: signed.Tx, AuditID: r.ID}, nil
}

func (p *plugin) signRecord(ctx context.Context, c caller, s Secret, req sign.Request) Record {
	hash := req.Digest
	if len(hash) != sha256.Size {
		sum := sha256.Sum256(hash)
		hash = sum[:]
	}
	r := Record{Session: c.Session, Workspace: c.Workspace, Caller: c.Kind, Secret: s.Name, Mode: modeSign}
	r.Sign = &SignRecord{Format: req.Format, PayloadHash: "0x" + hex.EncodeToString(hash)}
	m, whole := p.masker(ctx)
	if !whole {
		r.Target = "content hidden: the Keychain did not give the values to mask"
		return r
	}
	r.Target, r.Sign.Summary = clipLine(m.String(req.Title), maxLine), maskSummary(m, req.Summary)
	return r
}

func maskSummary(m *secretmask.Masker, lines []sign.Line) []sign.Line {
	var out []sign.Line
	for i, l := range lines {
		if i == maxSummary {
			return append(out, sign.Line{Label: "Left out", Value: fmt.Sprintf("%d more lines", len(lines)-i)})
		}
		out = append(out, sign.Line{Label: clipLine(m.String(l.Label), maxNameShown), Value: clipLine(m.String(l.Value), maxLine)})
	}
	return out
}

func summaryText(lines []sign.Line) string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.Label+": "+l.Value)
	}
	return strings.Join(out, "\n")
}

func signDetails(req sign.Request, why string) (string, error) {
	text := "Why it asks: " + why + "\n"
	for _, warning := range req.Unknown {
		if warning != why {
			text += "Warning: " + warning + "\n"
		}
	}
	text += summaryText(req.Summary)
	if req.Format == sign.Digest {
		text = blindText + "\n" + text
	}
	if len(text) > maxSignDetails {
		return "", errTooLong
	}
	return text, nil
}
