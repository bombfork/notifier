# 0003 — Credentials and validation

## Decision

A channel reads its settings, credentials included, from environment
variables named `NOTIFIER_<...>`. The composite action has one input per
setting, named after the variable without its prefix, in lower case with
dashes: `NOTIFIER_SMTP_HOST` is the input `smtp-host`. The action only
forwards inputs to variables; the binary validates.

Before anything is sent, `send` and `validate` check the settings of every
channel asked for:

1. Required settings are set. Values are trimmed first: blanks are not a
   value.
2. Each value has the form the channel expects (`New` of its definition).
3. Every problem of every channel is reported, each naming the channel, the
   variable and the action input. No value is ever part of an error.
4. If any channel has a problem, nothing is sent to any channel.

Validation is offline: it contacts nothing.

## Why

- **Environment, not flags.** Arguments show in process listings and in the
  command a workflow echoes. Secrets reach a step through `env:` anyway.
- **Validation in the binary.** It knows which channels were asked for, so it
  knows which inputs are needed: the action cannot mark them `required`.
  `required: true` would not help either: it does not fail a run when the
  caller passes an expression that evaluates to an empty string, which is
  what an unset secret does. One implementation also means the CLI and the
  action reject the same things, with tests.
- **Strict forms for webhook URLs.** A Discord webhook URL must be an `https`
  URL of a Discord host with a webhook path; a Slack one must be on
  `hooks.slack.com` under `/services/`. This catches the wrong secret pasted
  in the wrong place, and it means a message, which may hold private text,
  is not posted to an arbitrary host because a variable was wrong. The cost:
  a proxy in front of Discord or Slack is not supported.
- **All problems at once.** Each fix is a change of repository secrets and a
  new run. Reporting one problem per run wastes them.
- **All or nothing.** A notification that reached half of its channels looks
  sent. Failing before sending makes the failure unambiguous. This only
  covers what validation can see: a channel can still fail while sending,
  after another one succeeded (0002).
- **Offline.** A check that contacts the service would need network access
  and time at the start of every job, and for e-mail would mean logging in to
  the SMTP server twice. It may come as an option of `validate`.

## What follows

- `validate`, and the `validate-only` input, run the same checks without a
  message. Placed at the start of a job, they turn "the failure notification
  did not arrive" into a job that fails at once.
- `send --dry-run` runs the checks and prints the message.
- In GitHub Actions, the values of the settings marked secret are masked with
  `::add-mask::` before anything else is printed. Values that come from
  `secrets.*` are masked already; this covers a webhook URL kept in a
  variable or computed by a step.
- `internal/cli/action_test.go` compares `action.yml` to the definitions:
  every setting has an optional input without default, forwarded to its
  variable, and no variable is set that no channel reads.

## Open

- An online check in `validate`: Discord answers a `GET` on a webhook URL
  without posting, SMTP can log in without sending. Slack has no such call.
- Several destinations for one channel in one step (two Discord webhooks).
  Today that takes two steps.
- OAuth for SMTP (`XOAUTH2`), which some providers now require.
