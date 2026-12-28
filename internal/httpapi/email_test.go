package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/smtptest"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

func emailSettings(smtp *smtptest.Server, changes obj) obj {
	in := obj{
		"enabled": true, "host": smtp.Host, "port": smtp.Port, "security": "none", "username": "", "fromName": "Marlow",
		"fromAddress": "hours@marlow.example", "replyTo": "", "copyTo": "", "reminders": false, "reminderDays": []int{3, 10, 21}, "reminderNote": "",
	}
	for k, v := range changes {
		in[k] = v
	}
	return in
}

// mail turns email on, and returns the server it goes to.
func (p *person) mail(changes obj) *smtptest.Server {
	p.w.t.Helper()
	smtp := smtptest.New(p.w.t, "")
	p.call("PUT", "/api/email", emailSettings(smtp, changes), 204)
	return smtp
}

// deliver does the background work, and returns what was sent. Links that
// somebody asked for take a few seconds.
func (w *world) deliver(smtp *smtptest.Server) []smtptest.Message {
	w.t.Helper()
	for range 2 {
		if err := w.app.Work(w.t.Context()); err != nil {
			w.t.Fatal(err)
		}
		w.now = w.now.Add(10 * time.Second)
	}
	return smtp.Take()
}

func recipients(messages []smtptest.Message) []string {
	out := []string{}
	for _, m := range messages {
		out = append(out, m.To)
	}
	return out
}

// secretIn finds the secret of the link in a message.
func (w *world) secretIn(m smtptest.Message) string {
	w.t.Helper()
	found := regexp.MustCompile(regexp.QuoteMeta(address)+`(?:/portal)?/join/(\w+)`).FindAllStringSubmatch(m.Text, -1)
	if len(found) != 1 || strings.Count(m.HTML, found[0][1]) != 3 {
		w.t.Fatalf("no link in %q", m.Text)
	}
	return found[0][1]
}

// issued makes a client with one issued invoice, due in 30 days.
func (p *person) issued(client obj) (id, invoice string) {
	p.w.t.Helper()
	id = p.add("/api/clients", client)
	project := p.call("POST", "/api/projects", obj{"name": "Site", "clientId": json.RawMessage(id), "fixedPrice": obj{"feePence": 1000_00, "start": "2026-01-01"}}, 200)
	agreement := str(at(project, "agreementId"))
	if agreement == "null" {
		for _, a := range p.get("/api/agreements").([]any) {
			if str(at(a, "clientId")) == id {
				agreement = str(at(a, "id"))
			}
		}
	}
	invoice = str(at(p.call("POST", "/api/agreements/"+agreement+"/invoice", nil, 200), "invoice", "id"))
	p.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
	return id, invoice
}

func TestEmailSettings(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	smtp := smtptest.New(t, "")
	w.expect("off at first", at(priya.get("/api/email"), "enabled"), false)
	w.expect("off at first", at(priya.get("/api/session"), "email"), false)
	priya.call("POST", "/api/invites", obj{"email": "sam@example.com", "role": "member", "send": true}, 409)
	w.expect("nobody invited", len(at(priya.get("/api/people"), "invites").([]any)), 0)

	for name, changes := range map[string]obj{
		"no server":                    {"host": ""},
		"no from address":              {"fromAddress": ""},
		"a bad address":                {"replyTo": "me"},
		"a line break in the name":     {"fromName": "Marlow\r\nBcc: x@example.com"},
		"an address with a path":       {"host": "example.com/x"},
		"no days":                      {"reminders": true, "reminderDays": []int{}},
		"four days":                    {"reminderDays": []int{1, 2, 3, 4}},
		"day zero":                     {"reminderDays": []int{0}},
		"a password nobody has given":  {"username": "user", "security": "starttls"},
		"some other kind of security":  {"security": "maybe"},
		"a port that cannot be a port": {"port": 70000},
	} {
		if at(priya.call("PUT", "/api/email", emailSettings(smtp, changes), 422), "error") == nil {
			t.Errorf("%s: no reason given", name)
		}
	}
	// It has to be able to connect.
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"port": 1}), 409)
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"host": "8.8.8.8"}), 409)

	priya.call("POST", "/api/email/test", emailSettings(smtp, obj{"enabled": false}), 204)
	got := smtp.Take()
	w.expect("a test goes to whoever asked", recipients(got), []string{"priya@example.com"})
	priya.call("PUT", "/api/email", emailSettings(smtp, nil), 204)
	w.expect("on", at(priya.get("/api/session"), "email"), true)

	// Off, a password can be kept. It is never shown, and is no use elsewhere.
	saved := emailSettings(smtp, obj{"enabled": false, "username": "user", "password": "hush-hush", "security": "starttls"})
	priya.call("PUT", "/api/email", saved, 204)
	panel := priya.get("/api/email")
	w.expect("has a password", at(panel, "hasPassword"), true)
	if strings.Contains(str(panel), "hush") {
		t.Error("the password was shown")
	}
	elsewhere := smtptest.New(t, "hush-hush")
	delete(saved, "password")
	for k, v := range map[string]any{"port": elsewhere.Port, "username": "someone", "security": "tls", "host": "127.0.0.1"} {
		changed := obj{}
		for a, b := range saved {
			changed[a] = b
		}
		changed[k] = v
		priya.call("POST", "/api/email/test", changed, 422)
		changed["enabled"] = true
		priya.call("PUT", "/api/email", changed, 422)
	}

	// Changing this needs a recent sign-in.
	w.travel("2026-04-04")
	priya.call("PUT", "/api/email", emailSettings(smtp, nil), 403)
	priya.call("POST", "/api/email/test", emailSettings(smtp, nil), 403)
}

