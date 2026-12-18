#!/bin/bash
set -euo pipefail

out="${1:?output directory}"
: "${APPLE_TEAM_ID:?}"

scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

check_signature() {
  local path="$1" identifier="$2" details requirement
  codesign --verify --strict --verbose=2 "$path"
  details="$(codesign -dvvv "$path" 2>&1)"
  requirement="$(codesign -d -r- "$path" 2>&1)"
  grep -q "flags=.*runtime" <<< "$details" || { echo "$path: hardened runtime missing" >&2; return 1; }
  grep -q "^Timestamp=" <<< "$details" || { echo "$path: secure timestamp missing" >&2; return 1; }
  grep -q "^TeamIdentifier=$APPLE_TEAM_ID\$" <<< "$details" || { echo "$path: wrong team" >&2; return 1; }
  grep -q "identifier \"$identifier\"" <<< "$requirement" || { echo "$path: wrong identifier" >&2; return 1; }
  grep -q "certificate leaf\[subject.OU\] = $APPLE_TEAM_ID" <<< "$requirement" || { echo "$path: requirement lacks team" >&2; return 1; }
  codesign -d --entitlements - --xml "$path" 2> /dev/null > "$scratch/entitlements.plist"
  for key in com.apple.security.automation.apple-events com.apple.security.personal-information.addressbook; do
    [ "$(/usr/libexec/PlistBuddy -c "Print :$key" "$scratch/entitlements.plist")" = true ] || { echo "$path: entitlement $key missing" >&2; return 1; }
  done
  echo "ok $path ($identifier)"
}

for arch in arm64 amd64; do
  check_signature "$out/obkmacos-darwin-$arch" com.73ai.obkmacos

  mkdir -p "$scratch/$arch-binary"
  tar -xzf "$(ls "$out"/openbotkit_*_darwin_"$arch".tar.gz)" -C "$scratch/$arch-binary"
  check_signature "$scratch/$arch-binary/obk" com.73ai.openbotkit

  archive="$(ls "$out"/openbotkit-app_*_darwin_"$arch".tar.gz)"
  mkdir -p "$scratch/$arch"
  tar -xzf "$archive" -C "$scratch/$arch"
  app="$scratch/$arch/OpenBotKit.app"
  codesign --verify --deep --strict --verbose=2 "$app"
  check_signature "$app" com.73ai.openbotkit
  test -s "$app/Contents/Resources/OpenBotKit.icns" || { echo "$app: missing icon" >&2; exit 1; }
  xcrun stapler validate "$app"
  spctl --assess --type execute --verbose=4 "$app"
  file "$app/Contents/MacOS/openbotkit" | grep -q "$( [ "$arch" = arm64 ] && echo arm64 || echo x86_64 )" || { echo "$app: wrong architecture" >&2; exit 1; }
done
