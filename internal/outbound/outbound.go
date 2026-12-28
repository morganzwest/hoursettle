// Package outbound makes HTTP requests to addresses that people type in,
// without letting them reach anything that is not on the public internet.
package outbound

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Patience is how long one request may take, from looking up the name to the
// answer.
const Patience = 10 * time.Second

// ErrPrivate means that an address is not on the public internet.
var ErrPrivate = errors.New("not a public address")

// New returns a client that connects only to public addresses. The check is
// made on the address it is about to connect to, after its name has been
// looked up, so a name cannot lead anywhere else.
func New() *http.Client { return client(Public, nil, nil) }

// client can be given other rules, for tests.
func client(allowed func(netip.Addr) bool, roots *x509.CertPool, resolver *net.Resolver) *http.Client {
	dialer := &net.Dialer{
		Timeout: Patience, Resolver: resolver,
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil || !allowed(to.Addr()) {
				return ErrPrivate
			}
			return nil
		},
	}
	return &http.Client{
		Timeout: Patience,
		Transport: &http.Transport{
			// Never through a proxy: the proxy would do the looking up.
			Proxy:                  nil,
			DialContext:            dialer.DialContext,
			TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    Patience,
			ResponseHeaderTimeout:  Patience,
			MaxResponseHeaderBytes: 64 << 10,
			ForceAttemptHTTP2:      true,
			DisableKeepAlives:      true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// ForTests is New, but for a test server on this machine with a certificate
// of its own.
func ForTests(roots *x509.CertPool) *http.Client {
	return client(func(a netip.Addr) bool { return a.Unmap().IsLoopback() }, roots, nil)
}

// Everything in the IANA special-purpose registries that is not for reaching
// somebody on the internet, and the addresses that clouds answer on.
var notPublic = parse(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"168.63.129.16/32", // Azure
	"2001::/23",        // Teredo and other protocols
	"2001:db8::/32", "2002::/16", "3fff::/20",
)

// Every public IPv6 address so far is in here. Those that wrap an IPv4
// address, or are local, are not.
var public6 = netip.MustParsePrefix("2000::/3")

func parse(list ...string) []netip.Prefix {
	out := []netip.Prefix{}
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// Public reports whether an address is on the public internet.
func Public(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsValid() || a.Is6() && !public6.Contains(a) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