func TestEmailCanBeBlocked(t *testing.T) {
	t.Parallel()
	pool, smtp := testdb.New(t), smtptest.New(t, "")
	key := strings.Repeat("test key ", 4)
	for _, c := range []struct {
		options app.Options
		blocked bool
	}{
		{app.Options{URL: address, SecretKey: key}, false},
		{app.Options{URL: address, SecretKey: key, EmailOff: true}, true},
		{app.Options{URL: address}, true},
		// The links would not work, but the mail server is on this machine too.
		{app.Options{SecretKey: key}, false},
	} {
		a, err := app.New(pool, c.options)
		if err != nil {
			t.Fatal(err)
		}
		if needs, _ := a.NeedsSetup(t.Context()); needs {
			if _, err := a.Setup(t.Context(), app.SetupInput{Company: "Marlow", Name: "Priya", Email: "priya@example.com", Password: password}); err != nil {
				t.Fatal(err)
			}
		}
		s := app.EmailSettings{Enabled: true, Host: smtp.Host, Port: int32(smtp.Port), Security: "none", FromName: "Marlow", FromAddress: "hours@marlow.example"}
		if err := a.UpdateEmail(t.Context(), s); (err != nil) != c.blocked {
			t.Errorf("%+v: %v", c.options, err)
		}
		if on, _, _ := a.EmailOn(t.Context()); on == c.blocked {
			t.Errorf("%+v: on is %v", c.options, on)
		}
	}
}

func TestLinksByEmail(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	smtp := priya.mail(nil)

	out := priya.call("POST", "/api/invites", obj{"email": "sam@example.com", "role": "member", "send": true}, 200)
	w.expect("the secret is only in the email", at(out, "secret"), "")
	got := w.deliver(smtp)
	w.expect("invited", recipients(got), []string{"sam@example.com"})
	w.expect("status", at(priya.get("/api/people"), "invites", 0, "emailStatus"), "sent")
	sam := w.visitor()
	sam.call("POST", "/api/links/"+w.secretIn(got[0]), obj{"name": "Sam", "password": password}, 200)

	// An invite cancelled or replaced before it went out is not sent.
	priya.call("POST", "/api/invites", obj{"email": "tom@example.com", "role": "member", "send": true}, 200)
	priya.call("POST", "/api/invites", obj{"email": "tom@example.com", "role": "manager", "send": true}, 200)
	w.expect("sent once", len(w.deliver(smtp)), 1)
	priya.call("POST", "/api/invites", obj{"email": "ann@example.com", "role": "member", "send": true}, 200)
	invites := at(priya.get("/api/people"), "invites").([]any)
	for _, i := range invites {
		priya.call("DELETE", "/api/invites/"+str(at(i, "id")), nil, 204)
	}
	w.expect("nothing sent", len(w.deliver(smtp)), 0)

	// An address that is refused says so.
	smtp.Answer("RCPT", "550 no")
	priya.call("POST", "/api/invites", obj{"email": "gone@example.com", "role": "member", "send": true}, 200)
	w.deliver(smtp)
	smtp.Answer("RCPT", "")
	w.expect("status", at(priya.get("/api/people"), "invites", 0, "emailStatus"), "failed")
	w.expect("reason", at(priya.get("/api/people"), "invites", 0, "emailProblem"), "The server refused the address (code 550).")

	// No secret stays behind.
	sent := priya.get("/api/email/sent")
	w.expect("failed", at(sent, "failed"), 1)
	w.expect("latest", at(sent, "emails", 0, "to"), "gone@example.com")
	w.expect("only failures", len(at(priya.get("/api/email/sent?status=failed"), "emails").([]any)), 1)
}

