#!/usr/bin/env bash
# Cross-compile notifier archives for every (GOOS, GOARCH) target.
#
# Produces dist/notifier_<os>_<arch>.tar.gz files, each containing the
# notifier binary (notifier.exe on Windows), LICENSE and README.md, plus
# dist/checksums.txt with SHA-256 sums for every archive.
#
# Output layout matches the download URL the composite action in
# action.yml expects:
#   releases/download/<tag>/notifier_<os>_<arch>.tar.gz
#
# Targets are read from $RELEASER_GO_TARGETS (space-separated
# "<goos>/<goarch>" pairs, exported by releaser's "go" adapter at build
# time), falling back to a hardcoded list for local runs.
#
# RELEASER_VERSION is required; the build embeds it into the binary
# via -ldflags so `notifier --version` reports the release tag.

set -euo pipefail

: "${RELEASER_VERSION:?RELEASER_VERSION must be set}"

targets="${RELEASER_GO_TARGETS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64}"

rm -rf dist
mkdir -p dist

for target in $targets; do
  goos="${target%/*}"
  goarch="${target#*/}"

  binary="notifier"
  if [[ "$goos" == "windows" ]]; then
    binary="notifier.exe"
  fi

  staging="$(mktemp -d)"
  trap 'rm -rf "$staging"' EXIT

  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build \
    -trimpath \
    -ldflags "-s -w -X github.com/bombfork/notifier/internal/cli.Version=${RELEASER_VERSION}" \
    -o "${staging}/${binary}" \
    ./cmd

  cp LICENSE README.md "${staging}/"

  tar -czf "dist/notifier_${goos}_${goarch}.tar.gz" -C "${staging}" "${binary}" LICENSE README.md

  rm -rf "$staging"
  trap - EXIT
done

(cd dist && sha256sum notifier_*.tar.gz > checksums.txt)
