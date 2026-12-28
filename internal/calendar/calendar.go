// Package calendar reads somebody's meetings from the private iCal address of
// their calendar. The address comes from a user, and the server is what
// connects to it, so most of this is about not trusting it.
package calendar

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"code.dny.dev/ssrf"
)

const (
	patience  = 20 * time.Second // for all of it
	redirects = 3
	mostBytes = 25 << 20 // once unpacked
)

// Problem is what went wrong, in words for the calendar's owner. It never has
// the address in it, or anything about the server's own network.
type Problem string

func (p Problem) Error() string { return string(p) }

const (
	unreachable = Problem("Hoursettle could not reach that address.")
	gone        = Problem("There is no calendar at that address. It may have been reset. Copy it again from your calendar's settings.")
	failed      = Problem("The calendar's site answered with an error.")
	tooSlow     = Problem("The calendar's site took too long to answer.")
	tooBig      = Problem("That calendar is too big to read.")
	notOne      = Problem("That address leads to something that is not a calendar. Check that it is the iCal one, which usually ends in .ics.")
)

// CheckAddress returns the address to read, and the site it is on.
func CheckAddress(raw string) (address, site string, err error) {
	raw = strings.TrimSpace(raw)
	if scheme, rest, ok := strings.Cut(raw, "://"); ok && strings.EqualFold(scheme, "webcal") {
		raw = "https://" + rest // the same thing, by another name
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil || len(raw) > 2000 || u.Hostname() == "" || u.Scheme != "https":
		return "", "", Problem("Paste an address that begins with https:// or webcal://.")
	case u.User != nil || u.Port() != "" && u.Port() != "443":
		return "", "", Problem("Use an address without a name, password or port in it.")
	}
	u.Fragment = ""
	return u.String(), strings.ToLower(u.Hostname()), nil
}

// Reader fetches calendars.
type Reader struct{ client *http.Client }

// NewReader returns a Reader. Its transport only connects to public addresses,
// unless a test gives another.
func NewReader(transport http.RoundTripper) *Reader {
	if transport == nil {
		transport = publicOnly()
	}
	return &Reader{&http.Client{Transport: transport, CheckRedirect: checkRedirect}}
}

// publicOnly returns a transport that checks each address it is about to
// connect to, after its name was looked up. A name that leads somewhere
// private, now or on a second look, is refused, and so is a redirect to one.
func publicOnly() http.RoundTripper {
	guard := ssrf.New(
		ssrf.WithPorts(443),
		// Azure's own services are on an address that is otherwise public.
		ssrf.WithDeniedV4Prefixes(netip.MustParsePrefix("168.63.129.16/32")),
	)
	dialer := &net.Dialer{Timeout: patience / 2, Control: guard.Safe}
	return &http.Transport{
		Proxy:                  nil, // it would be the one to connect, unchecked
		DialContext:            dialer.DialContext,
		TLSHandshakeTimeout:    patience / 2,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
		ForceAttemptHTTP2:      true,
	}
}

func checkRedirect(next *http.Request, before []*http.Request) error {
	// Go would tell the next site the address of this one, which is a secret.
	next.Header.Del("Referer")
	if len(before) > redirects {
		return failed
	}
	if _, _, err := CheckAddress(next.URL.String()); err != nil {
		return unreachable
	}
	return nil
}

// Window is which meetings to look for, and whose.
type Window struct {
	From, To time.Time
	Zone     *time.Location // for times in the calendar that have none
	Me       []string       // the owner's email addresses
}

// Read returns the meetings in a calendar, in order. An error is a Problem, or
// the end of ctx.
func (r *Reader) Read(ctx context.Context, address string, w Window) ([]Meeting, error) {
	address, _, err := CheckAddress(address)
	if err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	meetings, err := r.read(limited, address, w)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case limited.Err() != nil:
		return nil, tooSlow
	}
	if p, ok := errors.AsType[Problem](err); ok {
		return nil, p
	} else if err != nil {
		return nil, unreachable // the error has the address in it
	}
	return meetings, nil
}

func (r *Reader) read(ctx context.Context, address string, w Window) ([]Meeting, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Hoursettle")
	req.Header.Set("Accept", "text/calendar")
	res, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return nil, gone
	default:
		return nil, failed
	}
	if u, err := url.Parse(address); err == nil {
		// Google puts the owner in the address.
		for part := range strings.SplitSeq(u.Path, "/") {
			if strings.Contains(part, "@") {
				w.Me = append(w.Me[:len(w.Me):len(w.Me)], part)
			}
		}
	}
	return parse(ctx, &limitedBody{res.Body, mostBytes}, w)
}

// limitedBody fails, where io.LimitReader would end as if all was well.
type limitedBody struct {
	r    io.Reader
	left int64
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, tooBig
	}
	n, err := l.r.Read(p[:min(int64(len(p)), l.left)])
	l.left -= int64(n)
	return n, err
}