func TestForgottenPassword(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	stranger := w.visitor()
	stranger.call("POST", "/api/forgot", obj{"email": "sam@example.com"}, 409) // email is off
	sam := w.join(priya, "sam@example.com", "member")
	smtp := priya.mail(nil)
	ask := func(email string) []smtptest.Message {
		t.Helper()
		stranger.call("POST", "/api/forgot", obj{"email": email}, 204)
		return w.deliver(smtp)
	}

	w.expect("nobody has this address", len(ask("nobody@example.com")), 0)
	stranger.call("POST", "/api/forgot", obj{"email": "not an address"}, 422)
	// It goes to the address stored, however it was typed. A letter that only
	// looks the same is not the same.
	first := ask("SAM@example.com")
	w.expect("sent to", recipients(first), []string{"sam@example.com"})
	w.expect("asked again at once", len(ask("sam@example.com")), 0)
	w.expect("a lookalike", len(ask("ſam@example.com")), 0)
	w.now = w.now.Add(6 * time.Minute)
	second := ask("sam@example.com")
	w.expect("a little later", len(second), 1)

	// Asking does not cancel a link, but using one ends them all, and every
	// session.
	stranger.call("POST", "/api/links/"+w.secretIn(first[0]), obj{"name": "", "password": "another password"}, 200)
	stranger.call("GET", "/api/links/"+w.secretIn(second[0]), nil, 404)
	sam.call("GET", "/api/projects", nil, 401)
	total := 2
	for range 6 {
		w.now = w.now.Add(6 * time.Minute)
		total += len(ask("sam@example.com"))
	}
	w.expect("sent in a day", total, 5)

	// Nothing for an account that is off.
	w.travel("2026-04-04")
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": false}, 204)
	w.expect("an account that is off", len(ask("sam@example.com")), 0)
}

func TestForgottenPortalPassword(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	ruth := priya.contact(client, "ruth@harbour.example")
	other := priya.add("/api/clients", obj{"name": "Kestrel"})
	smtp := priya.mail(nil)

	// A link to a portal that is off would only disappoint.
	contact := obj{"name": "Kim", "email": "kim@kestrel.example", "send": true}
	priya.call("POST", "/api/clients/"+other+"/contacts", contact, 409)
	priya.call("PUT", "/api/clients/"+other+"/portal", obj{"enabled": true, "view": nil}, 204)
	priya.call("POST", "/api/clients/"+other+"/contacts", contact, 200)
	got := w.deliver(smtp)
	w.expect("invited", recipients(got), []string{"kim@kestrel.example"})
	invite := w.secretIn(got[0])

	stranger := w.visitor()
	w.expect("offered", at(stranger.get("/api/portal/session"), "email"), true)
	stranger.call("POST", "/api/portal/forgot", obj{"email": "kim@kestrel.example"}, 204)
	stranger.call("POST", "/api/portal/forgot", obj{"email": "priya@example.com"}, 204) // not a contact
	got = w.deliver(smtp)
	w.expect("sent to", recipients(got), []string{"kim@kestrel.example"})
	stranger.get("/api/portal/links/" + invite) // still works
	stranger.call("POST", "/api/portal/links/"+w.secretIn(got[0]), obj{"name": "Kim", "password": password}, 200)
	stranger.call("GET", "/api/portal/links/"+invite, nil, 404)

	// Asking twice cancels neither. A new link from staff cancels both.
	ask := func() string {
		t.Helper()
		w.now = w.now.Add(6 * time.Minute)
		stranger.call("POST", "/api/portal/forgot", obj{"email": "kim@kestrel.example"}, 204)
		return w.secretIn(w.deliver(smtp)[0])
	}
	first, second := ask(), ask()
	stranger.get("/api/portal/links/" + first)
	stranger.get("/api/portal/links/" + second)
	kim := str(at(priya.get("/api/clients/"+other+"/portal"), "contacts", 0, "id"))
	priya.call("POST", "/api/contacts/"+kim+"/link", nil, 200)
	stranger.call("GET", "/api/portal/links/"+first, nil, 404)
	stranger.call("GET", "/api/portal/links/"+second, nil, 404)

	ruth.get("/api/portal/home")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": nil}, 204)
	stranger.call("POST", "/api/portal/forgot", obj{"email": "ruth@harbour.example"}, 204)
	w.expect("the portal is off for them", len(w.deliver(smtp)), 0)
}

