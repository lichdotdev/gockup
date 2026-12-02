#!/bin/sh
# Wraps a macOS binary in gockup.app, which puts it in Launchpad, Spotlight and
# the Dock with its icon: packaging/bundle.sh <binary> <version> <outdir>. Needs
# a Mac, for sips, iconutil and codesign.
set -eu
bin="$1" version="$2" app="$3/gockup.app"
here="$(cd "$(dirname "$0")" && pwd)"

rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
install -m 755 "$bin" "$app/Contents/MacOS/gockup"
sed "s/@VERSION@/$version/g" "$here/Info.plist" >"$app/Contents/Info.plist"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/gockup.iconset"
for size in 16 32 128 256 512; do
	sips -z "$size" "$size" "$here/gockup-mac.png" --out "$tmp/gockup.iconset/icon_${size}x$size.png" >/dev/null
	sips -z "$((size * 2))" "$((size * 2))" "$here/gockup-mac.png" --out "$tmp/gockup.iconset/icon_${size}x$size@2x.png" >/dev/null
done
iconutil -c icns "$tmp/gockup.iconset" -o "$app/Contents/Resources/gockup.icns"

# ad hoc: arm64 refuses to run what has no signature, and a bundle whose seal
# leaves out its icon reads as damaged. Not notarized.
codesign --force --sign - "$app"
