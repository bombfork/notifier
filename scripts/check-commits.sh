#!/usr/bin/env bash
# Checks that every commit in a range follows Conventional Commits.
#
# Usage: check-commits.sh [range]    (default: origin/main..HEAD)
set -euo pipefail

range=${1:-origin/main..HEAD}

message=$(mktemp)
trap 'rm -f "$message"' EXIT

commits=$(git rev-list --reverse --no-merges "$range")
if [ -z "$commits" ]; then
  echo "no commits in $range"
  exit 0
fi

failed=0
for commit in $commits; do
  git log -1 --format=%B "$commit" >"$message"
  subject=$(git log -1 --format='%h %s' "$commit")
  if output=$("$(dirname "$0")/check-commit-message.sh" "$message" 2>&1); then
    echo "ok    $subject"
  else
    echo "FAIL  $subject"
    echo "$output" | sed 's/^/      /'
    failed=1
  fi
done

exit "$failed"