func TestInvoicesByEmail(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client, invoice := priya.issued(obj{"name": "Harbour", "contactName": "Ruth Ellis", "contactEmail": "ruth@harbour.example", "invoiceEmail": "accounts@harbour.example", "reference": "PO 5512"})
	path := "/api/invoices/" + invoice
	w.expect("off", at(priya.get(path+"/email"), "on"), false)
	priya.call("POST", path+"/email", obj{"to": []string{"x@example.com"}, "message": "Hello"}, 409)
	smtp := priya.mail(obj{"copyTo": "books@marlow.example", "replyTo": "accounts@marlow.example"})

	ready := priya.get(path + "/email")
	w.expect("to", at(ready, "to"), []string{"accounts@harbour.example"})
	w.expect("message", at(ready, "message"), "Hello,\n\nOur invoice for Site is attached.\n\nThank you,\nMarlow")
	for _, to := range [][]string{{}, {"nonsense"}, {"a@x.example", "b@x.example", "c@x.example", "d@x.example", "e@x.example", "f@x.example"}} {
		priya.call("POST", path+"/email", obj{"to": to, "message": "Hello"}, 422)
	}
	priya.call("POST", path+"/email", obj{"to": []string{"a@x.example"}, "message": " "}, 422)

	// Ruth can sign in to the portal, so only she gets the button.
	priya.contact(client, "ruth@harbour.example")
	mail := obj{"to": []string{"accounts@harbour.example", "ruth@harbour.example", "RUTH@harbour.example"}, "message": "Dear <b>all</b>,\n\nHere it is."}
	priya.call("POST", path+"/email", mail, 204)
	priya.call("POST", path+"/email", mail, 204) // a second click
	got := w.deliver(smtp)
	w.expect("sent to", recipients(got), []string{"accounts@harbour.example", "ruth@harbour.example", "books@marlow.example"})
	w.expect("subject", got[0].Subject, "Invoice 0001 from Marlow")
	for _, want := range []string{"Dear <b>all</b>,", "Invoice: 0001", "Amount due: £1,000.00", "Due: 2 May 2026", "Your reference: PO 5512"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("%q is not in %s", want, got[0].Text)
		}
	}
	if strings.Contains(got[0].HTML, "<b>all") || strings.Contains(got[0].HTML+got[0].Text, "oursettle ") {
		t.Errorf("the page says %s", got[0].HTML)
	}
	w.expect("reply to", got[0].Header.Get("Reply-To"), "<accounts@marlow.example>")
	if !bytes.HasPrefix(got[0].Files["Invoice 0001.pdf"], []byte("%PDF-")) {
		t.Errorf("attached %d files", len(got[0].Files))
	}
	link := address + "/portal/invoices/" + invoice
	if strings.Contains(got[0].Text, link) || !strings.Contains(got[1].Text, link) || strings.Contains(got[2].Text, link) {
		t.Error("the button went to the wrong people")
	}
	history := at(priya.get(path+"/email"), "history").([]any)
	w.expect("history", len(history), 3)
	w.expect("status", at(history, 0, "status"), "sent")

	// A void invoice does not go out, even if it was waiting to.
	priya.call("POST", path+"/email", mail, 204)
	priya.call("PUT", path+"/status", obj{"status": "void"}, 204)
	w.expect("void", len(w.deliver(smtp)), 0)
	priya.call("POST", path+"/email", mail, 409)

	// The PDF is for whoever may see the invoice.
	sam := w.join(priya, "sam@example.com", "member")
	sam.call("GET", path+"/pdf", nil, 403)
	res, err := priya.http.Get(address + path + "/pdf")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	w.expect("type", res.Header.Get("Content-Type"), "application/pdf")
	w.expect("name", res.Header.Get("Content-Disposition"), `attachment; filename="Invoice 0001.pdf"`)
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Error("not a PDF")
	}
}

func TestIssueAndEmail(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client, first := priya.issued(obj{"name": "Harbour"})
	w.expect("nobody to send it to", len(at(priya.get("/api/invoices/"+first+"/email"), "to").([]any)), 0)
	project := priya.call("POST", "/api/projects", obj{"name": "App", "clientId": json.RawMessage(client), "fixedPrice": obj{"feePence": 500_00, "start": "2026-01-01"}}, 200)
	_ = project
	var agreement string
	for _, a := range priya.get("/api/agreements").([]any) {
		if at(a, "name") == "App" {
			agreement = str(at(a, "id"))
		}
	}
	draft := "/api/invoices/" + str(at(priya.call("POST", "/api/agreements/"+agreement+"/invoice", nil, 200), "invoice", "id"))
	mail := obj{"revision": 0, "email": obj{"to": []string{"ruth@harbour.example"}, "message": "Here it is."}}

	// If it cannot be emailed, it is not issued either.
	priya.call("POST", draft+"/issue", mail, 409)
	smtp := priya.mail(nil)
	priya.call("POST", draft+"/issue", obj{"revision": 0, "email": obj{"to": []string{"?"}, "message": "Here it is."}}, 422)
	priya.call("POST", draft+"/email", mail["email"], 409)
	priya.call("GET", draft+"/pdf", nil, 409)
	w.expect("still a draft", at(priya.get(draft), "status"), "draft")

	priya.call("POST", draft+"/issue", mail, 204)
	got := w.deliver(smtp)
	w.expect("sent", len(got), 1)
	w.expect("subject", got[0].Subject, "Invoice 0002 from Marlow")
}

