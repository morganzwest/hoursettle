package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/bookstest"
)

// owed is an invoice for £1,200 in the accounts that Ana can pay online, with
// number 0001.
func (o *office) owed() (ana *person, invoice string) {
	o.t.Helper()
	o.ready()
	ana, invoice = o.sent("Harbour", "ana@example.com")
	o.priya.payOnline()
	return ana, invoice
}

func (o *office) sent(name, email string) (contact *person, invoice string) {
	o.t.Helper()
	client, invoice := o.priya.issued(obj{"name": name})
	contact = o.priya.contact(client, email)
	o.priya.call("POST", "/api/invoices/"+invoice+"/books", obj{"addClient": true}, 204)
	o.work()
	o.state("sent", invoice, "issued sent unpaid")
	return contact, invoice
}

func (o *office) canPay(ana *person, invoice string) bool {
	o.t.Helper()
	can, _ := at(ana.get("/api/portal/invoices/"+invoice), "payment", "canPay").(bool)
	return can
}

// It is paid in the accounts while somebody has the payment page open.
func TestPaidInTheAccountsWhilePayingOnline(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		session := o.stripe.Last()
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, "2026-04-02" })
		o.stripe.Calls()
		o.priya.call("POST", "/api/books/check", nil, 204)
		o.state("paid there", invoice, "paid sent paid")
		o.work()
		if calls := o.stripe.Calls(); !slices.Contains(calls, "POST expire") {
			t.Errorf("the page was not closed: %v", calls)
		}
		o.event(session, "expired")
		o.expect("nothing to look at", o.priya.problems(), []string{})
	})
}

// A payment that takes days is on its way, and it is paid in the accounts too.
func TestPaidInTheAccountsAndOnline(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		session := o.stripe.Last()
		o.stripe.Pay(session, "ana@example.com", true)
		o.event(session, "completed")
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.later(61 * time.Minute)
		o.state("paid there", invoice, "paid sent paid")
		o.stripe.Set(session, obj{"payment_status": "paid"})
		o.event(session, "async_payment_succeeded")
		o.expect("somebody has to send one back", o.priya.problems(), []string{"twice"})
		o.dealWith("twice")

		// The accounts take theirs back, so the money from Stripe is what is left,
		// unless that is what was sent back.
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 0 })
		o.later(61 * time.Minute)
		o.state("still paid", invoice, "paid sent unpaid")
		o.expect("not asked for again", o.canPay(ana, invoice), false)
		o.expect("somebody has to look", o.priya.problems(), []string{"removed"})
		o.mark(invoice, "issued", 204)
		o.expect("that was what to do", o.priya.problems(), []string{})
		o.expect("owed after all", o.canPay(ana, invoice), true)
		o.mark(invoice, "paid", 204)
		o.expect("and that stays so", o.priya.problems(), []string{})
	})
}

// A bookkeeper takes a payment out and types it in again.
func TestPaymentTypedInAgain(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		session := o.stripe.Last()
		o.stripe.Pay(session, "ana@example.com", true)
		o.event(session, "completed")
		there := func(paid bool) {
			o.there.Change("0001", func(i *bookstest.Invoice) {
				if i.Paid = 0; paid {
					i.Paid = i.Total
				}
			})
			o.later(61 * time.Minute)
		}
		there(true)
		o.stripe.Set(session, obj{"payment_status": "paid"})
		o.event(session, "async_payment_succeeded")
		o.dealWith("twice")
		there(false)
		o.expect("removed", o.priya.problems(), []string{"removed"})
		there(true)
		o.expect("twice again", o.priya.problems(), []string{"twice"})
		there(false)
		o.dealWith("removed")
		there(true)
		o.expect("and again", o.priya.problems(), []string{"twice"})
		o.state("paid all along", invoice, "paid sent paid")
	})
}

// Somebody dealt with the accounts' payment being removed, and the one from
// Stripe is typed in there since.
func TestTypedInFromStripeAfterwards(t *testing.T) {
	for day, want := range map[string][]string{"2026-04-02": {}, "2026-04-01": {"twice"}} {
		t.Run(day, func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				ana, invoice := o.owed()
				ana.pay(invoice)
				session := o.stripe.Last()
				o.stripe.Pay(session, "ana@example.com", true)
				o.event(session, "completed")
				there := func(day string) {
					o.there.Change("0001", func(i *bookstest.Invoice) {
						if i.Paid, i.PaidOn = 0, ""; day != "" {
							i.Paid, i.PaidOn = i.Total, day
						}
					})
					o.later(61 * time.Minute)
				}
				there("2026-04-01")
				o.stripe.Set(session, obj{"payment_status": "paid"})
				o.event(session, "async_payment_succeeded")
				o.dealWith("twice")
				there("")
				o.dealWith("removed")
				there(day)
				o.state("paid all along", invoice, "paid sent paid")
				o.expect("to look at", o.priya.problems(), want)
			})
		})
	}
}

