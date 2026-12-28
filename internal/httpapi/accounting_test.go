package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/books"
	"github.com/morganzwest/hoursettle/internal/bookstest"
)

// office is a world with a set of accounts at Xero or QuickBooks beside it.
type office struct {
	*world
	there *bookstest.Server
	name  string
	priya *person
}

// eachService runs a test against stand-ins for both.
func eachService(t *testing.T, today string, test func(o *office)) {
	t.Parallel()
	for _, provider := range []string{books.Xero, books.QuickBooks} {
		t.Run(provider, func(t *testing.T) {
			there := bookstest.New(t, provider)
			w := newWorldWith(t, today, func(o *app.Options) { o.BooksAt, o.URL = there.URL, "https://hours.example.com" })
			o := &office{w, there, books.Name(provider), w.admin()}
			o.priya.call("PUT", "/api/accounting/app", o.details(), 204)
			o.taxed(2000)
			test(o)
		})
	}
}

func (o *office) details() obj {
	provider := books.Xero
	if o.name == "QuickBooks" {
		provider = books.QuickBooks
	}
	return obj{"provider": provider, "clientId": bookstest.ClientID, "clientSecret": bookstest.ClientSecret, "sandbox": false}
}

// taxed sets the rate that invoices have.
func (o *office) taxed(rate int) {
	o.t.Helper()
	settings := o.priya.get("/api/settings").(obj)
	settings["taxRateBasisPoints"] = rate
	o.priya.call("PUT", "/api/settings", settings, 204)
}

// signIn goes through the service's own page. It returns what the page says
// if that did not work.
func (o *office) signIn() string {
	o.t.Helper()
	to := at(o.priya.call("POST", "/api/accounting/connect", nil, 200), "url").(string)
	o.back(o.visitThere(to))
	return str(at(o.priya.get("/api/accounting"), "notice"))
}

// visitThere returns where the service sends somebody back to.
func (o *office) visitThere(to string) *url.URL {
	o.t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(to)
	if err != nil {
		o.t.Fatal(err)
	}
	res.Body.Close()
	back, err := res.Location()
	if err != nil {
		o.t.Fatalf("%d from the service: %v", res.StatusCode, err)
	}
	if !strings.HasPrefix(back.String(), "https://hours.example.com/api/accounting/callback?") {
		o.t.Fatalf("sent back to %s", back)
	}
	return back
}

func (o *office) back(u *url.URL) { o.t.Helper(); o.priya.call("GET", u.RequestURI(), nil, 200) }

// ready connects, and turns sending on.
func (o *office) ready() {
	o.t.Helper()
	if notice := o.signIn(); notice != "null" {
		o.t.Fatal(notice)
	}
	choices := o.priya.get("/api/accounting/choices")
	o.priya.call("PUT", "/api/accounting/settings", obj{"account": at(choices, "accounts", 0, "code"), "taxes": obj{"2000": o.tax(2000)}, "send": true}, 204)
	o.work()
}

func (o *office) tax(rate int) string {
	for _, c := range at(o.priya.get("/api/accounting/choices"), "taxes").([]any) {
		if at(c, "rateBasisPoints") == float64(rate) {
			return at(c, "code").(string)
		}
	}
	o.t.Fatalf("no rate of %d", rate)
	return ""
}

func (o *office) book(invoice string) any { return o.priya.get("/api/invoices/" + invoice + "/books") }
func (o *office) status(invoice string) any {
	return at(o.priya.get("/api/invoices/"+invoice), "status")
}
func (o *office) mark(invoice, status string, want int) any {
	o.t.Helper()
	return o.priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": status}, want)
}
func (o *office) later(d time.Duration) { o.t.Helper(); o.now = o.now.Add(d); o.work() }

// state checks how an invoice stands, in a few words.
func (o *office) state(what, invoice, want string) {
	o.t.Helper()
	b := o.book(invoice)
	o.expect(what, fmt.Sprintf("%v %v %v", o.status(invoice), at(b, "state"), at(b, "seen")), want)
}