func TestMailServerTrouble(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	_, invoice := priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"})
	_, second := priya.issued(obj{"name": "Kestrel", "contactEmail": "kim@kestrel.example"})
	smtp := priya.mail(nil)
	send := func(id, to string) {
		t.Helper()
		priya.call("POST", "/api/invoices/"+id+"/email", obj{"to": []string{to}, "message": "Here it is."}, 204)
	}
	status := func() any { return at(priya.get("/api/email-status"), "problem") }

	// While the server refuses the sign-in, everything waits.
	smtp.Answer("MAIL", "535 no")
	send(invoice, "ruth@harbour.example")
	send(second, "kim@kestrel.example")
	w.expect("sent", len(w.deliver(smtp)), 0)
	if status() == nil {
		t.Error("nobody was told")
	}
	smtp.Answer("MAIL", "")
	w.expect("not tried again at once", len(w.deliver(smtp)), 0)
	w.now = w.now.Add(2 * time.Minute)
	w.expect("both go when it is back", len(w.deliver(smtp)), 2)
	w.expect("and the problem is over", status(), nil)

	// One bad address does not stop the rest.
	smtp.Answer("RCPT", "550 no")
	send(invoice, "ruht@harbour.example")
	w.deliver(smtp)
	smtp.Answer("RCPT", "")
	w.expect("failed", at(priya.get("/api/email-status"), "failed"), []obj{{"id": json.RawMessage(invoice), "number": 1}})
	w.expect("to send again", at(priya.get("/api/invoices/"+invoice+"/email"), "to"), []string{"ruht@harbour.example"})
	send(second, "kim@kestrel.example")
	w.expect("the next one goes", len(w.deliver(smtp)), 1)
	w.now = w.now.Add(time.Minute)
	send(invoice, "ruth@harbour.example")
	w.deliver(smtp)
	w.expect("sorted out", at(priya.get("/api/email-status"), "failed"), []int{})

	// One of two addresses is refused, whichever comes first.
	for i, to := range [][]string{{"ruht@harbour.example", "boss@harbour.example"}, {"boss@harbour.example", "ruht@harbour.example"}} {
		w.now = w.now.Add(time.Minute)
		smtp.Answer("RCPT <ruht", "550 no")
		priya.call("POST", "/api/invoices/"+invoice+"/email", obj{"to": to, "message": "Here it is."}, 204)
		w.expect("one arrives", recipients(w.deliver(smtp)), []string{"boss@harbour.example"})
		w.expect("failed "+str(i), len(at(priya.get("/api/email-status"), "failed").([]any)), 1)
		w.expect("only the one that failed", at(priya.get("/api/invoices/"+invoice+"/email"), "to"), []string{"ruht@harbour.example"})
	}
	smtp.Answer("RCPT <ruht", "")

	// Words corrected before it went replace the first ones.
	smtp.Answer("RCPT", "450 busy")
	send(invoice, "ruth@harbour.example")
	w.deliver(smtp)
	smtp.Answer("RCPT", "")
	priya.call("POST", "/api/invoices/"+invoice+"/email", obj{"to": []string{"ruth@harbour.example"}, "message": "Corrected."}, 204)
	got := w.deliver(smtp)
	if len(got) != 1 || !strings.Contains(got[0].Text, "Corrected.") {
		t.Errorf("sent %+v", got)
	}

	// The problem is over once the server answers, even with nothing to send.
	smtp.Answer("MAIL", "535 no")
	send(invoice, "ruth@harbour.example")
	w.deliver(smtp)
	smtp.Answer("MAIL", "")
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "void"}, 204)
	w.now = w.now.Add(10 * time.Minute)
	w.expect("nothing to send", len(w.deliver(smtp)), 0)
	w.expect("the problem is over", status(), nil)
	invoice, second = second, invoice

	// A busy server is tried again, less and less often, for a day.
	smtp.Answer("RCPT", "450 busy")
	send(invoice, "ruth@harbour.example")
	for range 100 {
		w.deliver(smtp)
		w.now = w.now.Add(15 * time.Minute)
	}
	smtp.Answer("RCPT", "")
	w.expect("given up", len(w.deliver(smtp)), 0)
	w.expect("status", at(priya.get("/api/invoices/"+invoice+"/email"), "history", 0, "status"), "failed")

	// Turning email off drops what is waiting, and says so.
	send(invoice, "ruth@harbour.example")
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"enabled": false}), 204)
	w.deliver(smtp)
	w.expect("why", at(priya.get("/api/invoices/"+invoice+"/email"), "history", 0, "problem"), "Email was turned off before it went.")
	w.expect("shown", len(at(priya.get("/api/email-status"), "failed").([]any)), 1)
	priya.call("PUT", "/api/email", emailSettings(smtp, nil), 204)
	w.expect("dropped", len(w.deliver(smtp)), 0)
}

