package calendar

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"code.dny.dev/ssrf"
)

func TestCheckAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"https://calendar.google.com/calendar/ical/x/basic.ics": "calendar.google.com",
		" webcal://Outlook.Office365.com/owa/calendar/x.ics\n":  "outlook.office365.com",
		"https://example.com:443/a.ics#part":                    "example.com",
		"http://example.com/a.ics":                              "",
		"https://example.com:8443/a.ics":                        "",
		"https://sam:pass@example.com/a.ics":                    "",
		"file:///etc/passwd":                                    "",
		"https:///a.ics":                                        "",
		"calendar.ics":                                          "",
		"":                                                      "",
		"https://example.com/" + strings.Repeat("a", 2000):      "",
	} {
		address, site, err := CheckAddress(raw)
		if site != want || (err == nil) != (want != "") || want != "" && !strings.HasPrefix(address, "https://") {
			t.Errorf("%q: got %q, %q, %v", raw, address, site, err)
		}
	}
}

// Whatever a name leads to, the check is on the address being connected to.
func TestOnlyReachesPublicAddresses(t *testing.T) {
	transport := publicOnly()
	for host, want := range map[string]error{
		"localhost":               ssrf.ErrProhibitedIP,
		"127.0.0.1":               ssrf.ErrProhibitedIP,
		"127.1.2.3":               ssrf.ErrProhibitedIP,
		"0.0.0.0":                 ssrf.ErrProhibitedIP,
		"10.1.2.3":                ssrf.ErrProhibitedIP,
		"172.16.0.1":              ssrf.ErrProhibitedIP,
		"192.168.1.1":             ssrf.ErrProhibitedIP,
		"100.64.0.1":              ssrf.ErrProhibitedIP,
		"169.254.169.254":         ssrf.ErrProhibitedIP, // cloud metadata
		"168.63.129.16":           ssrf.ErrProhibitedIP, // Azure
		"100.100.100.200":         ssrf.ErrProhibitedIP, // Alibaba
		"224.0.0.1":               ssrf.ErrProhibitedIP,
		"[::1]":                   ssrf.ErrProhibitedIP,
		"[::ffff:127.0.0.1]":      ssrf.ErrProhibitedIP,
		"[::ffff:10.0.0.1]":       ssrf.ErrProhibitedIP,
		"[64:ff9b::a9fe:a9fe]":    ssrf.ErrProhibitedIP,
		"[fe80::1]":               ssrf.ErrProhibitedIP,
		"[fd00:ec2::254]":         ssrf.ErrProhibitedIP,
		"[2002:7f00:1::]":         ssrf.ErrProhibitedIP,
		"192.0.2.1:8080":          ssrf.ErrProhibitedPort,
		"calendar.example:22":     nil, // there is no such name
		"169.254.169.254:80":      ssrf.ErrProhibitedPort,
		"metadata.google.invalid": nil,
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+host+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = transport.RoundTrip(req)
		if err == nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", host, err, want)
		}
	}
	if transport.(*http.Transport).Proxy != nil {
		t.Error("a proxy would connect without the check")
	}
}

// site answers requests without a network.
type site func(w http.ResponseWriter, r *http.Request)

func (s site) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	s(w, r)
	return w.Result(), nil
}

func london(t *testing.T) *time.Location {
	t.Helper()
	z, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func march(t *testing.T) Window {
	z := london(t)
	return Window{From: time.Date(2026, 3, 2, 0, 0, 0, 0, z), To: time.Date(2026, 4, 6, 0, 0, 0, 0, z), Zone: z, Me: []string{"sam@example.com"}}
}

const small = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:a\r\nDTSTART:20260318T090000Z\r\nDTEND:20260318T093000Z\r\nSUMMARY:Stand-up\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestReading(t *testing.T) {
	const secret = "https://one.example/private-abc123/basic.ics"
	redirect := func(to string) site {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Host == "one.example" {
				http.Redirect(w, r, to, http.StatusFound)
				return
			}
			if s := fmt.Sprint(r.Header); strings.Contains(s, "abc123") || r.Header.Get("Referer") != "" {
				t.Errorf("the next site was told the address: %s", s)
			}
			_, _ = io.WriteString(w, small)
		}
	}
	for name, c := range map[string]struct {
		site site
		want error
	}{
		"a calendar":               {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, small) }, nil},
		"one with a mark in front": {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "\ufeff"+small) }, nil},
		"a redirect":               {redirect("https://two.example/x.ics"), nil},
		"a redirect to http":       {redirect("http://two.example/x.ics"), unreachable},
		"a redirect to a port":     {redirect("https://two.example:8443/x.ics"), unreachable},
		"a redirect with a name":   {redirect("https://sam:x@two.example/x.ics"), unreachable},
		"a redirect elsewhere":     {redirect("file:///etc/passwd"), unreachable},
		"redirects without end":    {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, r.URL.Path+"x", 302) }, failed},
		"a page":                   {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<!doctype html>") }, notOne},
		"nothing":                  {func(http.ResponseWriter, *http.Request) {}, notOne},
		"a missing page":           {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }, gone},
		"a refusal":                {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }, gone},
		"a fault":                  {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, failed},
	} {
		got, err := NewReader(c.site).Read(t.Context(), secret, march(t))
		if err != c.want || err == nil && len(got) != 1 {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, c.want)
		}
	}

	hops := 0
	three := site(func(w http.ResponseWriter, r *http.Request) {
		if hops++; hops <= redirects {
			http.Redirect(w, r, r.URL.Path+"x", 302)
			return
		}
		_, _ = io.WriteString(w, small)
	})
	if _, err := NewReader(three).Read(t.Context(), secret, march(t)); err != nil {
		t.Errorf("three redirects: %v", err)
	}
	broken := roundTripper(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("dial tcp 10.0.0.1:443 for " + r.URL.String())
	})
	if _, err := NewReader(broken).Read(t.Context(), secret, march(t)); err != unreachable {
		t.Errorf("a fault that names the address: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewReader(three).Read(ctx, secret, march(t)); !errors.Is(err, context.Canceled) {
		t.Errorf("after they left: %v", err)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Through a real connection, as unpacking is up to the transport.
func TestTooBigOnceUnpacked(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		defer z.Close()
		_, _ = io.WriteString(z, "BEGIN:VCALENDAR\n")
		line := []byte("X-PADDING:" + strings.Repeat("a", 1<<20) + "\n")
		for range 30 {
			if _, err := z.Write(line); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	real := server.Client().Transport
	toServer := roundTripper(func(r *http.Request) (*http.Response, error) {
		r.URL.Host = server.Listener.Addr().String()
		return real.RoundTrip(r)
	})
	if _, err := NewReader(toServer).Read(t.Context(), "https://big.example/a.ics", march(t)); err != tooBig {
		t.Errorf("got %v, want %v", err, tooBig)
	}
}