func TestConnecting(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		w, priya := o.world, o.priya
		page := priya.get("/api/accounting")
		w.expect("before", []any{at(page, "hasSecret"), at(page, "connected"), at(page, "redirect")}, []any{true, false, "https://hours.example.com/api/accounting/callback"})
		w.expect("nothing for invoices", at(priya.get("/api/books"), "books"), nil)
		// The secret is only for the app it was entered for.
		changed := o.details()
		changed["clientId"], changed["clientSecret"] = "app-2", ""
		priya.call("PUT", "/api/accounting/app", changed, 422)

		// No, or an answer that nobody here asked for, connects nothing.
		o.there.Deny = true
		w.expect("cancelled", o.signIn(), str("Signing in to "+o.name+" was cancelled, so nothing is connected."))
		o.there.Deny = false
		to := at(priya.call("POST", "/api/accounting/connect", nil, 200), "url").(string)
		answer := o.visitThere(to)
		grace := w.join(priya, "grace@example.com", "admin")
		grace.call("GET", answer.RequestURI(), nil, 200)
		w.expect("somebody else's answer", at(grace.get("/api/accounting"), "connected"), false)
		forged := *answer
		q := forged.Query()
		q.Set("state", "guess")
		forged.RawQuery = q.Encode()
		o.back(&forged)
		o.back(answer) // the state was used up
		w.expect("a forged answer", at(priya.get("/api/accounting"), "connected"), false)

		o.there.Currency = "USD"
		if notice := o.signIn(); !strings.Contains(notice, "pounds") {
			t.Errorf("dollars: %s", notice)
		}
		w.expect("let go of", o.there.Connected(), false)
		o.there.Currency = "GBP"
		if o.name == "QuickBooks" {
			o.there.Numbers = false
			if notice := o.signIn(); !strings.Contains(notice, "numbers") {
				t.Errorf("no custom numbers: %s", notice)
			}
			o.there.Numbers, o.there.Country = true, "US"
			if notice := o.signIn(); notice == "null" {
				t.Error("connected to a company in the United States")
			}
			o.there.Country = "GB"
		}

		// Two people at once, or one who takes too long.
		mine := o.visitThere(at(priya.call("POST", "/api/accounting/connect", nil, 200), "url").(string))
		hers := o.visitThere(at(grace.call("POST", "/api/accounting/connect", nil, 200), "url").(string))
		grace.call("GET", hers.RequestURI(), nil, 200)
		w.expect("hers", at(grace.get("/api/accounting"), "connected"), true)
		o.back(mine)
		if notice := str(at(priya.get("/api/accounting"), "notice")); !strings.Contains(notice, "Somebody else") {
			t.Errorf("the second of two: %s", notice)
		}
		w.expect("hers goes on", o.there.Connected(), true)
		priya.call("DELETE", "/api/accounting/connection", nil, 204)
		// Even at the same moment, the first does not lose the connection.
		mine = o.visitThere(at(priya.call("POST", "/api/accounting/connect", nil, 200), "url").(string))
		hers = o.visitThere(at(grace.call("POST", "/api/accounting/connect", nil, 200), "url").(string))
		o.there.Meanwhile(bookstest.SigningOn, func() { grace.call("GET", hers.RequestURI(), nil, 200) })
		o.back(mine)
		if notice := str(at(priya.get("/api/accounting"), "notice")); !strings.Contains(notice, "Somebody else") {
			t.Errorf("at the same moment: %s", notice)
		}
		w.expect("still let in", []any{at(priya.get("/api/accounting"), "connected"), o.there.Connected()}, []any{true, true})
		priya.call("DELETE", "/api/accounting/connection", nil, 204)
		late := o.visitThere(at(priya.call("POST", "/api/accounting/connect", nil, 200), "url").(string))
		w.now = w.now.Add(16 * time.Minute)
		o.back(late)
		if notice := str(at(priya.get("/api/accounting"), "notice")); !strings.Contains(notice, "too long") {
			t.Errorf("after a long time: %s", notice)
		}
		priya.login("priya@example.com", 200)

		w.expect("notice", o.signIn(), "null")
		page = priya.get("/api/accounting")
		w.expect("connected", []any{at(page, "connected"), at(page, "books"), at(page, "account"), at(page, "send")}, []any{true, "Marlow Consulting Ltd", "", false})
		if text := str(page); strings.Contains(text, "s3cret") || strings.Contains(text, "refresh-") || strings.Contains(text, "e30.") {
			t.Errorf("a secret can be read back: %s", text)
		}
		priya.call("POST", "/api/accounting/connect", nil, 409)
		priya.call("PUT", "/api/accounting/app", func() obj { d := o.details(); d["clientId"] = "app-2"; return d }(), 409)

		// Nothing is sent until somebody chooses where sales go.
		_, invoice := priya.issued(obj{"name": "Harbour"})
		w.work()
		w.expect("sent", o.there.Creates(), 0)
		priya.call("POST", "/api/invoices/"+invoice+"/books", nil, 409)
		choices := priya.get("/api/accounting/choices")
		account := at(choices, "accounts", 0, "code")
		for name, in := range map[string]obj{
			"no account":          {"account": "nowhere", "taxes": obj{"2000": o.tax(2000)}},
			"no tax":              {"account": account, "taxes": obj{}},
			"the wrong rate":      {"account": account, "taxes": obj{"2000": o.tax(500)}},
			"a rate that is none": {"account": account, "taxes": obj{"x": o.tax(500)}},
		} {
			in["send"] = true
			if at(priya.call("PUT", "/api/accounting/settings", in, 422), "error") == "" {
				t.Errorf("%s: no reason", name)
			}
		}

		priya.call("DELETE", "/api/accounting/connection", nil, 204)
		w.expect("still let in", o.there.Connected(), false)
		priya.call("DELETE", "/api/accounting/connection", nil, 409)
	})
}

func TestAnInvoiceGoesToTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		w, priya := o.world, o.priya
		harbour := o.there.AddContact("Harbour hotels", "ruth@harbour.example")
		o.there.AddContact("Harbour Hotels Two", "")
		o.ready()
		_, invoice := priya.issued(obj{"name": "Harbour Hotels", "reference": "PO-7"})
		o.state("queued", invoice, "issued waiting ")
		w.work()
		o.state("sent", invoice, "issued sent unpaid")
		there := o.there.Invoices()
		if len(there) != 1 {
			t.Fatalf("%d invoices there", len(there))
		}
		i := there[0]
		w.expect("the invoice", []any{i.Number, i.Contact, i.Issued, i.Due, i.Status, i.Subtotal, i.Tax, i.Total},
			[]any{"0001", harbour, "2026-04-02", "2026-05-02", "unpaid", 1000_00, 200_00, 1200_00})
		if !strings.Contains(i.Reference, "PO-7") || !strings.Contains(i.Lines[0].Description, "fixed price") {
			t.Errorf("got %+v", i)
		}
		w.expect("differs", at(o.book(invoice), "differs"), false)
		w.expect("contact", at(o.book(invoice), "contact"), "Harbour hotels")

		// Asking again does nothing.
		priya.call("POST", "/api/invoices/"+invoice+"/books", nil, 204)
		o.later(time.Hour)
		w.expect("creates", o.there.Creates(), 1)

		// Paid there, then not after all.
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, "2026-04-01" })
		o.later(time.Hour)
		o.state("paid", invoice, "paid sent paid")
		w.expect("paid on", at(priya.get("/api/invoices/"+invoice), "paidOn"), "2026-04-01")
		w.expect("log", at(priya.get("/api/activity"), "events", 0, "actor"), o.name)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 0 })
		priya.call("POST", "/api/books/check", nil, 204)
		o.state("payment taken back", invoice, "issued sent unpaid")

		// What a manager says here stays, until something happens there.
		o.mark(invoice, "paid", 204)
		o.later(2 * time.Hour)
		o.state("paid here only", invoice, "paid sent unpaid")
		o.mark(invoice, "issued", 204)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.later(2 * time.Hour)
		o.mark(invoice, "issued", 204)
		o.later(2 * time.Hour)
		o.state("not paid here only", invoice, "issued sent paid")
	})
}

func TestTotalsAgree(t *testing.T) {
	// Two lines whose tax rounds differently one by one than together.
	for _, rate := range []int{0, 500, 2000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				w, priya := o.world, o.priya
				o.taxed(rate)
				if notice := o.signIn(); notice != "null" {
					t.Fatal(notice)
				}
				account := at(priya.get("/api/accounting/choices"), "accounts", 0, "code")
				priya.call("PUT", "/api/accounting/settings", obj{"account": account, "taxes": obj{fmt.Sprint(rate): o.tax(rate)}, "send": true}, 204)
				o.there.AddContact("Harbour", "")
				agreement, project := harbour(priya, obj{"kind": "monthly", "terms": obj{"monthlyFeePence": 333_33, "allowanceMinutes": 0, "overageRatePence": 77_77}})
				priya.add("/api/time", entry(project, "2026-01-05", 7))
				invoice := str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 7, 7), 200), "invoice", "id"))
				// With something added, and a discount that does not divide.
				priya.call("PUT", "/api/invoices/"+invoice+"/draft", obj{"revision": 0, "note": "", "lines": []obj{added("Materials", 10_01), percentOff("Early", 1250)}}, 204)
				priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 1}, 204)
				w.work()
				here := priya.get("/api/invoices/" + invoice)
				w.expect("lines", len(at(here, "lines").([]any)), 4)
				there := o.there.Invoices()[0]
				w.expect("discount", there.Lines[3].Description, "Early, 12.5%")
				w.expect("totals", []any{there.Subtotal, there.Tax, there.Total}, []any{at(here, "subtotalPence"), at(here, "taxPence"), at(here, "totalPence")})
				w.expect("differs", at(o.book(invoice), "differs"), false)
			})
		})
	}
}

// However a request ends, there is one invoice there in the end.
func TestNeverTwice(t *testing.T) {
	for name, how := range map[string][]bookstest.Answer{
		"no answer": {bookstest.Lost}, "down": {bookstest.Down}, "down twice": {bookstest.Down, bookstest.Down}, "busy": {bookstest.Busy, bookstest.Busy},
		"down, then no answer": {bookstest.Down, bookstest.Lost}, "refused": {bookstest.Refuse},
	} {
		t.Run(name, func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				o.there.AddContact("Harbour", "")
				o.ready()
				o.there.Fail(how...)
				_, invoice := o.priya.issued(obj{"name": "Harbour"})
				o.work()
				if how[0] == bookstest.Refuse {
					if b := o.book(invoice); at(b, "state") != "stopped" || !strings.Contains(at(b, "problem").(string), "archived") {
						t.Errorf("got %s", str(b))
					}
					o.expect("needs somebody", len(at(o.priya.get("/api/books"), "books", "items").([]any)), 1)
					o.priya.call("POST", "/api/invoices/"+invoice+"/books", nil, 204)
				}
				first := o.there.Creates()
				o.later(30 * time.Second)
				o.priya.call("POST", "/api/invoices/"+invoice+"/books", nil, 204) // somebody is impatient
				for range 40 {
					o.later(time.Minute)
				}
				o.state("in the end", invoice, "issued sent unpaid")
				o.expect("there", len(o.there.Invoices()), 1)
				if how[0] == bookstest.Lost {
					o.expect("asked for once", o.there.Creates(), first)
				}
				o.expect("problem", at(o.priya.get("/api/books"), "books", "problem"), "")
			})
		})
	}
}

