#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
PLUGIN_NAME="com.kowalsky.opendeck-audio.sdPlugin"
SRC_DIR="${ROOT_DIR}/${PLUGIN_NAME}"
BIN_PATH="${SRC_DIR}/bin/opendeck-audio"

USE_SYMLINK=false
CUSTOM_TARGET=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --symlink)
      USE_SYMLINK=true
      shift
      ;;
    --target)
      CUSTOM_TARGET="$2"
      shift 2
      ;;
    *)
      echo "Unknown option: $1" >&2
      echo "Usage: $0 [--symlink] [--target /path/to/opendeck/plugins]" >&2
      exit 1
      ;;
  esac
done

if [[ ! -x "${BIN_PATH}" ]]; then
  echo "Building Go binary first..."
  mkdir -p "${SRC_DIR}/bin"
  (cd "${ROOT_DIR}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BIN_PATH}" ./cmd/opendeck-audio)
fi

detect_plugins_dir() {
  if [[ -n "${CUSTOM_TARGET}" ]]; then
    echo "${CUSTOM_TARGET}"
    return
  fi

  local native_dir="${XDG_CONFIG_HOME:-$HOME/.config}/opendeck/plugins"
  local flatpak_dir="$HOME/.var/app/me.amankhanna.opendeck/config/opendeck/plugins"

  if [[ -d "${native_dir}" || -d "$(dirname "${native_dir}")" ]]; then
    echo "${native_dir}"
  elif [[ -d "${flatpak_dir}" || -d "$(dirname "${flatpak_dir}")" ]]; then
    echo "${flatpak_dir}"
  else
    echo "${native_dir}"
  fi
}

PLUGINS_DIR="$(detect_plugins_dir)"
DEST_DIR="${PLUGINS_DIR}/${PLUGIN_NAME}"

mkdir -p "${PLUGINS_DIR}"
rm -rf "${DEST_DIR}"

if [[ "${USE_SYMLINK}" == true ]]; then
  ln -s "${SRC_DIR}" "${DEST_DIR}"
  echo "Symlinked ${DEST_DIR} -> ${SRC_DIR}"
else
  cp -a "${SRC_DIR}" "${DEST_DIR}"
  echo "Installed ${PLUGIN_NAME} to ${DEST_DIR}"
fi

echo "Restart OpenDeck to load the Dynamic Audio Mixer plugin."
