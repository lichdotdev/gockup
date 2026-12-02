#!/bin/sh
# Prints the CHANGELOG.md section of a version (v0.2.0), the notes of its release.
set -eu
version="${1#v}"
notes="$(awk -v head="## [$version]" '
	index($0, head) == 1 { on = 1; next }
	/^## / || /^\[.*\]: / { on = 0 }
	on' "$(dirname "$0")/../CHANGELOG.md")"
[ -n "$(printf %s "$notes" | tr -d '[:space:]')" ] || { echo "CHANGELOG.md has nothing under [$version]" >&2; exit 1; }
printf '%s\n' "$notes"