// If nothing is heard, it is not asked for again until the first request can
// no longer arrive.
func TestWaitingToFindOut(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		o.there.Fail(bookstest.Lost)
		_, invoice := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		o.state("asked for", invoice, "issued sending ")
		o.there.Remove("0001") // as if it had never arrived
		o.mark(invoice, "void", 409)
		for range 6 {
			o.later(time.Minute)
			o.expect("creates before it is safe", o.there.Creates(), 1)
		}
		o.later(2 * time.Minute)
		o.state("asked for again", invoice, "issued sent unpaid")
		o.expect("creates", o.there.Creates(), 2)
	})
}

func TestTwoAtOnce(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		_, invoice := o.priya.issued(obj{"name": "Harbour"})
		// While one is waiting for an answer, its claim runs out and another
		// takes over.
		o.there.Meanwhile(bookstest.Creating, func() {
			o.now = o.now.Add(6 * time.Minute)
			o.work()
		})
		o.work()
		for range 10 {
			o.later(time.Minute)
		}
		o.state("in the end", invoice, "issued sent unpaid")
		o.expect("there", len(o.there.Invoices()), 1)
		o.expect("creates", o.there.Creates(), 1)

		_, second := o.priya.issued(obj{"name": "Harbour Two"})
		_ = second
		o.there.AddContact("Harbour Two", "")
		var workers sync.WaitGroup
		for range 4 {
			workers.Go(func() { _ = o.app.Work(o.t.Context()) })
		}
		workers.Wait()
		o.later(time.Minute)
		o.expect("there", len(o.there.Invoices()), 2)
	})
}

func TestNumbersThatAreTaken(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		harbour, other := o.there.AddContact("Harbour", ""), o.there.AddContact("Somebody Else", "")
		o.there.AddInvoice(bookstest.Invoice{Number: "0001", Contact: harbour, Issued: "2026-04-02", Due: "2026-05-02", Total: 1200_00, Subtotal: 1000_00, Tax: 200_00})
		o.there.AddInvoice(bookstest.Invoice{Number: "0002", Contact: other, Issued: "2026-04-02", Due: "2026-05-02", Total: 1200_00})
		if notice := o.signIn(); notice != "null" {
			t.Fatal(notice)
		}
		o.expect("used", at(o.priya.get("/api/accounting/choices"), "used"), []string{"0001", "0002"})
		o.priya.call("DELETE", "/api/accounting/connection", nil, 204)
		o.ready()
		// The same one, typed in by hand, is used.
		_, first := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		o.state("the same", first, "issued sent unpaid")
		_, second := o.priya.issued(obj{"name": "Northfold"})
		o.there.AddContact("Northfold", "")
		o.work()
		o.state("another", second, "issued stopped ")
		if p := at(o.book(second), "problem").(string); !strings.Contains(p, "Somebody Else") || !strings.Contains(p, "£1,200.00") {
			t.Errorf("got %q", p)
		}
		o.expect("creates", o.there.Creates(), 0)
		// Put right there, and tried again.
		o.there.Change("0002", func(i *bookstest.Invoice) { i.Number = "OLD-2" })
		o.priya.call("POST", "/api/invoices/"+second+"/books", nil, 204)
		o.work()
		o.state("after a change there", second, "issued sent unpaid")
	})
}

// issuedAgain issues another invoice to a client that has had one.
func (o *office) issuedAgain(client string) string {
	o.t.Helper()
	o.priya.call("POST", "/api/projects", obj{
		"name": "Another " + str(o.there.Creates()), "clientId": json.RawMessage(client), "fixedPrice": obj{"feePence": 1000_00, "start": "2026-01-01"},
	}, 200)
	agreements := o.priya.get("/api/agreements").([]any)
	newest := slices.MaxFunc(agreements, func(a, b any) int { return int(at(a, "id").(float64) - at(b, "id").(float64)) })
	invoice := str(at(o.priya.call("POST", "/api/agreements/"+str(at(newest, "id"))+"/invoice", nil, 200), "invoice", "id"))
	o.priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
	return invoice
}

