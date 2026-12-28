// Package mailer sends email through an SMTP server.
package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"time"

	"github.com/wneessen/go-mail"
	"github.com/wneessen/go-mail/smtp"
)

// How the connection is encrypted.
const (
	STARTTLS = "starttls" // starts in the clear and then must encrypt
	TLS      = "tls"
	None     = "none" // only for a server on the same machine or private network
)

// Server is where mail goes out.
type Server struct {
	Host     string
	Port     int
	Security string
	Username string // empty for a server that needs no sign-in
	Password string
}

// Message is one email to one address.
type Message struct {
	ID       string // the same each time it is tried, so copies can be spotted
	FromName string
	From     string
	ReplyTo  string // empty for the from address
	To       string
	Subject  string
	Text     string
	HTML     string
	// Attachment is a PDF, if there is one.
	Attachment     []byte
	AttachmentName string
}

// Reason says what a failure means for the rest of the mail.
type Reason int

const (
	// Unavailable means the server cannot be used, so nothing will get through.
	Unavailable Reason = iota
	// Busy means this message may get through later.
	Busy
	// Refused means this message never will.
	Refused
)

// Problem is a failure, in words for whoever looks after the mail server. It
// leaves out what the server itself said, which could be anything. Cause is
// for the server's log.
type Problem struct {
	Reason  Reason
	Message string
	Cause   error
}

func (p *Problem) Error() string { return p.Message }
func (p *Problem) Unwrap() error { return p.Cause }

const (
	step = 15 * time.Second // to connect and sign in
	// Patience is how long the server may take over one message. Some check it
	// for viruses before they answer, and giving up first would send it again.
	Patience = 2 * time.Minute
)

// roots are the certificate authorities to trust. Nil means the system's.
var roots *x509.CertPool

// session is a connection that is ready to send.
type session struct {
	client *mail.Client
	smtp   *smtp.Client
}

func (s session) close() {
	_ = s.smtp.UpdateDeadline(5 * time.Second)
	_ = s.client.CloseWithSMTPClient(s.smtp) // however it says goodbye
}

func connect(ctx context.Context, s Server) (session, error) {
	options := []mail.Option{
		mail.WithPort(s.Port), mail.WithTimeout(step),
		mail.WithTLSConfig(&tls.Config{ServerName: s.Host, RootCAs: roots, MinVersion: tls.VersionTLS12}),
	}
	switch s.Security {
	case TLS:
		options = append(options, mail.WithSSL())
	case STARTTLS:
		options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
	default:
		if err := Nearby(ctx, s.Host); err != nil {
			return session{}, err
		}
		if s.Username != "" {
			return session{}, &Problem{Message: "A password can only be sent over an encrypted connection."}
		}
		options = append(options, mail.WithTLSPolicy(mail.NoTLS))
	}
	if s.Username != "" {
		options = append(options, mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover), mail.WithUsername(s.Username), mail.WithPassword(s.Password))
	}
	client, err := mail.NewClient(s.Host, options...)
	if err != nil {
		return session{}, &Problem{Message: "Check the server's name and port.", Cause: err}
	}
	conn, err := client.DialToSMTPClientWithContext(ctx)
	if err != nil {
		return session{}, &Problem{Message: explain(s, err), Cause: err}
	}
	return session{client, conn}, nil
}

// explain says why the server could not be used.
func explain(s Server, err error) string {
	var (
		dns         *net.DNSError
		certificate *tls.CertificateVerificationError
		record      tls.RecordHeaderError
		reply       *textproto.Error
	)
	timeout, isNet := errors.AsType[net.Error](err)
	switch {
	case errors.As(err, &dns):
		return fmt.Sprintf("There is no server called %s.", s.Host)
	case errors.As(err, &certificate):
		return "The server's certificate is not one this computer trusts."
	case errors.As(err, &record):
		return "The server did not answer with TLS. Check the encryption and the port."
	case errors.As(err, &reply) && reply.Code/10 == 53, errors.Is(err, mail.ErrPlainAuthNotSupported), errors.Is(err, mail.ErrNoSupportedAuthDiscovered):
		return "The server refused the username and password."
	case errors.As(err, &reply):
		return fmt.Sprintf("The server turned the connection away (code %d).", reply.Code)
	case isNet && timeout.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "The server did not answer in time. Check the encryption and the port."
	case isNet:
		return "The server could not be reached. Check its name and port."
	default:
		return "The server did not accept the connection. Check the encryption and the port."
	}
}

