#!/bin/bash
# Rebuilds packaging/AppIcon.icns, packaging/MenuBarIcon*.png and web/public icons from the SVG sources.
# Needs: node + the Playwright install in ../../tests, and macOS sips/iconutil.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$here/../.."
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
node "$here/render.mjs" "$tmp"
set="$tmp/AppIcon.iconset"; mkdir -p "$set"
for s in 16 32 128 256 512; do
  sips -z $s $s "$tmp/icon-1024.png" --out "$set/icon_${s}x${s}.png" >/dev/null
  d=$((s*2)); sips -z $d $d "$tmp/icon-1024.png" --out "$set/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$set" -o "$root/packaging/AppIcon.icns"
cp "$tmp/menubar.png" "$root/packaging/MenuBarIcon.png"
cp "$tmp/menubar@2x.png" "$root/packaging/MenuBarIcon@2x.png"
sips -z 180 180 "$tmp/icon-1024.png" --out "$root/web/public/apple-touch-icon.png" >/dev/null
echo "icons rebuilt"
