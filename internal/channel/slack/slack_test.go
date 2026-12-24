package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bombfork/notifier/internal/channel"
)

func open(url string) (channel.Channel, error) {
	return Definition.Open(func(name string) string {
		if name == EnvWebhookURL {
			return url
		}
		return ""
	})
}

func TestWebhookURLValidation(t *testing.T) {
	for _, url := range []string{
		"https://hooks.slack.com/services/T00000000/B00000000/abcDEF123",
		"https://hooks.slack-gov.com/services/T00000000/B00000000/abcDEF123",
	} {
		if _, err := open(url); err != nil {
			t.Errorf("%s: %v", url, err)
		}
	}

	for url, want := range map[string]string{
		"": "is not set",
		"http://hooks.slack.com/services/T0/B0/abc":           "is not an https URL",
		"https://slack.com/services/T0/B0/abc":                "is not a Slack URL",
		"https://hooks.slack.com.example.com/services/T/B/a":  "is not a Slack URL",
		"https://user@hooks.slack.com/services/T0/B0/abc":     "must not hold a user name",
		"https://hooks.slack.com/triggers/T0/123/abc":         "is not a Slack incoming webhook URL",
		"https://hooks.slack.com/services/T0/B0":              "is not a Slack incoming webhook URL",
		"https://discord.com/api/webhooks/123456789/abc-DEF_": "is not a Slack URL",
	} {
		_, err := open(url)
		if err == nil {
			t.Errorf("%q: no error", url)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %q does not contain %q", url, err, want)
		}
		if !strings.HasPrefix(err.Error(), "slack: "+EnvWebhookURL) {
			t.Errorf("%q: error %q does not name the channel and the setting", url, err)
		}
	}
}

func TestFormat(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  channel.Message
		want string
	}{
		{"body", channel.Message{Body: "hello"}, "hello"},
		{"title", channel.Message{Title: "Done"}, "*Done*"},
		{"title and body", channel.Message{Title: "Done", Body: "all good"}, "*Done*\nall good"},
		{
			"title and url",
			channel.Message{Title: "Done", Body: "all good", URL: "https://example.com/run"},
			"*<https://example.com/run|Done>*\nall good",
		},
		{
			"url without title",
			channel.Message{Body: "all good", URL: "https://example.com/run"},
			"all good\n<https://example.com/run>",
		},
		{
			"escaping",
			channel.Message{Title: "a < b", Body: "<!channel> R&D -> done"},
			"*a &lt; b*\n&lt;!channel&gt; R&amp;D -&gt; done",
		},
		{
			"url that would close the link",
			channel.Message{Title: "t", URL: "https://example.com/a|b>c"},
			"*<https://example.com/a%7Cb%3Ec|t>*",
		},
	} {
		if got := format(tc.msg); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatCutsTheBodyOnly(t *testing.T) {
	url := "https://example.com/run"
	got := format(channel.Message{Title: "Done", Body: strings.Repeat("a", maxText*2), URL: url})
	if n := len([]rune(got)); n > maxText {
		t.Errorf("text has %d characters, limit is %d", n, maxText)
	}
	if !strings.HasPrefix(got, "*<"+url+"|Done>*\n") || !strings.HasSuffix(got, "…") {
		t.Errorf("the title and its link are not whole: %q…%q", got[:40], got[len(got)-10:])
	}
}

func TestRender(t *testing.T) {
	p := render(channel.Message{Body: "hello"})
	if p.Text != "hello" || len(p.Attachments) != 0 {
		t.Errorf("payload = %+v", p)
	}

	p = render(channel.Message{Title: "Tests", Body: "2 failed", Status: channel.StatusFailure})
	if p.Text != "" || len(p.Attachments) != 1 {
		t.Fatalf("payload = %+v", p)
	}
	a := p.Attachments[0]
	if a.Color != "#E74C3C" || a.Text != "*Tests*\n2 failed" || a.Fallback != "Tests" {
		t.Errorf("attachment = %+v", a)
	}

	p = render(channel.Message{Body: "first line\nsecond", Status: channel.StatusInfo})
	if got := p.Attachments[0].Fallback; got != "first line" {
		t.Errorf("fallback = %q", got)
	}
}

func TestSend(t *testing.T) {
	var got payload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	c := &Channel{url: server.URL}
	if err := c.Send(context.Background(), channel.Message{Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	if got.Text != "hello" {
		t.Errorf("payload = %+v", got)
	}
}
