package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	valueMark    = "{value}"
	authHeader   = "Authorization"
	bearerForm   = "Bearer " + valueMark
	upgradeName  = "Upgrade"
	maxTemplate  = 200
	forwardStart = "Proxy-"
)

var (
	headerPattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,100}$")
	methodPattern = regexp.MustCompile(`^[A-Z]{1,20}$`)
	encodedByte   = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)
	encodedSlash  = regexp.MustCompile(`(?i)%(2f|5c)`)

	hopHeaders      = []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", upgradeName}
	ownHeaders      = append([]string{"Host", "Content-Length", "Accept-Encoding", "Expect"}, hopHeaders...)
	overrideHeaders = []string{"X-Http-Method", "X-Http-Method-Override", "X-Method-Override", "X-Original-Url", "X-Rewrite-Url", "X-Original-Uri", "X-Forwarded-Host", "X-Forwarded-Path", "X-Forwarded-Prefix"}
	usualHeaders    = []string{"Accept", "Accept-Encoding", "Accept-Language", "Content-Length", "Content-Type", "Date", "Traceparent", "Tracestate", "User-Agent"}
	agentHeaders    = append([]string{authHeader, "Cookie", "Referer"}, overrideHeaders...)

	errBase       = errors.New("base: start it with https://, for example https://api.github.com")
	errBasePlain  = errors.New("base: leave out the user, the query and the fragment")
	errOneWay     = errors.New("header and query: use one of them")
	errHeaderName = errors.New("header: this is not a name that a request can carry")
	errOwnHeader  = errors.New("header: Clubmate sets this one itself, use another")
	errTemplate   = errors.New("template: put {value} where the key goes, for example X-Api-Key: {value}")
	errQueryName  = errors.New("query: use the name of one parameter, for example key")
	errMethod     = errors.New("methods: use names such as GET or POST")
	errPathStart  = errors.New("paths: start each path with /")
	errPathForm   = errors.New("this form of the path is refused: an encoded slash or backslash, a double encoding or a control character")
	errUpgrade    = errors.New("the proxy does not carry WebSocket or another upgrade")
	errAPIValue   = errors.New("an API token is one line with no control characters")
	errHTTPField  = errors.New("base, header, template, query, methods and paths are only for the kind http")
	errHTTPFields = errors.New("an API token has no programs, hosts, target or mask setting")
)

type HTTPRule struct {
	Base     string   `json:"base"`
	Header   string   `json:"header,omitempty"`
	Template string   `json:"template,omitempty"`
	Query    string   `json:"query,omitempty"`
	Methods  []string `json:"methods,omitempty"`
	Paths    []string `json:"paths,omitempty"`
}

func (r HTTPRule) clean() (HTTPRule, error) {
	var errs [4]error
	r.Base, errs[0] = cleanBase(r.Base)
	r.Header, r.Template, r.Query, errs[1] = cleanPlace(r.Header, r.Template, r.Query)
	r.Methods, errs[2] = cleanMethods(r.Methods)
	r.Paths, errs[3] = cleanPaths(r.Paths)
	return r, errors.Join(errs[:]...)
}

func cleanBase(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "", errBase
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errBasePlain
	}
	at, err := cleanPath(u.EscapedPath())
	if err != nil {
		return "", err
	}
	host := strings.TrimSuffix(strings.ToLower(u.Host), ":443")
	return (&url.URL{Scheme: u.Scheme, Host: host, Path: strings.TrimRight(at, "/")}).String(), nil
}

func cleanPlace(header, template, query string) (string, string, string, error) {
	header, template, query = http.CanonicalHeaderKey(strings.TrimSpace(header)), strings.TrimSpace(template), strings.TrimSpace(query)
	switch {
	case query != "" && header+template != "":
		return "", "", "", errOneWay
	case query != "" && (len(query) > maxNameShown || strings.ContainsFunc(query, unicode.IsControl)):
		return "", "", "", errQueryName
	case query != "":
		return "", "", query, nil
	case header == "" && template == "":
		return authHeader, bearerForm, "", nil
	case !headerPattern.MatchString(header):
		return "", "", "", errHeaderName
	case slices.Contains(ownHeaders, header) || strings.HasPrefix(header, forwardStart):
		return "", "", "", errOwnHeader
	case strings.Count(template, valueMark) != 1 || len(template) > maxTemplate || strings.ContainsFunc(template, unicode.IsControl):
		return "", "", "", errTemplate
	}
	return header, template, "", nil
}

