package httpapi

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/fakestripe"
)

func (p *person) status(method, path, body string) int {
	req, _ := http.NewRequest(method, address+path, strings.NewReader(body))
	res, err := p.http.Do(req)
	if err != nil {
		p.w.t.Error(err)
		return 0
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

// payOnline turns online payment on.
func (p *person) payOnline() {
	p.w.t.Helper()
	p.call("PUT", "/api/online-payment", obj{"enabled": true, "key": fakestripe.LiveKey, "webhookSecret": fakestripe.Secret}, 204)
	p.w.stripe.Calls()
}

// hook delivers a message from Stripe, and returns the status it got.
func (w *world) hook(body []byte, signature string) int {
	w.t.Helper()
	req, _ := http.NewRequest("POST", w.server.URL+"/api/stripe/webhook", strings.NewReader(string(body)))
	req.Header.Set("Stripe-Signature", signature)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func (w *world) event(session, kind string) {
	w.t.Helper()
	w.expect(kind, w.hook(w.stripe.Event(session, kind)), 204)
}

func (w *world) work() {
	w.t.Helper()
	if err := w.app.Work(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

// owing is a client with an unpaid invoice for £1,000, somebody who can pay
// it, and online payment.
func owing(t *testing.T) (w *world, priya, rhea *person, client, invoice string) {
	w = newWorld(t, "2026-04-02")
	priya = w.admin()
	client, invoice = priya.issued(obj{"name": "Harbour"})
	rhea = priya.contact(client, "rhea@example.com")
	priya.payOnline()
	return w, priya, rhea, client, invoice
}

func (p *person) pay(invoice string) string {
	p.w.t.Helper()
	return at(p.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 200), "url").(string)
}

func (p *person) invoiceStatus(invoice string) any {
	return at(p.get("/api/invoices/"+invoice), "status")
}

func (p *person) problems() []string {
	out := []string{}
	for _, x := range at(p.get("/api/payment-status"), "payments").([]any) {
		out = append(out, at(x, "problem").(string))
	}
	return out
}

func TestOnlinePaymentIsOffUntilSetUp(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client, invoice := priya.issued(obj{"name": "Harbour"})
	rhea := priya.contact(client, "rhea@example.com")
	silent := func(when string) {
		t.Helper()
		for _, path := range []string{"/api/portal/session", "/api/portal/home", "/api/portal/invoices/" + invoice} {
			body := strings.ToLower(str(rhea.get(path)))
			for _, word := range []string{"stripe", "canpay", `"payment":`} {
				if strings.Contains(body, word) {
					t.Errorf("%s: %s mentions %s", when, path, word)
				}
			}
		}
		rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	}
	silent("before it is set up")

	set := func(want int, enabled bool, key, secret string) string {
		t.Helper()
		out := priya.call("PUT", "/api/online-payment", obj{"enabled": enabled, "key": key, "webhookSecret": secret}, want)
		said, _ := at(out, "error").(string)
		return said
	}
	set(422, true, "", "")
	set(422, true, fakestripe.LiveKey, "")
	set(422, true, "pk_live_pretend0000", fakestripe.Secret)
	set(422, true, fakestripe.LiveKey, "pretend")
	w.expect("wrong key", strings.Contains(set(409, true, "rk_live_wrong000000", fakestripe.Secret), "does not accept the key"), true)
	w.expect("weak key", strings.Contains(set(409, true, fakestripe.WeakKey, fakestripe.Secret), "Write for Checkout Sessions"), true)
	w.stripe.SetDown(true)
	w.expect("no Stripe", strings.Contains(set(409, true, fakestripe.LiveKey, fakestripe.Secret), "could not be reached"), true)
	w.stripe.SetDown(false)
	w.expect("nothing was saved", at(priya.get("/api/online-payment"), "hasKey"), false)

	// A test key works, but offers clients nothing.
	set(204, true, fakestripe.TestKey, fakestripe.Secret)
	w.expect("opened and closed a page", w.stripe.Calls(), []string{"POST", "POST expire"})
	silent("with a test key")

	set(204, true, fakestripe.LiveKey, "")
	panel := priya.get("/api/online-payment")
	w.expect("hint", at(panel, "keyHint"), "0000")
	w.expect("webhook", at(panel, "webhook"), address+"/api/stripe/webhook")
	w.expect("not heard from yet", at(panel, "heardAt"), nil)
	for _, secret := range []string{fakestripe.LiveKey, fakestripe.TestKey, fakestripe.Secret} {
		if all := str(panel) + str(priya.get("/api/activity")); strings.Contains(all, secret) {
			t.Error("a secret was sent back")
		}
	}
	var stored string
	if err := w.pool.QueryRow(t.Context(), "SELECT stripe_settings::text FROM stripe_settings").Scan(&stored); err != nil || strings.Contains(stored, "pretend") {
		t.Errorf("stored in the clear: %s %v", stored, err)
	}
	// Closing that page made Stripe send a message, which shows that the
	// webhook works.
	w.event(w.stripe.Last(), "expired")
	w.expect("heard from", at(priya.get("/api/online-payment"), "heardAt") != nil, true)
	w.expect("can pay", at(rhea.get("/api/portal/invoices/"+invoice), "payment", "canPay"), true)

	set(204, false, "", "")
	silent("once it is off again")

	// Both are lost with the server's secret key, so one alone is not enough.
	if _, err := w.pool.Exec(t.Context(), "UPDATE stripe_settings SET webhook_secret = 'unreadable'"); err != nil {
		t.Fatal(err)
	}
	w.expect("signing secret lost", strings.Contains(set(409, true, fakestripe.LiveKey, ""), "HOURSETTLE_SECRET_KEY has changed"), true)
	w.expect("still off", at(priya.get("/api/online-payment"), "enabled"), false)
	set(204, true, fakestripe.LiveKey, fakestripe.Secret)
	set(204, false, "", "")
	// It takes a recent sign-in.
	w.now = w.now.Add(time.Hour)
	set(403, true, "", "")
}

func TestPayingAnInvoice(t *testing.T) {
	w, priya, rhea, client, invoice := owing(t)
	page := rhea.pay(invoice)
	session := w.stripe.Last()
	w.expect("page", strings.HasSuffix(page, session), true)

	// Whoever else asks gets the same page.
	jo := priya.contact(client, "jo@example.com")
	w.expect("the same page", jo.pay(invoice), page)
	w.expect("asked for once", w.stripe.Last(), session)

	// Other people's invoices, and staff who look at the portal.
	ana := priya.contact(priya.add("/api/clients", obj{"name": "Northfold"}), "ana@example.com")
	ana.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 404)
	priya.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 401)

	// Coming back from the page means nothing by itself.
	rhea.get("/api/portal/invoices/" + invoice)
	w.expect("still unpaid", priya.invoiceStatus(invoice), "issued")

	w.stripe.Pay(session, "accounts@harbour.example", false)
	body, signature := w.stripe.Event(session, "completed")
	w.expect("not signed", w.hook(body, ""), 400)
	w.expect("signed by another", w.hook(body, fakestripe.Sign(body, "whsec_other", w.now)), 400)
	w.expect("too old", w.hook(body, fakestripe.Sign(body, fakestripe.Secret, w.now.Add(-6*time.Minute))), 400)
	w.expect("changed on the way", w.hook([]byte(strings.Replace(string(body), "100000", "100001", 1)), signature), 400)
	w.expect("still unpaid", priya.invoiceStatus(invoice), "issued")

	w.expect("signed", w.hook(body, signature), 204)
	w.expect("paid", priya.invoiceStatus(invoice), "paid")
	w.expect("again", w.hook(body, signature), 204)
	w.event(session, "expired") // late, and out of order
	w.expect("still paid", priya.invoiceStatus(invoice), "paid")
	w.expect("nothing to look at", priya.problems(), []string{})

	paid := at(priya.get("/api/invoices/"+invoice+"/payments"), 0)
	w.expect("opened by", at(paid, "openedBy"), "Ana Voss")
	w.expect("payer", at(paid, "payerEmail"), "accounts@harbour.example")
	w.expect("reference", at(paid, "reference"), "pi_"+session)
	if n := strings.Count(str(priya.get("/api/activity?area=billing")), "marked it as paid"); n != 1 {
		t.Errorf("recorded %d times, want once", n)
	}
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)

	// Refunded in Stripe, so it is owed again. A late message changes nothing.
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "issued"}, 204)
	w.expect("a late message", w.hook(body, signature), 204)
	w.expect("still unpaid", priya.invoiceStatus(invoice), "issued")
	if again := rhea.pay(invoice); again == page {
		t.Error("the used page was handed out again")
	}
}

