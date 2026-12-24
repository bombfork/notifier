#!/usr/bin/env bash
# Checks that a commit message follows Conventional Commits, with the commit
# types this repository accepts. Shared by the commit-msg hook and the
# commits:check task so both apply the same rule.
#
# Usage: check-commit-message.sh <commit message file>
set -euo pipefail

# The standard types, plus deps for dependency updates.
types=build,chore,ci,deps,docs,feat,fix,perf,refactor,revert,style,test

exec hk util check-conventional-commit --allowed-types "$types" "$1"
