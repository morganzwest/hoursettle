package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Who the next reminder goes to, and who still has to get an invoice, after
// some sendings. Each is written as its kind and minute, then its addresses:
// "boss" was sent it, "-boss" failed, "~boss" is waiting, "=boss" is one of
// our own, and "~boss<1" was first sent it in minute 1.
func TestAfterSendings(t *testing.T) {
	for _, test := range []struct{ name, sendings, reached, failed string }{
		{"nothing", "", "", ""},
		{"one", "invoice 1 boss accounts", "boss accounts", ""},
		{"somebody else later", "invoice 1 boss, invoice 2 accounts", "accounts", ""},
		{"to ourselves later", "invoice 1 boss, invoice 2 =us", "boss", ""},
		{"one failed", "invoice 1 boss -acounts", "boss", "acounts"},
		{"and was corrected", "invoice 1 boss -acounts, invoice 2 accounts", "boss accounts", ""},
		{"twice", "invoice 1 boss -acounts, invoice 2 -acconts, invoice 3 accounts", "boss accounts", ""},
		{"before a complete one", "invoice 1 old, invoice 2 boss -acounts, invoice 3 accounts", "boss accounts", ""},
		{"waiting, then sent again", "invoice 1 boss, invoice 2 slow<1", "boss slow", ""},
		{"a reminder failed", "invoice 1 boss accounts, reminder 2 boss -accounts", "boss accounts", "accounts"},
		{"and was corrected", "invoice 1 boss accounts, reminder 2 boss -accounts, invoice 3 books", "boss books", ""},
		{"a reminder arrived, but the invoice had not", "invoice 1 boss -accounts, reminder 2 boss", "boss", "accounts"},
		{"two reminders arrived", "invoice 1 boss -accounts, reminder 2 boss, reminder 3 boss", "boss", "accounts"},
		{"a later reminder arrived", "invoice 1 boss, reminder 2 -boss, reminder 3 boss", "boss", ""},
		{"both failed", "invoice 1 boss -accounts, reminder 2 -boss", "boss", "accounts boss"},
		{"replaced, then trouble", "invoice 1 old -typo, invoice 2 boss, invoice 3 -boss, invoice 4 books", "books", ""},
		{"an old failure that was settled", "invoice 1 boss accounts, reminder 2 boss -accounts, reminder 3 boss accounts, invoice 4 books", "books", ""},
		{"still waiting", "invoice 1 boss, invoice 2 ~accounts", "boss", ""},
	} {
		var sendings []store.ListSendingsRow
		var emails []store.Email
		for _, sending := range slices.Backward(strings.Split(test.sendings, ", ")) {
			words := strings.Fields(sending)
			if len(words) == 0 {
				continue
			}
			minute := func(s string) time.Time { return time.Unix(int64(s[0]-'0')*60, 0) }
			var group []store.Email
			for _, to := range words[2:] {
				e := store.ListSendingsRow{Kind: words[0], Status: "sent", CreatedAt: minute(words[1]), FirstAt: minute(words[1])}
				to, first, moved := strings.Cut(to, "<")
				if moved {
					e.FirstAt = minute(first)
				}
				switch to[0] {
				case '-':
					e.Status = "failed"
				case '~':
					e.Status = "waiting"
				case '=':
					e.Ours = true
				}
				e.Recipient = strings.TrimLeft(to, "-~=")
				sendings = append(sendings, e)
				group = append(group, store.Email{Kind: e.Kind, Status: e.Status, Recipient: e.Recipient, CreatedAt: e.CreatedAt})
			}
			slices.Reverse(group) // newest first
			emails = append(emails, group...)
		}
		if got := strings.Join(lastReached(sendings), " "); got != test.reached {
			t.Errorf("%s: reached %q, not %q", test.name, got, test.reached)
		}
		if got := strings.Join(lastFailed(emails), " "); got != test.failed {
			t.Errorf("%s: failed %q, not %q", test.name, got, test.failed)
		}
	}
}