func TestStripeSaysSomethingElse(t *testing.T) {
	for name, c := range map[string]struct {
		change  obj
		problem []string
	}{
		"less money":           {obj{"amount_total": int64(999_99)}, []string{"mismatch"}},
		"another currency":     {obj{"currency": "usd"}, []string{"mismatch"}},
		"test money":           {obj{"livemode": false}, []string{"mismatch"}},
		"another page":         {obj{"id": "cs_other"}, []string{"mismatch"}},
		"not paid":             {obj{"payment_status": "unpaid"}, []string{}},
		"not finished":         {obj{"status": "open"}, []string{}},
		"not a payment":        {obj{"mode": "setup"}, []string{}},
		"for somebody else":    {obj{"metadata": obj{"hoursettle": "another", "payment": "x"}}, []string{}},
		"with nothing with it": {obj{"metadata": nil}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			w, priya, rhea, _, invoice := owing(t)
			rhea.pay(invoice)
			session := w.stripe.Last()
			w.stripe.Pay(session, "rhea@example.com", false)
			w.stripe.Set(session, c.change)
			w.event(session, "completed")
			w.expect("status", priya.invoiceStatus(invoice), "issued")
			w.expect("problems", priya.problems(), c.problem)
		})
	}
}

func TestAnInvoiceThatChangesWhileSomebodyPays(t *testing.T) {
	for status, problem := range map[string]string{"void": "void", "paid": "twice"} {
		t.Run(status, func(t *testing.T) {
			w, priya, rhea, _, invoice := owing(t)
			rhea.pay(invoice)
			first := w.stripe.Last()
			mark := func(status string) {
				t.Helper()
				priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": status}, 204)
			}

			// In time: the page is closed.
			mark(status)
			w.stripe.Calls()
			w.work()
			w.expect("closed the page", w.stripe.Calls(), []string{"POST expire"})
			w.event(first, "expired")
			w.expect("nothing to look at", priya.problems(), []string{})
			if status == "void" {
				rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 404)
				_, invoice = priya.issued(obj{"name": "Northfold"})
				rhea = priya.contact(str(at(priya.get("/api/invoices"), 0, "clientId")), "ana@example.com")
			} else {
				mark("issued")
			}

			// Too late: the money is there, and somebody has to send it back.
			rhea.pay(invoice)
			second := w.stripe.Last()
			mark(status)
			w.stripe.Pay(second, "rhea@example.com", false)
			w.work()
			w.expect("asked after closing failed", w.stripe.Calls(), []string{"POST", "POST expire", "GET"})
			w.expect("status", priya.invoiceStatus(invoice), status)
			w.expect("problem", priya.problems(), []string{problem})
			w.event(second, "completed")
			w.expect("said once", priya.problems(), []string{problem})

			id := at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
			priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "slow"}, 409)
			priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": problem}, 204)
			priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": problem}, 409)
			priya.call("POST", "/api/payments/nonsense/dealt-with", obj{"problem": problem}, 404)
			w.expect("dealt with", priya.problems(), []string{})
		})
	}
}

