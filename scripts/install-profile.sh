#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_PATH="${REPO_ROOT}/com.kowalsky.opendeck-audio.sdPlugin/bin/opendeck-audio"

if [[ ! -x "${BIN_PATH}" ]]; then
  echo "Building Go binary first..."
  (cd "${REPO_ROOT}" && mkdir -p "$(dirname "${BIN_PATH}")" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BIN_PATH}" ./cmd/opendeck-audio)
fi

exec "${BIN_PATH}" install-profile "$@"