func cleanMethods(in []string) ([]string, error) {
	var out []string
	for _, m := range cleanList(in) {
		m = strings.ToUpper(m)
		if !methodPattern.MatchString(m) || m == http.MethodConnect || m == http.MethodTrace {
			return nil, errMethod
		}
		out = append(out, m)
	}
	return out, nil
}

func cleanPaths(in []string) ([]string, error) {
	var out []string
	for _, raw := range cleanList(in) {
		if !strings.HasPrefix(raw, "/") {
			return nil, errPathStart
		}
		at, err := cleanPath(raw)
		if err != nil {
			return nil, fmt.Errorf("paths: %w", err)
		}
		if at = strings.TrimRight(at, "/"); at == "" {
			return nil, nil
		}
		out = append(out, at)
	}
	return out, nil
}

func cleanPath(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if encodedSlash.MatchString(raw) {
		return "", errPathForm
	}
	text, err := url.PathUnescape(raw)
	if err != nil || encodedByte.MatchString(text) || strings.Contains(text, `\`) || strings.ContainsFunc(text, unicode.IsControl) {
		return "", errPathForm
	}
	for part := range strings.SplitSeq(text, "/") {
		if name, _, params := strings.Cut(part, ";"); params && (name == "." || name == "..") {
			return "", errPathForm
		}
	}
	out := path.Clean("/" + text)
	if out != "/" && (strings.HasSuffix(text, "/") || strings.HasSuffix(text, "/.") || strings.HasSuffix(text, "/..")) {
		out += "/"
	}
	return out, nil
}

func (r HTTPRule) refuses(name, method, at string) error {
	if len(r.Methods) > 0 && !slices.Contains(r.Methods, method) || method == http.MethodConnect || method == http.MethodTrace {
		return fmt.Errorf("%s may not send %s", name, clipLine(method, maxNameShown))
	}
	if len(r.Paths) > 0 && !slices.ContainsFunc(r.Paths, func(p string) bool { return at == p || strings.HasPrefix(at, p+"/") }) {
		return fmt.Errorf("%s may go only to paths below %s", name, strings.Join(r.Paths, ", "))
	}
	return nil
}

func (r HTTPRule) host() string {
	u, err := url.Parse(r.Base)
	if err != nil {
		return ""
	}
	return u.Host
}

func (r HTTPRule) url(at, query string) (*url.URL, error) {
	u, err := url.Parse(r.Base)
	if err != nil {
		return nil, errBase
	}
	u.Path, u.RawPath, u.RawQuery = u.Path+at, "", query
	return u, nil
}

func (r HTTPRule) sign(req *http.Request, value string) {
	if r.Query == "" {
		req.Header[r.Header] = []string{strings.Replace(r.Template, valueMark, value, 1)}
		return
	}
	pairs := slices.DeleteFunc(strings.Split(req.URL.RawQuery, "&"), func(pair string) bool {
		name, _, _ := strings.Cut(pair, "=")
		text, err := url.QueryUnescape(name)
		return pair == "" || err != nil || strings.EqualFold(text, r.Query)
	})
	req.URL.RawQuery = strings.Join(append(pairs, url.QueryEscape(r.Query)+"="+url.QueryEscape(value)), "&")
}

func requestHeader(in http.Header) http.Header {
	out := dropHop(in)
	for name := range out {
		plain := http.CanonicalHeaderKey(strings.ReplaceAll(name, "_", "-"))
		if slices.Contains(agentHeaders, plain) || strings.HasPrefix(plain, forwardStart) {
			delete(out, name)
		}
	}
	out.Set("Accept-Encoding", "identity")
	return out
}

func dropHop(in http.Header) http.Header {
	out := in.Clone()
	for _, line := range in.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			out.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range hopHeaders {
		out.Del(name)
	}
	return out
}
