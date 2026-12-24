#!/usr/bin/env bash
# Runs `mise run ci` on every commit of a range, oldest first, and stops at
# the first commit that fails. Pull requests are merged by rebase, so each of
# their commits lands on main and must pass on its own.
#
# Usage: test-commits.sh [range]    (default: origin/main..HEAD)
#
# The working tree must be clean: each commit is checked out in turn.
set -euo pipefail

# Everything runs from this function so that bash has read the whole script
# before a checkout replaces the file with another version of it.
main() {
  local range=${1:-origin/main..HEAD}

  if [ -n "$(git status --porcelain)" ]; then
    echo "working tree is not clean: commit or set aside your changes first" >&2
    exit 1
  fi

  local commits
  commits=$(git rev-list --reverse --no-merges "$range")
  if [ -z "$commits" ]; then
    echo "no commits in $range"
    exit 0
  fi

  # Checkouts are forced: the tree was clean when the script started, so a
  # change found later was made by a step below. `mise install` rewrites
  # mise.lock when the tools installed differ from the ones it locks.

  # Not local: the exit trap runs after this function has returned.
  start=$(git symbolic-ref --quiet --short HEAD || git rev-parse HEAD)
  trap 'git checkout --quiet --force "$start"' EXIT

  local commit subject
  for commit in $commits; do
    subject=$(git log -1 --format='%h %s' "$commit")
    echo "==> $subject"
    git checkout --quiet --force --detach "$commit"
    # A commit may change the pinned tools.
    mise install --quiet
    if ! mise run ci; then
      echo "FAIL  $subject" >&2
      exit 1
    fi
    echo "ok    $subject"
  done
}

main "$@"
