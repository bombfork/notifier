package email

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bombfork/notifier/internal/channel"
)

// fakeServer is an SMTP server for one test: it speaks enough of the protocol
// for a delivery and records what the client did.
type fakeServer struct {
	// implicit starts TLS with the connection; otherwise startTLS says
	// whether the STARTTLS extension is offered.
	implicit bool
	startTLS bool
	// mechanisms are the AUTH mechanisms offered, empty for none.
	mechanisms string
	// reject is a recipient the server refuses.
	reject string

	listener net.Listener
	config   *tls.Config
	roots    *x509.CertPool
	done     chan struct{}

	mu        sync.Mutex
	encrypted bool
	auth      string
	from      string
	to        []string
	data      string
}

func (s *fakeServer) start(t *testing.T) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "fake smtp"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	s.roots = x509.NewCertPool()
	s.roots.AddCert(cert)
	s.config = &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS12,
	}

	s.listener, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.serve(conn)
	}()
	t.Cleanup(func() {
		_ = s.listener.Close()
		<-s.done
	})
}

func (s *fakeServer) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	encrypted := false
	if s.implicit {
		conn = tls.Server(conn, s.config)
		encrypted = true
	}
	text := textproto.NewConn(conn)
	reply := func(format string, args ...any) { _ = text.PrintfLine(format, args...) }

	reply("220 fake ESMTP")
	for {
		line, err := text.ReadLine()
		if err != nil {
			return
		}
		command := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(command, "EHLO"):
			extensions := []string{"fake"}
			if s.startTLS && !encrypted {
				extensions = append(extensions, "STARTTLS")
			}
			if s.mechanisms != "" {
				extensions = append(extensions, "AUTH "+s.mechanisms)
			}
			for i, extension := range extensions {
				separator := "-"
				if i == len(extensions)-1 {
					separator = " "
				}
				reply("250%s%s", separator, extension)
			}
		case command == "STARTTLS":
			reply("220 go ahead")
			conn = tls.Server(conn, s.config)
			text = textproto.NewConn(conn)
			encrypted = true
		case strings.HasPrefix(command, "AUTH PLAIN "):
			decoded, _ := base64.StdEncoding.DecodeString(line[len("AUTH PLAIN "):])
			parts := strings.Split(string(decoded), "\x00")
			s.record(func() { s.auth = "plain " + strings.Join(parts[1:], ":") })
			reply("235 welcome")
		case command == "AUTH LOGIN":
			reply("334 %s", base64.StdEncoding.EncodeToString([]byte("Username:")))
			user, _ := text.ReadLine()
			reply("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
			password, _ := text.ReadLine()
			decodedUser, _ := base64.StdEncoding.DecodeString(user)
			decodedPassword, _ := base64.StdEncoding.DecodeString(password)
			s.record(func() { s.auth = "login " + string(decodedUser) + ":" + string(decodedPassword) })
			reply("235 welcome")
		case strings.HasPrefix(command, "MAIL FROM:"):
			s.record(func() {
				s.encrypted = encrypted
				s.from = address(line)
			})
			reply("250 ok")
		case strings.HasPrefix(command, "RCPT TO:"):
			to := address(line)
			if to == s.reject {
				reply("550 no such user")
				continue
			}
			s.record(func() { s.to = append(s.to, to) })
			reply("250 ok")
		case command == "DATA":
			reply("354 send it")
			lines, err := text.ReadDotLines()
			if err != nil {
				return
			}
			s.record(func() { s.data = strings.Join(lines, "\n") + "\n" })
			reply("250 queued")
		case command == "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 not implemented")
		}
	}
}

func (s *fakeServer) record(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// address is what stands between the angle brackets of MAIL FROM and RCPT TO.
func address(line string) string {
	_, rest, _ := strings.Cut(line, "<")
	inside, _, _ := strings.Cut(rest, ">")
	return inside
}

// channel returns a channel that sends to the server and trusts its
// certificate.
func (s *fakeServer) channel(t *testing.T, overrides channel.Values) *Channel {
	t.Helper()
	_, port, err := net.SplitHostPort(s.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	values := channel.Values{
		EnvHost: "127.0.0.1",
		EnvPort: port,
		EnvFrom: "CI <ci@example.com>",
		EnvTo:   "dev@example.com, ops@example.com",
	}
	if s.implicit {
		values[EnvTLS] = tlsImplicit
	}
	for name, value := range overrides {
		values[name] = value
	}
	c, err := newChannel(values)
	if err != nil {
		t.Fatal(err)
	}
	if got := strconv.Itoa(c.port); got != port {
		t.Fatalf("port = %s, want %s", got, port)
	}
	c.roots = s.roots
	return c
}

// wait returns once the server is done with its connection, so that what it
// recorded can be read.
func (s *fakeServer) wait(t *testing.T) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the server is still waiting for the client")
	}
}