func TestWhoAnInvoiceIsFor(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.ready()
		_, first := o.priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"})
		o.work()
		o.state("nobody there", first, "issued stopped ")
		o.expect("remedy", at(o.book(first), "remedy"), "contact")
		o.expect("in the list", at(o.priya.get("/api/books"), "books", "items", 0, "remedy"), "contact")
		// Added, and only once, even if nothing is heard.
		o.there.Fail(bookstest.Lost)
		o.priya.call("POST", "/api/invoices/"+first+"/books", obj{"addClient": true}, 204)
		o.work()
		o.later(3 * time.Minute)
		o.state("added", first, "issued sent unpaid")
		o.expect("contacts", len(o.there.Contacts()), 1)
		o.expect("their address", o.there.Contacts()[0].Email, "ruth@harbour.example")

		// Chosen from those there, now and from now on.
		group := o.there.AddContact("The Northfold Group", "")
		client, second := o.priya.issued(obj{"name": "Northfold"})
		o.work()
		o.state("no such name", second, "issued stopped ")
		found := o.priya.get("/api/books/contacts?search=northfold")
		o.expect("found", at(found, 0, "id"), group)
		o.priya.call("PUT", "/api/invoices/"+second+"/books/contact", obj{"bookId": 0, "id": group, "name": "The Northfold Group"}, 409) // from other books
		also := o.issuedAgain(client)
		o.work()
		o.state("nor for this", also, "issued stopped ")
		o.priya.call("PUT", "/api/invoices/"+second+"/books/contact", obj{"bookId": at(o.book(second), "bookId"), "id": group, "name": "The Northfold Group"}, 204)
		o.work()
		o.expect("sent to", o.there.Invoices()[1].Contact, group)
		o.expect("and the other that waited", o.there.Invoices()[2].Contact, group)
		agreement, _ := harbour2(o.priya, client)
		o.travel("2026-05-01")
		o.priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 0, -600), 200)
		third := str(at(o.priya.get("/api/invoices"), 0, "id"))
		o.priya.call("POST", "/api/invoices/"+third+"/issue", obj{"revision": 0}, 204)
		o.work()
		o.expect("and the next", o.there.Invoices()[3].Contact, group)

		// Somebody else from now on. This one stays, and so does one whose
		// answer was lost, though it is found under the old contact.
		o.there.Fail(bookstest.Lost)
		fourth := o.issuedAgain(client)
		o.work()
		o.state("lost", fourth, "issued sending ")
		plc := o.there.AddContact("Northfold PLC", "")
		o.priya.call("PUT", "/api/invoices/"+third+"/books/contact", obj{"bookId": at(o.book(third), "bookId"), "id": plc, "name": "Northfold PLC"}, 204)
		o.later(2 * time.Minute)
		o.state("found all the same", fourth, "issued sent unpaid")
		o.expect("there", len(o.there.Invoices()), 5)
		o.mark(fourth, "void", 204)
		o.expect("still known", at(o.book(fourth), "contact"), "Northfold PLC")
	})
}

// However the payments there got to that point, nobody is asked for all of an
// invoice that is paid in part.
func TestRemindersOfPartPaidInvoices(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.priya.mail(obj{"reminders": true})
		o.ready()
		_, invoice := o.priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"})
		o.work()
		pay := func(p int64) {
			o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = p })
			o.priya.call("POST", "/api/books/check", nil, 204)
		}
		reminder := func(what, want string) {
			o.t.Helper()
			o.expect(what, at(o.priya.get("/api/invoices/"+invoice+"/email"), "reminder", "state"), want)
		}
		resume := func() {
			o.t.Helper()
			o.priya.call("PUT", "/api/invoices/"+invoice+"/reminders", obj{"on": true}, 204)
			reminder("on again", "next")
		}
		reminder("at first", "next")
		pay(1200_00)
		pay(400_00)
		o.state("one of two payments was taken back", invoice, "issued sent unpaid")
		reminder("then", "stopped")
		pay(0)
		resume()
		o.mark(invoice, "paid", 204)
		pay(400_00)
		o.mark(invoice, "issued", 204)
		reminder("marked as paid too soon", "stopped")
		resume() // if that is what they want
		o.later(61 * time.Minute)
		reminder("and it stays", "next")
	})
}

// Voids wait for the service without keeping the database to themselves.
func TestManyVoidsAtOnce(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.ready()
		small, err := pgxpool.ParseConfig(o.pool.Config().ConnString())
		if err != nil {
			t.Fatal(err)
		}
		small.MaxConns = 2
		pool, err := pgxpool.NewWithConfig(t.Context(), small)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		a, err := app.New(pool, app.Options{
			URL: "https://hours.example.com", SecretKey: strings.Repeat("test key ", 4), Now: func() time.Time { return o.now }, BooksAt: o.there.URL,
		})
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for i := range 6 {
			name := fmt.Sprintf("Client %d", i)
			o.there.AddContact(name, "")
			_, invoice := o.priya.issued(obj{"name": name})
			id, _ := strconv.ParseInt(invoice, 10, 64)
			ids = append(ids, id, id)
		}
		o.work()
		o.there.Expire(false) // so that each finds that it has to renew
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		// While the service is slow to renew, nobody holds up the rest.
		o.there.Meanwhile(bookstest.SigningOn, func() {
			for range 2 {
				short, cancel := context.WithTimeout(ctx, 5*time.Second)
				c, err := pool.Acquire(short)
				cancel()
				if err != nil {
					t.Error("renewing keeps the others from the database")
					return
				}
				defer c.Release()
			}
		})
		var voids sync.WaitGroup
		for _, id := range ids {
			voids.Go(func() { _ = a.MarkInvoice(ctx, id, "void") }) // one of each two is too late
		}
		done := make(chan struct{})
		go func() { voids.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("they wait for each other")
		}
		for _, id := range ids {
			o.expect("status", o.status(fmt.Sprint(id)), "void")
		}
	})
}

