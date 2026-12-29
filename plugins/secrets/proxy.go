package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/internal/secretmask"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const (
	proxyPort   = "proxy-port"
	proxyRoute  = "/c/"
	portTries   = 10
	portPause   = 100 * time.Millisecond
	dialWait    = 10 * time.Second
	headWait    = 10 * time.Second
	idleWait    = 90 * time.Second
	proxyBuffer = 32 << 10
	maxKeptBody = 1 << 20

	hiddenQuery   = "query"
	hiddenHeaders = "headers"
	hiddenBody    = "body"
)

var (
	errRoute     = errors.New("use " + proxyRoute + "<caller token>/<NAME>/<path>")
	errEncoded   = errors.New("the service sent a compressed reply, which cannot be masked")
	errSwitched  = errors.New("the service changed the protocol")
	errCutReply  = errors.New("the reply did not end")
	errNoBody    = errors.New("the body of the request did not arrive")
	errNoRequest = errors.New("the request could not be built")

	hiddenWords = map[string]string{hiddenQuery: "a query", hiddenHeaders: "more headers", hiddenBody: "a body"}
)

type proxyServer struct {
	url string
}

type proxyUse struct {
	caller caller
	name   string
	method string
	path   string
	query  string
	body   bool
	head   bool
}

type refusal struct {
	Error string `json:"error"`
	From  string `json:"from"`
}

func newTransport() *http.Transport {
	return &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: dialWait}).DialContext,
		TLSHandshakeTimeout: dialWait,
		IdleConnTimeout:     idleWait,
		ForceAttemptHTTP2:   true,
		DisableCompression:  true,
	}
}

func (p *plugin) startProxy(ctx context.Context) error {
	var port int
	if _, err := p.h.StorageGet(ctx, proxyPort, &port); err != nil {
		return fmt.Errorf("read the port: %w", err)
	}
	ln, err := listenAgain(ctx, port)
	if err != nil {
		return err
	}
	now := ln.Addr().(*net.TCPAddr).Port
	if now != port {
		if err := p.h.StorageSet(ctx, proxyPort, now); err != nil {
			return errors.Join(fmt.Errorf("store the port: %w", err), ln.Close())
		}
	}
	p.proxy.url = "http://" + ln.Addr().String()
	srv := &http.Server{Handler: http.HandlerFunc(p.serveProxy), ReadHeaderTimeout: headWait, IdleTimeout: idleWait, ErrorLog: log.New(io.Discard, "", 0)}
	srv.BaseContext = func(net.Listener) context.Context { return pluginsdk.Own("answer the proxy of the secrets") }
	context.AfterFunc(p.bg, func() { _ = srv.Close() })
	go func() { _ = srv.Serve(ln) }()
	return nil
}