func TestSlowPayments(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	smtp := priya.mail(obj{"reminders": true})
	path := "/api/portal/invoices/" + invoice
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", true)
	w.event(session, "completed")
	w.expect("status", priya.invoiceStatus(invoice), "issued")
	w.expect("on its way", at(rhea.get(path), "arriving"), true)
	w.expect("cannot pay twice", at(rhea.get(path), "payment"), nil)
	rhea.call("POST", path+"/pay", nil, 409)

	// It is past due, but nobody is chased for it.
	w.travel("2026-05-06")
	w.expect("not called late", at(priya.get("/api/invoices"), 0, "overdue"), false)
	owed := priya.get("/api/reports/invoices?from=2026-01-01&to=2026-12-31")
	w.expect("nor in reports", at(owed, "owedTotal", "latePence"), []int{1000_00, 0, 0, 0, 0})
	w.expect("no reminder", recipients(w.deliver(smtp)), []string{})
	w.expect("slow", priya.problems(), []string{"slow"})

	// It fails. The message about setting off comes again, too late.
	w.event(session, "async_payment_failed")
	w.event(session, "completed")
	w.expect("can pay again", at(rhea.get(path), "payment"), obj{"canPay": true, "failed": true})
	w.expect("late now", at(priya.get("/api/invoices"), 0, "overdue"), true)
	w.expect("a day to see it", recipients(w.deliver(smtp)), []string{})
	w.expect("managers are told", priya.problems(), []string{"failed"})
	w.expect("so is the client", at(rhea.get("/api/portal/home"), "invoices", 0, "paymentFailed"), true)

	// The next one gets through, and the two messages are the wrong way round.
	rhea.pay(invoice)
	w.expect("nothing about the last one", at(rhea.get(path), "payment"), obj{"canPay": true})
	session = w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", true)
	early, signature := w.stripe.Event(session, "completed")
	w.stripe.Set(session, obj{"payment_status": "paid"})
	w.event(session, "async_payment_succeeded")
	w.expect("paid", priya.invoiceStatus(invoice), "paid")
	w.expect("late", w.hook(early, signature), 204)
	w.expect("still paid", priya.invoiceStatus(invoice), "paid")
	w.expect("not on its way", at(rhea.get(path), "arriving"), nil)
	w.expect("nothing to look at", priya.problems(), []string{})
}