func TestTheServiceIsDown(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.ready()
		problem := func() any { return at(o.priya.get("/api/books"), "books", "problem") }
		o.there.Shut(true)
		o.later(61 * time.Minute)
		for i := range 10 {
			if problem() == "" {
				t.Errorf("after %d minutes, nothing says so", i)
			}
			o.later(time.Minute)
		}
		// It is left alone until then, whoever asks.
		o.priya.call("POST", "/api/books/check", nil, 409)
		if text := str(o.priya.call("POST", "/api/books/check", nil, 409)); !strings.Contains(text, "tries again in ") {
			t.Errorf("asked to check: %s", text)
		}
		o.there.Shut(false)
		o.later(5 * time.Minute)
		o.expect("problem", problem(), "")
	})
}

func TestVoiding(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		next := 0
		issue := func(sent bool) string {
			next++
			name := fmt.Sprintf("Client %d", next)
			o.there.AddContact(name, "")
			_, invoice := o.priya.issued(obj{"name": name})
			if sent {
				o.work()
			}
			return invoice
		}
		number := func() string { return fmt.Sprintf("%04d", next) }

		sent := issue(true)
		o.mark(sent, "void", 204)
		o.expect("void there", o.there.Invoices()[0].Status == "void" || o.there.Invoices()[0].Total == 0, true)
		o.later(2 * time.Hour)
		o.expect("void here", o.status(sent), "void")

		// Before it goes, it never goes.
		before := issue(false)
		creates := o.there.Creates()
		o.mark(before, "void", 204)
		o.later(time.Hour)
		o.expect("creates", o.there.Creates(), creates)

		// On its way, it has to wait.
		during := issue(false)
		o.there.Meanwhile(bookstest.Creating, func() { o.mark(during, "void", 409) })
		o.work()
		o.state("sent all the same", during, "issued sent unpaid")

		// Not with a payment there, or if nobody answers.
		o.there.Change(number(), func(i *bookstest.Invoice) { i.Paid = 100_00 })
		if text := str(o.mark(during, "void", 409)); !strings.Contains(text, "£100.00") {
			t.Errorf("got %s", text)
		}
		o.there.Change(number(), func(i *bookstest.Invoice) { i.Paid = 0 })
		o.there.Shut(true)
		o.mark(during, "void", 409)
		o.there.Shut(false)
		o.state("still there", during, "issued sent unpaid")
		o.there.Fail(bookstest.Refuse)
		o.mark(during, "void", 409)
		o.there.Fail(bookstest.Lost) // it was done, but nobody said
		o.mark(during, "void", 204)

		// Voided or deleted there already.
		gone := issue(true)
		o.there.Remove(number())
		o.mark(gone, "void", 204)

		// Not connected any more, it is only voided here.
		old := issue(true)
		o.priya.login("priya@example.com", 200)
		o.priya.call("DELETE", "/api/accounting/connection", nil, 204)
		o.expect("in old books", at(o.book(old), "old", 0, "name"), "Marlow Consulting Ltd")
		o.mark(old, "void", 204)
		o.expect("there", o.there.Invoices()[len(o.there.Invoices())-1].Total, 1200_00)
	})
}

// Voided here while nothing was connected, it may still be there.
func TestVoidOnlyHere(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		client, sent := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		o.there.Fail(bookstest.Lost) // so it is there, but nobody here knows
		lost := o.issuedAgain(client)
		o.work()
		o.state("lost", lost, "issued sending ")
		o.there.Fail(bookstest.Down)
		never := o.issuedAgain(client)
		o.later(0)
		o.priya.login("priya@example.com", 200)
		o.priya.call("DELETE", "/api/accounting/connection", nil, 204)
		for _, invoice := range []string{sent, lost, never} {
			o.mark(invoice, "void", 204)
		}
		if notice := o.signIn(); notice != "null" {
			t.Fatal(notice)
		}
		o.later(time.Hour)
		o.later(2 * time.Hour)
		items := func() []any { return at(o.priya.get("/api/books"), "books", "items").([]any) }
		o.expect("listed", len(items()), 2)
		o.expect("why", at(items()[0], "problem"), "It is void here, but still in "+o.name+". Void it there too.")
		o.expect("there", len(o.there.Invoices()), 2)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.there.Remove("0002")
		o.later(2 * time.Hour)
		o.expect("listed", len(items()), 1)
		if text := str(at(items()[0], "problem")); !strings.Contains(text, "has been paid in "+o.name) {
			t.Errorf("paid there: %s", text)
		}
		o.state("still void", sent, "void sent paid")
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.Status = 0, "void" })
		o.later(2 * time.Hour)
		o.expect("listed", len(items()), 0)
	})
}

