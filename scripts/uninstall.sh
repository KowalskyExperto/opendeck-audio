#!/usr/bin/env bash
set -euo pipefail

PLUGIN_NAME="com.kowalsky.opendeck-audio.sdPlugin"
CANDIDATES=(
  "${XDG_CONFIG_HOME:-$HOME/.config}/opendeck/plugins/${PLUGIN_NAME}"
  "$HOME/.var/app/me.amankhanna.opendeck/config/opendeck/plugins/${PLUGIN_NAME}"
)

REMOVED=false
for path in "${CANDIDATES[@]}"; do
  if [[ -e "${path}" || -L "${path}" ]]; then
    rm -rf "${path}"
    echo "Removed ${path}"
    REMOVED=true
  fi
done

if [[ "${REMOVED}" == false ]]; then
  echo "Plugin ${PLUGIN_NAME} was not found in standard OpenDeck directories."
fi