// What somebody said would not come can come all the same.
func TestMoneyThatComesAfterAll(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", true)
	w.event(session, "completed")
	home := rhea.get("/api/portal/home")
	w.expect("to pay", at(home, "unpaidPence"), 0)
	w.expect("on its way", at(home, "arrivingPence"), 1000_00)
	w.travel("2026-05-06")
	w.work()
	id := at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
	priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "slow"}, 204)
	w.expect("said to have failed", at(priya.get("/api/invoices/"+invoice+"/payments"), 0, "dealtWithBy"), "Priya")
	w.expect("nothing left to look at", priya.problems(), []string{})
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "void"}, 204)
	w.stripe.Set(session, obj{"payment_status": "paid"})
	w.event(session, "async_payment_succeeded")
	w.expect("send it back", priya.problems(), []string{"void"})
	w.expect("nobody has yet", at(priya.get("/api/invoices/"+invoice+"/payments"), 0, "dealtWithBy"), nil)
}

// A page opened with the old key could not be followed with a new one.
func TestChangingTheKeyWhileSomebodyPays(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	change := func(want int) {
		t.Helper()
		priya.call("PUT", "/api/online-payment", obj{"enabled": true, "key": fakestripe.LiveKey, "webhookSecret": ""}, want)
	}
	rhea.pay(invoice)
	if _, err := w.pool.Exec(t.Context(), "UPDATE payments SET status = 'creating', session_id = NULL"); err != nil {
		t.Fatal(err)
	}
	change(409)
	w.now = w.now.Add(2 * time.Minute)
	w.work() // nobody ever had its address
	change(204)
}

func TestStripeIsAskedWhenItSaysNothing(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", false)
	w.stripe.Calls()
	w.work()
	w.expect("too soon", w.stripe.Calls(), nil)
	w.now = w.now.Add(3 * time.Minute)
	w.stripe.SetDown(true)
	w.work()
	w.expect("said why", strings.Contains(at(priya.get("/api/payment-status"), "problem").(string), "could not be reached"), true)
	w.expect("still unpaid", priya.invoiceStatus(invoice), "issued")
	said := at(rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409), "error").(string)
	w.expect("clients are told little", strings.Contains(said, "Stripe"), false)
	w.stripe.SetDown(false)
	w.now = w.now.Add(3 * time.Minute)
	w.work()
	w.expect("paid", priya.invoiceStatus(invoice), "paid")
	w.expect("fine again", at(priya.get("/api/payment-status"), "problem"), nil)
	w.stripe.Calls()
	w.now = w.now.Add(24 * time.Hour)
	w.work()
	w.expect("nothing left to ask", w.stripe.Calls(), nil)
}

