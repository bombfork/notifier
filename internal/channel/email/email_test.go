package email

import (
	"context"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/bombfork/notifier/internal/channel"
)

func values(overrides map[string]string) func(string) string {
	base := map[string]string{
		EnvHost: "smtp.example.com",
		EnvFrom: "CI <ci@example.com>",
		EnvTo:   "dev@example.com",
	}
	for name, value := range overrides {
		base[name] = value
	}
	return func(name string) string { return base[name] }
}

func TestDefaults(t *testing.T) {
	ch, err := Definition.Open(values(nil))
	if err != nil {
		t.Fatal(err)
	}
	c := ch.(*Channel)
	if c.port != 587 || c.implicit {
		t.Errorf("port %d, implicit %v: want 587 with STARTTLS", c.port, c.implicit)
	}
	if c.from.Address != "ci@example.com" || len(c.to) != 1 || c.to[0].Address != "dev@example.com" {
		t.Errorf("from %v, to %v", c.from, c.to)
	}
}

func TestTLSMode(t *testing.T) {
	for _, tc := range []struct {
		port, mode string
		implicit   bool
	}{
		{"465", "", true},
		{"587", "", false},
		{"25", "", false},
		{"2465", "implicit", true},
		{"465", "starttls", false},
		{"587", "STARTTLS", false},
	} {
		ch, err := Definition.Open(values(map[string]string{EnvPort: tc.port, EnvTLS: tc.mode}))
		if err != nil {
			t.Errorf("port %s, mode %q: %v", tc.port, tc.mode, err)
			continue
		}
		if got := ch.(*Channel).implicit; got != tc.implicit {
			t.Errorf("port %s, mode %q: implicit = %v, want %v", tc.port, tc.mode, got, tc.implicit)
		}
	}
}

func TestRecipients(t *testing.T) {
	ch, err := Definition.Open(values(map[string]string{
		EnvTo: "a@example.com, B <b@example.com>,\n\n  c@example.com\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, to := range ch.(*Channel).to {
		got = append(got, to.Address)
	}
	if strings.Join(got, " ") != "a@example.com b@example.com c@example.com" {
		t.Errorf("recipients = %v", got)
	}
}

func TestValidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		overrides map[string]string
		want      string
	}{
		{"no host", map[string]string{EnvHost: ""}, EnvHost + " is not set"},
		{"no sender", map[string]string{EnvFrom: ""}, EnvFrom + " is not set"},
		{"no recipient", map[string]string{EnvTo: " \n "}, EnvTo + " is not set"},
		{"host with scheme", map[string]string{EnvHost: "smtp://smtp.example.com"}, EnvHost + " must be a host name"},
		{"host with port", map[string]string{EnvHost: "smtp.example.com:587"}, EnvHost + " must be a host name"},
		{"port", map[string]string{EnvPort: "smtp"}, EnvPort + " is not a port number"},
		{"port range", map[string]string{EnvPort: "70000"}, EnvPort + " is not a port number"},
		{"tls", map[string]string{EnvTLS: "none"}, EnvTLS + ` must be "starttls" or "implicit"`},
		{"user without password", map[string]string{EnvUsername: "ci"}, EnvPassword + " is not set, while"},
		{"password without user", map[string]string{EnvPassword: "hunter2"}, EnvUsername + " is not set, while"},
		{"sender", map[string]string{EnvFrom: "ci at example.com"}, EnvFrom + " is not an e-mail address"},
		{"recipients", map[string]string{EnvTo: "dev@example.com, nobody"}, EnvTo + " is not a list of e-mail addresses"},
	} {
		_, err := Definition.Open(values(tc.overrides))
		if err == nil {
			t.Errorf("%s: no error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not contain %q", tc.name, err, tc.want)
		}
	}
}

func TestValidationReportsEverythingAndHidesValues(t *testing.T) {
	_, err := Definition.Open(values(map[string]string{
		EnvPort:     "0",
		EnvTLS:      "plain",
		EnvPassword: "hunter2",
		EnvFrom:     "nobody",
	}))
	if err == nil {
		t.Fatal("no error")
	}
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 4 {
		t.Errorf("%d problems reported, want 4:\n%s", len(lines), err)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "email: NOTIFIER_") {
			t.Errorf("line %q does not name the channel and the setting", line)
		}
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error holds the password:\n%s", err)
	}
}

