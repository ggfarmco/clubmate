package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-For", "127.0.0.1")
	addr, err := proxyConfig{}.source(r)
	require.ErrorIs(t, err, errAdmission)
	require.False(t, addr.IsValid())
}

func TestProxyPeerAndLocalEndpoint(t *testing.T) {
	p := proxyConfig{Listen: netip.MustParseAddrPort("127.0.0.1:8080"), Trusted: netip.MustParseAddr("127.0.0.1")}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:42"
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.TCPAddrFromAddrPort(p.Listen)))
	for _, values := range [][]string{nil, {"1.2.3.4, 5.6.7.8"}, {"::1", "::1"}, {"::1%lo"}, {"0.0.0.0"}, {"host"}} {
		r.Header["X-Forwarded-For"] = values
		_, err := p.source(r)
		require.Error(t, err)
	}
	r.Header.Set("X-Forwarded-For", "::ffff:192.0.2.1")
	ip, err := p.source(r)
	require.NoError(t, err)
	require.Equal(t, "192.0.2.1", ip.String())
	p.Listen = netip.MustParseAddrPort("127.0.0.1:8081")
	_, err = p.source(r)
	require.Error(t, err)
	p.Listen = netip.MustParseAddrPort("127.0.0.1:8080")
	r.RemoteAddr = "100.64.1.1:43"
	_, err = p.source(r)
	require.Error(t, err)
	ip, err = proxyConfig{}.source(r)
	require.NoError(t, err)
	require.Equal(t, "100.64.1.1", ip.String())
}

func TestListenerSelection(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:80", "[::]:80", "example.org:8080", "192.168.1.1:80", "100.64.0.1:80"} {
		_, err := newListeners(t.Context(), nil, addr, nil).wanted()
		require.Error(t, err)
	}
	l := newListeners(t.Context(), nil, "", func() ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("100.64.0.1")}, nil
	})
	l.port = 80
	hosts, err := l.wanted()
	require.NoError(t, err)
	require.Equal(t, []string{"100.64.0.1:80"}, hosts)
}

// deploy/proxy/test.sh starts each proxy in a networkless container.
func TestLoopbackHTTPS(t *testing.T) {
	if os.Getenv("CM_EDGE_TEST") == "" {
		t.Skip("run deploy/proxy/test.sh")
	}
	roots := x509.NewCertPool()
	pem, err := os.ReadFile("/tmp/ca.crt")
	require.NoError(t, err)
	require.True(t, roots.AppendCertsFromPEM(pem))
	base := "https://127.0.0.1:8443"
	for _, cfg := range []*tls.Config{{}, {RootCAs: roots, ServerName: "wrong.invalid"}, {RootCAs: roots, Time: func() time.Time { return time.Now().Add(72 * time.Hour) }}} {
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
		_, err := client.Get(base)
		var certErr *tls.CertificateVerificationError
		if cfg.ServerName != "" {
			require.Error(t, err)
		} else {
			require.ErrorAs(t, err, &certErr)
		}
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	defer client.CloseIdleConnections()
	p := proxyConfig{Listen: netip.MustParseAddrPort("127.0.0.1:8080"), Trusted: netip.MustParseAddr("127.0.0.1")}
	exerciseInterrupts(t, p, base, client)
	exercisePinRecovery(t, p, base, client)
	s, key := edgeFixture(t)
	l := newListeners(t.Context(), s.directHandler(p, proofReceiver()), p.Listen.String(), nil)
	require.True(t, l.start(8080), l.state().err)
	defer l.stop()
	exerciseSocket(t, base, client, key)
}
