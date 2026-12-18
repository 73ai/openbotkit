#!/bin/bash
set -euo pipefail

favicon="${1:?favicon svg}"
output="${2:?output icns}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

{
  echo '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">'
  echo '<rect x="100" y="100" width="824" height="824" rx="185" fill="#f2f2f4"/>'
  echo '<g fill="none" transform="translate(262 262) scale(15.5)">'
  sed '1d;$d' "$favicon"
  echo '</g></svg>'
} > "$work/icon.svg"

sizes=(16 32 48 128 256 512 1024)
for size in "${sizes[@]}"; do
  rsvg-convert -w "$size" -h "$size" "$work/icon.svg" -o "$work/$size.png"
done

png2icns "$output" $(for size in "${sizes[@]}"; do echo "$work/$size.png"; done)