func TestReminders(t *testing.T) {
	w := newWorld(t, "2026-04-01") // a Wednesday, so invoices are due on Friday 1 May
	priya := w.admin()
	client, invoice := priya.issued(obj{"name": "Harbour", "contactName": "Ruth", "contactEmail": "ruth@harbour.example"})
	path := "/api/invoices/" + invoice
	smtp := priya.mail(obj{"reminderNote": "Please quote the number."})
	on := func(day string) []smtptest.Message {
		t.Helper()
		w.travel(day)
		return w.deliver(smtp)
	}
	next := func() any { return at(priya.get(path+"/email"), "reminder") }
	signIn := func() {
		priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	}

	w.expect("off until turned on", len(on("2026-05-04")), 0)
	w.expect("off", next(), nil)
	signIn()
	reminders := emailSettings(smtp, obj{"reminders": true, "reminderNote": "Please quote the number."})
	priya.call("PUT", "/api/email", reminders, 204)

	// The first was due on day 3, a Monday, and that is today. Nobody has had a
	// chance to check it, so it is left out.
	w.expect("next", next(), obj{"state": "next", "on": "2026-05-11", "to": []string{"ruth@harbour.example"}})
	w.expect("not today", len(w.deliver(smtp)), 0)
	reminders["reminderDays"] = []int{4, 10, 21}
	priya.call("PUT", "/api/email", reminders, 204)
	w.expect("next", at(next(), "on"), "2026-05-05")
	got := on("2026-05-05")
	w.expect("first", recipients(got), []string{"ruth@harbour.example"})
	w.expect("subject", got[0].Subject, "Reminder: invoice 0001 from Marlow")
	for _, want := range []string{"Hello Ruth,", "was due on 1 May 2026, 4 days ago", "Please quote the number.", "Amount due: £1,000.00"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("%q is not in %s", want, got[0].Text)
		}
	}
	w.expect("attached", len(got[0].Files), 1)
	w.expect("not twice", len(w.deliver(smtp))+len(on("2026-05-06")), 0)

	// The second falls on Monday 11 May. It goes to whoever got the invoice
	// last, unless that was one of us.
	priya.call("POST", path+"/email", obj{"to": []string{"boss@harbour.example"}, "message": "Here it is."}, 204)
	w.expect("sent", len(w.deliver(smtp)), 1)
	priya.call("POST", path+"/email", obj{"to": []string{"priya@example.com"}, "message": "For me."}, 204)
	w.expect("sent", len(w.deliver(smtp)), 1)
	w.now = w.now.Add(time.Minute)
	priya.call("POST", path+"/email", obj{"to": []string{"hours@marlow.example"}, "message": "For the files."}, 204)
	w.expect("sent", len(w.deliver(smtp)), 1)
	w.expect("who gets it", at(next(), "to"), []string{"boss@harbour.example"})
	w.travel("2026-05-11")
	w.now = w.now.Add(-2 * time.Hour) // seven in the morning
	w.expect("too early", len(w.deliver(smtp)), 0)
	upcoming := priya.get("/api/email-status")
	w.expect("shown first", at(upcoming, "nextOn"), "2026-05-11")
	w.expect("shown first", at(upcoming, "next", 0, "to"), []string{"boss@harbour.example"})
	w.expect("how much", at(upcoming, "next", 0, "totalPence"), 1000_00)
	w.expect("second", recipients(on("2026-05-11")), []string{"boss@harbour.example"})

	// Stopped for this invoice, and started again after the third was due.
	priya.call("PUT", path+"/reminders", obj{"on": false}, 204)
	w.expect("stopped", at(next(), "state"), "stopped")
	w.expect("none", len(on("2026-05-22")), 0)
	w.travel("2026-05-25")
	priya.call("PUT", path+"/reminders", obj{"on": true}, 204)
	w.expect("missed ones are left out", len(w.deliver(smtp)), 0)
	w.expect("done", at(next(), "state"), "done")

	// Paused for a client.
	w.travel("2026-06-01")
	_, other := priya.issued(obj{"name": "Kestrel", "contactEmail": "kim@kestrel.example"}) // due 1 July
	_, nowhere := priya.issued(obj{"name": "Larch"})
	kestrel := obj{}
	for _, c := range priya.get("/api/clients").([]any) {
		if at(c, "name") == "Kestrel" {
			kestrel = obj{"name": "Kestrel", "contactEmail": "kim@kestrel.example", "active": true, "remindersPaused": true, "id": at(c, "id")}
		}
	}
	id := str(kestrel["id"])
	delete(kestrel, "id")
	priya.call("PUT", "/api/clients/"+id, kestrel, 204)
	w.expect("paused", len(on("2026-07-06")), 0)
	w.expect("paused", at(priya.get("/api/invoices/"+other+"/email"), "reminder", "state"), "paused")
	w.expect("no address", at(priya.get("/api/invoices/"+nowhere+"/email"), "reminder", "state"), "nowhere")
	kestrel["remindersPaused"] = false
	priya.call("PUT", "/api/clients/"+id, kestrel, 204)

	// Away for a while: only the latest goes. Never at a weekend.
	w.expect("a Saturday", len(on("2026-07-25")), 0)
	got = on("2026-07-27")
	w.expect("one, not two", recipients(got), []string{"kim@kestrel.example"})
	w.expect("that was the last", at(priya.get("/api/invoices/"+other+"/email"), "reminder", "state"), "done")

	// Emailed, or found to be unpaid after all, on a day that a reminder is
	// due. It would be one too many.
	w.travel("2026-08-03")
	_, late := priya.issued(obj{"name": "Oak", "contactEmail": "ola@oak.example"}) // due 2 September
	w.travel("2026-09-07")
	priya.call("POST", "/api/invoices/"+late+"/email", obj{"to": []string{"ola@oak.example"}, "message": "Here it is."}, 204)
	w.expect("only the invoice", len(w.deliver(smtp)), 1)
	w.travel("2026-09-14")
	priya.call("PUT", "/api/invoices/"+late+"/status", obj{"status": "paid"}, 204)
	priya.call("POST", "/api/invoices/"+late+"/email", obj{"to": []string{"ola@oak.example"}, "message": "Here it is."}, 204)
	got = w.deliver(smtp)
	if len(got) != 1 || strings.Contains(got[0].Text, "Amount due") || !strings.Contains(got[0].Text, "Paid: 14 September 2026") {
		t.Errorf("a paid invoice says %+v", got)
	}
	priya.call("PUT", "/api/invoices/"+late+"/status", obj{"status": "issued"}, 204)
	w.expect("not chased the same day", len(w.deliver(smtp)), 0)
	priya.call("PUT", "/api/invoices/"+late+"/status", obj{"status": "paid"}, 204)

	// Paid while one is waiting.
	w.travel("2026-10-01")
	_, paid := priya.issued(obj{"name": "Maple", "contactEmail": "mo@maple.example"}) // due 31 October
	smtp.Answer("RCPT", "450 busy")
	w.expect("waiting", len(on("2026-11-05")), 0)
	smtp.Answer("RCPT", "")
	priya.call("PUT", "/api/invoices/"+paid+"/status", obj{"status": "paid"}, 204)
	w.now = w.now.Add(time.Hour)
	w.expect("never sent", len(w.deliver(smtp)), 0)
	_ = client

	preview := priya.call("POST", "/api/email/reminders", obj{"days": []int{10, 3}, "note": "Be quick."}, 200)
	w.expect("days", []any{at(preview, 0, "day"), at(preview, 1, "day")}, []int{3, 10})
	if text := at(preview, 1, "text").(string); !strings.Contains(text, "10 days ago") || !strings.Contains(text, "Be quick.") {
		t.Errorf("the preview says %s", text)
	}
}

