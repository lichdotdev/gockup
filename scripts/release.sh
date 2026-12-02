#!/bin/sh
# Cuts a release: what is under [Unreleased] in CHANGELOG.md becomes the
# version's section, committed and tagged. Pushing the tag publishes it.
set -eu
cd "$(dirname "$0")/.."
version="${1:?usage: scripts/release.sh 0.2.0}"
version="${version#v}"
echo "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$' || { echo "$version is not a version: 0.2.0, 0.2.0-rc.1" >&2; exit 1; }
[ "$(git branch --show-current)" = main ] || { echo "release from main" >&2; exit 1; }
git diff --quiet HEAD || { echo "commit your changes first" >&2; exit 1; }
! git rev-parse -q --verify "refs/tags/v$version" >/dev/null || { echo "v$version exists" >&2; exit 1; }
scripts/notes.sh Unreleased >/dev/null

sed -i.bak "s/^## \[Unreleased\]\$/## [Unreleased]\\
\\
## [$version] - $(date +%Y-%m-%d)/" CHANGELOG.md
rm CHANGELOG.md.bak
git commit -q -m "v$version" CHANGELOG.md
git tag -a "v$version" -m "v$version"
echo "tagged v$version; publish it with: git push origin main v$version"