func listenAgain(ctx context.Context, port int) (net.Listener, error) {
	for range portTries {
		ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil || port == 0 {
			return ln, err
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			break
		}
		select {
		case <-time.After(portPause):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return net.Listen("tcp4", "127.0.0.1:0")
}

func proxyForm(name string) string {
	return "$" + contract.SecretsURLEnv + proxyRoute + "$" + contract.SecretsCallerEnv + "/" + name
}

func (p *plugin) serveProxy(w http.ResponseWriter, r *http.Request) {
	if to, signs, err := signerRoute(r.URL.EscapedPath()); signs {
		if err != nil {
			refuse(w, http.StatusNotFound, err)
			return
		}
		p.serveSigner(w, r, to)
		return
	}
	u, s, record, err := p.admit(r)
	if err != nil {
		refuse(w, http.StatusForbidden, err)
		return
	}
	value, err := p.valueOf(r.Context(), s)
	if err != nil {
		p.endProxy(r.Context(), record, "no value")
		refuse(w, http.StatusBadGateway, err)
		return
	}
	mask := secretmask.New([]secretmask.Value{{Name: s.Name, Secret: value}})
	res, err := p.send(r, u, *s.HTTP, string(value))
	if err != nil {
		p.endProxy(r.Context(), record, "no answer")
		refuse(w, http.StatusBadGateway, errors.New(clipLine(mask.String(s.HTTP.host()+" did not answer: "+err.Error()), maxLine)))
		return
	}
	defer res.Body.Close()
	result := "HTTP " + strconv.Itoa(res.StatusCode)
	if err := unmaskable(res); err != nil {
		p.endProxy(r.Context(), record, result+", not passed on")
		refuse(w, http.StatusBadGateway, err)
		return
	}
	err = reply(w, res, mask)
	p.endProxy(r.Context(), record, result)
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (p *plugin) admit(r *http.Request) (proxyUse, Secret, Record, error) {
	ctx := r.Context()
	parts := strings.SplitN(strings.TrimPrefix(r.URL.EscapedPath(), proxyRoute), "/", 3)
	if !strings.HasPrefix(r.URL.EscapedPath(), proxyRoute) || len(parts) < 2 {
		return proxyUse{}, Secret{}, Record{}, errRoute
	}
	c, err := p.resolve(ctx, parts[0])
	if err != nil {
		return proxyUse{}, Secret{}, Record{}, err
	}
	u := proxyUse{caller: c, name: parts[1], method: r.Method, query: r.URL.RawQuery, body: r.ContentLength != 0, head: len(ownWords(r.Header)) > 0}
	record := Record{Session: c.Session, Workspace: c.Workspace, Caller: c.Kind, Mode: modeProxy}
	found, err := p.known([]string{u.name})
	if err != nil {
		return u, Secret{}, record, err
	}
	s := found[0]
	if s.Kind != kindHTTP {
		return u, s, record, fmt.Errorf("%s is no API token: the proxy cannot send it, see secrets_list", s.Name)
	}
	record.Target = clipLine(r.Method+" "+s.HTTP.host(), maxLine)
	if len(parts) == 3 {
		u.path, err = cleanPath("/" + parts[2])
	}
	if r.Header.Get(upgradeName) != "" {
		err = errUpgrade
	}
	if err = errors.Join(err, p.refusesRequest(u, s)); err != nil {
		return u, s, record, errors.Join(p.auditAll(ctx, record, []string{s.Name}, decisionRefused, sentence(err)), err)
	}
	body, err := bodyKey(r)
	if err != nil {
		return u, s, record, err
	}
	record.Target, record.seen = p.requestLine(ctx, u, *s.HTTP)
	record, permits, err := p.permit(ctx, c, record, use{names: []string{s.Name}, line: record.Target, details: u.details(), key: p.useKey(modeProxy, []string{s.HTTP.Base, u.method, u.path, u.query, headerKey(r.Header), body})})
	if err != nil {
		return u, s, record, err
	}
	now, err := p.known([]string{u.name})
	if err != nil {
		return u, s, record, err
	}
	if now[0].HTTP == nil || s.HTTP.Base != now[0].HTTP.Base {
		return u, s, record, fmt.Errorf("%s changed, send the request again", s.Name)
	}
	if err := p.refusesRequest(u, now[0]); err != nil {
		return u, s, record, errors.Join(p.auditAll(ctx, record, []string{s.Name}, decisionRefused, sentence(err)), err)
	}
	ok := permits[s.Name]
	record.Secret, record.Decision, record.Why, record.Device = s.Name, decisionAllowed, ok.Why, ok.Device
	record, err = p.audit(ctx, record)
	return u, now[0], record, err
}

func bodyKey(r *http.Request) (string, error) {
	switch {
	case r.ContentLength == 0:
		return "", nil
	case r.ContentLength < 0, r.ContentLength > maxKeptBody:
		return newID("body_"), nil
	}
	raw := make([]byte, r.ContentLength)
	if _, err := io.ReadFull(r.Body, raw); err != nil {
		return "", errNoBody
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func headerKey(in http.Header) string {
	raw, _ := json.Marshal(requestHeader(in))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ownWords(in http.Header) http.Header {
	out := requestHeader(in)
	for _, name := range usualHeaders {
		out.Del(name)
	}
	return out
}

func (p *plugin) refusesRequest(u proxyUse, s Secret) error {
	if !s.inWorkspace(u.caller.Workspace) {
		return fmt.Errorf("%s does not work in this workspace", s.Name)
	}
	return s.HTTP.refuses(s.Name, u.method, u.path)
}

func (u proxyUse) hidden() []string {
	var parts []string
	for _, part := range []struct {
		there bool
		text  string
	}{{u.query != "", hiddenQuery}, {u.head, hiddenHeaders}, {u.body, hiddenBody}} {
		if part.there {
			parts = append(parts, part.text)
		}
	}
	return parts
}

func (u proxyUse) details() string {
	var parts []string
	for _, part := range u.hidden() {
		parts = append(parts, hiddenWords[part])
	}
	switch n := len(parts); n {
	case 0:
		return ""
	case 1:
		return "Not shown here: " + parts[0] + "."
	default:
		return "Not shown here: " + strings.Join(parts[:n-1], ", ") + " and " + parts[n-1] + "."
	}
}

func (p *plugin) requestLine(ctx context.Context, u proxyUse, rule HTTPRule) (string, hookSeen) {
	unseen := hookSeen{hidden: append([]string{hiddenTarget}, u.hidden()...)}
	target, err := rule.url(u.path, "")
	if err != nil {
		return u.method, unseen
	}
	m, whole := p.masker(ctx)
	if !whole {
		return clipLine(u.method+" "+target.Host, maxLine) + " (path hidden: the Keychain did not give the values to mask)", unseen
	}
	seen := hookSeen{target: cleanText(m.String(u.method + " " + target.Host + target.Path)), hidden: u.hidden()}
	return clipLine(seen.target, maxLine), seen
}

func (p *plugin) permit(ctx context.Context, c caller, record Record, u use) (Record, map[string]permit, error) {
	record, lin, err := p.who(ctx, c, record)
	if err != nil {
		return record, nil, err
	}
	if record.hooks, err = p.askHooks(ctx, c, lin, record, u.names, func(s Secret) string { return p.wouldDecide(c, lin, s) }); err != nil {
		return record, nil, err
	}
	permits, err := p.answer(ctx, c, lin, record, u)
	return record, permits, err
}

func (p *plugin) who(ctx context.Context, c caller, record Record) (Record, secretsapi.Lineage, error) {
	if c.user() {
		return record, secretsapi.Lineage{}, nil
	}
	if c.Session == "" {
		return record, secretsapi.Lineage{Workspace: c.Workspace, Job: secretsapi.JobTest}, nil
	}
	lin, err := p.lineage(ctx, c.Session)
	record.SessionTitle = lin.Titles[c.Session]
	return record, lin, err
}

func (p *plugin) answer(ctx context.Context, c caller, lin secretsapi.Lineage, record Record, u use) (map[string]permit, error) {
	u.hooks = record.hooks
	permits, err := p.allow(ctx, c, lin, record, u)
	switch {
	case errors.Is(err, errDenied):
		err = errors.Join(p.auditAll(ctx, record, u.names, decisionDenied, ""), err)
	case errors.Is(err, errHookDenied):
		err = errors.Join(p.auditAll(ctx, record, u.names, decisionRefused, whyHookRefuse), err)
	case errors.Is(err, errUnattended):
		err = errors.Join(p.auditAll(ctx, record, u.names, decisionRefused, whyNoGrant), err)
	case errors.Is(err, errOnlyRules):
		err = errors.Join(p.auditAll(ctx, record, u.names, decisionRefused, u.reason), err)
	case errors.Is(err, errTooLong):
		err = errors.Join(p.auditAll(ctx, record, u.names, decisionRefused, err.Error()), err)
	}
	return permits, err
}

func (p *plugin) send(r *http.Request, u proxyUse, rule HTTPRule, value string) (*http.Response, error) {
	target, err := rule.url(u.path, u.query)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(r.Context(), u.method, "/", nil)
	if err != nil {
		return nil, errNoRequest
	}
	req.URL, req.Host, req.Header = target, target.Host, requestHeader(r.Header)
	if u.body {
		req.Body, req.ContentLength = r.Body, r.ContentLength
	}
	rule.sign(req, value)
	return p.transport.RoundTrip(req)
}

func unmaskable(res *http.Response) error {
	if res.StatusCode == http.StatusSwitchingProtocols {
		return errSwitched
	}
	for _, line := range res.Header.Values("Content-Encoding") {
		for name := range strings.SplitSeq(line, ",") {
			if name = strings.TrimSpace(name); name != "" && !strings.EqualFold(name, "identity") {
				return errEncoded
			}
		}
	}
	return nil
}

func reply(w http.ResponseWriter, res *http.Response, mask *secretmask.Masker) error {
	head := w.Header()
	for name, values := range dropHop(res.Header) {
		if name == "Set-Cookie" || name == "Content-Length" {
			continue
		}
		for _, v := range values {
			head.Add(name, mask.String(v))
		}
	}
	w.WriteHeader(res.StatusCode)
	out := mask.Writer(flushed{w: w, rc: http.NewResponseController(w)})
	_, err := io.CopyBuffer(struct{ io.Writer }{out}, res.Body, make([]byte, proxyBuffer))
	if err = errors.Join(err, out.Close()); err != nil {
		return errCutReply
	}
	return nil
}

type flushed struct {
	w  io.Writer
	rc *http.ResponseController
}

func (f flushed) Write(b []byte) (int, error) {
	n, err := f.w.Write(b)
	if err != nil {
		return n, err
	}
	return n, f.rc.Flush()
}

func (p *plugin) endProxy(ctx context.Context, r Record, result string) {
	r.Result, r.DurationMS = result, p.now().Sub(r.At).Milliseconds()
	logError("record the end of a request", p.finish(context.WithoutCancel(ctx), r))
}

func refuse(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(refusal{Error: strings.ReplaceAll(err.Error(), "\n", "; "), From: "clubmate"})
}