// The ways a reminder could still go to somebody who should not get it today.
func TestRemindersAreNotSentByMistake(t *testing.T) {
	w := newWorld(t, "2026-04-01")
	priya := w.admin()
	smtp := priya.mail(obj{"reminders": true})
	_, invoice := priya.issued(obj{"name": "Harbour", "contactEmail": "ruth@harbour.example"}) // due Friday 1 May
	path := "/api/invoices/" + invoice
	email := func(to ...string) {
		t.Helper()
		w.now = w.now.Add(time.Minute)
		priya.call("POST", path+"/email", obj{"to": to, "message": "Here it is."}, 204)
	}

	// One address is refused, so the invoice goes to another instead. The next
	// reminder is for everybody who got it.
	smtp.Answer("RCPT <ruht", "550 no")
	email("boss@harbour.example", "ruht@harbour.example")
	w.deliver(smtp)
	smtp.Answer("RCPT <ruht", "")
	email("ruth@harbour.example")
	w.deliver(smtp)
	to := func() any { return at(priya.get(path+"/email"), "reminder", "to") }
	w.expect("both", to(), []string{"boss@harbour.example", "ruth@harbour.example"})
	email("accounts@harbour.example")
	w.deliver(smtp)
	w.expect("only the last, as nothing went wrong before it", to(), []string{"accounts@harbour.example"})

	// Emailed while a reminder is waiting for a busy server.
	w.travel("2026-05-04")
	smtp.Answer("RCPT", "450 busy")
	w.expect("waiting", len(w.deliver(smtp)), 0)
	smtp.Answer("RCPT", "")
	email("ruth@harbour.example")
	w.now = w.now.Add(time.Hour)
	got := w.deliver(smtp)
	if len(got) != 1 || got[0].Subject != "Invoice 0001 from Marlow" {
		t.Errorf("sent %+v", got)
	}

	// The days change while one is waiting.
	w.travel("2026-05-11")
	smtp.Answer("RCPT", "450 busy")
	w.expect("waiting", len(w.deliver(smtp)), 0)
	smtp.Answer("RCPT", "")
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"reminders": true, "reminderDays": []int{3, 11, 21}}), 204)
	w.now = w.now.Add(time.Hour)
	w.expect("not today", len(w.deliver(smtp)), 0)

	// A restored backup, with email held back until payments are up to date.
	options := app.Options{URL: address, SecretKey: strings.Repeat("test key ", 4), Now: func() time.Time { return w.now }}
	held, open := options, options
	held.EmailOff = true
	work := func(o app.Options) int {
		t.Helper()
		a, err := app.New(w.pool, o)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Work(t.Context()); err != nil {
			t.Fatal(err)
		}
		return len(smtp.Take())
	}
	w.travel("2026-05-12")
	smtp.Answer("RCPT", "450 busy")
	w.expect("waiting", len(w.deliver(smtp)), 0)
	smtp.Answer("RCPT", "")
	w.travel("2026-05-22")
	w.expect("held back", work(held), 0)
	w.expect("still nothing on the day it is let go", work(open), 0)
	w.travel("2026-05-25")
	w.expect("the one that was due meanwhile is left out", work(open), 0)
}

