package relayaddr

import (
	"cmp"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"

	"clubmate/internal/buildinfo"
)

const (
	URLEnv      = "CLUBMATE_RELAY_URL"
	TestModeEnv = "CLUBMATE_TEST_MODE"
)

var (
	ErrTestMode = errors.New("no relay in test mode")
	ErrNotHTTPS = errors.New("relay url must be https://<host>[:port]")
)

func Base() (string, error) {
	if os.Getenv(URLEnv) == "" && testMode() {
		return "", ErrTestMode
	}
	base, ok := HTTPS(Default())
	if !ok {
		return "", ErrNotHTTPS
	}
	return base, nil
}

func Default() string {
	return cmp.Or(os.Getenv(URLEnv), buildinfo.RelayURL)
}

func HTTPS(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !(u.Scheme == "https" || u.Scheme == "http" && loopbackInTests(u.Hostname())) || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return strings.TrimSuffix(u.String(), "/"), true
}

func NoRedirects(client *http.Client) *http.Client {
	strict := *client
	strict.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &strict
}

func loopbackInTests(host string) bool {
	ip, err := netip.ParseAddr(host)
	return testMode() && err == nil && ip.IsLoopback()
}

func testMode() bool {
	return os.Getenv(TestModeEnv) == "1"
}
