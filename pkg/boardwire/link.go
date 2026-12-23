package boardwire

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
)

const (
	appScheme   = "clubmate"
	appHost     = "board"
	joinPath    = "/join"
	hostPath    = "/host"
	testModeEnv = "CLUBMATE_TEST_MODE"
	codeBytes   = 16
	longestHost = 253
)

var (
	ErrLink = errors.New("this is not a team link")

	codeForm = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	hostForm = regexp.MustCompile(`^[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*$`)
)

type Invite struct {
	Server string
	Code   string
	Host   bool
}

func NewCode() string {
	b := make([]byte, codeBytes)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func ParseInvite(s string) (Invite, error) {
	s = strings.TrimSpace(s)
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !codeForm.MatchString(u.Fragment) {
		return Invite{}, ErrLink
	}
	out := Invite{Code: u.Fragment, Host: u.Path == hostPath}
	switch {
	case u.Scheme == appScheme:
		if u.Host != appHost {
			return Invite{}, ErrLink
		}
		out.Host = u.Query().Get("host") == "1"
		if u, err = url.Parse(u.Query().Get("server")); err != nil {
			return Invite{}, ErrLink
		}
	case u.Path != joinPath && u.Path != hostPath:
		return Invite{}, ErrLink
	}
	if out.Server, err = ServerURL(u.Scheme + "://" + u.Host); err != nil || u.User != nil {
		return Invite{}, ErrLink
	}
	return out, nil
}

func ServerURL(s string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(s), "/"))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the address of a team server is https://<name>")
	}
	if !plainHost(u.Hostname()) {
		return "", errors.New("the name of a team server has only the letters a-z, digits, dots and hyphens (a name in another alphabet is written as xn--…)")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || os.Getenv(testModeEnv) != "1" || !loopback(u.Hostname())) {
		return "", errors.New("a team server needs https")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func (i Invite) Web() string {
	path := joinPath
	if i.Host {
		path = hostPath
	}
	return i.Server + path + "#" + i.Code
}

func (i Invite) App() string {
	q := url.Values{"server": {i.Server}}
	if i.Host {
		q.Set("host", "1")
	}
	return appScheme + "://" + appHost + "?" + q.Encode() + "#" + i.Code
}

func plainHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Zone() == ""
	}
	return len(host) <= longestHost && hostForm.MatchString(host)
}

func loopback(host string) bool {
	addr, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && addr.IsLoopback()
}