// It was marked as unpaid by mistake, then as paid, and the client paid by bank
// as well. Nobody can tell which is right, but the log has all of it.
func TestPaidInTheAccountsAfterAMistake(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		o.stripe.Pay(o.stripe.Last(), "ana@example.com", false)
		o.event(o.stripe.Last(), "completed")
		o.mark(invoice, "issued", 204)
		o.mark(invoice, "paid", 204)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, "2026-04-02" })
		o.later(61 * time.Minute)
		o.state("paid", invoice, "paid sent paid")
		if log := str(o.priya.get("/api/activity")); !strings.Contains(log, "was marked as not counting before") {
			t.Errorf("not in the log: %s", log)
		}
	})
}

// It was paid by bank while a slow payment was on its way.
func TestPaidByBankDuringASlowPayment(t *testing.T) {
	for day, want := range map[string][]string{"2026-04-02": {}, "2026-04-04": {"twice"}, "2026-04-06": {}} {
		t.Run(day, func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				ana, invoice := o.owed()
				ana.pay(invoice)
				session := o.stripe.Last()
				o.stripe.Pay(session, "ana@example.com", true)
				o.event(session, "completed")
				o.later(4 * 24 * time.Hour)
				o.stripe.Set(session, obj{"payment_status": "paid"})
				o.event(session, "async_payment_succeeded")
				o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, day })
				o.later(61 * time.Minute)
				o.state("paid", invoice, "paid sent paid")
				o.expect("to look at", o.priya.problems(), want)
			})
		})
	}
}

// dealWith deals with the only payment there is to look at.
func (o *office) dealWith(problem string) {
	o.t.Helper()
	id := at(o.priya.get("/api/payment-status"), "payments", 0, "id").(string)
	o.priya.call("POST", "/api/payments/"+id+"/dealt-with", obj{"problem": problem}, 204)
	o.expect("dealt with", o.priya.problems(), []string{})
}

// The accounts are read after it was paid online, and say when they were paid.
func TestPaidOnlineAfterTheAccounts(t *testing.T) {
	for name, c := range map[string]struct {
		day  string
		want []string
	}{"typed in from Stripe": {"2026-04-02", []string{}}, "paid by bank the day before": {"2026-04-01", []string{"twice"}}} {
		t.Run(name, func(t *testing.T) {
			eachService(t, "2026-04-02", func(o *office) {
				ana, invoice := o.owed()
				ana.pay(invoice)
				o.stripe.Pay(o.stripe.Last(), "ana@example.com", false)
				o.event(o.stripe.Last(), "completed")
				o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, c.day })
				o.priya.call("POST", "/api/books/check", nil, 204)
				o.state("paid", invoice, "paid sent paid")
				o.expect("to look at", o.priya.problems(), c.want)
			})
		})
	}
}

// Money that was sent back does not keep an invoice paid.
func TestRefundedAndThenPaidInTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		o.stripe.Pay(o.stripe.Last(), "ana@example.com", false)
		o.event(o.stripe.Last(), "completed")
		o.mark(invoice, "issued", 204)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, "2026-04-02" })
		o.later(61 * time.Minute)
		o.state("paid by bank", invoice, "paid sent paid")
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 0 })
		o.later(61 * time.Minute)
		o.state("which bounced", invoice, "issued sent unpaid")
		o.expect("in case it was never sent back", o.priya.problems(), []string{"unpaid"})
		ana.pay(invoice)
		o.stripe.Pay(o.stripe.Last(), "ana@example.com", false)
		o.event(o.stripe.Last(), "completed")
		o.expect("no longer, once it is paid", o.priya.problems(), []string{})
	})
}

// One that is partly paid in the accounts is not offered online, as the page
// would ask for all of it.
func TestPartPaidInTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		o.expect("at first", o.canPay(ana, invoice), true)
		ana.pay(invoice)
		session := o.stripe.Last()
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 400_00 })
		o.priya.call("POST", "/api/books/check", nil, 204)
		o.expect("not now", o.canPay(ana, invoice), false)
		ana.call("POST", "/api/portal/invoices/"+invoice+"/pay", nil, 409)

		// Somebody paid just before the page was closed.
		o.stripe.Pay(session, "ana@example.com", false)
		o.work()
		o.state("paid here", invoice, "paid sent unpaid")
		o.expect("too much came", o.priya.problems(), []string{"part"})
		o.dealWith("part")
	})
}

func TestPartPaymentTakenBackInTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 400_00 })
		o.later(61 * time.Minute)
		o.expect("not now", o.canPay(ana, invoice), false)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 0 })
		o.later(61 * time.Minute)
		o.expect("once it is all owed", o.canPay(ana, invoice), true)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 400_00 })
		o.later(61 * time.Minute)
		o.priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
		o.priya.call("DELETE", "/api/accounting/connection", nil, 204)
		o.expect("not once the accounts are disconnected", o.canPay(ana, invoice), false)
	})
}

