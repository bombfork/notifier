// Package discord delivers messages to a Discord channel through an incoming
// webhook.
package discord

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	"github.com/bombfork/notifier/internal/channel"
	"github.com/bombfork/notifier/internal/webhook"
)

// EnvWebhookURL holds the webhook URL, which is the credential.
const EnvWebhookURL = "NOTIFIER_DISCORD_WEBHOOK_URL"

// Limits of the Discord API, in characters.
const (
	maxContent     = 2000
	maxTitle       = 256
	maxDescription = 4096
)

// Definition is the discord channel.
var Definition = channel.Definition{
	Name:    "discord",
	Summary: "a Discord channel, through an incoming webhook",
	Settings: []channel.Setting{
		{
			Env:         EnvWebhookURL,
			Description: "URL of the Discord webhook (https://discord.com/api/webhooks/<id>/<token>)",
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
	"discord.com":        true,
	"discordapp.com":     true,
	"ptb.discord.com":    true,
	"canary.discord.com": true,
}

var webhookPath = regexp.MustCompile(`^/api(/v\d+)?/webhooks/\d+/[A-Za-z0-9._-]+$`)

// validateWebhookURL accepts the URLs Discord gives for a webhook, and
// nothing else: the message must not go to another host by mistake.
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
		return channel.Invalid(EnvWebhookURL, "is not a Discord URL: its host must be discord.com")
	case !webhookPath.MatchString(u.Path):
		return channel.Invalid(EnvWebhookURL, "is not a Discord webhook URL: its path must be /api/webhooks/<id>/<token>")
	}
	return nil
}

// Channel posts to one Discord webhook.
type Channel struct {
	url    string
	client webhook.Client
}

type payload struct {
	Content string  `json:"content,omitempty"`
	Embeds  []embed `json:"embeds,omitempty"`
	// Without it, text coming from a pull request title or a commit message
	// could ping @everyone.
	AllowedMentions allowedMentions `json:"allowed_mentions"`
}

type allowedMentions struct {
	Parse []string `json:"parse"`
}

type embed struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Color       *int   `json:"color,omitempty"`
}

// Send posts the message: as plain text when it is only a body, as an embed
// when it has a title, a status or a URL.
func (c *Channel) Send(ctx context.Context, msg channel.Message) error {
	return c.client.PostJSON(ctx, c.url, render(msg))
}

func render(msg channel.Message) payload {
	p := payload{AllowedMentions: allowedMentions{Parse: []string{}}}
	if msg.Title == "" && msg.Status == channel.StatusNone && msg.URL == "" {
		p.Content = channel.Truncate(msg.Body, maxContent)
		return p
	}

	e := embed{
		Title:       channel.Truncate(msg.Title, maxTitle),
		Description: msg.Body,
	}
	if rgb, ok := msg.Status.Color(); ok {
		e.Color = &rgb
	}
	if msg.URL != "" {
		if e.Title != "" {
			// The URL of an embed is the link of its title.
			e.URL = msg.URL
		} else {
			// Kept whole: a cut URL leads nowhere.
			room := maxDescription - len([]rune(msg.URL)) - 2
			e.Description = strings.TrimSpace(channel.Truncate(e.Description, room) + "\n\n" + msg.URL)
		}
	}
	e.Description = channel.Truncate(e.Description, maxDescription)
	p.Embeds = []embed{e}
	return p
}
