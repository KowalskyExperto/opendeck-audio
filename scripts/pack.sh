#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
PLUGIN_NAME="com.kowalsky.opendeck-audio.sdPlugin"
DIST_DIR="${ROOT_DIR}/dist"
OUT_FILE="${DIST_DIR}/com.kowalsky.opendeck-audio.streamDeckPlugin"

if [[ ! -x "${ROOT_DIR}/${PLUGIN_NAME}/bin/opendeck-audio" ]]; then
  mkdir -p "${ROOT_DIR}/${PLUGIN_NAME}/bin"
  (cd "${ROOT_DIR}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${ROOT_DIR}/${PLUGIN_NAME}/bin/opendeck-audio" ./cmd/opendeck-audio)
fi

mkdir -p "${DIST_DIR}"
rm -f "${OUT_FILE}"

(cd "${ROOT_DIR}" && zip -r -q "${OUT_FILE}" "${PLUGIN_NAME}")
echo "Created package: ${OUT_FILE}"
