// Package email delivers messages by e-mail through an SMTP server.
package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/bombfork/notifier/internal/channel"
)

// The settings of the channel.
const (
	EnvHost     = "NOTIFIER_SMTP_HOST"
	EnvPort     = "NOTIFIER_SMTP_PORT"
	EnvUsername = "NOTIFIER_SMTP_USERNAME"
	EnvPassword = "NOTIFIER_SMTP_PASSWORD" // #nosec G101 -- the name of a variable, not a password.
	EnvTLS      = "NOTIFIER_SMTP_TLS"
	EnvFrom     = "NOTIFIER_EMAIL_FROM"
	EnvTo       = "NOTIFIER_EMAIL_TO"
)

// The values of NOTIFIER_SMTP_TLS. There is none for a connection in clear.
const (
	tlsStartTLS = "starttls"
	tlsImplicit = "implicit"
)

const (
	defaultPort = "587"
	// implicitPort is the port on which TLS starts with the connection.
	implicitPort = 465

	dialTimeout = 15 * time.Second
	// sendTimeout bounds the exchange when the context has no deadline.
	sendTimeout = time.Minute
	maxSubject  = 200
)

// Definition is the email channel.
var Definition = channel.Definition{
	Name:    "email",
	Summary: "e-mail, through an SMTP server",
	Settings: []channel.Setting{
		{Env: EnvHost, Description: "Host name of the SMTP server", Required: true},
		{Env: EnvPort, Description: "Port of the SMTP server", Default: defaultPort},
		{Env: EnvUsername, Description: "User name for the SMTP server; leave empty for a server without authentication"},
		{Env: EnvPassword, Description: "Password for the SMTP server", Secret: true},
		{Env: EnvTLS, Description: `How the connection is encrypted: "starttls" or "implicit"; by default, implicit on port 465 and starttls elsewhere`},
		{Env: EnvFrom, Description: "Address the e-mail is sent from", Required: true},
		{Env: EnvTo, Description: "Addresses the e-mail is sent to, separated by commas or line breaks", Required: true},
	},
	New: func(values channel.Values) (channel.Channel, error) {
		return newChannel(values)
	},
}

// Channel sends through one SMTP server, always over TLS.
type Channel struct {
	host     string
	port     int
	implicit bool
	username string
	password string
	from     *mail.Address
	to       []*mail.Address

	// roots replaces the system certificate authorities, for tests.
	roots *x509.CertPool
}

func newChannel(values channel.Values) (*Channel, error) {
	c := &Channel{
		host:     values[EnvHost],
		username: values[EnvUsername],
		password: values[EnvPassword],
	}
	var errs []error

	if net.ParseIP(c.host) == nil && strings.ContainsAny(c.host, "/: \t") {
		errs = append(errs, channel.Invalid(EnvHost, "must be a host name, without scheme or port"))
	}

	port, err := strconv.Atoi(values[EnvPort])
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, channel.Invalid(EnvPort, "is not a port number"))
	}
	c.port = port

	switch strings.ToLower(values[EnvTLS]) {
	case "":
		c.implicit = port == implicitPort
	case tlsStartTLS:
	case tlsImplicit:
		c.implicit = true
	default:
		errs = append(errs, channel.Invalid(EnvTLS, `must be "starttls" or "implicit"`))
	}

	switch {
	case c.username != "" && c.password == "":
		errs = append(errs, channel.Invalid(EnvPassword, "is not set, while "+EnvUsername+" is"))
	case c.username == "" && c.password != "":
		errs = append(errs, channel.Invalid(EnvUsername, "is not set, while "+EnvPassword+" is"))
	}

	if c.from, err = mail.ParseAddress(values[EnvFrom]); err != nil {
		errs = append(errs, channel.Invalid(EnvFrom, "is not an e-mail address"))
	}
	if c.to, err = parseRecipients(values[EnvTo]); err != nil {
		errs = append(errs, channel.Invalid(EnvTo, "is not a list of e-mail addresses"))
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return c, nil
}

// parseRecipients reads addresses separated by commas, line breaks, or both.
func parseRecipients(list string) ([]*mail.Address, error) {
	var lines []string
	for _, line := range strings.FieldsFunc(list, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line = strings.Trim(line, ", \t"); line != "" {
			lines = append(lines, line)
		}
	}
	return mail.ParseAddressList(strings.Join(lines, ","))
}

