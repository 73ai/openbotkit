#!/bin/bash
set -euo pipefail

keychain="${RUNNER_TEMP:?}/obk-signing.keychain-db"

create() {
  : "${APPLE_CERTIFICATE:?}" "${APPLE_CERTIFICATE_PASSWORD:?}"
  password="$(uuidgen)"
  certificate="$(mktemp)"
  trap 'rm -f "$certificate"' EXIT
  printf '%s' "$APPLE_CERTIFICATE" | base64 --decode > "$certificate"
  security create-keychain -p "$password" "$keychain"
  security set-keychain-settings -lut 3600 "$keychain"
  security unlock-keychain -p "$password" "$keychain"
  security import "$certificate" -f pkcs12 -k "$keychain" -P "$APPLE_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple: -k "$password" "$keychain" > /dev/null
  security list-keychains -d user -s "$keychain" login.keychain-db
  echo "KEYCHAIN_PATH=$keychain" >> "$GITHUB_ENV"
}

delete() {
  security delete-keychain "$keychain" 2> /dev/null || true
  rm -f "$keychain"
}

"$1"