// Nearby refuses a server that is not on the same machine or private network.
func Nearby(ctx context.Context, host string) error {
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return &Problem{Message: fmt.Sprintf("There is no server called %s.", host), Cause: err}
	}
	for _, a := range addresses {
		if !a.IP.IsLoopback() && !a.IP.IsPrivate() {
			return &Problem{Message: "Choose an encryption. Mail can go without it only to a server on the same machine or private network."}
		}
	}
	return nil
}

// Check connects and signs in, without sending anything.
func Check(ctx context.Context, s Server) error {
	conn, err := connect(ctx, s)
	if err != nil {
		return err
	}
	conn.close()
	return nil
}

// Send delivers one message to the server. It gives the server until ctx ends
// to take it, up to Patience.
func Send(ctx context.Context, s Server, m Message) error {
	msg := mail.NewMsg()
	for _, err := range []error{msg.FromFormat(m.FromName, m.From), msg.To(m.To), replyTo(msg, m.ReplyTo)} {
		if err != nil {
			return &Problem{Reason: Refused, Message: "That is not an address mail can go to.", Cause: err}
		}
	}
	msg.Subject(m.Subject)
	msg.SetMessageIDWithValue(m.ID)
	msg.SetDate()
	msg.SetGenHeader(mail.Header("Auto-Submitted"), "auto-generated") // so that nobody's holiday reply comes back
	msg.SetBodyString(mail.TypeTextPlain, m.Text)
	msg.AddAlternativeString(mail.TypeTextHTML, m.HTML)
	if m.Attachment != nil {
		msg.AttachReadSeeker(m.AttachmentName, bytes.NewReader(m.Attachment), mail.WithFileContentType("application/pdf"))
	}

	conn, err := connect(ctx, s)
	if err != nil {
		return err
	}
	defer conn.close()
	patience := Patience
	if end, ok := ctx.Deadline(); ok {
		patience = max(min(patience, time.Until(end)), 100*time.Millisecond)
	}
	if err := mail.WithTimeout(patience)(conn.client); err != nil {
		return err
	}
	err = conn.client.SendWithSMTPClient(conn.smtp, msg)
	// The server can take a message and still fail afterwards. Sending it
	// again would deliver it twice.
	if err == nil || msg.IsDelivered() {
		return nil
	}
	var failure *mail.SendError
	if !errors.As(err, &failure) {
		return &Problem{Reason: Busy, Message: "The connection was lost while sending.", Cause: err}
	}
	code := failure.ErrorCode()
	switch {
	case failure.Reason == mail.ErrSMTPMailFrom:
		return &Problem{Message: fmt.Sprintf("The server does not accept mail from %s (code %d).", m.From, code), Cause: err}
	case code >= 500 && failure.Reason == mail.ErrSMTPRcptTo:
		return &Problem{Refused, fmt.Sprintf("The server refused the address (code %d).", code), err}
	case code >= 500:
		return &Problem{Refused, fmt.Sprintf("The server refused the message (code %d).", code), err}
	case code == 0 && failure.Reason == mail.ErrSMTPDataClose:
		// It has the whole message and never said what it did with it. Trying
		// again could deliver it over and over.
		return &Problem{Refused, "The server took the message but did not confirm it. Check whether it arrived before sending it again.", err}
	case code >= 400:
		return &Problem{Busy, fmt.Sprintf("The server asked to try later (code %d).", code), err}
	default:
		return &Problem{Busy, "The connection was lost while sending.", err}
	}
}

func replyTo(msg *mail.Msg, address string) error {
	if address == "" {
		return nil
	}
	return msg.ReplyTo(address)
}
