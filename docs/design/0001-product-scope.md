# 0001 — Product scope

## Decision

notifier sends a notification from a GitHub Actions workflow run to one or
more channels. It has the shape of
[releaser](https://github.com/bombfork/releaser) and
[updater](https://github.com/bombfork/updater):

- a single-binary Go CLI,
- a composite GitHub Action that downloads the released binary and runs it,
- steps in the workflows of the consumer repository that call the action.

It replaces the third-party notification actions that workflows carry today,
one per channel, each with its own inputs and its own idea of what a message
is.

## Why

- releaser and updater report what they did and leave the announcement to the
  consumer workflow (updater 0001). That announcement needs a tool.
- A notification step is the least tested part of a workflow: it runs when
  something else failed, and a secret that is not set makes it do nothing, or
  fail, at the worst moment. Checking its credentials is the feature (0003).
- One action for every channel means one pin to keep up to date, and one way
  to write a message.

## Constraints

- **No configuration file.** releaser and updater act on the repository as a
  whole and read `.github/<tool>.yaml`. A notification belongs to a step: what
  to say, to whom, and when (`if:`) are decided there. Everything is an input
  of the action, or a flag and environment variables of the CLI.
- **The workflow decides when.** notifier does not look at the outcome of the
  job to decide whether to send. `if: ${{ failure() }}` does that, and
  `status` only says how to present the message.
- **The message is the caller's.** notifier adds nothing to it: no footer, no
  link to the run unless `url` gives one. Templates of common messages may
  come later, as an option.
- **A failed notification is a failed step.** The caller decides whether that
  fails the job, with `continue-on-error`.
- **notifier uses itself, releaser and updater.** Its own workflows build it
  from the commit they run on: the action needs a release, and a repository
  cannot wait for its own release to announce it.

## Open

- Templates for the usual messages (workflow failed, release published), so
  that consumers do not write the same `title` and `url` expressions.
- A first step of releaser and updater's generated workflows that calls
  notifier, once it is released.
