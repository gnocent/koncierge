// Package netsafe holds the rules of the outgoing HTTP clients that no single client owns.
package netsafe

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// maxHops is the number of redirections followed in a row.
const maxHops = 5

// SameOrigin is the CheckRedirect of a client: a redirection is followed only to the same host and port
// as the first request, with the same scheme, or from http to https on the same host and port (or the
// default ports, 80 and 443). Each hop is also checked against the one before it: never from https to
// http, even when the chain goes back to the origin. At most maxHops times. Otherwise it gives
// http.ErrUseLastResponse: the caller sees the 3xx and treats it as a failure.
func SameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if len(via) > maxHops {
		return http.ErrUseLastResponse
	}
	first, prev, to := via[0].URL, via[len(via)-1].URL, req.URL
	if !step(first, to) || !step(prev, to) {
		return http.ErrUseLastResponse
	}
	return nil
}

// step tells whether a redirection from one URL to another stays in the origin: the same scheme, host and
// port, or http to https on the same host with the same port or the default ones.
func step(from, to *url.URL) bool {
	if !strings.EqualFold(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == to.Scheme {
		return port(from) == port(to)
	}
	if from.Scheme == "http" && to.Scheme == "https" {
		fp, tp := port(from), port(to)
		return fp == tp || (fp == "80" && tp == "443")
	}
	return false
}

// port is the port of a URL, the default one of its scheme when it has none.
func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// ErrForbidden is the refusal of a dial to an address that no outgoing request of Koncierge may reach.
var ErrForbidden = errors.New("address not allowed: link-local or cloud metadata")

var (
	linkLocal4 = netip.MustParsePrefix("169.254.0.0/16")
	linkLocal6 = netip.MustParsePrefix("fe80::/10")
	metadata6  = netip.MustParseAddr("fd00:ec2::254")
)

// Forbidden tells whether ip is link-local (169.254.0.0/16, fe80::/10) or the IPv6 address of the AWS metadata
// service. An IPv4 address written in IPv6 (::ffff:a.b.c.d) is taken as the IPv4 one. RFC 1918 and loopback are allowed.
func Forbidden(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	return linkLocal4.Contains(ip) || linkLocal6.Contains(ip) || ip == metadata6
}

// Control is the Control of a net.Dialer: it receives the resolved address, so the resolution of a name is covered too.
func Control(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	if Forbidden(ip) {
		return ErrForbidden
	}
	return nil
}

// Transport returns a clone of http.DefaultTransport whose dials go through Control. The proxy of the environment is kept.
func Transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: Control}).DialContext
	return t
}

// CheckURL refuses a URL whose host is a forbidden IP literal: behind a proxy, Control sees only the proxy.
func CheckURL(u *url.URL) error {
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && Forbidden(ip) {
		return ErrForbidden
	}
	return nil
}
