#!/bin/sh
# Puts gockup, in $GOCKUP_BIN, in the applications menu: the entry and the icon
# are in the directory given. The window takes its icon from the entry.
set -eu
data="${XDG_DATA_HOME:-$HOME/.local/share}"
mkdir -p "$data/applications" "$data/icons/hicolor/scalable/apps"
cp "$1/gockup.svg" "$data/icons/hicolor/scalable/apps/gockup.svg"
sed "s|^Exec=.*|Exec=\"$GOCKUP_BIN/gockup\"|" "$1/gockup.desktop" >"$data/applications/gockup.desktop"
if command -v update-desktop-database >/dev/null; then update-desktop-database -q "$data/applications" || true; fi