// parse reads a composed e-mail back: its headers, and its decoded body.
func parse(t *testing.T, data string) (mail.Header, string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatalf("composed e-mail cannot be read: %v\n%s", err, data)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(m.Body))
	if err != nil {
		t.Fatal(err)
	}
	return m.Header, strings.ReplaceAll(string(body), "\r\n", "\n")
}

func compose(t *testing.T, msg channel.Message) (mail.Header, string) {
	t.Helper()
	c, err := newChannel(channel.Values{
		EnvHost: "smtp.example.com",
		EnvPort: "587",
		EnvFrom: "Intégration <ci@example.com>",
		EnvTo:   "dev@example.com, ops@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := c.compose(msg, time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, string(data))
}

func TestCompose(t *testing.T) {
	long := strings.Repeat("très long ", 40)
	header, body := compose(t, channel.Message{
		Title:  "Déploiement terminé",
		Body:   "line one\n" + long + "\n.\nlast",
		Status: channel.StatusSuccess,
		URL:    "https://example.com/run",
	})

	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	if subject != "[success] Déploiement terminé" {
		t.Errorf("subject = %q", subject)
	}
	from, err := header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "Intégration" || from[0].Address != "ci@example.com" {
		t.Errorf("from = %v, %v", from, err)
	}
	to, err := header.AddressList("To")
	if err != nil || len(to) != 2 {
		t.Errorf("to = %v, %v", to, err)
	}
	if date, err := header.Date(); err != nil || date.Year() != 2026 {
		t.Errorf("date = %v, %v", date, err)
	}
	if id := header.Get("Message-ID"); !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@example.com>") {
		t.Errorf("message id = %q", id)
	}
	if got := header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("content type = %q", got)
	}

	want := "line one\n" + long + "\n.\nlast\n\nhttps://example.com/run\n"
	if body != want {
		t.Errorf("body:\n%q\nwant:\n%q", body, want)
	}
}

func TestSubject(t *testing.T) {
	for _, tc := range []struct {
		msg  channel.Message
		want string
	}{
		{channel.Message{Title: "Done"}, "Done"},
		{channel.Message{Body: "\nfirst line\nsecond"}, "first line"},
		{channel.Message{Body: "tests failed", Status: channel.StatusFailure}, "[failure] tests failed"},
		// A line break in a subject would start another header.
		{channel.Message{Title: "Done\r\nBcc: someone@example.com"}, "Done Bcc: someone@example.com"},
	} {
		if got := subject(tc.msg); got != tc.want {
			t.Errorf("subject(%+v) = %q, want %q", tc.msg, got, tc.want)
		}
	}
	if got := len([]rune(subject(channel.Message{Title: strings.Repeat("a", 500)}))); got != maxSubject {
		t.Errorf("subject has %d characters, want %d", got, maxSubject)
	}
}

func TestText(t *testing.T) {
	for _, tc := range []struct {
		msg  channel.Message
		want string
	}{
		{channel.Message{Title: "Done", Body: "all good"}, "all good\n"},
		{channel.Message{Title: "Done"}, "Done\n"},
		{channel.Message{Title: "Done", URL: "https://example.com"}, "https://example.com\n"},
		{channel.Message{Body: "all good", URL: "https://example.com"}, "all good\n\nhttps://example.com\n"},
	} {
		if got := text(tc.msg); got != tc.want {
			t.Errorf("text(%+v) = %q, want %q", tc.msg, got, tc.want)
		}
	}
}

func TestSendFailsWhenTheServerIsUnreachable(t *testing.T) {
	c, err := newChannel(channel.Values{EnvHost: "127.0.0.1", EnvPort: "1", EnvFrom: "ci@example.com", EnvTo: "dev@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Send(context.Background(), channel.Message{Body: "hello"})
	if err == nil || !strings.Contains(err.Error(), "connect to 127.0.0.1:1") {
		t.Errorf("error = %v", err)
	}
}