// A warning goes away by itself once Stripe can be reached again.
func TestStripeComesBack(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	w.stripe.SetDown(true)
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	w.work()
	w.expect("still down", strings.Contains(str(priya.get("/api/payment-status")), "could not be reached"), true)
	w.stripe.SetDown(false)
	w.now = w.now.Add(16 * time.Minute)
	w.work()
	w.expect("fine again", at(priya.get("/api/payment-status"), "problem"), nil)

	// It can come back and say that something else is wrong.
	w.stripe.SetDown(true)
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	w.stripe.SetDown(false)
	w.stripe.Revoke(true)
	w.now = w.now.Add(16 * time.Minute)
	w.work()
	w.expect("a new problem", strings.Contains(str(priya.get("/api/payment-status")), "does not accept the key"), true)
}

// That Stripe answers about a page does not show that it opens new ones.
func TestStripeOpensNoMorePages(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	client, other := priya.issued(obj{"name": "Northfold"})
	ana := priya.contact(client, "ana@example.com")
	rhea.pay(invoice)
	w.stripe.Refuse(true)
	refused := func(when string, want bool) {
		t.Helper()
		w.expect(when, strings.Contains(str(priya.get("/api/payment-status")), "cannot currently make live charges"), want)
	}
	ana.call("POST", "/api/portal/invoices/"+other+"/pay", nil, 409)
	refused("managers are told", true)
	w.now = w.now.Add(3 * time.Minute)
	w.stripe.Calls()
	w.work()
	w.expect("asked about the open page", w.stripe.Calls(), []string{"GET"})
	refused("still", true)
	w.stripe.SetDown(true)
	ana.call("POST", "/api/portal/invoices/"+other+"/pay", nil, 409)
	w.stripe.SetDown(false)
	w.now = w.now.Add(16 * time.Minute)
	w.work()
	refused("after Stripe was away too", true)
	again := obj{"enabled": true, "key": "", "webhookSecret": ""}
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/online-payment", again, 409)
	w.stripe.Refuse(false)
	priya.call("PUT", "/api/online-payment", again, 204)
	refused("mended", false)
}

// Nobody waits for ever for money, even if Stripe can no longer be asked.
func TestSlowPaymentsAfterStripeIsLeft(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", true)
	w.event(session, "completed")
	priya.call("PUT", "/api/online-payment", obj{"enabled": false, "key": "", "webhookSecret": "", "remove": true}, 409)
	priya.call("PUT", "/api/online-payment", obj{"enabled": false, "key": "", "webhookSecret": ""}, 204)
	w.expect("nothing yet", str(priya.get("/api/payment-status")), str(obj{"payments": []obj{}}))
	w.stripe.Revoke(true)
	w.travel("2026-05-06")
	w.work()
	w.expect("told", priya.problems(), []string{"slow"})
	status := priya.get("/api/payment-status")
	w.expect("and why", strings.Contains(str(at(status, "unfollowed")), "does not accept the key"), true)
	w.expect("no way to pay again", at(status, "payments", 0, "canPay"), false)
	priya.call("POST", "/api/payments/"+at(status, "payments", 0, "id").(string)+"/dealt-with", obj{"problem": "slow"}, 204)
	w.expect("over", str(priya.get("/api/payment-status")), str(obj{"payments": []obj{}}))

	// Then nothing needs the keys.
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/online-payment", obj{"enabled": true, "key": "", "webhookSecret": "", "remove": true}, 422)
	priya.call("PUT", "/api/online-payment", obj{"enabled": false, "key": "", "webhookSecret": "", "remove": true}, 204)
	panel := priya.get("/api/online-payment")
	w.expect("removed", []any{at(panel, "hasKey"), at(panel, "hasSecret"), at(panel, "keyHint")}, []any{false, false, ""})
	priya.call("PUT", "/api/online-payment", obj{"enabled": true, "key": "", "webhookSecret": ""}, 422)
}

