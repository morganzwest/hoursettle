package stripe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"
)

func sign(secret, at, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(at + "." + body))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestSignatures(t *testing.T) {
	const secret, body = "whsec_test", `{"type":"checkout.session.completed","data":{"object":{"id":"cs_1"}}}`
	now := time.Unix(1_800_000_000, 0)
	stamp := func(ago time.Duration) string { return strconv.FormatInt(now.Add(-ago).Unix(), 10) }
	at := stamp(0)
	good, other := sign(secret, at, body), sign("whsec_other", at, body)
	for name, c := range map[string]struct {
		header, body, secret string
		ok                   bool
	}{
		"good":                        {"t=" + at + ",v1=" + good, body, secret, true},
		"with spaces":                 {"t=" + at + ", v1=" + good, body, secret, true},
		"one of two, while rolling":   {"t=" + at + ",v1=" + other + ",v1=" + good, body, secret, true},
		"just in time":                {"t=" + stamp(5*time.Minute) + ",v1=" + sign(secret, stamp(5*time.Minute), body), body, secret, true},
		"too old":                     {"t=" + stamp(301*time.Second) + ",v1=" + sign(secret, stamp(301*time.Second), body), body, secret, false},
		"from the future":             {"t=" + stamp(-301*time.Second) + ",v1=" + sign(secret, stamp(-301*time.Second), body), body, secret, false},
		"another secret":              {"t=" + at + ",v1=" + other, body, secret, false},
		"a changed body":              {"t=" + at + ",v1=" + good, body + " ", secret, false},
		"a changed time":              {"t=" + stamp(time.Second) + ",v1=" + good, body, secret, false},
		"only the scheme for testing": {"t=" + at + ",v0=" + good, body, secret, false},
		"no signature":                {"t=" + at, body, secret, false},
		"no time":                     {"v1=" + good, body, secret, false},
		"not hexadecimal":             {"t=" + at + ",v1=zz", body, secret, false},
		"nothing":                     {"", body, secret, false},
		"no secret":                   {"t=" + at + ",v1=" + sign("", at, body), body, "", false},
	} {
		event, err := Read([]byte(c.body), c.header, c.secret, now)
		if c.ok && (err != nil || event.Session.ID != "cs_1") {
			t.Errorf("%s: %v", name, err)
		}
		if !c.ok && !errors.Is(err, ErrSignature) {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
}