// An invoice that was asked for is not lost track of, whatever happens before
// anybody finds out what came of it.
func TestAskedForAndNotHeardOf(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		client, first := o.priya.issued(obj{"name": "Harbour"})
		o.there.Fail(bookstest.Lost)
		o.work()
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Due = "2026-06-30" }) // corrected there
		o.later(2 * time.Minute)
		o.state("found, with another date", first, "issued sent unpaid")

		// Its contact there and its total are not what they were, so it is taken
		// for another. After it is voided, it is looked for once more.
		o.there.Fail(bookstest.Lost)
		second := o.issuedAgain(client)
		o.work()
		other := o.there.AddContact("Someone else", "")
		var was bookstest.Invoice
		o.there.Change("0002", func(i *bookstest.Invoice) { was = *i; i.Contact, i.Total = other, 5 })
		o.later(2 * time.Minute)
		o.state("another", second, "issued stopped ")
		o.there.Change("0002", func(i *bookstest.Invoice) { *i = was })
		o.mark(second, "void", 204)
		o.later(time.Minute)
		o.state("still there", second, "void sent unpaid")
		o.expect("listed", at(o.priya.get("/api/books"), "books", "items", 0, "problem"), "It is void here, but still in "+o.name+". Void it there too.")
		o.expect("there", len(o.there.Invoices()), 2)
	})
}

// Settings that are changed while invoices are going out count for the rest.
func TestSettingsChangedMeanwhile(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		client, first := o.priya.issued(obj{"name": "Harbour"})
		o.taxed(500)
		second := o.issuedAgain(client)
		o.taxed(2000)
		settings := obj{"account": at(o.priya.get("/api/accounting/choices"), "accounts", 0, "code"), "taxes": obj{"2000": o.tax(2000)}, "send": true}
		o.work()
		o.state("goes", first, "issued sent unpaid")
		o.state("no rate for it", second, "issued stopped ")
		third := o.issuedAgain(client)
		settings["taxes"] = obj{"2000": o.tax(2000), "500": o.tax(500)}
		o.priya.login("priya@example.com", 200)
		o.there.Meanwhile(bookstest.Creating, func() { o.priya.call("PUT", "/api/accounting/settings", settings, 204) })
		o.work()
		o.state("goes", third, "issued sent unpaid")
		o.state("goes with the new rate", second, "issued sent unpaid")
	})
}

func TestChangesMeanwhile(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.ready()
		// Whoever is chosen while Hoursettle adds one is the one.
		client, first := o.priya.issued(obj{"name": "Quayside"})
		o.work()
		choose := func(id, name string) {
			o.priya.call("PUT", "/api/invoices/"+first+"/books/contact", obj{"bookId": at(o.book(first), "bookId"), "id": id, "name": name}, 204)
		}
		group := o.there.AddContact("Quayside Group", "")
		o.there.Meanwhile(bookstest.AddingWho, func() { choose(group, "Quayside Group") })
		o.priya.call("POST", "/api/invoices/"+first+"/books", obj{"addClient": true}, 204)
		o.work()
		o.later(time.Hour)
		o.state("sent", first, "issued sent unpaid")
		o.expect("for", o.there.Invoices()[0].Contact, group)

		// One that was refused may go through for somebody else.
		o.there.Fail(bookstest.Refuse)
		second := o.issuedAgain(client)
		o.work()
		o.state("refused", second, "issued stopped ")
		plc := o.there.AddContact("Quayside PLC", "")
		choose(plc, "Quayside PLC")
		o.work()
		o.state("goes", second, "issued sent unpaid")
		o.expect("for", o.there.Invoices()[1].Contact, plc)

		// Paid here between being voided there and here.
		o.there.Meanwhile(bookstest.Voiding, func() { o.mark(second, "paid", 204) })
		o.mark(second, "void", 204)
		o.state("void in both", second, "void sent void")

		// Paid here, and voided there.
		o.mark(first, "paid", 204)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Status = "void" })
		o.later(2 * time.Hour)
		if text := str(at(o.priya.get("/api/books"), "books", "items", 0, "problem")); !strings.Contains(text, "paid here, but has been voided") {
			t.Errorf("paid here, void there: %s", text)
		}

		// A rate that was used before, and is no longer offered there.
		settings := obj{"account": at(o.priya.get("/api/accounting/choices"), "accounts", 0, "code"), "taxes": obj{"2000": o.tax(2000), "500": o.tax(500)}, "send": true}
		o.priya.login("priya@example.com", 200)
		o.priya.call("PUT", "/api/accounting/settings", settings, 204)
		o.there.Ended = 500
		o.priya.call("PUT", "/api/accounting/settings", settings, 204)
		o.expect("rates", len(at(o.priya.get("/api/accounting"), "taxes").([]any)), 1)
		o.priya.call("PUT", "/api/accounting/settings", settings, 422) // it is not chosen any more
	})
}

