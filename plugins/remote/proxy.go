package main

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
)

const (
	proxyEnv = "CLUBMATE_REMOTE_PROXY"
	httpsEnv = "CLUBMATE_REMOTE_HTTPS"
)

var errProxy = errors.New(proxyEnv + " must be a loopback address with a port, and " + httpsEnv + " the https address of the proxy")

type proxyConfig struct {
	Listen  netip.AddrPort `json:"listen"`
	Trusted netip.Addr     `json:"trusted"`
}

func validSource(ip netip.Addr) bool {
	return ip.Zone() == "" && (ip.IsLoopback() || ip.IsGlobalUnicast())
}

func (p proxyConfig) source(r *http.Request) (netip.Addr, error) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || peer.Addr().Zone() != "" {
		return netip.Addr{}, errAdmission
	}
	ip := peer.Addr().Unmap()
	if p == (proxyConfig{}) {
		if ip.IsLoopback() || isTailnet(ip) {
			return ip, nil
		}
		return netip.Addr{}, errAdmission
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || local.AddrPort() != p.Listen || !p.Listen.Addr().IsLoopback() || !ip.IsLoopback() || ip != p.Trusted {
		return netip.Addr{}, errAdmission
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) != 1 {
		return netip.Addr{}, errAdmission
	}
	client, err := netip.ParseAddr(values[0])
	if err != nil || !validSource(client.Unmap()) {
		return netip.Addr{}, errAdmission
	}
	return client.Unmap(), nil
}

// publicEntry is the HTTPS entry through a proxy on this computer: where the proxy
// connects to, and the address that a link carries. With none set there is no entry.
func publicEntry(env func(string) string) (proxyConfig, string, error) {
	listen, public := env(proxyEnv), env(httpsEnv)
	if listen == "" && public == "" {
		return proxyConfig{}, "", nil
	}
	at, err := netip.ParseAddrPort(listen)
	u, uerr := url.Parse(public)
	if err != nil || uerr != nil || !at.Addr().IsLoopback() || at.Port() == 0 || u.Scheme != "https" || u.Host == "" || public != "https://"+u.Host {
		return proxyConfig{}, "", errProxy
	}
	return proxyConfig{Listen: at, Trusted: at.Addr()}, public, nil
}
