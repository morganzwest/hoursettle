// Package smtptest is a mail server for tests, which keeps what it is sent
// and can be told to misbehave.
package smtptest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// Message is one that the server accepted.
type Message struct {
	To      string
	Subject string
	Header  mail.Header
	Text    string
	HTML    string
	// Files are the attachments, by name.
	Files map[string][]byte
}

// Server is a running mail server.
type Server struct {
	Host  string
	Port  int
	Roots *x509.CertPool // trusts its certificate

	listener net.Listener
	tls      *tls.Config
	password string

	mu       sync.Mutex
	replies  map[string]string
	hangUp   bool
	delay    time.Duration
	messages []Message
}

// New starts a server on this machine. With a password, it asks for STARTTLS
// and then for "user" with that password.
func New(t *testing.T, password string) *Server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Host: "localhost", Port: l.Addr().(*net.TCPAddr).Port, listener: l, password: password, replies: map[string]string{}}
	if password != "" {
		s.certificate(t)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *Server) certificate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(der)
	s.Roots = x509.NewCertPool()
	s.Roots.AddCert(parsed)
	s.tls = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

// Answer makes the server reply to a command, such as RCPT, with something
// other than success. An empty reply goes back to normal. The end of a
// message is called ".",
// and "RCPT <name" is only for addresses that start so.
func (s *Server) Answer(command, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies[command] = reply
}

// HangUp makes the server drop the connection as soon as it has taken a
// message.
func (s *Server) HangUp(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hangUp = on
}

// Delay makes the server slow to say that it has taken a message.
func (s *Server) Delay(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delay = d
}

// Take returns the messages since it was last called.
func (s *Server) Take() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.messages
	s.messages = nil
	return out
}

func (s *Server) serve(c net.Conn) {
	defer func() { c.Close() }()
	r := bufio.NewReader(c)
	say := func(line string) { fmt.Fprint(c, line+"\r\n") }
	say("220 localhost ready")
	var to string
	secure, signedIn := false, s.password == ""
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		command := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		s.mu.Lock()
		reply, hangUp := s.replies[command], s.hangUp
		for start, r := range s.replies {
			if r != "" && strings.HasPrefix(start, "RCPT <") && strings.HasPrefix(line, "RCPT TO:"+start[5:]) {
				reply = r
			}
		}
		s.mu.Unlock()
		if reply != "" {
			say(reply)
			continue
		}
		switch command {
		case "EHLO", "HELO":
			switch {
			case s.tls != nil && !secure:
				say("250-localhost\r\n250 STARTTLS")
			case s.tls != nil:
				say("250-localhost\r\n250 AUTH PLAIN")
			default:
				say("250 localhost")
			}
		case "STARTTLS":
			say("220 go on")
			c = tls.Server(c, s.tls)
			r, secure = bufio.NewReader(c), true
		case "AUTH":
			given, _ := base64.StdEncoding.DecodeString(line[strings.LastIndex(line, " ")+1:])
			if string(given) != "\x00user\x00"+s.password {
				say("535 no")
				continue
			}
			signedIn = true
			say("235 welcome")
		case "MAIL":
			if !signedIn {
				say("530 sign in first")
				continue
			}
			say("250 ok")
		case "RCPT":
			to = line[strings.Index(line, "<")+1 : strings.Index(line, ">")]
			say("250 ok")
		case "DATA":
			say("354 go on")
			var data strings.Builder
			for {
				part, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(part, "."))
			}
			s.mu.Lock()
			reply, delay := s.replies["."], s.delay
			if reply == "" {
				s.messages = append(s.messages, parse(to, data.String()))
			}
			s.mu.Unlock()
			if reply != "" {
				say(reply)
				continue
			}
			time.Sleep(delay)
			say("250 taken")
			if hangUp {
				return
			}
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func parse(to, data string) Message {
	out := Message{To: to, Files: map[string][]byte{}}
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		out.Text = "unreadable: " + err.Error()
		return out
	}
	out.Header = m.Header
	out.Subject, _ = new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	out.read(m.Header.Get("Content-Type"), m.Header.Get("Content-Transfer-Encoding"), "", m.Body)
	return out
}

func (m *Message) read(kind, encoding, name string, body io.Reader) {
	kind, params, _ := mime.ParseMediaType(kind)
	if strings.HasPrefix(kind, "multipart/") {
		parts := multipart.NewReader(body, params["boundary"])
		for {
			p, err := parts.NextRawPart()
			if err != nil {
				return
			}
			m.read(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p.FileName(), p)
		}
	}
	switch encoding {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	}
	all, _ := io.ReadAll(body)
	text := strings.ReplaceAll(string(all), "\r\n", "\n")
	switch {
	case name != "":
		m.Files[name] = all
	case kind == "text/html":
		m.HTML = text
	default:
		m.Text = text
	}
}
