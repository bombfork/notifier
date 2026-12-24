# notifier

A CLI and companion GitHub Action to send notifications from GitHub Actions workflow runs.

Sibling of [bombfork/releaser](https://github.com/bombfork/releaser) and [bombfork/updater](https://github.com/bombfork/updater), with the same shape: a single-binary CLI (`notifier`) and a composite action that downloads the released binary and runs it.

> Early stage: three channels, Discord, Slack and e-mail.

## Usage

```bash
notifier channels                    # list the channels and the settings each one reads
notifier validate --channel discord  # check the settings of channels, send nothing
notifier send --channel discord --title "Release published" --status success --message "v1.2.3 is out"
notifier send --channel email,slack --message-file notes.md --dry-run
```

A message has a title, a body, or both, and optionally:

- a status, `success`, `failure`, `warning`, `cancelled` or `info`, which colors the message where the channel can. `job.status` of GitHub Actions has the right form;
- a URL, what the message is about: the workflow run, a pull request.

`--message-file` reads the body from a file, `-` for the standard input.

### Channels

| Channel | Sends to | Rendering |
|---|---|---|
| `discord` | a Discord channel, through an incoming webhook | plain text for a body alone, an embed otherwise: the title linked to the URL, the status as its color. Mentions (`@everyone`, roles, users) never ping |
| `slack` | a Slack channel, through an incoming webhook | the title in bold and linked to the URL, then the body; the status as a colored bar. `<`, `>` and `&` are escaped, so `<!channel>` does not ping |
| `email` | the recipients, through an SMTP server | plain text; the subject is the title, or the first line of the body, after the status: `[failure] Tests failed` |

Text that is too long for a channel is cut, with an ellipsis: a notification that arrives cut is better than one that does not arrive.

### Settings

A channel reads its credentials from environment variables, never from the command line. `notifier channels` prints this list:

| Channel | Variable | | |
|---|---|---|---|
| `discord` | `NOTIFIER_DISCORD_WEBHOOK_URL` | required, secret | `https://discord.com/api/webhooks/<id>/<token>` |
| `slack` | `NOTIFIER_SLACK_WEBHOOK_URL` | required, secret | `https://hooks.slack.com/services/...` |
| `email` | `NOTIFIER_SMTP_HOST` | required | host name of the SMTP server |
| | `NOTIFIER_SMTP_PORT` | default `587` | |
| | `NOTIFIER_SMTP_USERNAME` | optional | leave empty for a server without authentication |
| | `NOTIFIER_SMTP_PASSWORD` | optional, secret | |
| | `NOTIFIER_SMTP_TLS` | optional | `starttls` or `implicit`; by default, implicit on port 465 and starttls elsewhere |
| | `NOTIFIER_EMAIL_FROM` | required | address the e-mail is sent from |
| | `NOTIFIER_EMAIL_TO` | required | recipients, separated by commas or line breaks |

### Validation

Before anything is sent, the settings of every channel asked for are checked:

- required settings are set. An unset secret reaches a workflow as an empty string, which is the usual way a notification silently stops working;
- each value has the form its channel expects. A Discord webhook URL is an `https` URL of `discord.com` with the path of a webhook, a Slack one of `hooks.slack.com`: a URL pasted in the wrong secret is refused, and the message does not go to another host;
- for e-mail: the port is a port, the addresses are addresses, user name and password come together.

All the problems are reported at once, each with the variable and the action input to fix. Values are never printed:

```
discord: NOTIFIER_DISCORD_WEBHOOK_URL is not a Discord URL: its host must be discord.com (action input discord-webhook-url)
email: NOTIFIER_SMTP_HOST is not set (action input smtp-host)
email: NOTIFIER_EMAIL_TO is not a list of e-mail addresses (action input email-to)
```

When one channel cannot be used, nothing is sent to the others. Validation does not contact anything: a webhook that was deleted, or a wrong password, only shows when sending.

### Sending

- The message goes to each channel in turn, also after one of them failed. The command fails when any did, and names it.
- Webhooks are tried up to three times on network errors, `429` and `5xx` responses, waiting what the server asks for. Redirects are not followed.
- E-mail is only sent over TLS, with the certificate of the server verified. A server that does not offer `STARTTLS` is refused. Authentication is `PLAIN`, or `LOGIN` for the servers that only offer that.
- `--timeout` (default one minute) bounds the whole command.

In GitHub Actions, `notifier` masks the secret settings in the logs, which covers a credential that does not come from a secret, and writes the step output `sent`.

The design is described in [docs/design](docs/design/README.md).

## GitHub Action

```yaml
- uses: bombfork/notifier@<commit> # v0.1.0
  if: ${{ failure() }}
  with:
    version: v0.1.0
    channels: discord
    discord-webhook-url: ${{ secrets.DISCORD_WEBHOOK }}
    status: ${{ job.status }}
    title: ${{ github.workflow }} failed in ${{ github.repository }}
    url: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
```

`<commit>` is the commit of the release: `git ls-remote https://github.com/bombfork/notifier v0.1.0` prints it. With the tag in the trailing comment and in `version`, [updater](https://github.com/bombfork/updater) moves all three to each new release. Referencing the tag instead, `bombfork/notifier@v0.1.0`, works without `version`.

| Input | |
|---|---|
| `channels` | required: `discord`, `email`, `slack`, separated by commas, spaces or line breaks |
| `title`, `message` | at least one of them |
| `status`, `url` | optional |
| `validate-only` | `true` checks the inputs of the channels and sends nothing |
| `dry-run` | `true` checks the inputs and shows the message without sending it |
| `version` | release of notifier to run; required when the action is pinned to a commit |

Each setting has an input named after its variable, without the prefix and with dashes: `discord-webhook-url`, `slack-webhook-url`, `smtp-host`, `smtp-port`, `smtp-username`, `smtp-password`, `smtp-tls`, `email-from`, `email-to`. Only those of the channels listed in `channels` are needed.

The output `sent` lists the channels that took the message, one per line.

Several channels at once, with a body:

```yaml
- uses: bombfork/notifier@<commit> # v0.1.0
  with:
    version: v0.1.0
    channels: discord, email
    discord-webhook-url: ${{ secrets.DISCORD_WEBHOOK }}
    smtp-host: smtp.example.com
    smtp-username: ${{ vars.SMTP_USERNAME }}
    smtp-password: ${{ secrets.SMTP_PASSWORD }}
    email-from: CI <ci@example.com>
    email-to: |
      dev@example.com
      ops@example.com
    status: success
    title: ${{ github.event.release.tag_name }} is released
    message: ${{ github.event.release.body }}
    url: ${{ github.event.release.html_url }}
```

### Failing early

A notification about a failure is often the last step of a job, and the one nobody tests. With `validate-only`, the same inputs are checked when the job starts:

```yaml
steps:
  - uses: bombfork/notifier@<commit> # v0.1.0
    with:
      version: v0.1.0
      channels: discord
      discord-webhook-url: ${{ secrets.DISCORD_WEBHOOK }}
      validate-only: true
  # ... the job ...
```

### When the notification fails

The step fails when a channel could not be used or did not take the message, and so does the job. Where a lost notification must not fail a job that succeeded, add `continue-on-error: true` to the step.

### Untrusted text

Titles and messages often hold text someone else wrote: a pull request title, a commit message. Pass it through inputs, as above, never inside a `run:` script. notifier keeps it from pinging a Discord server or a Slack channel, and from adding headers to an e-mail.