// The key is deleted in Stripe while somebody has a payment page open.
func TestAPageThatCannotBeFollowed(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	w.stripe.Revoke(true)
	w.now = w.now.Add(3 * time.Minute)
	w.work()
	off := obj{"enabled": false, "key": "", "webhookSecret": ""}
	priya.call("PUT", "/api/online-payment", off, 204)
	unfollowed := func(when string) {
		t.Helper()
		w.expect(when, strings.Contains(str(at(priya.get("/api/payment-status"), "unfollowed")), "does not accept the key"), true)
	}
	unfollowed("known at once")
	priya.call("PUT", "/api/online-payment", obj{"enabled": false, "key": "", "webhookSecret": fakestripe.Secret}, 204)
	unfollowed("a new signing secret shows nothing about the key")
	w.expect("it could still be paid", priya.problems(), []string{})
	w.now = w.now.Add(26 * time.Hour)
	w.work()
	w.expect("told", priya.problems(), []string{"unsure"})
	w.expect("on the invoice too", at(priya.get("/api/invoices/"+invoice+"/payments"), 0, "problem"), "unsure")
	id := at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
	off["remove"] = true
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/online-payment", off, 409)
	priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "unsure"}, 204)
	w.expect("nobody is told that it failed", at(rhea.get("/api/portal/home"), "invoices", 0, "paymentFailed"), nil)
	priya.call("PUT", "/api/online-payment", off, 204)

	// Not if Stripe can say what became of it.
	w.stripe.Revoke(false)
	priya.payOnline()
	rhea.call("POST", "/api/portal/login", obj{"email": "rhea@example.com", "password": password}, 200)
	rhea.pay(invoice)
	w.now = w.now.Add(26 * time.Hour)
	w.work()
	w.expect("it closed by itself", priya.problems(), []string{})
}

// Somebody says that nothing came of a payment, and then it turns out to be on
// its way.
func TestASlowPaymentThatWasGivenUp(t *testing.T) {
	for name, again := range map[string]bool{"nothing since": false, "another begun since": true} {
		t.Run(name, func(t *testing.T) {
			w, priya, rhea, _, invoice := owing(t)
			rhea.pay(invoice)
			first := w.stripe.Last()
			w.stripe.Revoke(true)
			w.now = w.now.Add(26 * time.Hour)
			w.work()
			id := at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
			priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "unsure"}, 204)
			w.stripe.Revoke(false)
			if again {
				rhea.call("POST", "/api/portal/login", obj{"email": "rhea@example.com", "password": password}, 200)
				rhea.pay(invoice)
			}
			w.stripe.Pay(first, "rhea@example.com", true)
			w.event(first, "completed")
			w.expect("on its way", at(priya.get("/api/invoices/"+invoice), "arriving") == true, !again)
			if !again {
				rhea.call("POST", "/api/portal/login", obj{"email": "rhea@example.com", "password": password}, 200)
				rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
			}
			w.stripe.Set(first, obj{"payment_status": "paid"})
			w.event(first, "async_payment_succeeded")
			w.expect("paid", priya.invoiceStatus(invoice), "paid")
			w.expect("nothing to look at", priya.problems(), []string{})
		})
	}
}

// A slow payment fails after a manager has marked the invoice as paid.
func TestAPaymentFailsAfterTheInvoiceWasMarked(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "rhea@example.com", true)
	w.event(session, "completed")
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "paid"}, 204)
	w.event(session, "async_payment_failed")
	w.expect("told", priya.problems(), []string{"marked"})
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "issued"}, 204)
	w.expect("that was what to do", priya.problems(), []string{})
}

// A webhook that stops working shows, as payments go through without it.
func TestAWebhookThatStops(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	w.event(w.stripe.Last(), "open")
	w.expect("fine", at(priya.get("/api/online-payment"), "missed"), false)
	w.stripe.Pay(w.stripe.Last(), "rhea@example.com", false)
	w.now = w.now.Add(3 * time.Minute)
	w.work()
	w.expect("paid", priya.invoiceStatus(invoice), "paid")
	w.expect("it may still come", at(priya.get("/api/online-payment"), "missed"), false)
	w.now = w.now.Add(6 * time.Minute)
	w.expect("it did not", at(priya.get("/api/online-payment"), "missed"), true)
	w.event(w.stripe.Last(), "completed")
	w.expect("it did after all", at(priya.get("/api/online-payment"), "missed"), false)
}