// Send delivers the message to every recipient in one e-mail.
func (c *Channel) Send(ctx context.Context, msg channel.Message) error {
	data, err := c.compose(msg, time.Now())
	if err != nil {
		return err
	}

	address := net.JoinHostPort(c.host, strconv.Itoa(c.port))
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", address, err)
	}
	defer func() { _ = conn.Close() }()

	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(sendTimeout)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}

	tlsConfig := &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12, RootCAs: c.roots}
	if c.implicit {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, c.host)
	if err != nil {
		return fmt.Errorf("greet %s: %w", address, err)
	}
	if !c.implicit {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("%s does not offer STARTTLS: nothing is sent over a connection in clear", address)
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("start TLS with %s: %w", address, err)
		}
	}

	if c.username != "" {
		auth, err := c.auth(client)
		if err != nil {
			return err
		}
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("authenticate: %w", err)
		}
	}

	if err := client.Mail(c.from.Address); err != nil {
		return fmt.Errorf("sender refused: %w", err)
	}
	for _, to := range c.to {
		if err := client.Rcpt(to.Address); err != nil {
			return fmt.Errorf("recipient %s refused: %w", to.Address, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("send the message: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("send the message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("send the message: %w", err)
	}
	// The message is accepted: a failed goodbye changes nothing.
	_ = client.Quit()
	return nil
}

// auth picks the mechanism: PLAIN, or LOGIN for the servers that only know
// that one.
func (c *Channel) auth(client *smtp.Client) (smtp.Auth, error) {
	_, mechanisms := client.Extension("AUTH")
	offered := strings.Fields(strings.ToUpper(mechanisms))
	for _, mechanism := range offered {
		if mechanism == "PLAIN" {
			return smtp.PlainAuth("", c.username, c.password, c.host), nil
		}
	}
	for _, mechanism := range offered {
		if mechanism == "LOGIN" {
			return loginAuth{username: c.username, password: c.password}, nil
		}
	}
	return nil, errors.New("the server accepts neither PLAIN nor LOGIN authentication")
}

// loginAuth is the LOGIN mechanism, which net/smtp does not provide.
type loginAuth struct {
	username, password string
}

func (a loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("the connection is not encrypted")
	}
	return "LOGIN", nil, nil
}

func (a loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(string(fromServer)), ":")) {
	case "username":
		return []byte(a.username), nil
	case "password":
		return []byte(a.password), nil
	}
	return nil, errors.New("unexpected challenge from the server")
}

// compose writes the e-mail: headers, then the body as plain text.
func (c *Channel) compose(msg channel.Message, now time.Time) ([]byte, error) {
	id, err := messageID(c.from.Address)
	if err != nil {
		return nil, err
	}
	recipients := make([]string, 0, len(c.to))
	for _, to := range c.to {
		recipients = append(recipients, to.String())
	}

	var b bytes.Buffer
	header := func(name, value string) {
		fmt.Fprintf(&b, "%s: %s\r\n", name, value)
	}
	header("From", c.from.String())
	header("To", strings.Join(recipients, ", "))
	header("Subject", mime.QEncoding.Encode("utf-8", subject(msg)))
	header("Date", now.Format(time.RFC1123Z))
	header("Message-ID", id)
	header("Auto-Submitted", "auto-generated")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")

	body := quotedprintable.NewWriter(&b)
	if _, err := body.Write([]byte(text(msg))); err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// subject is the title, or the first line of the body, after the status.
func subject(msg channel.Message) string {
	s := msg.Title
	if s == "" {
		s, _, _ = strings.Cut(strings.TrimSpace(msg.Body), "\n")
	}
	// A header is one line: no line break gets through, whatever the title.
	s = strings.Join(strings.Fields(s), " ")
	if msg.Status != channel.StatusNone {
		s = fmt.Sprintf("[%s] %s", msg.Status, s)
	}
	return channel.Truncate(s, maxSubject)
}

// text is the body, then the URL. A message with only a title repeats it,
// rather than being an empty e-mail.
func text(msg channel.Message) string {
	body := strings.TrimSpace(msg.Body)
	if body == "" && msg.URL == "" {
		body = msg.Title
	}
	if msg.URL != "" {
		body = strings.TrimSpace(body + "\n\n" + msg.URL)
	}
	return body + "\n"
}

// messageID is unique, in the domain of the sender.
func messageID(from string) (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	_, domain, _ := strings.Cut(from, "@")
	return fmt.Sprintf("<%s@%s>", hex.EncodeToString(random), domain), nil
}
