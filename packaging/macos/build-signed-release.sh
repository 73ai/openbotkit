#!/bin/bash
set -euo pipefail

version="${1:?version}"
out="${2:?output directory}"
work="${3:?work directory}"
: "${APPLE_SIGNING_IDENTITY:?}"

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../.." && pwd)"
bundle_id="com.73ai.openbotkit"
helper_id="com.73ai.obkmacos"

sign() {
  codesign --force --options runtime --timestamp \
    --entitlements "$here/entitlements.plist" \
    ${KEYCHAIN_PATH:+--keychain "$KEYCHAIN_PATH"} \
    --sign "$APPLE_SIGNING_IDENTITY" "$@"
}

swift_target() {
  case "$1" in
    arm64) echo arm64-apple-macosx14.0 ;;
    amd64) echo x86_64-apple-macosx13.0 ;;
  esac
}

mkdir -p "$out"
cd "$root"
for arch in arm64 amd64; do
  binary="$work/obk_darwin_$arch/obk"
  app="$work/app_darwin_$arch/OpenBotKit.app"
  mkdir -p "$(dirname "$binary")" "$app/Contents/MacOS" "$app/Contents/Resources"

  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build \
    -ldflags "-s -w -X github.com/73ai/openbotkit/internal/cli.Version=$version" \
    -o "$binary" .

  cp "$binary" "$app/Contents/MacOS/openbotkit"
  cp "$here/Info.plist" "$app/Contents/Info.plist"
  "$here/make-icns.sh" "$root/website/public/favicon.svg" "$app/Contents/Resources/OpenBotKit.icns"
  sign -i "$bundle_id" "$binary"
  sign "$app"

  helper="$out/obkmacos-darwin-$arch"
  swiftc -O -target "$(swift_target "$arch")" -o "$helper" swift/obkmacos.swift
  sign -i "$helper_id" "$helper"
done
