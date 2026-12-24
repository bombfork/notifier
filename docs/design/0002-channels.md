# 0002 — Channels

## Decision

A channel is a way to deliver a message: Discord, Slack, e-mail. The core of
notifier is the model in `internal/channel`, which every channel implements:

- `Message`: a title, a body, a status, a URL. At least a title or a body.
- `Channel`: one method, `Send(ctx, Message) error`.
- `Definition`: what the rest of the program needs to know about a channel
  without importing it. Its name, the settings it reads (0003), and `New`,
  which validates the values of the settings and returns the `Channel`.

Each channel is a package under `internal/channel/` that exports its
`Definition`. The list of channels lives in `internal/cli/channels.go`.
`internal/notify` works on definitions only: select by name, open all of
them, send to each.

## Why

- **One message model.** The caller writes a notification once and names the
  channels. What differs between channels (an embed, a colored bar, a
  subject) is the channel's business.
- **A small model.** Title, body, status and URL are what every channel can
  show. Fields, images or buttons exist on some channels only; a model with
  them would be Discord's or Slack's model, with the others approximating it.
- **Definitions carry the settings as data.** The `channels` command, the
  check of required settings, the masks in GitHub Actions and the test that
  compares `action.yml` to the channels all read the same list. A channel
  cannot have a setting the action does not forward.

## Rendering rules

Each channel renders the model the way it can. Common rules:

- **Too long is cut, not refused.** Each channel knows its limits and cuts the
  body with an ellipsis. The title's link and a URL are kept whole.
- **The text does not ping.** Messages carry text from pull request titles
  and commit messages. Discord gets `allowed_mentions` with nothing allowed;
  Slack gets `<`, `>` and `&` escaped, which also disarms `<!channel>`.
- **The text does not escape its place.** An e-mail subject is one line,
  whatever the title; a URL cannot close the Slack link it is written in.
- **The status is a color where there is one**, a prefix of the subject in an
  e-mail. Without status, Discord and Slack get a plain message.

## Sending rules

- Channels are tried in the order given. A failure does not stop the others:
  the command fails at the end, with the name of each channel that failed.
- Webhooks (`internal/webhook`) are tried up to three times on network
  errors, `429` and `5xx`, and honor `Retry-After` up to a cap. Other
  responses are final. Redirects are not followed: the host was validated,
  the target of a redirect was not.
- E-mail is sent over TLS only, implicit or with `STARTTLS`, with the
  certificate verified. There is no setting to send in clear or to skip the
  verification.
- A webhook URL is a credential. Errors of the HTTP client are stripped of the
  URL before they are reported.

## Open

- Mentions on purpose: pinging a role when a release fails. It needs an
  explicit setting per channel, since the default must stay silent.
- Other channels: Microsoft Teams, Telegram, Matrix, a generic JSON webhook.
- Markdown differs between channels (`**bold**` for Discord, `*bold*` for
  Slack, nothing for plain-text e-mail). The body is passed as is; converting
  it, or sending HTML e-mail, is not decided.