var testMessage = channel.Message{Title: "Done", Body: "all good", Status: channel.StatusSuccess}

func TestSendWithStartTLSAndPlainAuth(t *testing.T) {
	server := &fakeServer{startTLS: true, mechanisms: "LOGIN PLAIN"}
	server.start(t)
	c := server.channel(t, channel.Values{EnvUsername: "ci", EnvPassword: "hunter2"})

	if err := c.Send(context.Background(), testMessage); err != nil {
		t.Fatal(err)
	}
	server.wait(t)

	if !server.encrypted {
		t.Error("the e-mail was sent in clear")
	}
	if server.auth != "plain ci:hunter2" {
		t.Errorf("auth = %q", server.auth)
	}
	if server.from != "ci@example.com" {
		t.Errorf("from = %q", server.from)
	}
	if strings.Join(server.to, " ") != "dev@example.com ops@example.com" {
		t.Errorf("to = %v", server.to)
	}
	header, body := parse(t, server.data)
	if header.Get("Subject") != "[success] Done" || body != "all good\n" {
		t.Errorf("subject %q, body %q", header.Get("Subject"), body)
	}
}

func TestSendWithImplicitTLSAndLoginAuth(t *testing.T) {
	server := &fakeServer{implicit: true, mechanisms: "LOGIN XOAUTH2"}
	server.start(t)
	c := server.channel(t, channel.Values{EnvUsername: "ci", EnvPassword: "hunter2"})

	if err := c.Send(context.Background(), testMessage); err != nil {
		t.Fatal(err)
	}
	server.wait(t)

	if !server.encrypted {
		t.Error("the e-mail was sent in clear")
	}
	if server.auth != "login ci:hunter2" {
		t.Errorf("auth = %q", server.auth)
	}
	if server.data == "" {
		t.Error("no e-mail received")
	}
}

func TestSendWithoutAuthentication(t *testing.T) {
	server := &fakeServer{startTLS: true, mechanisms: "PLAIN"}
	server.start(t)
	c := server.channel(t, nil)

	if err := c.Send(context.Background(), testMessage); err != nil {
		t.Fatal(err)
	}
	server.wait(t)

	if server.auth != "" {
		t.Errorf("auth = %q, want none", server.auth)
	}
	if server.data == "" {
		t.Error("no e-mail received")
	}
}

func TestSendRefusesAConnectionInClear(t *testing.T) {
	server := &fakeServer{mechanisms: "PLAIN"}
	server.start(t)
	c := server.channel(t, channel.Values{EnvUsername: "ci", EnvPassword: "hunter2"})

	err := c.Send(context.Background(), testMessage)
	if err == nil || !strings.Contains(err.Error(), "does not offer STARTTLS") {
		t.Fatalf("error = %v", err)
	}
	server.wait(t)

	if server.auth != "" || server.from != "" || server.data != "" {
		t.Errorf("something was sent in clear: auth %q, from %q, data %q", server.auth, server.from, server.data)
	}
}

func TestSendVerifiesTheCertificate(t *testing.T) {
	server := &fakeServer{startTLS: true}
	server.start(t)
	c := server.channel(t, nil)
	c.roots = nil

	err := c.Send(context.Background(), testMessage)
	if err == nil || !strings.Contains(err.Error(), "start TLS") {
		t.Fatalf("error = %v", err)
	}
	server.wait(t)

	if server.data != "" {
		t.Error("the e-mail was sent to a server that was not verified")
	}
}

func TestSendWithoutAMechanismInCommon(t *testing.T) {
	server := &fakeServer{startTLS: true, mechanisms: "XOAUTH2"}
	server.start(t)
	c := server.channel(t, channel.Values{EnvUsername: "ci", EnvPassword: "hunter2"})

	err := c.Send(context.Background(), testMessage)
	if err == nil || !strings.Contains(err.Error(), "neither PLAIN nor LOGIN") {
		t.Fatalf("error = %v", err)
	}
}

func TestSendReportsARefusedRecipient(t *testing.T) {
	server := &fakeServer{startTLS: true, reject: "ops@example.com"}
	server.start(t)
	c := server.channel(t, nil)

	err := c.Send(context.Background(), testMessage)
	if err == nil || !strings.Contains(err.Error(), "recipient ops@example.com refused") {
		t.Fatalf("error = %v", err)
	}
	server.wait(t)

	if server.data != "" {
		t.Error("the e-mail was sent although a recipient was refused")
	}
}
