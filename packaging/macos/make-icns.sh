#!/bin/bash
set -euo pipefail

favicon="${1:?favicon svg}"
output="${2:?output icns}"

glyph="$(grep -Ev '</?svg' "$favicon")"
[ -n "$glyph" ] || { echo "$favicon: no artwork found" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

cat > "$work/icon.svg" <<SVG
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">
<filter id="shadow" x="-10%" y="-10%" width="120%" height="125%">
<feDropShadow dx="0" dy="10" stdDeviation="12" flood-color="#000000" flood-opacity="0.3"/>
</filter>
<rect x="100" y="100" width="824" height="824" rx="185" fill="#f2f2f4" stroke="#c8c8ce" stroke-width="3" filter="url(#shadow)"/>
<g fill="none" transform="translate(262 262) scale(15.5)">
$glyph
</g>
</svg>
SVG

images=()
for size in 16 32 48 128 256 512 1024; do
  rsvg-convert -w "$size" -h "$size" "$work/icon.svg" -o "$work/$size.png"
  images+=("$work/$size.png")
done

png2icns "$output" "${images[@]}"