func TestAPageThatClosesByItself(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	first := rhea.pay(invoice)
	w.now = w.now.Add(61 * time.Minute)
	if second := rhea.pay(invoice); second == first {
		t.Error("the old page was handed out")
	}
	// Paid just before it closed, with no message: found out before another
	// page could take the money twice.
	w.stripe.Pay(w.stripe.Last(), "rhea@example.com", false)
	w.now = w.now.Add(61 * time.Minute)
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	w.expect("paid", priya.invoiceStatus(invoice), "paid")
}

func TestTurningOnlinePaymentOffWithPaymentsOpen(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	_, other := priya.issued(obj{"name": "Northfold"})
	ana := priya.contact(str(at(priya.get("/api/invoices/"+other), "clientId")), "ana@example.com")
	_ = ana
	rhea.pay(invoice)
	session := w.stripe.Last()
	set := func(want int, enabled bool, key string) {
		t.Helper()
		priya.call("PUT", "/api/online-payment", obj{"enabled": enabled, "key": key, "webhookSecret": ""}, want)
	}
	// Another account's key could not follow the payment.
	set(409, true, fakestripe.OtherKey)
	set(409, true, fakestripe.TestKey)
	set(204, true, fakestripe.LiveKey)

	w.stripe.Pay(session, "rhea@example.com", true)
	w.event(session, "completed")
	set(204, false, "")
	w.expect("unfinished", at(priya.get("/api/online-payment"), "unfinished"), 1)
	w.expect("still on its way", at(rhea.get("/api/portal/invoices/"+invoice), "arriving"), true)
	w.stripe.Set(session, obj{"payment_status": "paid"})
	w.event(session, "async_payment_succeeded")
	w.expect("paid, though it is off", priya.invoiceStatus(invoice), "paid")
	set(204, true, fakestripe.OtherKey) // nothing depends on the old one now

	// An open page is closed when it is turned off.
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "issued"}, 204)
	rhea.pay(invoice)
	set(204, false, "")
	w.stripe.Calls()
	w.work()
	w.expect("closed", w.stripe.Calls(), []string{"POST expire"})
}

// Going back to a backup forgets payments that Stripe knows of.
func TestMoneyThatIsNotOnRecord(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	rhea.pay(invoice)
	session := w.stripe.Last()
	if _, err := w.pool.Exec(t.Context(), "DELETE FROM payments"); err != nil {
		t.Fatal(err)
	}
	w.stripe.Pay(session, "rhea@example.com", false)
	w.event(session, "completed")
	w.event(session, "completed")
	w.expect("unpaid", priya.invoiceStatus(invoice), "issued")
	w.expect("somebody has to look", priya.problems(), []string{"unknown"})
	id := at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
	priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "unknown"}, 204)

	// And the other way round: a payment that Stripe does not know.
	rhea.pay(invoice)
	if _, err := w.pool.Exec(t.Context(), "UPDATE payments SET session_id = 'cs_gone' WHERE status = 'open'"); err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(3 * time.Minute)
	w.work()
	w.expect("lost", priya.problems(), []string{"lost"})
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	id = at(priya.get("/api/payment-status"), "payments", 0, "id").(string)
	priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": "lost"}, 204)
	rhea.pay(invoice)
}

func TestPayingAtTheSameTime(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	statuses := make(chan int, 6)
	for range 6 {
		go func() { statuses <- rhea.status("POST", "/api/portal/invoices/"+invoice+"/pay", "") }()
	}
	got := []int{}
	for range 6 {
		got = append(got, <-statuses)
	}
	if !slices.Contains(got, 200) || slices.ContainsFunc(got, func(s int) bool { return s != 200 && s != 409 }) {
		t.Errorf("got %v", got)
	}
	opened := slices.DeleteFunc(w.stripe.Calls(), func(c string) bool { return c != "POST" })
	w.expect("pages opened", len(opened), 1)
	_ = priya
}