// Money from Stripe is not forgotten because the accounts take back what
// somebody typed in there, or the client would be asked for it again.
func TestPaidOnlineStaysPaid(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		o.stripe.Pay(o.stripe.Last(), "ana@example.com", false)
		o.event(o.stripe.Last(), "completed")
		o.state("paid", invoice, "paid sent unpaid")
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.later(61 * time.Minute)
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid = 0 })
		o.later(61 * time.Minute)
		o.state("still paid", invoice, "paid sent unpaid")
		if !strings.Contains(str(o.priya.get("/api/activity?area=billing")), "It was paid online, so it stays paid here") {
			t.Error("nobody is told")
		}
		o.expect("and not asked for", o.canPay(ana, invoice), false)
	})
}

// Voiding is done in the accounts first, which takes a moment.
func TestVoidingWhileSomebodyPaysOnline(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		ana, invoice := o.owed()
		ana.pay(invoice)
		session := o.stripe.Last()
		o.stripe.Pay(session, "ana@example.com", false)
		o.there.Meanwhile(bookstest.Voiding, func() { o.event(session, "completed") })
		o.mark(invoice, "void", 204)
		o.state("void in both", invoice, "void sent void")
		o.expect("the money has to go back", o.priya.problems(), []string{"void"})

		// One that is paid in the accounts is not voided, and its page is closed.
		bo, other := o.sent("Quay", "bo@example.com")
		bo.pay(other)
		o.there.Change("0002", func(i *bookstest.Invoice) { i.Paid = i.Total })
		o.mark(other, "void", 409)
		o.expect("still owed until payments are checked", o.status(other), "issued")
		o.later(61 * time.Minute)
		o.expect("paid", o.status(other), "paid")

		// The page closes once it is void.
		o.priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
		cy, third := o.sent("Mill", "cy@example.com")
		cy.pay(third)
		o.mark(third, "void", 204)
		o.stripe.Calls()
		o.work()
		if calls := o.stripe.Calls(); !slices.Contains(calls, "POST expire") {
			t.Errorf("the page was not closed: %v", calls)
		}
		cy.call("POST", "/api/portal/invoices/"+third+"/pay", nil, 404)
	})
}

// A payment tells other programs, once, that the invoice is paid.
func TestPaymentsAreAnnounced(t *testing.T) {
	w, r := hooked(t, "2026-04-02")
	priya := w.admin()
	priya.call("POST", "/api/webhooks", obj{"url": r.URL + "/hook", "events": []string{"invoice.paid"}}, 200)
	client, invoice := priya.issued(obj{"name": "Harbour"})
	ana := priya.contact(client, "ana@example.com")
	priya.payOnline()
	ana.pay(invoice)
	w.stripe.Pay(w.stripe.Last(), "ana@example.com", false)
	w.event(w.stripe.Last(), "completed")
	w.event(w.stripe.Last(), "completed")
	w.work()
	n := 0
	for _, m := range at(priya.get("/api/webhooks/"+str(at(priya.get("/api/webhooks"), 0, "id"))+"/messages"), "messages").([]any) {
		if at(m, "event") == "invoice.paid" {
			n++
		}
	}
	w.expect("told once", n, 1)
}

// What people cost, profit and online payment are for people who sign in. A
// key finds none of it, whatever it may do.
func TestKeysSeeNoCosts(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	_, invoice := priya.issued(obj{"name": "Quay"})
	_, project := harbour(priya, obj{}, priya)
	priya.costs(priya, 43_21)
	priya.add("/api/time", entry(project, "2026-04-01", 60))
	all := priya.key("All", "clients", "clients:change", "time", "time:change", "invoices", "invoices:change")
	for _, path := range []string{"/profit?from=2026-01&to=2026-04", "/costs", "/online-payment", "/payment-status", "/invoices/" + invoice + "/payments", "/extra"} {
		if got, _ := all.status("GET", "/api"+path, nil); got != 401 {
			t.Errorf("GET /api%s with a key: %d", path, got)
		}
		if got, _ := all.status("GET", "/v1"+path, nil); got != 404 {
			t.Errorf("GET /v1%s: %d", path, got)
		}
	}
	for _, path := range []string{"clients", "projects", "people", "time?from=2026-04-01&to=2026-04-30", "agreements", "invoices", "invoices/" + invoice} {
		said := strings.ToLower(str(all.get("/v1/" + path)))
		for _, word := range []string{"4321", "cost", "profit", "stripe"} {
			if strings.Contains(said, word) {
				t.Errorf("/v1/%s says %q", path, word)
			}
		}
	}
}

// A deposit can be dated before its invoice. It was paid as fast as can be, and
// must not make the others look faster.
func TestADepositBeforeTheInvoice(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		_, invoice := o.owed()
		o.there.Change("0001", func(i *bookstest.Invoice) { i.Paid, i.PaidOn = i.Total, "2026-03-12" })
		o.later(61 * time.Minute)
		o.state("paid", invoice, "paid sent paid")
		o.expect("its own date", at(o.priya.get("/api/invoices/"+invoice), "paidOn"), "2026-03-12")
		o.expect("days to pay", at(o.priya.get("/api/reports/invoices?from=2026-04-01&to=2026-04-30"), "daysToPay"), 0)
	})
}
