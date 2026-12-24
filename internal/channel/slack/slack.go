// Package slack delivers messages to a Slack channel through an incoming
// webhook.
package slack

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/bombfork/notifier/internal/channel"
	"github.com/bombfork/notifier/internal/webhook"
)

// EnvWebhookURL holds the webhook URL, which is the credential.
const EnvWebhookURL = "NOTIFIER_SLACK_WEBHOOK_URL"

// maxText is the length Slack recommends for the text of a message, in
// characters.
const maxText = 4000

// Definition is the slack channel.
var Definition = channel.Definition{
	Name:    "slack",
	Summary: "a Slack channel, through an incoming webhook",
	Settings: []channel.Setting{
		{
			Env:         EnvWebhookURL,
			Description: "URL of the Slack incoming webhook (https://hooks.slack.com/services/...)",
			Required:    true,
			Secret:      true,
		},
	},
	New: func(values channel.Values) (channel.Channel, error) {
		target := values[EnvWebhookURL]
		if err := validateWebhookURL(target); err != nil {
			return nil, err
		}
		return &Channel{url: target}, nil
	},
}

var hosts = map[string]bool{
	"hooks.slack.com":     true,
	"hooks.slack-gov.com": true,
}

// Workflow triggers (/triggers/...) live on the same host and take another
// payload: they are not incoming webhooks.
var webhookPath = regexp.MustCompile(`^/services/[A-Za-z0-9]+/[A-Za-z0-9]+/[A-Za-z0-9]+$`)

func validateWebhookURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return channel.Invalid(EnvWebhookURL, "is not a URL")
	}
	switch {
	case u.Scheme != "https":
		return channel.Invalid(EnvWebhookURL, "is not an https URL")
	case u.User != nil:
		return channel.Invalid(EnvWebhookURL, "must not hold a user name")
	case !hosts[strings.ToLower(u.Host)]:
		return channel.Invalid(EnvWebhookURL, "is not a Slack URL: its host must be hooks.slack.com")
	case !webhookPath.MatchString(u.Path):
		return channel.Invalid(EnvWebhookURL, "is not a Slack incoming webhook URL: its path must be /services/<team>/<app>/<token>")
	}
	return nil
}

// Channel posts to one Slack incoming webhook.
type Channel struct {
	url    string
	client webhook.Client
}

type payload struct {
	Text        string       `json:"text,omitempty"`
	Attachments []attachment `json:"attachments,omitempty"`
}

type attachment struct {
	Color    string   `json:"color"`
	Fallback string   `json:"fallback"`
	Text     string   `json:"text"`
	MrkdwnIn []string `json:"mrkdwn_in"`
}

// Send posts the message. A status puts it in an attachment, the only form
// Slack colors.
func (c *Channel) Send(ctx context.Context, msg channel.Message) error {
	return c.client.PostJSON(ctx, c.url, render(msg))
}

func render(msg channel.Message) payload {
	text := format(msg)
	rgb, ok := msg.Status.Color()
	if !ok {
		return payload{Text: text}
	}
	fallback := msg.Title
	if fallback == "" {
		fallback = firstLine(msg.Body)
	}
	return payload{Attachments: []attachment{{
		Color:    fmt.Sprintf("#%06X", rgb),
		Fallback: channel.Truncate(fallback, maxText),
		Text:     text,
		MrkdwnIn: []string{"text"},
	}}}
}

// format writes the message in Slack's mrkdwn: the title in bold and linked
// to the URL, then the body.
func format(msg channel.Message) string {
	var head, tail string
	switch {
	case msg.Title != "" && msg.URL != "":
		head = fmt.Sprintf("*<%s|%s>*", escapeURL(msg.URL), escape(msg.Title))
	case msg.Title != "":
		head = "*" + escape(msg.Title) + "*"
	case msg.URL != "":
		tail = "<" + escapeURL(msg.URL) + ">"
	}

	// The head and the tail are kept whole: the body takes what is left.
	room := maxText - len([]rune(head)) - len([]rune(tail)) - 2
	parts := make([]string, 0, 3)
	for _, part := range []string{head, escape(channel.Truncate(msg.Body, room)), tail} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n")
}

// The three characters Slack asks to escape. Escaping them also keeps text
// from a pull request title or a commit message from writing a <!channel>
// mention.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escape(s string) string {
	return escaper.Replace(s)
}

// escapeURL keeps a URL from closing the <url|text> form it is written in.
func escapeURL(s string) string {
	return strings.NewReplacer("|", "%7C", "<", "%3C", ">", "%3E").Replace(s)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}