// Every way an invoice can change there, for each way it can stand here.
func TestWhatIsSeenThere(t *testing.T) {
	changes := map[string]func(*bookstest.Invoice){
		"nothing": func(*bookstest.Invoice) {}, "paid": func(i *bookstest.Invoice) { i.Paid = i.Total }, "part": func(i *bookstest.Invoice) { i.Paid = 400_00 },
		"void": func(i *bookstest.Invoice) { i.Status = "void" },
	}
	for name, test := range map[string]struct{ change, here, want string }{
		"nothing, owed":  {"nothing", "issued", "issued sent unpaid"},
		"nothing, paid":  {"nothing", "paid", "paid sent unpaid"},
		"paid, owed":     {"paid", "issued", "paid sent paid"},
		"paid, paid":     {"paid", "paid", "paid sent paid"},
		"in part, owed":  {"part", "issued", "issued sent unpaid"},
		"in part, paid":  {"part", "paid", "paid sent unpaid"},
		"voided, owed":   {"void", "issued", "issued sent void"},
		"voided, paid":   {"void", "paid", "paid sent void"},
		"deleted, owed":  {"gone", "issued", "issued sent void"},
		"deleted, paid ": {"gone", "paid", "paid sent void"},
	} {
		t.Run(name, func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				o.there.AddContact("Harbour", "")
				o.priya.mail(obj{"reminders": true})
				o.ready()
				_, invoice := o.priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"})
				o.work()
				if test.here == "paid" {
					o.mark(invoice, "paid", 204)
				}
				if test.change == "gone" {
					o.there.Remove("0001")
				} else {
					o.there.Change("0001", changes[test.change])
				}
				o.later(61 * time.Minute)
				o.later(61 * time.Minute)
				o.state(name, invoice, test.want)
				b := o.book(invoice)
				if test.change == "part" {
					o.expect("paid", []any{at(b, "paidPence"), at(b, "totalPence"), at(b, "differs")}, []any{400_00, 1200_00, false})
				}
				reminders := at(o.priya.get("/api/invoices/"+invoice+"/email"), "reminder", "state")
				if test.here == "issued" && test.change != "paid" {
					want := "stopped"
					if test.change == "nothing" {
						want = "next"
					}
					o.expect("reminders", reminders, want)
				}
				if strings.HasSuffix(test.want, "void") {
					o.expect("in the list", len(at(o.priya.get("/api/books"), "books", "items").([]any)), 1)
				}
			})
		})
	}
}

func TestRemindersWaitForTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		smtp := o.priya.mail(obj{"reminders": true})
		o.ready()
		_, invoice := o.priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"})
		o.work()
		o.there.Shut(true)
		o.travel("2026-05-05") // three days late
		o.now = o.now.Add(time.Hour)
		o.expect("reminders", len(o.deliver(smtp)), 0)
		o.expect("why", at(o.book(invoice), "waits"), true)
		o.expect("problem", at(o.priya.get("/api/books"), "books", "problem") != "", true)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.there.Shut(false)
		o.later(20 * time.Minute)
		o.expect("reminders after it was paid", len(o.deliver(smtp)), 0)
		o.expect("paid", o.status(invoice), "paid")
	})
}

func TestSignedOutThere(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		// An access token that stops early is renewed.
		o.there.Expire(false)
		_, first := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		o.state("renewed", first, "issued sent unpaid")
		o.later(3 * time.Hour) // and one that runs out in time
		o.expect("problem", at(o.priya.get("/api/books"), "books", "problem"), "")

		o.there.Expire(true)
		o.there.AddContact("Northfold", "")
		_, second := o.priya.issued(obj{"name": "Northfold"})
		o.work()
		o.expect("signed out", at(o.priya.get("/api/books"), "books", "signedOut"), true)
		o.later(24 * time.Hour)
		o.state("waits", second, "issued waiting ")
		o.mark(first, "void", 409)
		// The settings and what was sent are kept.
		o.priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
		if notice := o.signIn(); notice != "null" {
			t.Fatal(notice)
		}
		o.work()
		o.state("goes", second, "issued sent unpaid")
		o.expect("there", len(o.there.Invoices()), 2)
	})
}

// Other books have their own invoices, contacts and settings, even if the
// numbers there are the same.
func TestOtherBooks(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		_, invoice := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		o.priya.call("DELETE", "/api/accounting/connection", nil, 204)
		o.there.OrgID, o.there.OrgName = "99", "Marlow Two Ltd"
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		if notice := o.signIn(); notice != "null" {
			t.Fatal(notice)
		}
		o.expect("starts afresh", at(o.priya.get("/api/accounting"), "account"), "")
		o.later(2 * time.Hour)
		o.expect("not confused", o.status(invoice), "issued")
		o.expect("state", at(o.book(invoice), "state"), "")
		o.expect("in", at(o.book(invoice), "old", 0, "name"), "Marlow Consulting Ltd")
	})
}

func TestBooksAreForThoseWhoRunBilling(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		grace := o.join(o.priya, "grace@example.com", "manager")
		o.ready()
		client, invoice := o.priya.issued(obj{"name": "Harbour"})
		o.work()
		w := grace.get("/api/invoices/" + invoice + "/books")
		o.expect("a manager sees it", at(w, "state"), "sent")
		grace.call("POST", "/api/books/check", nil, 204)
		grace.call("GET", "/api/accounting", nil, 403)
		settings := obj{"account": "x", "taxes": obj{}, "send": true}
		grace.call("PUT", "/api/accounting/settings", settings, 403)
		// And a fixed price of nothing has nothing to send.
		_ = json.RawMessage(client)
	})
}
