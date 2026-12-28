package outbound

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestPublic(t *testing.T) {
	for _, a := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700::1111", "::ffff:8.8.8.8", "172.15.0.1", "172.32.0.1"} {
		if !Public(netip.MustParseAddr(a)) {
			t.Errorf("%s was refused", a)
		}
	}
	for _, a := range []string{
		"127.0.0.1", "127.9.9.9", "::1", "0.0.0.0", "::", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254",
		"168.63.129.16", "100.64.0.1", "100.100.100.200", "198.18.0.1", "224.0.0.1", "255.255.255.255", "fe80::1", "fe80::1%eth0", "fc00::1",
		"fd00:ec2::254", "ff02::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:10.0.0.1", "64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe",
		"2002:7f00:1::", "2001:db8::1", "::127.0.0.1", "192.0.0.8", "2001::1",
	} {
		if Public(netip.MustParseAddr(a)) {
			t.Errorf("%s was allowed", a)
		}
	}
	if Public(netip.Addr{}) {
		t.Error("no address was allowed")
	}
}

// server counts what reaches it.
func server(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32, *x509.CertPool) {
	hits := new(atomic.Int32)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); h(w, r) }))
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return s, hits, roots
}

func ok(http.ResponseWriter, *http.Request) {}

func TestNothingPrivateIsReached(t *testing.T) {
	s, hits, _ := server(t, ok)
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	// A proxy would be asked to look up the name, so it must not be used.
	t.Setenv("HTTPS_PROXY", s.URL)
	t.Setenv("HTTP_PROXY", s.URL)
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]", "[::ffff:127.0.0.1]", "2130706433", "0x7f.1", "0"} {
		res, err := New().Get("https://" + host + ":" + port)
		if err == nil {
			res.Body.Close()
			t.Errorf("%s answered", host)
		}
	}
	if _, err := New().Get(s.URL); !errors.Is(err, ErrPrivate) {
		t.Errorf("got %v", err)
	}
	if hits.Load() != 0 {
		t.Errorf("%d requests arrived", hits.Load())
	}
}

// answers is a name server that gives a different address each time.
func answers(t *testing.T, each ...[]string) *net.Resolver {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	asked := 0
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) == 0 {
				continue
			}
			q := m.Questions[0]
			m.Response, m.RecursionAvailable, m.Additionals = true, true, nil
			if q.Type == dnsmessage.TypeA {
				for _, a := range each[min(asked, len(each)-1)] {
					m.Answers = append(m.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
						Body:   &dnsmessage.AResource{A: netip.MustParseAddr(a).As4()},
					})
				}
				asked++
			}
			out, _ := m.Pack()
			_, _ = conn.WriteTo(out, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", conn.LocalAddr().String())
	}}
}

// The address that is checked is the one that is connected to, whatever the
// name said before.
func TestNamesThatLeadSomewherePrivate(t *testing.T) {
	s, hits, roots := server(t, ok)
	_, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	// 127.0.0.2 stands for a public address here, and nothing answers on it.
	allowed := func(a netip.Addr) bool { return a.String() == "127.0.0.2" }
	for name, each := range map[string][][]string{
		"private":                    {{"127.0.0.1"}},
		"public at first":            {{"127.0.0.2"}, {"127.0.0.1"}},
		"both at once":               {{"127.0.0.2", "127.0.0.1"}},
		"both, with the private one": {{"127.0.0.1", "127.0.0.2"}},
	} {
		c := client(allowed, roots, answers(t, each...))
		c.Timeout = 3e9
		for range 2 {
			if res, err := c.Get("https://example.com:" + port); err == nil {
				res.Body.Close()
				t.Errorf("%s: it answered", name)
			}
		}
	}
	if hits.Load() != 0 {
		t.Errorf("%d requests arrived", hits.Load())
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	inside, hits, _ := server(t, ok)
	s, _, roots := server(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inside.URL, http.StatusTemporaryRedirect)
	})
	res, err := ForTests(roots).Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect || hits.Load() != 0 {
		t.Errorf("got %d, and %d requests went on", res.StatusCode, hits.Load())
	}
}