// Mail that waits is not kept for ever, nor its secrets, if email is blocked.
func TestLinksThatNoLongerWork(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	priya.contact(client, "ruth@harbour.example")
	sam := w.join(priya, "sam@example.com", "member")
	smtp := priya.mail(nil)
	ruth := str(at(priya.get("/api/clients/"+client+"/portal"), "contacts", 0, "id"))

	link := func() {
		t.Helper()
		priya.call("POST", "/api/contacts/"+ruth+"/link", obj{"send": true}, 200)
		priya.call("POST", "/api/people/"+str(sam.id)+"/reset", obj{"send": true}, 200)
	}
	link()
	w.expect("both go", len(w.deliver(smtp)), 2)
	link()
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": nil}, 204)
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": false}, 204)
	w.expect("neither goes", len(w.deliver(smtp)), 0)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	w.expect("and somebody is told", at(priya.get("/api/clients/"+client+"/portal"), "contacts", 0, "emailProblem"), "The portal was off when it was due to go.")

	// Turning an account off and on again does not bring back an old link.
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": true}, 204)
	secret := str(at(priya.call("POST", "/api/people/"+str(sam.id)+"/reset", nil, 200), "secret"))
	secret = strings.Trim(secret, `"`)
	w.visitor().get("/api/links/" + secret)
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": false}, 204)
	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": true}, 204)
	w.visitor().call("GET", "/api/links/"+secret, nil, 404)

	priya.call("POST", "/api/invites", obj{"email": "tom@example.com", "role": "member", "send": true}, 200)
	a, err := app.New(w.pool, app.Options{URL: address, Now: func() time.Time { return w.now }}) // the key is gone
	if err != nil {
		t.Fatal(err)
	}
	if status, err := a.EmailStatus(t.Context()); err != nil || !strings.Contains(status.Problem, "HOURSETTLE_SECRET_KEY") {
		t.Errorf("managers see %+v, %v", status, err)
	}
	if err := a.Work(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.expect("told", at(priya.get("/api/people"), "invites", 0, "emailProblem"), "Email was off on the server.")
	var secrets int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM emails WHERE secret IS NOT NULL").Scan(&secrets); err != nil || secrets != 0 {
		t.Errorf("%d secrets kept, %v", secrets, err)
	}
}

// With passwords off, a link to choose one would lead nowhere. With a changed
// secret key, everybody who can do something about it is told.
func TestEmailWithoutPasswords(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	smtp := priya.mail(nil)
	if _, err := w.pool.Exec(t.Context(), "UPDATE auth_settings SET password_on = false, saml_on = true, saml_metadata = 'x'"); err != nil {
		t.Fatal(err)
	}
	priya.call("POST", "/api/people/"+str(priya.id)+"/reset", obj{"send": true}, 409)
	w.visitor().call("POST", "/api/forgot", obj{"email": "priya@example.com"}, 204)
	got := w.deliver(smtp)
	if len(got) != 1 || got[0].Subject != "Signing in to Hoursettle" || strings.Contains(got[0].Text, "/join/") {
		t.Errorf("sent %+v", got)
	}

	if _, err := w.pool.Exec(t.Context(), "UPDATE email_settings SET username = 'user', password = 'nonsense', security = 'starttls'"); err != nil {
		t.Fatal(err)
	}
	priya.call("POST", "/api/invites", obj{"email": "sam@example.com", "role": "member", "send": true}, 200)
	w.expect("none sent", len(w.deliver(smtp)), 0)
	if problem, _ := at(priya.get("/api/email-status"), "problem").(string); !strings.Contains(problem, "HOURSETTLE_SECRET_KEY has changed") {
		t.Errorf("the problem is %q", problem)
	}
	off := emailSettings(smtp, obj{"enabled": false, "username": "user", "security": "starttls"})
	priya.call("PUT", "/api/email", off, 204)
	w.expect("told that it never went", at(priya.get("/api/people"), "invites", 0, "emailStatus"), "failed")
}