func TestWhatCannotBePaidOnline(t *testing.T) {
	w, priya, rhea, client, invoice := owing(t)
	// The client's portal hides invoices.
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"invoices": false})}, 204)
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 404)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	// Too much for Stripe.
	if _, err := w.pool.Exec(t.Context(), "UPDATE invoice_lines SET amount_pence = 100000000"); err != nil {
		t.Fatal(err)
	}
	w.expect("no button", at(rhea.get("/api/portal/invoices/"+invoice), "payment"), nil)
	rhea.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)
	w.expect("Stripe was not asked", w.stripe.Calls(), nil)

	// A copy of the data that somebody is trying things on.
	copied, err := app.New(w.pool, app.Options{URL: address, SecretKey: strings.Repeat("test key ", 4), StripeOff: true, Stripe: w.stripe, Now: func() time.Time { return w.now }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.pool.Exec(t.Context(), "UPDATE invoice_lines SET amount_pence = 100000"); err != nil {
		t.Fatal(err)
	}
	rhea.pay(invoice)
	w.stripe.Calls()
	w.now = w.now.Add(time.Hour)
	if err := copied.Work(t.Context()); err != nil {
		t.Error(err)
	}
	w.expect("the copy asked nothing", w.stripe.Calls(), nil)
}

func TestEmailsSayThatAnInvoiceCanBePaid(t *testing.T) {
	w, priya, _, _, invoice := owing(t)
	smtp := priya.mail(nil)
	send := func() string {
		priya.call("POST", "/api/invoices/"+invoice+"/email", obj{"to": []string{"rhea@example.com"}, "message": "Hello"}, 204)
		return w.deliver(smtp)[0].Text
	}
	w.expect("with online payment", strings.Contains(send(), "View and pay:"), true)
	priya.call("PUT", "/api/online-payment", obj{"enabled": false, "key": "", "webhookSecret": ""}, 204)
	w.expect("without", strings.Contains(send(), "View invoice:"), true)
}

// A hidden invoice cannot be paid, and hiding one closes its payment page.
func TestPayingAHiddenInvoice(t *testing.T) {
	w, priya, rhea, _, invoice := owing(t)
	show := func(on bool) {
		t.Helper()
		priya.call("PUT", "/api/invoices/"+invoice+"/options", obj{"inPortal": on}, 204)
	}
	pay := "/api/portal/invoices/" + invoice + "/pay"
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Calls()
	show(false)
	rhea.call("POST", pay, nil, 404)
	w.work()
	w.expect("closed the page", w.stripe.Calls(), []string{"POST expire"})
	w.event(session, "expired")
	show(true)
	rhea.pay(invoice)

	// Paid just before it was hidden: the money is theirs all the same.
	w.stripe.Pay(w.stripe.Last(), "rhea@example.com", false)
	show(false)
	w.work()
	w.expect("status", priya.invoiceStatus(invoice), "paid")
	w.expect("problems", priya.problems(), []string{})
}

// Whatever stops payments on the server is said before a client finds out.
func TestManagersHearThatPaymentIsStopped(t *testing.T) {
	w, priya, _, _, _ := owing(t)
	var key []byte
	if err := w.pool.QueryRow(t.Context(), "SELECT api_key FROM stripe_settings").Scan(&key); err != nil {
		t.Fatal(err)
	}
	set := func(key []byte) {
		t.Helper()
		if _, err := w.pool.Exec(t.Context(), "UPDATE stripe_settings SET api_key = $1", key); err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(16 * time.Minute)
		w.work()
	}
	problem := func() string { return str(at(priya.get("/api/payment-status"), "problem")) }
	set([]byte("sealed with another key"))
	w.expect("said", strings.Contains(problem(), "HOURSETTLE_SECRET_KEY has changed"), true)
	set(key)
	w.expect("mended", problem(), str(nil))

	off, err := app.New(w.pool, app.Options{URL: address, SecretKey: strings.Repeat("test key ", 4), StripeOff: true, Stripe: w.stripe, Now: func() time.Time { return w.now }})
	if err != nil {
		t.Fatal(err)
	}
	status, err := off.PaymentStatus(t.Context())
	if err != nil || !strings.Contains(status.Problem, "HOURSETTLE_STRIPE is off") {
		t.Errorf("got %+v, %v", status, err)
	}
}
