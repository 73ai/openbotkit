#!/bin/bash
set -euo pipefail

version="${1:?version}"
out="${2:?output directory}"
work="${3:?work directory}"
: "${APPLE_API_KEY_ID:?}" "${APPLE_API_ISSUER:?}" "${APPLE_API_KEY_P8:?}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
key="$scratch/AuthKey_$APPLE_API_KEY_ID.p8"
printf '%s' "$APPLE_API_KEY_P8" | base64 --decode > "$key"
chmod 600 "$key"

submission="$scratch/submission"
mkdir -p "$submission"
for arch in arm64 amd64; do
  mkdir -p "$submission/$arch"
  cp "$work/obk_darwin_$arch/obk" "$submission/$arch/obk"
  cp "$out/obkmacos-darwin-$arch" "$submission/$arch/obkmacos"
  ditto "$work/app_darwin_$arch/OpenBotKit.app" "$submission/$arch/OpenBotKit.app"
done
ditto -c -k --sequesterRsrc "$submission" "$scratch/submission.zip"

xcrun notarytool submit "$scratch/submission.zip" \
  --key "$key" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER" \
  --wait --output-format json > "$scratch/result.json"
id="$(jq -r .id "$scratch/result.json")"
status="$(jq -r .status "$scratch/result.json")"
xcrun notarytool log "$id" \
  --key "$key" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER" > "$scratch/log.json"
if [ "$status" != "Accepted" ]; then
  echo "notarization $id ended as $status" >&2
  cat "$scratch/log.json" >&2
  exit 1
fi

cdhash() {
  codesign -dvvv "$1" 2>&1 | sed -n 's/^CDHash=//p'
}
for file in "$submission"/*/obk "$submission"/*/obkmacos "$submission"/*/OpenBotKit.app; do
  hash="$(cdhash "$file")"
  if ! jq -e --arg hash "$hash" 'any(.ticketContents[]?; .cdhash == $hash)' "$scratch/log.json" > /dev/null; then
    echo "notarization $id does not cover $file (cdhash $hash)" >&2
    exit 1
  fi
done

for arch in arm64 amd64; do
  app="$work/app_darwin_$arch/OpenBotKit.app"
  for attempt in 1 2 3 4 5; do
    xcrun stapler staple "$app" && break
    [ "$attempt" = 5 ] && exit 1
    sleep 20
  done
  COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/openbotkit-app_${version}_darwin_$arch.tar.gz" -C "$(dirname "$app")" OpenBotKit.app
  COPYFILE_DISABLE=1 tar --no-xattrs -czf "$out/openbotkit_${version}_darwin_$arch.tar.gz" \
    -C "$work/obk_darwin_$arch" obk -C "$root" CHANGELOG.md README.md
done
echo "notarization $id accepted"
