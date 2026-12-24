package discord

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
		"https://discord.com/api/webhooks/123456789012345678/abc-DEF_123",
		"https://discordapp.com/api/webhooks/123456789012345678/abc-DEF_123",
		"https://canary.discord.com/api/v10/webhooks/123456789012345678/abc-DEF_123",
		"https://discord.com/api/webhooks/123456789012345678/abc-DEF_123?thread_id=42",
	} {
		if _, err := open(url); err != nil {
			t.Errorf("%s: %v", url, err)
		}
	}

	for url, want := range map[string]string{
		"": "is not set",
		"http://discord.com/api/webhooks/123/abc":            "is not an https URL",
		"discord.com/api/webhooks/123/abc":                   "is not an https URL",
		"https://example.com/api/webhooks/123/abc":           "is not a Discord URL",
		"https://discord.com.example.com/api/webhooks/1/abc": "is not a Discord URL",
		"https://user@discord.com/api/webhooks/123/abc":      "must not hold a user name",
		"https://discord.com/channels/123/456":               "is not a Discord webhook URL",
		"https://discord.com/api/webhooks/123":               "is not a Discord webhook URL",
		"https://hooks.slack.com/services/T000/B000/XXXX":    "is not a Discord URL",
	} {
		_, err := open(url)
		if err == nil {
			t.Errorf("%q: no error", url)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %q does not contain %q", url, err, want)
		}
		if !strings.HasPrefix(err.Error(), "discord: "+EnvWebhookURL) {
			t.Errorf("%q: error %q does not name the channel and the setting", url, err)
		}
	}
}

func TestValidationErrorHidesTheValue(t *testing.T) {
	_, err := open("https://example.com/api/webhooks/123/secret-token")
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), "example.com") {
		t.Errorf("error %q holds the value", err)
	}
}

func TestRenderPlain(t *testing.T) {
	p := render(channel.Message{Body: "hello @everyone"})
	if p.Content != "hello @everyone" || len(p.Embeds) != 0 {
		t.Errorf("payload = %+v", p)
	}

	encoded, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	// An absent or null list would let Discord parse every mention.
	if !strings.Contains(string(encoded), `"allowed_mentions":{"parse":[]}`) {
		t.Errorf("mentions are not disabled in %s", encoded)
	}
}

func TestRenderPlainIsCut(t *testing.T) {
	p := render(channel.Message{Body: strings.Repeat("é", maxContent+10)})
	if got := len([]rune(p.Content)); got != maxContent {
		t.Errorf("content has %d characters, want %d", got, maxContent)
	}
}

func TestRenderEmbed(t *testing.T) {
	p := render(channel.Message{
		Title:  "Release published",
		Body:   "v1.2.3 is out",
		Status: channel.StatusSuccess,
		URL:    "https://example.com/release",
	})
	if p.Content != "" || len(p.Embeds) != 1 {
		t.Fatalf("payload = %+v", p)
	}
	e := p.Embeds[0]
	if e.Title != "Release published" || e.Description != "v1.2.3 is out" || e.URL != "https://example.com/release" {
		t.Errorf("embed = %+v", e)
	}
	if e.Color == nil || *e.Color != 0x2ECC71 {
		t.Errorf("color = %v", e.Color)
	}
}

func TestRenderEmbedWithoutTitleKeepsTheURL(t *testing.T) {
	url := "https://example.com/run"
	p := render(channel.Message{Body: strings.Repeat("a", maxDescription*2), URL: url})
	e := p.Embeds[0]
	if e.URL != "" {
		t.Errorf("an embed without title has no link, got %q", e.URL)
	}
	if !strings.HasSuffix(e.Description, "…\n\n"+url) {
		t.Errorf("description does not end with the URL: %q", e.Description[len(e.Description)-40:])
	}
	if got := len([]rune(e.Description)); got > maxDescription {
		t.Errorf("description has %d characters, limit is %d", got, maxDescription)
	}
}

func TestRenderStatusOnly(t *testing.T) {
	p := render(channel.Message{Body: "tests failed", Status: channel.StatusFailure})
	if len(p.Embeds) != 1 || p.Embeds[0].Description != "tests failed" || p.Embeds[0].Color == nil {
		t.Errorf("payload = %+v", p)
	}
}

func TestSend(t *testing.T) {
	var got payload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	c := &Channel{url: server.URL}
	if err := c.Send(context.Background(), channel.Message{Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	if got.Content != "hello" {
		t.Errorf("payload = %+v", got)
	}
}
