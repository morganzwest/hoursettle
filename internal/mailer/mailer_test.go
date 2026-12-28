package mailer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/smtptest"
)

func message() Message {
	return Message{
		ID: "1.2@example.com", FromName: "Ridgeline, \"Consulting\"", From: "hours@ridgeline.example", ReplyTo: "accounts@ridgeline.example",
		To: "ruth@harbour.example", Subject: "Invoice 0012 för Harbour", Text: "Hello\n.\nBye", HTML: "<p>Hello</p>",
		Attachment: []byte("%PDF-"), AttachmentName: "Invoice 0012.pdf",
	}
}

func reason(t *testing.T, err error) Reason {
	t.Helper()
	p, ok := errors.AsType[*Problem](err)
	if !ok {
		t.Fatalf("%v is not a problem with the server", err)
	}
	return p.Reason
}

func TestSend(t *testing.T) {
	smtp := smtptest.New(t, "")
	server := Server{Host: smtp.Host, Port: smtp.Port, Security: None}
	if err := Send(t.Context(), server, message()); err != nil {
		t.Fatal(err)
	}
	got := smtp.Take()
	if len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	m := got[0]
	if m.To != "ruth@harbour.example" || m.Subject != "Invoice 0012 för Harbour" || strings.TrimSpace(m.Text) != "Hello\n.\nBye" ||
		!strings.Contains(m.HTML, "<p>Hello</p>") || string(m.Files["Invoice 0012.pdf"]) != "%PDF-" {
		t.Errorf("arrived as %+v", m)
	}
	if from, _ := m.Header.AddressList("From"); len(from) != 1 || from[0].Name != "Ridgeline, \"Consulting\"" {
		t.Errorf("from %v", m.Header["From"])
	}
	if m.Header.Get("Message-Id") != "<1.2@example.com>" || m.Header.Get("Reply-To") != "<accounts@ridgeline.example>" {
		t.Errorf("headers %v", m.Header)
	}

	for _, c := range []struct {
		command, reply string
		want           Reason
	}{
		{"RCPT", "550 no such person", Refused}, {"RCPT", "450 zebra", Busy}, {".", "554 spam", Refused}, {"DATA", "451 zebra", Busy},
		{"MAIL", "550 not from there", Unavailable}, {"EHLO", "421 closed", Unavailable},
	} {
		smtp.Answer(c.command, c.reply)
		smtp.Answer("HELO", map[bool]string{true: c.reply}[c.command == "EHLO"])
		err := Send(t.Context(), server, message())
		if err == nil || reason(t, err) != c.want {
			t.Errorf("%s %s: %v", c.command, c.reply, err)
		} else if strings.Contains(err.Error(), strings.SplitN(c.reply, " ", 2)[1]) {
			t.Errorf("%q repeats what the server said", err)
		}
		smtp.Answer(c.command, "")
	}
	smtp.Answer("HELO", "")

	// The server took it, then the line went dead. That is not a failure.
	smtp.HangUp(true)
	if err := Send(t.Context(), server, message()); err != nil || len(smtp.Take()) != 1 {
		t.Errorf("after hanging up: %v", err)
	}
	smtp.HangUp(false)

	// The server has it all and says nothing. It may have arrived, so it is not
	// tried again.
	smtp.Delay(time.Second)
	slow, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if err := Send(slow, server, message()); err == nil || reason(t, err) != Refused || !strings.Contains(err.Error(), "did not confirm") {
		t.Errorf("a silent server: %v", err)
	}
	smtp.Take()
	// Slow is not the same as silent.
	if err := Send(t.Context(), server, message()); err != nil || len(smtp.Take()) != 1 {
		t.Errorf("a slow server: %v", err)
	}
}

func TestSignIn(t *testing.T) {
	smtp := smtptest.New(t, "secret")
	server := Server{Host: smtp.Host, Port: smtp.Port, Security: STARTTLS, Username: "user", Password: "secret"}
	if err := Check(t.Context(), server); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a certificate nobody vouches for: %v", err)
	}
	roots = smtp.Roots
	defer func() { roots = nil }()
	if err := Send(t.Context(), server, message()); err != nil || len(smtp.Take()) != 1 {
		t.Fatal(err)
	}
	wrong := server
	wrong.Password = "guess"
	if err := Check(t.Context(), wrong); err == nil || err.Error() != "The server refused the username and password." {
		t.Errorf("a wrong password: %v", err)
	}
	wrong = server
	wrong.Security = None
	if err := Check(t.Context(), wrong); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Errorf("a password in the clear: %v", err)
	}
	wrong.Security = TLS
	if err := Check(t.Context(), wrong); err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Errorf("the wrong encryption: %v", err)
	}
}

func TestUnencryptedStaysClose(t *testing.T) {
	for host, ok := range map[string]bool{"127.0.0.1": true, "192.168.1.5": true, "10.0.0.2": true, "8.8.8.8": false, "2001:4860:4860::8888": false} {
		if err := Nearby(context.Background(), host); (err == nil) != ok {
			t.Errorf("%s: %v", host, err)
		}
	}
	if err := Check(t.Context(), Server{Host: "127.0.0.1", Port: 1, Security: None}); err == nil || reason(t, err) != Unavailable {
		t.Errorf("nobody listening: %v", err)
	}
}
